'use strict';

// Runs in a disposable worker. Only the normalized asset list leaves it.
const maxJSON = 512 * 1024 * 1024;
const list = value => Array.isArray(value) ? value : [];
const strings = value => list(value).filter(v => typeof v === 'string' && v);

function boothID(value) {
  if (!value) return '';
  const text = String(value).trim();
  if (/^[1-9]\d{0,15}$/.test(text)) return text;
  try {
    const url = new URL(text);
    if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.port ||
        !/^(?:[a-z0-9-]+\.)?booth\.pm$/i.test(url.hostname)) return '';
    return url.pathname.match(/^\/(?:[a-z]{2}(?:-[a-z]{2})?\/)?items\/([1-9]\d{0,15})\/?$/i)?.[1] || '';
  } catch { return ''; }
}

function sourceLinks(values) {
  const links = new Map();
  for (const [value, label] of values) {
    const id = boothID(value);
    if (id && !links.has(id)) links.set(id, { id, label });
  }
  return [...links.values()];
}

function sourcePath(path) {
  if (typeof path !== 'string' || !path || path.includes('\0')) return '';
  const name = path.replaceAll('\\', '/');
  if (/^[a-z]:\/+$/i.test(name)) return name.slice(0, 3);
  return name.replace(/\/+$/, '') || '/';
}

function pathKey(path) {
  return /^(?:[a-z]:|\/\/)/i.test(path) ? path.toLowerCase() : path;
}

function vrcalAsset(a) {
  const manual = a.manual || {}, online = a.online || {};
  const paths = [[a.path, ['folder', 'unity-project'].includes(a.kind) ? 'dir' : 'file']];
  for (const m of list(a.members)) paths.push([m.path, ['folder', 'unity-project'].includes(m.kind) ? 'dir' : 'file']);
  for (const evidence of list(a.localEvidence)) {
    for (const p of strings(evidence.files)) {
      const outer = p.split('!/')[0];
      const file = outer !== p || /\.(zip|7z|rar|unitypackage|fbx|prefab|blend|psd)$/i.test(outer);
      paths.push([outer, file ? 'file' : 'path']);
    }
  }
  const links = [[manual.sourceUrl, '手动关联']];
  if (online.confirmedSource || online.status === 'matched') {
    links.push([online.url, online.confirmedSource ? '已确认' : '自动匹配']);
  }
  const rejected = new Set(strings(online.rejectedUrls).map(boothID));
  for (const url of [...list(online.candidates).map(c => c.url), ...strings(a.hintUrls)]) {
    if (!rejected.has(boothID(url))) links.push([url, '候选']);
  }
  return { name: manual.title || online.title || a.name, paths, links: sourceLinks(links) };
}

function mioAsset(a, library) {
  const user = library.user?.[a.key] || {};
  const paths = list(a.locations).map(l => [l.path, l.kind === 'dir' ? 'dir' : 'file']);
  for (const p of [...strings(a.packages), ...strings(a.archives)]) paths.push([p, 'file']);
  const links = user.noBooth ? [] : sourceLinks([
    [user.boothUrl, '手动关联'], [a.boothId, '扫描记录'],
    [library.boothMatch?.[a.key]?.id ?? library.boothMatch?.[a.key], '自动匹配'],
  ]);
  return { name: user.name || a.name || a.rawName, paths, links };
}

function absolutePath(p) {
  return /^(?:[a-z]:\/|\/)/i.test(p);
}

// These indexes store locations per item rather than declaring scan roots.
// Keep unrelated top-level folders and network shares independently mappable.
function inferRoots(paths) {
  const groups = new Map();
  for (const path of paths) {
    if (!absolutePath(path)) continue;
    const parts = path.split('/');
    const floor = path.startsWith('//') ? 4 : 1;
    if (parts.length > floor) parts.pop();
    const group = pathKey(parts.slice(0, floor + 1).join('/'));
    const prev = groups.get(group);
    if (!prev) { groups.set(group, parts); continue; }
    const windows = /^[a-z]:\/|^\/\//i.test(path);
    let n = 0;
    while (n < prev.length && n < parts.length &&
           (windows ? prev[n].toLowerCase() === parts[n].toLowerCase() : prev[n] === parts[n])) n++;
    prev.length = n;
  }
  return [...groups.values()].map(parts => {
    const p = parts.join('/');
    return /^[a-z]:$/i.test(p) ? p + '/' : p || '/';
  });
}

function itemManager(data) {
  const entries = data.map(a => {
    let p = sourcePath(a.localPath);
    if (/^file:\/\//i.test(p)) {
      try {
        const u = new URL(p);
        p = decodeURIComponent(u.hostname ? '//' + u.hostname + u.pathname : u.pathname.replace(/^\/([a-z]:\/)/i, '$1'));
      } catch { p = ''; }
    }
    const kind = /\.(zip|7z|rar|unitypackage|fbx|blend|png|jpe?g|psd|pdf)$/i.test(p) ? 'file' : 'path';
    const links = [[a.boothItemId, '商品编号'], [a.url, '条目链接']];
    if (!links.some(([value]) => boothID(value))) {
      const folder = p.split('/').reverse().find(s => /^b[1-9]\d{0,11}$/i.test(s));
      if (folder) links.push([folder.slice(1), '目录名线索']);
    }
    return { name: a.title, paths: [[p, kind]], links: sourceLinks(links) };
  });
  return normalize('ItemManager', inferRoots(entries.map(a => a.paths[0][0])), entries);
}

const vaultFolder = 'AvatarVault 库目录（含 orig）';

function avatarVault(data, archive, prefix = '') {
  if (data?.version !== 1 || !Array.isArray(data.collections) || !Array.isArray(data.items) ||
      !data.items.every(a => a && typeof a.id === 'string' && typeof a.name === 'string' &&
        ('storedPath' in a || 'refOnly' in a || 'originPath' in a))) {
    throw new Error('无法识别 AvatarVault 索引，请从「导出整库」重新选择备份。');
  }
  const external = [];
  let hasStored = false;
  const entries = data.items.map(a => {
    let p = sourcePath(a.refOnly ? a.originPath : a.storedPath);
    if (absolutePath(p)) external.push(p);
    else if (!a.refOnly && /^orig\/[^/]+\/.+/.test(p) && p.split('/').every(s => s && s !== '.' && s !== '..' && !s.includes(':'))) {
      hasStored = true;
      p = vaultFolder + '/' + p;
    } else p = '';
    const links = [[a.boothUrl, '商品链接'], [a.boothItemId, '商品编号']];
    for (const url of String(a.notes || '').match(/https?:\/\/[^\s<>"'，。；、）]+/gi) || []) {
      links.push([url.replace(/[)\].,;]+$/, ''), '备注链接']);
    }
    return { name: a.name, paths: [[p, a.refOnly || a.kind === 'folder' ? 'dir' : 'file']], links: sourceLinks(links) };
  });
  const roots = inferRoots(external);
  if (hasStored) roots.unshift(vaultFolder);
  const result = normalize('AvatarVault', roots, entries);
  if (archive && hasStored) {
    result.archiveRoots = [0];
    for (const a of result.assets) for (const f of a.files) {
      if (f.root === 0) {
        f.archivePath = prefix + f.rel;
        f.inArchive = archive.has(f.archivePath);
      }
    }
  }
  return result;
}

// Paths from relative indexes must stay inside the directory explicitly
// mapped by the user. A malformed path must never select the whole directory.
function relativePath(value) {
  if (typeof value !== 'string') return '';
  const path = value.replaceAll('\\', '/');
  return path.split('/').every(s => s && s !== '.' && s !== '..' && !/[:\0]/.test(s)) ? path : '';
}

function metadata(a) {
  const text = v => typeof v === 'string' ? v.trim() : '';
  return { category: text(a.category), creator: text(a.creator), tags: [...new Set(strings(a.tags).map(text).filter(Boolean))],
    note: text(a.note), favorite: a.favorite === true };
}

function relativeLibrary(source) {
  const roots = [], assets = [], indexes = new Map();
  function file(label, value, kind = 'file') {
    const rel = relativePath(value);
    if (!rel) return null;
    if (!indexes.has(label)) {
      indexes.set(label, roots.length);
      roots.push(label);
    }
    return { root: indexes.get(label), path: label + '/' + rel, rel, kind };
  }
  function add(name, files, links, info = {}) {
    const unique = new Map();
    for (const f of files) if (f) unique.set(f.path, f);
    const asset = { name: String(name || '未命名素材'), files: [...unique.values()], links: sourceLinks(links), metadata: metadata(info) };
    assets.push(asset);
    return asset;
  }
  return { file, add, result: { source, roots, assets } };
}

function unityLibrary(data) {
  const lib = relativeLibrary('AssetsManagerForVRChat');
  const groups = new Map(data.groups.map(g => [g.id, g]));
  for (const a of data.entries) {
    const p = relativePath(a.cachedPath);
    const links = list(a.links).map(l => [l.url, '资源链接']);
    const parents = [], seen = new Set();
    for (let g = groups.get(a.groupId); g && !seen.has(g.id); g = groups.get(g.parentId)) {
      seen.add(g.id); parents.push(g); links.push([g.url, '分组链接']);
    }
    const notes = list(a.notes).map(n => [n.title, n.text].filter(Boolean).join('\n'));
    const file = /^(Assets|Packages)\//.test(p) ? lib.file('Unity 工程目录（含 Assets）', p, 'path') : null;
    const asset = lib.add(a.nickname || a.cachedName || p.split('/').pop(), [file], links, {
      category: parents.map(g => g.name).reverse().join(' / '), tags: a.tags, favorite: a.favorite,
      note: [...notes, ...parents.map(g => g.note)].filter(Boolean).join('\n') });
    if (/^[a-f0-9]{32}$/i.test(a.guid)) asset.guid = a.guid.toLowerCase();
    const cover = a.coverFile || parents.find(g => g.coverFile)?.coverFile;
    if (relativePath(cover)) asset.cover = { root: 0, rel: 'ProjectSettings/AssetsManagerForVRChat/Covers/' + cover };
  }
  if (lib.result.assets.some(a => a.guid) && !lib.result.roots.length) lib.result.roots.push('Unity 工程目录（含 Assets）');
  lib.result.unity = true;
  return lib.result;
}

function hoard(entries, single) {
  const lib = relativeLibrary('Hoard Asset Manager');
  for (const a of entries) {
    const folder = relativePath(a.folder);
    // External locations are hints only. Never auto-select a server path
    // from another installation's catalog.
    const label = single ? 'Hoard 商品目录（含 asset.json）' :
      a.location || a.library ? 'Hoard · ' + (a.location || a.library) : 'Hoard 下载目录（含 catalog.json）';
    const files = strings(a.files).map(name => {
      if (single || a.location) return lib.file(label, name);
      return folder && lib.file(label, folder + '/' + name);
    });
    const asset = lib.add(a.name, files, [[a.page, '公开页面'], [a.url, '商品链接']],
      { creator: a.creator, tags: a.tags, category: a.group, note: [a.note, a.your_note].filter(Boolean).join('\n') });
    if (asset.files.length) asset.cover = { root: asset.files[0].root,
      stem: (single || a.location ? '' : folder + '/') + '_thumbnail.' };
  }
  return lib.result;
}

const konoIndex = /^(?:avatars|avatarWearables|worldObjects|otherAssets)\.json$/i;

function konoAsset(documents, archive, prefix = '') {
  const lib = relativeLibrary('KonoAsset'), members = new Map();
  const label = 'KonoAsset 库目录（含 data）';
  if (archive) {
    for (const path of archive.keys()) {
      if (!path.startsWith(prefix + 'data/')) continue;
      const rel = relativePath(path.slice(prefix.length));
      const [, id, ...rest] = rel.split('/');
      if (!id || !rest.length) continue;
      if (!members.has(id)) members.set(id, []);
      members.get(id).push({ ...lib.file(label, rel), archivePath: path, inArchive: true, outputPath: rest.join('/') });
    }
    lib.result.archiveRoots = [0];
  }
  const seen = new Set();
  for (const doc of documents) {
    const items = Array.isArray(doc) ? doc : [2, 3].includes(doc?.version) && doc.data;
    if (!Array.isArray(items)) throw new Error('无法识别 KonoAsset 元数据版本。');
    for (const a of items) {
      if (!/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(a?.id) ||
          typeof a.description?.name !== 'string' || seen.has(a.id)) throw new Error('KonoAsset 条目无效或重复。');
      seen.add(a.id);
      const files = members.get(a.id) || [lib.file(label, 'data/' + a.id, 'dir')];
      const d = a.description;
      const asset = lib.add(d.name, files, [[d.boothItemId, '商品编号']], {
        creator: d.creator, category: a.category, tags: [...strings(d.tags), ...strings(a.supportedAvatars)], note: d.memo });
      const rel = relativePath(d.imageFilename);
      if (rel) asset.cover = { root: 0, rel: 'images/' + rel, archivePath: prefix + 'images/' + rel };
    }
  }
  return lib.result;
}

// The human-readable export has no metadata JSON. Treat BOOTH.url as
// text only, and never stage Windows shortcuts as original assets.
async function konoReadable(archive) {
  const groups = new Map(), lib = relativeLibrary('KonoAsset');
  for (const [path, entry] of archive) {
    const match = relativePath(path).match(/^(?:Avatars\/([^/]+)|(?:AvatarWearables|WorldObjects|OtherAssets)\/([^/]+)\/([^/]+))\/(.+)$/);
    if (!match) continue;
    const [, avatar, category, name, rel] = match;
    const key = path.slice(0, -rel.length);
    if (!groups.has(key)) groups.set(key, { name: avatar || name, category: category || '虚拟形象', files: [], links: [] });
    const group = groups.get(key);
    if (rel === 'BOOTH.url' && entry.size <= 8192) {
      const url = (await (await entry.read()).text()).match(/^URL=(https?:\/\/[^\r\n]+)/mi)?.[1];
      group.links.push([url, '商品链接']);
    } else if (!/\.(url|lnk)$/i.test(rel)) {
      group.files.push({ ...lib.file('KonoAsset 导出目录', path), archivePath: path, inArchive: true, outputPath: rel });
    }
  }
  if (!groups.size) return null;
  for (const g of groups.values()) lib.add(g.name, g.files, g.links, g);
  lib.result.archiveRoots = [0];
  return lib.result;
}

function nekoAsset(entries, roots, archive, inventory) {
  const lib = relativeLibrary('NekoNekoAsset');
  const labels = new Map(roots.map((r, i) => [r.id, 'NekoNekoAsset ' + (i + 1) + ' · ' + (r.label || r.path || r.id)]));
  const paths = new Map(), prefixes = new Map();
  if (archive) {
    for (const id of [...labels.keys(), '__media']) {
      const hex = Array.from(new TextEncoder().encode(id), b => b.toString(16).padStart(2, '0')).join('');
      prefixes.set(id, 'payload/' + hex + '/');
    }
    for (const item of inventory) {
      const prefix = prefixes.get(item.rootId), rel = relativePath(item.relativePath);
      if (!prefix || !rel || item.isDirectory || item.archivePath !== prefix + rel) continue;
      paths.set(item.archivePath, item);
    }
  }
  for (const p of entries) {
    const files = [];
    function member(label, rootId, relative, outputPath) {
      const f = lib.file(label, relative);
      if (!f) return;
      if (outputPath) f.outputPath = outputPath;
      if (archive) {
        const item = paths.get(prefixes.get(rootId) + f.rel);
        f.archivePath = item?.archivePath;
        f.inArchive = !!item && archive.has(f.archivePath);
        if (item) f.expectedHash = item.hash;
      }
      files.push(f);
    }
    for (const a of list(p.files)) {
      const label = labels.get(a.rootId);
      if (!label || a.rootId === '__media') continue;
      const base = relativePath(a.extractedPath);
      const extracted = list(a.extractedInventory).filter(e => !e.isDirectory && relativePath(e.relativePath));
      if (a.originalAvailable !== false || !base || !extracted.length) member(label, a.rootId, a.relativePath);
      if (base && extracted.length && (a.originalAvailable === false || !a.relativePath)) {
        for (const e of extracted) member(label, a.rootId, base + '/' + e.relativePath, base.split('/').pop() + '/' + relativePath(e.relativePath));
      }
    }
    const id = (p.provider || p.store) === 'booth' ? p.id : '';
    const asset = lib.add(p.title, files, [[p.sourceUrl, '商品链接'], [p.sourceOriginUrl, '原始链接'], [id, '商品编号']],
      { ...p, creator: p.shop });
    const media = relativePath(p.thumbnailPath);
    if (media.startsWith('media/')) asset.cover = { root: files[0]?.root, rel: '.nna/data/' + media,
      archivePath: paths.get(prefixes.get('__media') + media)?.archivePath };
  }
  if (archive) lib.result.archiveRoots = lib.result.roots.map((_, i) => i);
  return lib.result;
}

function nekoBackup(data, archive) {
  const catalog = archive ? data.catalogue : data;
  const r = catalog?.records;
  if (catalog?.format !== 'NekoNekoAsset' || catalog.version !== 1 || !catalog.complete ||
      !Array.isArray(r?.product) || !Array.isArray(r.root) || !Array.isArray(r.artifact) ||
      (archive && (data.version !== 1 || !Array.isArray(data.inventory)))) throw new Error('无法识别 NekoNekoAsset 备份。');
  const edits = new Map(list(r.overlay).map(a => [a.id, a]));
  const products = new Map(r.product.map(p => {
    const edit = edits.get(p.id);
    return [p.id, { ...p, ...edit, title: edit?.title || p.title, sourceUrl: edit?.sourceUrl,
      sourceOriginUrl: p.sourceUrl, files: [] }];
  }));
  for (const a of r.artifact) products.get(a.productId)?.files.push(a);
  return nekoAsset(products.values(), r.root, archive, data.inventory);
}

async function databaseLibrary(file) {
  const { readSQLite } = await import('./migration-sqlite.js');
  const { source, entries, roots } = await readSQLite(file);
  if (source === 'NekoNekoAsset') return nekoAsset(entries, roots);
  if (source === 'LibManor') {
    for (const a of entries) a.links = sourceLinks(a.links);
    const result = normalize(source, inferRoots(entries.flatMap(a => a.paths.map(([p]) => sourcePath(p)))), entries);
    result.assets.forEach((asset, i) => {
      asset.metadata = metadata(entries[i]);
      const name = sourcePath(entries[i].thumbnail).split('/').pop();
      if (relativePath(name)) asset.cover = { folder: 'thumbs', rel: name };
    });
    return result;
  }
  // Avatance stores unlabelled blobs. Map the local blobs directory and
  // restore the original filename only when staging a copy.
  const lib = relativeLibrary(source);
  lib.result.localOnly = true;
  for (const a of entries) {
    const names = new Set(), files = [];
    for (const { hash, name } of a.files) {
      if (!/^[a-f0-9]{64}$/.test(hash) || !relativePath(name) || /[\\/]/.test(name)) continue;
      const f = lib.file('Avatance · blobs 文件夹', hash.slice(0, 2) + '/' + hash);
      f.expectedHash = hash;
      f.outputPath = names.has(name.toLowerCase()) ? hash + '/' + name : name;
      names.add(name.toLowerCase());
      files.push(f);
    }
    const asset = lib.add(a.name, files, a.links, a);
    if (relativePath(a.thumbnail)) asset.cover = { folder: 'thumbnails', rel: a.thumbnail };
  }
  return lib.result;
}

function portableLibrary(data, archive) {
  const invalid = () => { throw new Error('通用 ZIP 索引无效，请重新从 VRC 素材库迁出。'); };
  if (data.version !== 1 || !Array.isArray(data.assets) || !data.assets.length) invalid();
  const lib = relativeLibrary('VRC 素材库'), folders = new Set();
  for (const a of data.assets) {
    const folder = relativePath(a?.folder);
    if (!/^assets\/[^/]+$/.test(folder) || folders.has(folder) || typeof a.name !== 'string' ||
        !Array.isArray(a.files) || !a.files.length) invalid();
    folders.add(folder);
    const names = new Set(), files = [];
    for (const item of a.files) {
      const name = relativePath(item?.name);
      if (!name || names.has(name) || !/^[0-9a-f]{64}$/.test(item.sha256) || !Number.isSafeInteger(item.size) || item.size < 0) invalid();
      names.add(name);
      const path = folder + '/files/' + name;
      files.push({ ...lib.file('通用 ZIP 解压目录（含 assets）', path), outputPath: name, archivePath: path,
        inArchive: archive.get(path)?.size === item.size, expectedHash: item.sha256 });
    }
    const asset = lib.add(a.name, files, [[a.booth, '商品链接']], a);
    if (a.cover) {
      const rel = relativePath(a.cover);
      if (!rel.startsWith(folder + '/')) invalid();
      asset.cover = { root: 0, rel, archivePath: rel };
    }
  }
  lib.result.archiveRoots = [0];
  return lib.result;
}

async function readJSON(blob) {
  if (blob.size > maxJSON) throw new Error('整理数据超过 512 MB，请分批导出后再试。');
  try { return JSON.parse(await blob.text()); }
  catch { throw new Error('无法解析 JSON，请重新选择应用导出的完整备份。'); }
}

async function readBackup(file) {
  if (/\.(sqlite3?|db)$/i.test(file.name)) return databaseLibrary(file);
  if (!/\.(zip|nna-backup)$/i.test(file.name)) {
    const data = await readJSON(file);
    if (data?.format === 'NekoNekoAsset') return nekoBackup(data);
    if (data?.format === 'hoard-catalog' && [2, 3, 4].includes(data.version) && Array.isArray(data.assets)) return hoard(data.assets, false);
    if (data?.format === 'hoard-asset' && [2, 3].includes(data.version)) return hoard([data], true);
    // Hoard 1.5 did not write format/version. Require both the original
    // filename and the store-specific fields before accepting these files.
    if (data && data.format == null && data.version == null) {
      const legacy = a => a && typeof a.name === 'string' && typeof a.store === 'string' && typeof a.folder === 'string' &&
        Array.isArray(a.files) && Array.isArray(a.tags) && Array.isArray(a.suggested_tags);
      if (file.name === 'catalog.json' && data.generated_at && Array.isArray(data.assets) && data.assets.every(legacy)) return hoard(data.assets, false);
      if (file.name === 'asset.json' && legacy(data)) return hoard([data], true);
    }
    if (data?.schemaVersion === 1 && Array.isArray(data.groups) && Array.isArray(data.entries) &&
        data.entries.every(a => a && typeof a.cachedPath === 'string')) return unityLibrary(data);
    if (konoIndex.test(file.name) || data?.data?.[0]?.description?.boothItemId !== undefined) return konoAsset([data]);
    if (Array.isArray(data) && (data.length || file.name.toLowerCase() === 'items.json') &&
        data.every(a => a && typeof a.id === 'string' && typeof a.title === 'string' && typeof a.localPath === 'string')) {
      return itemManager(data);
    }
    if (data && Array.isArray(data.items)) return avatarVault(data);
    if (data?.format !== 'vrchat-asset-library' || ![1, 2].includes(data.version) || !Array.isArray(data.assets)) {
      throw new Error('无法识别此索引。请按「使用方法」选择对应软件的备份文件。');
    }
    const downloadDirs = strings(data.downloadPaths).map(p => sourcePath(p).replace(/\/[^/]+$/, ''));
    return normalize('VRCAL', [...strings(data.settings?.roots), ...downloadDirs], data.assets.map(vrcalAsset));
  }
  const { openModelZip } = await import('../live2d/model-zip-v1.js');
  const zip = await openModelZip(file);
  try {
    async function entry(name, limit) {
      const e = zip.entries.get(name);
      if (!e || e.size > limit) throw new Error('导出包缺少必要数据或条目过大。');
      return readJSON(await e.read());
    }
    if (!zip.entries.has('manifest.json')) {
      const metadata = [...zip.entries.keys()].filter(p => /^(?:[^/]+\/)?metadata\/[^/]+$/.test(p) && konoIndex.test(p.split('/').pop()));
      if (metadata.length) {
        const prefixes = new Set(metadata.map(p => p.slice(0, p.lastIndexOf('metadata/'))));
        if (prefixes.size !== 1 || metadata.reduce((sum, p) => sum + zip.entries.get(p).size, 0) > maxJSON) {
          throw new Error('请选择单个 KonoAsset 结构化备份，元数据不得超过 512 MB。');
        }
        const docs = [];
        for (const p of metadata) docs.push(await entry(p, maxJSON));
        return konoAsset(docs, zip.entries, [...prefixes][0]);
      }
      const indexes = zip.entries.has('index.json') ? ['index.json'] :
        [...zip.entries.keys()].filter(p => /^[^/]+\/index\.json$/.test(p));
      if (!indexes.length) {
        const readable = await konoReadable(zip.entries);
        if (readable) return readable;
      }
      if (indexes.length !== 1) throw new Error('无法识别 ZIP。请按「使用方法」选择整库备份。');
      const name = indexes[0];
      return avatarVault(await entry(name, maxJSON), zip.entries, name.slice(0, -'index.json'.length));
    }
    const m = await entry('manifest.json', 256 * 1024 * 1024);
    if (m?.format === 'vrc-library-portable') return portableLibrary(m, zip.entries);
    if (m?.format === 'NekoNekoAsset.full-backup') return nekoBackup(m, zip.entries);
    if (m?.app !== 'MioVRCA' || m.kind !== 'library-export' || m.format !== 1) {
      throw new Error('请选择 MioVRCA 素材库导出包或 NekoNekoAsset 完整备份。');
    }
    const lib = await entry('library.json', maxJSON);
    if (!Array.isArray(lib.assets) && !(lib.assets === null && m.assets === 0)) throw new Error('导出包缺少素材列表。');
    return normalize('MioVRCA', m.roots, list(lib.assets).map(a => mioAsset(a, lib)));
  } finally { await zip.close(); }
}

function normalize(source, oldRoots, entries) {
  const roots = [...new Set(strings(oldRoots).map(sourcePath).filter(Boolean))];
  const ordered = roots.map((p,i) => ({ i, key: pathKey(p) })).sort((a,b) => b.key.length - a.key.length);
  const assets = entries.map(({ name, paths, links }) => {
    const files = new Map();
    for (const [raw, kind] of paths) {
      const path = sourcePath(raw), key = pathKey(path);
      if (!path || files.has(key)) continue;
      const root = ordered.find(r => key === r.key || key.startsWith(r.key.replace(/\/$/, '') + '/'));
      const rel = root ? path.slice(roots[root.i].length).replace(/^\/+/, '') || '.' : '';
      const safe = rel === '.' || (rel && rel.split('/').every(p => p && p !== '.' && p !== '..' && !p.includes(':')));
      files.set(key, { path, kind, root: safe ? root.i : -1, rel: safe ? rel : '' });
    }
    return { name: String(name || paths[0]?.[0] || '未命名素材'), files: [...files.values()], links };
  });
  return { source, roots, assets };
}

self.onmessage = async event => {
  try { self.postMessage({ data: await readBackup(event.data) }); }
  catch (error) { self.postMessage({ error: error.message || '无法读取备份，请检查文件格式。' }); }
};
