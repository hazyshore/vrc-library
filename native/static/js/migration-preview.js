'use strict';

// Only send a bounded thumbnail after confirmation. Do not treat covers as
// original files, or a new cover would defeat file reuse on the next import.
async function sourceThumbnail(ref, mappings, zip, extra) {
  if (!ref) return;
  const m = mappings[ref.root];
  let blob;
  if (ref.folder) blob = extra.get(ref.rel);
  else if (m?.select.value === '@archive' && ref.archivePath) {
    const entry = zip?.entries.get(ref.archivePath);
    if (entry?.size <= 16 << 20) blob = await entry.read();
  } else if (m?.select.value === '@local') {
    if (ref.stem) {
      for (const ext of ['png', 'jpg', 'jpeg', 'webp']) {
        blob = m.blobs.get(ref.stem + ext);
        if (blob) break;
      }
    } else blob = m.blobs.get(ref.rel);
  }
  if (!blob || blob.size > 16 << 20 || !/\.(png|jpe?g|webp|gif|bmp)$/i.test(blob.name || ref.archivePath)) return;
  const bitmap = await createImageBitmap(blob);
  try {
    const scale = Math.min(1, 640 / Math.max(bitmap.width, bitmap.height));
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.round(bitmap.width * scale));
    canvas.height = Math.max(1, Math.round(bitmap.height * scale));
    const ctx = canvas.getContext('2d');
    ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.drawImage(bitmap, 0, 0, canvas.width, canvas.height);
    return canvas.toDataURL('image/jpeg', 0.9).split(',')[1];
  } finally { bitmap.close(); }
}


function bindSourceMigrationPreview() {
  const status = $('sourcePreviewStatus'), picker = $('sourcePreviewFile');
  const results = $('sourcePreviewResults'), rows = $('sourcePreviewRows');
  const filter = $('sourcePreviewFilter'), check = $('sourcePreviewCheck');
  let worker, request, backup, mappings, page = 0, view = [];
  const selected = new Map(); // asset → chosen BOOTH ID, empty means files only
  const metadata = $('sourceImportMetadata'), favorites = $('sourceImportFavorites');
  const coverFiles = new Map();
  const dest = $('sourceImportDest'), review = $('sourceImportReview'), confirmBox = $('sourceImportConfirmBox');
  let importing = false, plan = null, radioSequence = 0;
  function showSelectionPage() {
    const list = $('sourceImportSelections'), start = list.children.length;
    for (const t of plan.slice(start, start + 40)) {
      const li = element('li', t.asset.name + ' · ');
      if (t.booth) {
        const link = element('a', 'BOOTH #' + t.booth);
        link.href = boothURL(t.booth); link.target = '_blank'; link.rel = 'noopener noreferrer'; li.append(link);
      } else li.append(uiText('只迁入素材'));
      list.append(li);
    }
    $('sourceImportMore').hidden = list.children.length >= plan.length;
  }
  const pageSize = 40;

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text != null) node.textContent = text;
    if (className) node.className = className;
    return node;
  }

  function invalidate() {
    selected.clear(); invalidatePlan();
    request?.abort();
    request = null;
    if (backup?.unity) for (const asset of backup.assets) {
      asset.files = asset.originalFiles;
      delete asset.notice;
    }
    for (const asset of backup?.assets || []) for (const f of asset.files) {
      if (mappings[f.root]?.select.value === '@archive') f.state = f.inArchive ? 'found' : 'missing';
      else delete f.state;
    }
    check.disabled = false;
    page = 0;
    if (backup) render();
  }

  function invalidatePlan() {
    plan = null;
    confirmBox.hidden = true;
    review.disabled = !selected.size;
    review.textContent = selected.size ? uiText('核对迁入清单（') + selected.size + uiText(' 件）') : uiText('核对迁入清单');
  }

  function counts(asset) {
    const n = { found: 0, missing: 0, unknown: 0 };
    for (const f of asset.files) n[f.state || 'unknown']++;
    return n;
  }

  function showRows() {
    rows.replaceChildren();
    if (!view.length) rows.append(element('p', uiText('没有符合条件的素材。'), 'set-help'));
    for (const { asset, n } of view.slice(page * pageSize, (page + 1) * pageSize)) {
      const row = element('div', null, 'source-import-row');
      const choose = element('input');
      choose.type = 'checkbox'; choose.checked = selected.has(asset); choose.disabled = !n.found;
      choose.setAttribute('aria-label', uiText('迁入 ') + asset.name);
      const detail = element('details', null, 'source-preview-item');
      const head = element('summary');
      head.append(element('strong', asset.name));
      const parts = [];
      if (n.found) parts.push(uiText('已找到 ') + n.found);
      if (n.missing) parts.push(uiText('缺失 ') + n.missing);
      if (n.unknown || !asset.files.length) parts.push(uiText('待核对') + (n.unknown ? ' ' + n.unknown : ''));
      if (asset.links.length) parts.push('BOOTH ' + asset.links.length);
      if (asset.metadata?.favorite) parts.push(uiText('旧库收藏'));
      if (asset.notice) parts.push(asset.notice);
      if (asset.importStatus) parts.push(asset.importStatus);
      head.append(element('small', parts.join(' · '), n.missing ? 'source-preview-warn' : 'set-help'));
      detail.append(head);
      choose.onchange = () => {
        if (choose.checked) selected.set(asset, ''); else selected.delete(asset);
        for (const input of detail.querySelectorAll('input[type=radio]')) {
          input.disabled = !choose.checked; input.checked = input.value === '';
        }
        invalidatePlan();
      };
      detail.addEventListener('toggle', () => {
        if (!detail.open || detail.children.length > 1) return;
        const radioName = 'source-booth-' + (++radioSequence);
        function choice(id, text) {
          const label = element('label'), input = element('input');
          input.type = 'radio'; input.name = radioName; input.value = id;
          input.disabled = !selected.has(asset); input.checked = (selected.get(asset) || '') === id;
          input.onchange = () => { if (input.checked) { selected.set(asset, id); invalidatePlan(); } };
          label.append(input, document.createTextNode(' ' + text));
          const p = element('p'); p.append(label); detail.append(p); return p;
        }
        if (asset.links.length) choice('', uiText('只迁入素材'));
        for (const link of asset.links) {
          const a = element('a', 'BOOTH #' + link.id);
          a.href = boothURL(link.id);
          a.target = '_blank'; a.rel = 'noopener noreferrer';
          choice(link.id, uiText('绑定 · ') + link.label + ' ').append(a);
        }
        if (!asset.links.length) detail.append(element('p', uiText('备份中没有可用的 BOOTH 链接。'), 'set-help'));
        const info = asset.metadata;
        const description = [info?.category, info?.creator, info?.tags.join('、'), info?.note].filter(Boolean).join(' · ');
        if (description) detail.append(element('p', description, 'source-preview-path'));
        if (!asset.files.length) detail.append(element('p', uiText('备份中没有本地文件位置。'), 'set-help'));
        for (const f of asset.files) {
          const labels = { found: uiText('已找到'), missing: uiText('缺失'), unknown: uiText('待核对') };
          const line = element('p', null, 'source-preview-path');
          line.title = f.path;
          const where = mappings[f.root]?.select.value === '@archive' ? uiText('ZIP 内') : '';
          line.append(element('span', where + labels[f.state || 'unknown'], f.state === 'missing' ? 'source-preview-warn' : 'set-help'),
            document.createTextNode(' · ' + (f.kind === 'dir' ? uiText('目录 ') : '') + (f.outputPath || (f.rel && f.rel !== '.' ? f.rel : f.path))));
          detail.append(line);
        }
      });
      row.append(choose, detail); rows.append(row);
    }
    const pages = Math.ceil(view.length / pageSize);
    $('sourcePreviewPages').hidden = pages < 2;
    $('sourcePreviewPrev').disabled = page === 0;
    $('sourcePreviewNext').disabled = page + 1 >= pages;
    $('sourcePreviewPageCount').textContent = (page + 1) + ' / ' + pages;
  }

  function render() {
    results.hidden = false;
    let found = 0, missingFiles = 0, missingOther = 0, linked = 0;
    view = [];
    for (const asset of backup.assets) {
      const n = counts(asset);
      const complete = n.found > 0 && !n.missing && !n.unknown;
      if (complete) found++;
      if (asset.links.length) linked++;
      for (const f of asset.files) if (f.state === 'missing') {
        if (f.kind === 'file') missingFiles++;
        else missingOther++;
      }
      if (filter.value === 'all' || (filter.value === 'found' && complete) ||
          (filter.value === 'missing' && n.missing) || (filter.value === 'unknown' && (n.unknown || !asset.files.length)) ||
          (filter.value === 'links' && asset.links.length)) view.push({ asset, n });
    }
    $('sourcePreviewTotals').textContent = uiText('共 ') + backup.assets.length + uiText(' 件素材 · 已定位 ') + found +
      uiText(' 件 · ') + linked + uiText(' 件有 BOOTH 链接 · 缺失文件 ') + missingFiles + uiText(' 项') +
      (missingOther ? uiText(' · 其他缺失路径 ') + missingOther + uiText(' 项') : '');
    showRows();
  }

  function mappingRow(old, i) {
    const row = element('div', null, 'source-preview-map');
    const label = element('label', old);
    const select = element('select');
    select.id = 'sourcePreviewRoot' + i; label.htmlFor = select.id;
    select.add(new Option(uiText('选择对应目录…'), ''));
    const roots = settingsData?.roots || [];
    const canonical = p => {
      const s = p.replaceAll('\\', '/').replace(/\/+$/, '');
      return /^(?:[a-z]:|\/\/)/i.test(s) ? s.toLowerCase() : s;
    };
    if (!backup.localOnly) for (const root of roots) select.add(new Option(uiText('素材库 · ') + root, root));
    select.add(new Option(uiText('选择本机文件夹…'), '@local'));
    const archived = backup.archiveRoots?.includes(i);
    if (archived) select.add(new Option(uiText('核对备份 ZIP 内的原件'), '@archive'));
    select.value = archived ? '@archive' : backup.localOnly ? '@local' : roots.find(p => canonical(old) === canonical(p)) || '';
    const local = element('input');
    local.type = 'file'; local.setAttribute('webkitdirectory', '');
    local.setAttribute('aria-label', uiText('为 ') + old + uiText(' 选择本机文件夹'));
    const sub = element('input'); sub.type = 'text';
    sub.placeholder = uiText('子目录（可选）'); sub.setAttribute('aria-label', old + uiText(' 在授权目录下的相对位置'));
    const m = { select, sub, localFiles: null, blobs: new Map() };
    function change() {
      local.hidden = select.value !== '@local';
      sub.hidden = !select.value || !local.hidden || select.value === '@archive';
      invalidate(); status.textContent = uiText('目录已更改，点击「核对文件」更新结果。');
    }
    local.hidden = select.value !== '@local';
    sub.hidden = !select.value || !local.hidden || select.value === '@archive';
    select.onchange = change; sub.oninput = change;
    local.onchange = () => {
      const names = new Map();
      m.blobs.clear();
      for (const file of local.files) {
        const parts = file.webkitRelativePath.split('/').slice(1);
        m.blobs.set(parts.join('/'), file);
        let path = '';
        parts.forEach((part, idx) => {
          path += (idx ? '/' : '') + part;
          names.set(path, idx + 1 === parts.length ? 'file' : 'dir');
        });
      }
      if (names.size) names.set('.', 'dir');
      m.localFiles = names; change();
    };
    row.append(label, select, sub, local); mappings.push(m);
    return row;
  }

  const drop = $('sourceBackupDrop'), dropLabel = $('sourceBackupLabel');
  for (const type of ['dragenter', 'dragover', 'dragleave', 'drop']) {
    drop.addEventListener(type, event => {
      if (!event.dataTransfer?.types.includes('Files')) return;
      event.preventDefault();
      event.stopPropagation();
      if (type === 'dragleave' && drop.contains(event.relatedTarget)) return;
      drop.classList.toggle('drag-over', !picker.disabled && (type === 'dragenter' || type === 'dragover'));
      if (type !== 'drop' || picker.disabled) return;
      const files = event.dataTransfer.files;
      if (files.length !== 1 || !picker.accept.split(',').some(ext => files[0].name.toLowerCase().endsWith(ext))) {
        status.textContent = uiText('请一次拖入一个 JSON、ZIP、NekoNekoAsset 备份或 SQLite 数据库。');
        return;
      }
      picker.files = files;
      picker.dispatchEvent(new Event('change', { bubbles: true }));
    });
  }
  picker.onchange = () => {
    if (importing) return;
    selected.clear(); invalidatePlan(); $('sourceImportReport').replaceChildren(); $('sourceImportProgress').textContent = '';
    worker?.terminate(); request?.abort(); request = null; backup = null;
    mappings = []; page = 0; view = []; filter.value = 'all'; coverFiles.clear();
    $('sourcePreviewMapping').hidden = true; results.hidden = true; rows.replaceChildren();
    $('sourcePreviewRoots').replaceChildren(); status.textContent = '';
    const file = picker.files[0];
    dropLabel.textContent = file?.name || uiText('选择或拖入素材库备份');
    drop.dataset.state = file ? 'reading' : '';
    if (!file) return;
    status.textContent = uiText('正在读取备份…');
    worker = new Worker('js/migration-reader.js', { type: 'module' });
    const current = worker;
    function finish(data, error) {
      if (current !== worker) return;
      current.terminate(); worker = null;
      drop.dataset.state = error ? 'error' : 'ready';
      if (error) { status.textContent = uiText('读取失败：') + error; return; }
      backup = data;
      metadata.parentElement.hidden = !data.assets.some(a => a.cover || a.metadata?.tags.length ||
        a.metadata?.creator || a.metadata?.category || a.metadata?.note);
      favorites.parentElement.hidden = !data.assets.some(a => a.metadata?.favorite);
      $('sourceImportMetadataHelp').hidden = metadata.parentElement.hidden && favorites.parentElement.hidden;
      if (data.unity) for (const a of data.assets) a.originalFiles = a.files;
      dest.replaceChildren(...(settingsData?.roots || []).map(root => new Option(root + uiText(' / 迁入素材'), root)));
      status.textContent = data.source + ' · ' + file.name;
      $('sourcePreviewRoots').replaceChildren(...data.roots.map(mappingRow));
      const coverFolder = data.assets.find(a => a.cover?.folder)?.cover.folder;
      if (coverFolder) {
        const label = element('label', uiText('旧库封面文件夹（可选） · ') + coverFolder);
        const input = element('input');
        input.type = 'file'; input.setAttribute('webkitdirectory', '');
        input.onchange = () => {
          coverFiles.clear();
          for (const file of input.files) coverFiles.set(file.webkitRelativePath.split('/').slice(1).join('/'), file);
          invalidatePlan();
        };
        label.append(input); $('sourcePreviewRoots').append(label);
      }
      $('sourcePreviewMapping').hidden = !data.roots.length;
      check.disabled = false;
      invalidate();
    }
    worker.onmessage = e => finish(e.data.data, e.data.error);
    worker.onerror = () => finish(null, uiText('无法读取文件，请检查备份并重新选择。'));
    worker.postMessage(file);
  };

  check.onclick = async () => {
    invalidate();
    const active = new AbortController();
    request = active; check.disabled = true;
    status.textContent = uiText('正在核对文件位置…');
    if (backup.unity && mappings[0]?.select.value === '@local') {
      try {
        status.textContent = uiText('正在根据 Unity GUID 核对资源和依赖…');
        const { unityDependencies } = await import('./migration-unity.js');
        if (request !== active) return;
        if (!mappings[0].blobs.size) throw new Error(uiText('请选择包含 Assets 的 Unity 工程文件夹'));
        const resolved = await unityDependencies(mappings[0].blobs, backup.assets, active.signal);
        if (request !== active) return;
        resolved.forEach((row, i) => Object.assign(backup.assets[i], row));
      } catch (error) {
        if (request !== active) return;
        status.textContent = error.message; check.disabled = false; request = null; return;
      }
    }
    const groups = mappings.map(() => new Map());
    for (const a of backup.assets) for (const f of a.files) {
      const group = groups[f.root];
      if (!group) continue;
      if (!group.has(f.rel)) group.set(f.rel, []);
      group.get(f.rel).push(f);
    }
    const problems = [];
    const readKinds = (root, paths) => api('api/migration-preview/paths', {
      method: 'POST', signal: active.signal, headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ root, paths }),
    });
    for (const [i, group] of groups.entries()) {
      const m = mappings[i], target = m.select.value;
      if (!target || target === '@archive' || !group.size) continue;
      try {
        const names = [...group.keys()];
        const prefix = m.sub.value.trim().replaceAll('\\', '/').replace(/\/$/, '');
        if (target !== '@local' && prefix && prefix.split('/').some(s => !s || s === '.' || s === '..' || s.includes(':'))) {
          throw new Error(uiText('子目录需要填写相对路径'));
        }
        if (target !== '@local' && prefix && (await readKinds(target, [prefix]))[0] !== 'dir') {
          throw new Error(uiText('找不到所选子目录或无法读取，请核对目录位置'));
        }
        for (let start = 0; start < names.length; start += 256) {
          const batch = names.slice(start, start + 256);
          let kinds;
          if (target === '@local') {
            if (!m.localFiles?.size) throw new Error(uiText('请选择包含素材的本机文件夹'));
            kinds = batch.map(p => m.localFiles.get(p) || 'missing');
          } else {
            const paths = batch.map(p => prefix ? (p === '.' ? prefix : prefix + '/' + p) : p);
            kinds = await readKinds(target, paths);
          }
          if (request !== active) return;
          batch.forEach((p, j) => {
            for (const f of group.get(p)) {
              const actual = kinds[j];
              f.checkedKind = actual;
              if (actual === f.kind || (f.kind === 'path' && ['file', 'dir'].includes(actual))) f.state = 'found';
              else if (actual === 'unknown' || (target === '@local' && f.kind !== 'file' && actual === 'missing')) f.state = 'unknown';
              else f.state = 'missing';
            }
          });
        }
      } catch (error) {
        if (request !== active) return;
        problems.push(backup.roots[i] + '：' + error.message);
      }
    }
    if (request !== active) return;
    render(); check.disabled = false; request = null;
    status.textContent = problems.length ? problems.join('；') : uiText('核对完成。未映射或无法读取的位置显示为「待核对」。');
  };
  filter.onchange = () => { page = 0; render(); };
  $('sourceSelectVisible').onclick = () => {
    for (const {asset,n} of view) if (n.found && !selected.has(asset)) selected.set(asset, '');
    invalidatePlan(); showRows();
  };
  $('sourceClearSelected').onclick = () => { selected.clear(); invalidatePlan(); showRows(); };
  dest.onchange = invalidatePlan;
  metadata.onchange = favorites.onchange = invalidatePlan;
  $('sourceImportMore').onclick = showSelectionPage;
  $('sourceImportBack').onclick = invalidatePlan;
  review.onclick = () => {
    if (!selected.size || !dest.value || importing) return;
    plan = [...selected].map(([asset, booth]) => ({ asset, booth, ...sourceImportManifest(asset, mappings),
      metadata: metadata.checked && !metadata.parentElement.hidden ? asset.metadata : undefined, cover: metadata.checked ? asset.cover : undefined,
      favorite: favorites.checked && asset.metadata?.favorite }));
    const count = key => plan.reduce((sum, p) => sum + p[key].length, 0);
    $('sourceImportSummary').textContent = uiText('已选 ') + plan.length + uiText(' 件素材、') + plan.filter(p => p.booth).length +
      uiText(' 个 BOOTH 绑定。库内路径 ') + count('existing') + uiText(' 个，本机或备份中待校验 ') + count('files') +
      uiText(' 个文件，跳过缺失或未核对的位置 ') + plan.reduce((sum,p) => sum + p.skipped, 0) +
      uiText(' 个。新文件将复制到 ') + dest.value + uiText(' / 迁入素材。');
    if (plan.some(t => t.metadata || t.favorite)) {
      $('sourceImportSummary').textContent += uiText('保留整理信息 ') + plan.filter(t => t.metadata).length +
        uiText(' 件，加入当前账号收藏 ') + plan.filter(t => t.favorite).length + uiText(' 件。');
    }
    $('sourceImportSelections').replaceChildren();
    showSelectionPage();
    confirmBox.hidden = false; $('sourceImportConfirm').focus();
  };
  $('sourceImportConfirm').onclick = async () => {
    if (!plan || importing) return;
    const tasks = plan, destRoot = dest.value, rootIndex = settingsData.roots.indexOf(destRoot);
    if (rootIndex < 0) { invalidatePlan(); return; }
    importing = true;
    const controls = [...$('sourcePreviewPage').querySelectorAll('button,input,select')].filter(el => !el.disabled);
    controls.forEach(el => { el.disabled = true; });
    rows.inert = true;
    const report = $('sourceImportReport'), progress = $('sourceImportProgress');
    report.replaceChildren(); confirmBox.hidden = true;
    let zip, hasher, hashBackup, copied = 0, reused = 0, bound = 0, skipped = 0, failed = 0;
    try {
      if (tasks.some(t => t.files.some(f => f.archive) || (t.cover?.archivePath && mappings[t.cover.root]?.select.value === '@archive'))) {
        const { openModelZip } = await import('../live2d/model-zip-v1.js');
        zip = await openModelZip(picker.files[0]);
        hashBackup = picker.files[0];
      }
      if (tasks.some(t => t.files.length)) hasher = new Worker('js/source-import-hash.js');
      for (const [i,t] of tasks.entries()) {
        const staged = [], uploads = [];
        const update = message => { progress.textContent = (i + 1) + ' / ' + tasks.length + ' · ' + t.asset.name + ' · ' + message; };
        update(uiText('正在处理'));
        skipped += t.skipped;
        try {
          update(uiText('正在校验原件'));
          let proofs = t.files.length ? await sourceImportHashes(hasher,t.files,hashBackup,update) : [];
          if (t.files.length) hashBackup = null;
          skipped += t.files.length - proofs.length;
          const thumbnail = await sourceThumbnail(t.cover, mappings, zip, coverFiles).catch(() => {
            report.append(element('li', t.asset.name + uiText(' · 旧库封面无法读取，已跳过封面。')));
          });
          const apply = () => api('api/source-migration/import', { method: 'POST', headers: {'Content-Type':'application/json'},
            body: JSON.stringify({ title: t.asset.name, booth: t.booth, destination: destRoot, existing: t.existing, proofs, uploads,
              metadata: t.metadata, favorite: t.favorite, thumbnail }) });
          update(uiText('正在查找库内相同原件'));
          let result = await apply();
          if (result.need?.length) {
            const need = new Set(result.need);
            for (const file of t.files.filter(f => need.has(f.path))) {
              try {
                const upload = await stageSourceMember(file, zip, String(rootIndex), staged, update);
                if (!upload) throw new DOMException(uiText('找不到原件'),'NotFoundError');
                uploads.push(upload);
              } catch (err) {
                if (!['NotFoundError','NotReadableError'].includes(err.name)) throw err;
                proofs = proofs.filter(p => p.path !== file.path); skipped++;
              }
            }
            result = await apply();
            if (result.need?.length) throw new Error(uiText('核对期间库内原件发生变化，请重试'));
          }
          copied += result.copied; reused += result.reused; bound += result.bound; skipped += result.skipped;
          if (result.warning) report.append(element('li', t.asset.name + ' · ' + result.warning));
          t.asset.importStatus = result.folder ? uiText('已复制到 ') + result.folder :
            result.reused ? (uiText('已复用 ') + result.reused + uiText(' 件')) : uiText('已跳过');
          if (result.bound) t.asset.importStatus += uiText(' · 已绑定 #') + t.booth;
          selected.delete(t.asset);
        } catch (error) {
          failed++; report.append(element('li', t.asset.name + ' · ' + error.message));
        } finally {
          for (const id of staged) await uploadPost('api/upload/cancel', { id }).catch(() => {});
        }
      }
      progress.textContent = uiText('迁入完成 · 新复制 ') + copied + uiText(' 个文件 · 原位复用 ') + reused + uiText(' 件素材 · 绑定 ') + bound +
        uiText(' 件 · 跳过 ') + skipped + uiText(' 个位置') + (failed ? ' · ' + failed + uiText(' 件需要处理') : '');
      if (copied || reused) void softReload();
    } catch (error) { progress.textContent = uiText('迁入中断：') + error.message; }
    finally {
      hasher?.terminate();
      try { await zip?.close(); } finally {
        controls.forEach(el => { el.disabled = false; }); rows.inert = false; importing = false;
        invalidatePlan(); render();
      }
    }
  };
  $('sourcePreviewPrev').onclick = () => { if (page > 0) { page--; showRows(); } };
  $('sourcePreviewNext').onclick = () => { if ((page + 1) * pageSize < view.length) { page++; showRows(); } };
}
