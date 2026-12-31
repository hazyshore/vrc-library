'use strict';

const COMPANION_MODEL_LIMIT = 256 * 1024 * 1024;
const COMPANION_MODEL_ENTRY = /\.model3\.json$/i;

function companionLocalPath(parent, ref) {
  if (typeof ref !== 'string' || !ref || /^(?:[\\/]|[a-z][a-z0-9+.-]*:)/i.test(ref) || ref.includes('\0')) {
    throw new Error(uiText('模型引用必须是本地相对路径'));
  }
  const parts = parent ? parent.split('/') : [];
  for (const part of ref.replaceAll('\\', '/').split('/')) {
    if (part === '..') {
      if (!parts.length) throw new Error(uiText('模型引用超出了所选文件夹'));
      parts.pop();
    } else if (part && part !== '.') parts.push(part);
  }
  return parts.join('/');
}

async function companionModelStorage(mode, value) {
  if (!window.indexedDB) throw new Error(uiText('当前浏览器无法保存 Live2D 模型'));
  const db = await new Promise((resolve, reject) => {
    const request = indexedDB.open('vrclib-live2d', 1);
    request.onupgradeneeded = () => request.result.createObjectStore('models');
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error);
  });
  try {
    return await new Promise((resolve, reject) => {
      const tx = db.transaction('models', mode === 'read' ? 'readonly' : 'readwrite');
      const store = tx.objectStore('models');
      const request = mode === 'read' ? store.get(STORE_PREFIX)
        : mode === 'remove' ? store.delete(STORE_PREFIX) : store.put(value, STORE_PREFIX);
      tx.oncomplete = () => resolve(request.result);
      tx.onabort = () => reject(tx.error || new Error(uiText('无法保存模型')));
    });
  } finally { db.close(); }
}

function companionFolderSource(files) {
  const entries = new Map();
  for (const file of files) {
    const path = companionLocalPath('', file.webkitRelativePath || file.name);
    entries.set(path, { size: file.size, read: async () => file });
  }
  return { entries, close: () => {} };
}

async function readCompanionModelHotkeys(entries, entry, parent, expressions, motions) {
  const config = entries.get(entry.replace(COMPANION_MODEL_ENTRY, '.vtube.json'));
  if (!config || config.size > 8 * 1024 * 1024) return [];
  let data;
  try { data = JSON.parse(await (await config.read()).text()); }
  catch { return []; } // A model can still render with a missing or invalid VTS configuration.
  if (!Array.isArray(data?.Hotkeys)) return [];

  const find = (items, ref) => {
    let path;
    try { path = companionLocalPath(parent, ref).toLowerCase(); } catch { return null; }
    const direct = items.find(item => companionLocalPath(parent, item.File).toLowerCase() === path);
    if (direct) return direct;
    // VTS stores basenames for files in subfolders, such as Exp3/ and Animation/.
    if (/[\\/]/.test(ref)) return null;
    const candidates = items.filter(item => item.File.replaceAll('\\', '/').split('/').at(-1).toLowerCase() === ref.toLowerCase());
    return candidates.length === 1 ? candidates[0] : null;
  };
  const animationFiles = Object.values(motions).flat().filter(item => item?.File);
  const expressionFiles = expressions.filter(item => item?.File && item?.Name);
  const hotkeys = [];
  for (const item of data.Hotkeys) {
    if (!item || item.IsActive === false) continue;
    const action = item.Action;
    const file = action === 'ToggleExpression' ? find(expressionFiles, item.File)?.Name
      : action === 'TriggerAnimation' || action === 'ChangeIdleAnimation' ? find(animationFiles, item.File)?.File : '';
    if (!file && action !== 'RemoveAllExpressions') continue;
    const keys = [item.Triggers?.Trigger1, item.Triggers?.Trigger2, item.Triggers?.Trigger3]
      .filter(key => typeof key === 'string' && key && key !== 'None');
    const seconds = Number(item.DeactivateAfterSecondsAmount);
    hotkeys.push({ name: typeof item.Name === 'string' && item.Name.trim() ? item.Name.trim() : file || uiText('移除所有表情'),
      action, file, keys, hold: item.DeactivateAfterKeyUp === true, freeze: item.StopsOnLastFrame === true,
      seconds: item.DeactivateAfterSeconds && Number.isFinite(seconds) && seconds > 0 ? seconds : 0 });
  }
  return hotkeys;
}

async function prepareCompanionModel(entries, entry, candidates, progress) {
  const manifest = entries.get(entry);
  if (manifest.size > 2 * 1024 * 1024) throw new Error(uiText('模型清单过大，请检查 .model3.json'));
  let data;
  try { data = JSON.parse(await (await manifest.read()).text()); }
  catch { throw new Error(uiText('无法读取 .model3.json，请检查模型清单')); }
  const refs = data?.FileReferences;
  if (data?.Version !== 3 || !refs?.Moc || !Array.isArray(refs.Textures) || !refs.Textures.length) {
    throw new Error(uiText('请选择完整的 VTS 模型，包含 .model3.json、.moc3 和贴图'));
  }
  const slash = entry.lastIndexOf('/');
  const parent = slash < 0 ? '' : entry.slice(0, slash);
  const dir = parent ? parent + '/' : '';
  const name = entry.slice(slash + 1).replace(COMPANION_MODEL_ENTRY, '');
  const expressions = Array.isArray(refs.Expressions) ? refs.Expressions.slice() : [];
  const motions = refs.Motions && typeof refs.Motions === 'object' && !Array.isArray(refs.Motions)
    ? { ...refs.Motions } : {};
  const otherDirs = candidates.filter(path => path !== entry).map(path => path.slice(0, path.lastIndexOf('/') + 1));
  const referenced = new Set([
    ...expressions.map(e => e?.File),
    ...Object.values(motions).flat().map(e => e?.File),
  ].filter(Boolean).map(file => companionLocalPath(parent, file)));
  if (!otherDirs.includes(dir)) {
    // VTube Studio packs commonly put expressions and motions next to the model
    // without listing them in FileReferences.
    for (const file of entries.keys()) {
      if (!file.startsWith(dir) || referenced.has(file) || otherDirs.some(other => other.startsWith(dir) && file.startsWith(other))) continue;
      const suffix = /\.(exp3|motion3)\.json$/i.exec(file);
      if (!suffix) continue;
      const relative = file.slice(dir.length);
      const label = relative.split('/').at(-1).slice(0, -suffix[0].length);
      if (suffix[1].toLowerCase() === 'exp3') {
        if (!expressions.some(e => e?.Name === label)) expressions.push({ Name: label, File: relative });
      } else {
        const hasIdle = Object.entries(motions).some(([group, list]) => /^idle$/i.test(group) && list?.length);
        const group = !hasIdle && /^(?:idle(?:[ _-].*)?|待机(?:动画)?|待機(?:動畫|アニメ)?)$/i.test(label) ? 'Idle' : 'VTS';
        motions[group] = [...(motions[group] || []), { Name: label, File: relative }];
      }
    }
  }
  data.FileReferences = { ...refs, Expressions: expressions, Motions: motions };
  const hotkeys = await readCompanionModelHotkeys(entries, entry, parent, expressions, motions);

  const wanted = [refs.Moc, ...refs.Textures, refs.Physics, refs.Pose,
    ...expressions.map(e => e?.File), ...Object.values(motions).flat().map(e => e?.File)];
  const paths = new Map();
  let total = 0;
  for (const file of new Set(wanted.filter(Boolean))) {
    const path = companionLocalPath(parent, file);
    const asset = entries.get(path);
    if (!asset) throw new Error(uiText('缺少模型文件：') + file);
    if (!paths.has(path)) total += asset.size;
    const aliases = paths.get(path) || [];
    aliases.push(file);
    paths.set(path, aliases);
  }
  if (total > COMPANION_MODEL_LIMIT) throw new Error(uiText('模型资源超过 256 MB，请使用贴图较小的版本'));
  const files = new Map();
  let done = 0;
  for (const [path, aliases] of paths) {
    progress(uiText`正在读取模型文件 ${++done} / ${paths.size}…`);
    const blob = await entries.get(path).read();
    for (const file of aliases) files.set(file, blob);
  }
  return { name, manifest: JSON.stringify(data), files, hotkeys };
}

function bindCompanionModels(onChange, moduleURL) {
  const zip = $('companionZip'), folder = $('companionFolder');
  const pickZip = $('companionPickZip'), pickFolder = $('companionPickFolder'), remove = $('companionRemove');
  const status = $('companionModelStatus'), choice = $('companionModelChoice');
  const list = $('companionModelList'), use = $('companionUseModel');
  let source = null, candidates = [], selected = null;

  const message = text => { status.textContent = text; };
  const busy = on => {
    pickZip.disabled = pickFolder.disabled = use.disabled = on;
    remove.disabled = on || !selected;
  };
  const saved = (record, activate) => {
    selected = record;
    remove.hidden = !record;
    message(record ? uiText('当前模型 · ') + record.name : uiText('尚未选择模型'));
    onChange(record, activate);
  };
  const closeSource = async () => {
    const previous = source;
    source = null;
    choice.hidden = true;
    if (previous) await previous.close();
  };
  const showError = error => {
    message(/[\u4e00-\u9fff]/.test(error?.message || '') ? error.message : uiText('无法读取模型，请检查 ZIP 或模型文件夹'));
  };
  const install = async path => {
    const record = await prepareCompanionModel(source.entries, path, candidates, message);
    try { await companionModelStorage('write', record); }
    catch { throw new Error(uiText('无法在此设备保存模型，请检查浏览器存储空间后重试')); }
    saved(record, true);
  };

  async function choose(input, isZip) {
    const files = [...input.files];
    input.value = '';
    if (!files.length) return;
    busy(true);
    message(uiText('正在查找模型…'));
    try {
      await closeSource();
      if (isZip) {
        const { openModelZip } = await import(moduleURL);
        source = await openModelZip(files[0]);
      } else source = companionFolderSource(files);
      candidates = [...source.entries.keys()].filter(path => !path.startsWith('__MACOSX/') && COMPANION_MODEL_ENTRY.test(path)).sort();
      if (!candidates.length) throw new Error(uiText('没有找到 .model3.json，请选择完整的 VTS 模型'));
      if (candidates.length === 1) {
        await install(candidates[0]);
        await closeSource();
      } else {
        list.replaceChildren(...candidates.map(path => new Option(path, path)));
        choice.hidden = false;
        message(uiText('请选择要使用的模型'));
      }
    } catch (error) {
      showError(error);
      await closeSource();
    } finally { busy(false); }
  }

  pickZip.addEventListener('click', () => zip.click());
  pickFolder.addEventListener('click', () => folder.click());
  zip.addEventListener('change', () => choose(zip, true));
  folder.addEventListener('change', () => choose(folder, false));
  use.addEventListener('click', async () => {
    if (!source || !candidates.includes(list.value)) return;
    busy(true);
    try { await install(list.value); await closeSource(); }
    catch (error) { showError(error); }
    finally { busy(false); }
  });
  remove.addEventListener('click', async () => {
    busy(true);
    try {
      await closeSource();
      await companionModelStorage('remove');
      saved(null, false);
    } catch { message(uiText('无法移除本机模型，请重试')); }
    finally { busy(false); }
  });
  busy(true);
  companionModelStorage('read').then(record => saved(record || null, false), () => {
    message(uiText('当前浏览器无法读取本机模型存储'));
  }).finally(() => busy(false));
}
