// Resolve references only inside the Unity project explicitly chosen by the
// user. Never read Library, Temp, logs or external packages.
export async function unityDependencies(blobs, assets, signal) {
  const project = new Map(), byGuid = new Map(), refs = new Map();
  const guidLine = /^guid:\s*([a-f0-9]{32})\b/im;
  const allowed = /^(?:Assets|Packages)\/(?!.*(?:^|\/)(?:\.{1,2}|\.git)\/)/;
  const safe = p => allowed.test(p) && p.split('/').every(s => s && s !== '.' && s !== '..' && !/[\\:\0]/.test(s));
  for (const [p, f] of blobs) if (safe(p)) project.set(p, f);
  const metas = [...project].filter(([p]) => p.endsWith('.meta'));
  for (let i = 0; i < metas.length; i += 32) {
    signal.throwIfAborted();
    await Promise.all(metas.slice(i, i + 32).map(async ([path, file]) => {
      const guid = (await file.slice(0, 4096).text()).match(guidLine)?.[1].toLowerCase();
      if (guid) byGuid.set(guid, byGuid.has(guid) ? null : path.slice(0, -5));
    }));
  }

  async function references(path) {
    if (refs.has(path)) return refs.get(path);
    const file = project.get(path), found = new Set();
    let binary = false;
    if (file && /\.(?:meta|prefab|unity|asset|mat|anim|controller|overrideController|playable|mask|shadergraph|vfx|spriteatlas|preset|renderTexture|physicMaterial|guiskin|mixer|lighting|terrainlayer)$/i.test(path)) {
      // Scan in chunks with overlap so a GUID split across chunks still matches.
      for (let pos = 0; pos < file.size; pos += 1 << 20) {
        signal.throwIfAborted();
        const text = await file.slice(pos, pos + (1 << 20) + 128).text();
        if (text.includes('\0')) { binary = true; break; }
        for (const m of text.matchAll(/\bguid\s*:\s*([a-f0-9]{32})\b/gi)) {
          if (!m[1].startsWith('0000000000000000')) found.add(m[1].toLowerCase());
        }
      }
    }
    const result = { found, binary };
    refs.set(path, result);
    return result;
  }

  const results = [];
  for (const asset of assets) {
    signal.throwIfAborted();
    const cached = asset.files[0]?.rel;
    let main = cached;
    if (asset.guid) {
      // A different GUID at the cached path is a different asset.
      if (byGuid.has(asset.guid)) main = byGuid.get(asset.guid);
      else if (project.has(cached + '.meta')) main = null;
    }
    const files = [], visited = new Set(), unresolved = new Set();
    let binary = false;
    const queue = new Set(main && safe(main) ? [main] : []);
    for (const path of queue) {
      if (visited.has(path)) continue;
      visited.add(path);
      if (!project.has(path)) {
        const prefix = path + '/';
        let folder = false;
        for (const p of project.keys()) if (p.startsWith(prefix) && !p.endsWith('.meta')) {
          queue.add(p); folder = true;
        }
        if (!folder) { unresolved.add(path); continue; }
      }
      for (const p of [path, path + '.meta']) {
        if (!project.has(p)) continue;
        files.push({ root: 0, rel: p, path: p, kind: 'file', outputPath: p });
        const r = await references(p);
        binary ||= r.binary;
        for (const guid of r.found) {
          const target = byGuid.get(guid);
          if (target) queue.add(target);
          else unresolved.add(guid);
        }
      }
    }
    const notices = [];
    if (main && main !== cached) notices.push('已按 GUID 重新定位');
    if (!main && asset.guid) notices.push('GUID 缺失或重复，未自动选择');
    if (unresolved.size) notices.push(unresolved.size + ' 个引用未找到');
    if (binary) notices.push('二进制资源的内部引用需在 Unity 核对');
    results.push({ files, notice: notices.join(' · ') });
  }
  return results;
}
