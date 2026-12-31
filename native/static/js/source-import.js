'use strict';

function sourceImportHashes(worker, members, backup, progress) {
  return new Promise((resolve, reject) => {
    worker.onmessage = ({data}) => {
      if (data.progress) { progress(uiText('校验 ') + data.progress.name + ' · ' + formatSize(data.progress.bytes) + ' / ' + formatSize(data.progress.size)); return; }
      if (data.error) reject(new Error(data.error)); else resolve(data.proofs);
    };
    worker.onerror = () => reject(new Error(uiText('文件校验失败，请重新选择原件')));
    worker.postMessage({ members, backup });
  });
}

// Build a manifest from paths the user checked. Resolve whole-folder records
// into their actual members, retaining the hierarchy and deduplicating evidence
// that also names one of those files separately.
function sourceImportManifest(asset, mappings) {
  const existing = [], copies = new Map(), bases = new Map();
  let skipped = 0;
  function add(root, rel, file, archive, parent, info) {
    const key = root + '/' + rel;
    if (copies.has(key)) return;
    copies.set(key, { root, rel, file, archive, info });
    const parts = parent === '.' ? [] : parent.split('/');
    const base = bases.get(root);
    if (!base) bases.set(root, parts);
    else {
      let i = 0;
      while (i < base.length && i < parts.length && base[i] === parts[i]) i++;
      base.length = i;
    }
  }
  for (const f of asset.files) {
    if (f.state !== 'found') { skipped++; continue; }
    const m = mappings[f.root], target = m.select.value;
    if (target === '@local') {
      if (m.localFiles.get(f.rel) === 'dir') {
        const prefix = f.rel === '.' ? '' : f.rel + '/';
        for (const [p, file] of m.blobs) if (p.startsWith(prefix)) add(f.root, p, file, '', f.rel);
      } else if (m.blobs.has(f.rel)) {
        add(f.root, f.rel, m.blobs.get(f.rel), '', f.rel.split('/').slice(0, -1).join('/') || '.', f);
      }
    } else if (target === '@archive') {
      add(f.root, f.rel, null, f.archivePath, f.rel.split('/').slice(0, -1).join('/') || '.', f);
    } else {
      const parent = m.sub.value.trim().replaceAll('\\', '/').replace(/\/$/, '');
      const path = [parent, f.rel === '.' ? '' : f.rel].filter(Boolean).join('/');
      if (path) existing.push({ root: target, path, kind: f.checkedKind }); else skipped++;
    }
  }
  const files = [];
  for (const f of copies.values()) {
    const rel = f.info?.outputPath || f.rel.split('/').slice(bases.get(f.root).length).join('/');
    if (rel.split('/').some(p => !p || /^[.@#]/.test(p) || /^(thumbs\.db|desktop\.ini)$/i.test(p))) { skipped++; continue; }
    const path = (bases.size > 1 ? '目录' + (f.root + 1) + '/' : '') + rel;
    files.push({ path, file: f.file, archive: f.archive, expectedHash: f.info?.expectedHash });
  }
  return { existing, files, skipped };
}

async function stageSourceMember(member, zip, target, staged, progress) {
  const file = member.file, entry = file ? null : zip?.entries.get(member.archive);
  if (!file && !entry) return null;
  const size = file ? file.size : entry.size;
  const name = member.path.split('/').pop();
  const session = await uploadPost('api/upload/start', { target, name, size, migration: true });
  const id = session.id;
  staged.push(id);
  let offset = 0, chunkSize = 8 << 20;
  async function send(blob) {
    for (let start = 0; start < blob.size;) {
      const piece = blob.slice(start, start + chunkSize);
      try {
        const ack = await api('api/upload/chunk?id=' + encodeURIComponent(id) + '&offset=' + offset, { method: 'PUT', body: piece });
        if (ack.received !== offset + piece.size) throw new Error(uiText('服务器接收进度不符'));
      } catch (err) {
        if (err.status === 413 && chunkSize > 512 << 10) { chunkSize >>= 1; continue; }
        const receipt = await uploadPost('api/upload/status', { id });
        if (receipt.received !== offset + piece.size) throw err;
      }
      offset += piece.size; start += piece.size;
      progress(name + ' · ' + formatSize(offset) + ' / ' + formatSize(size));
    }
  }
  if (file) {
    while (offset < size) {
      const bytes = await file.slice(offset, offset + chunkSize).arrayBuffer();
      await send(new Blob([bytes]));
    }
  } else {
    let chunks = [], bytes = 0;
    async function flush() {
      if (bytes) await send(new Blob(chunks));
      chunks = []; bytes = 0;
    }
    await entry.writeTo(async chunk => {
      chunks.push(chunk); bytes += chunk.length;
      if (bytes >= chunkSize) await flush();
    });
    await flush();
  }
  if (offset !== size) throw new Error(uiText('原件读取不完整，请重新选择文件夹'));
  return { id, path: member.path };
}
