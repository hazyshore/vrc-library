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
    result.archiveRoot = 0;
    for (const a of result.assets) for (const f of a.files) {
      if (f.root === 0) {
        f.archivePath = prefix + f.rel;
        f.inArchive = archive.has(f.archivePath);
      }
    }
  }
  return result;
}

async function readJSON(blob) {
  if (blob.size > maxJSON) throw new Error('整理数据超过 512 MB，请分批导出后再试。');
  try { return JSON.parse(await blob.text()); }
  catch { throw new Error('无法解析 JSON，请重新选择应用导出的完整备份。'); }
}

async function readBackup(file) {
  if (!file.name.toLowerCase().endsWith('.zip')) {
    const data = await readJSON(file);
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
      const indexes = zip.entries.has('index.json') ? ['index.json'] :
        [...zip.entries.keys()].filter(p => /^[^/]+\/index\.json$/.test(p));
      if (indexes.length !== 1) throw new Error('请选择单个 AvatarVault 整库备份或 MioVRCA 导出的 ZIP。');
      const name = indexes[0];
      return avatarVault(await entry(name, maxJSON), zip.entries, name.slice(0, -'index.json'.length));
    }
    const m = await entry('manifest.json', 4 * 1024 * 1024);
    if (m?.app !== 'MioVRCA' || m.kind !== 'library-export' || m.format !== 1) {
      throw new Error('请选择 MioVRCA「导出素材库」生成的 ZIP。');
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
