'use strict';

function bindSourceMigrationPreview() {
  const status = $('sourcePreviewStatus'), picker = $('sourcePreviewFile');
  const results = $('sourcePreviewResults'), rows = $('sourcePreviewRows');
  const filter = $('sourcePreviewFilter'), check = $('sourcePreviewCheck');
  let worker, request, backup, mappings, page = 0, view = [];
  const pageSize = 40;

  function element(tag, text, className) {
    const node = document.createElement(tag);
    if (text != null) node.textContent = text;
    if (className) node.className = className;
    return node;
  }

  function invalidate() {
    request?.abort();
    request = null;
    for (const asset of backup?.assets || []) for (const f of asset.files) {
      if (mappings[f.root]?.select.value === '@archive') f.state = f.inArchive ? 'found' : 'missing';
      else delete f.state;
    }
    check.disabled = false;
    page = 0;
    if (backup) render();
  }

  function counts(asset) {
    const n = { found: 0, missing: 0, unknown: 0 };
    for (const f of asset.files) n[f.state || 'unknown']++;
    return n;
  }

  function showRows() {
    rows.replaceChildren();
    if (!view.length) rows.append(element('p', '没有符合条件的素材。', 'set-help'));
    for (const { asset, n } of view.slice(page * pageSize, (page + 1) * pageSize)) {
      const detail = element('details', null, 'source-preview-item');
      const head = element('summary');
      head.append(element('strong', asset.name));
      const parts = [];
      if (n.found) parts.push('已找到 ' + n.found);
      if (n.missing) parts.push('缺失 ' + n.missing);
      if (n.unknown || !asset.files.length) parts.push('待核对' + (n.unknown ? ' ' + n.unknown : ''));
      if (asset.links.length) parts.push('BOOTH ' + asset.links.length);
      head.append(element('small', parts.join(' · '), n.missing ? 'source-preview-warn' : 'set-help'));
      detail.append(head);
      detail.addEventListener('toggle', () => {
        if (!detail.open || detail.children.length > 1) return;
        for (const link of asset.links) {
          const a = element('a', 'BOOTH #' + link.id);
          a.href = boothURL(link.id);
          a.target = '_blank'; a.rel = 'noopener noreferrer';
          const p = element('p', link.label + ' · ');
          p.append(a); detail.append(p);
        }
        if (!asset.links.length) detail.append(element('p', '备份中没有可用的 BOOTH 链接。', 'set-help'));
        if (!asset.files.length) detail.append(element('p', '备份中没有本地文件位置。', 'set-help'));
        for (const f of asset.files) {
          const labels = { found: '已找到', missing: '缺失', unknown: '待核对' };
          const line = element('p', null, 'source-preview-path');
          line.title = f.path;
          const where = mappings[f.root]?.select.value === '@archive' ? 'ZIP 内' : '';
          line.append(element('span', where + labels[f.state || 'unknown'], f.state === 'missing' ? 'source-preview-warn' : 'set-help'),
            document.createTextNode(' · ' + (f.kind === 'dir' ? '目录 ' : '') + (f.rel && f.rel !== '.' ? f.rel : f.path)));
          detail.append(line);
        }
      });
      rows.append(detail);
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
    $('sourcePreviewTotals').textContent = '共 ' + backup.assets.length + ' 件素材 · 已定位 ' + found +
      ' 件 · ' + linked + ' 件有 BOOTH 链接 · 缺失文件 ' + missingFiles + ' 项' +
      (missingOther ? ' · 其他缺失路径 ' + missingOther + ' 项' : '');
    showRows();
  }

  function mappingRow(old, i) {
    const row = element('div', null, 'source-preview-map');
    const label = element('label', old);
    const select = element('select');
    select.id = 'sourcePreviewRoot' + i; label.htmlFor = select.id;
    select.add(new Option('选择对应目录…', ''));
    const roots = settingsData?.roots || [];
    const canonical = p => {
      const s = p.replaceAll('\\', '/').replace(/\/+$/, '');
      return /^(?:[a-z]:|\/\/)/i.test(s) ? s.toLowerCase() : s;
    };
    for (const root of roots) select.add(new Option('素材库 · ' + root, root));
    select.add(new Option('选择本机文件夹…', '@local'));
    if (backup.archiveRoot === i) select.add(new Option('核对备份 ZIP 内的原件', '@archive'));
    select.value = backup.archiveRoot === i ? '@archive' : roots.find(p => canonical(old) === canonical(p)) || '';
    const local = element('input');
    local.type = 'file'; local.setAttribute('webkitdirectory', '');
    local.setAttribute('aria-label', '为 ' + old + ' 选择本机文件夹');
    const sub = element('input'); sub.type = 'text';
    sub.placeholder = '子目录（可选）'; sub.setAttribute('aria-label', old + ' 在授权目录下的相对位置');
    const m = { select, sub, localFiles: null };
    function change() {
      local.hidden = select.value !== '@local';
      sub.hidden = !select.value || !local.hidden || select.value === '@archive';
      invalidate(); status.textContent = '目录已更改，点击「核对文件」更新结果。';
    }
    local.hidden = true; sub.hidden = !select.value || select.value === '@archive';
    select.onchange = change; sub.oninput = change;
    local.onchange = () => {
      const names = new Map();
      for (const file of local.files) {
        const parts = file.webkitRelativePath.split('/').slice(1);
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

  picker.onchange = () => {
    worker?.terminate(); request?.abort(); request = null; backup = null;
    mappings = []; page = 0; view = []; filter.value = 'all';
    $('sourcePreviewMapping').hidden = true; results.hidden = true; rows.replaceChildren();
    $('sourcePreviewRoots').replaceChildren(); status.textContent = '';
    const file = picker.files[0];
    if (!file) return;
    status.textContent = '正在读取备份…';
    worker = new Worker('js/migration-reader.js', { type: 'module' });
    const current = worker;
    function finish(data, error) {
      if (current !== worker) return;
      current.terminate(); worker = null;
      if (error) { status.textContent = '读取失败：' + error; return; }
      backup = data;
      status.textContent = data.source + ' · ' + file.name;
      $('sourcePreviewRoots').replaceChildren(...data.roots.map(mappingRow));
      $('sourcePreviewMapping').hidden = !data.roots.length;
      check.disabled = false;
      invalidate();
    }
    worker.onmessage = e => finish(e.data.data, e.data.error);
    worker.onerror = () => finish(null, '无法读取文件，请检查备份并重新选择。');
    worker.postMessage(file);
  };

  check.onclick = async () => {
    invalidate();
    const active = new AbortController();
    request = active; check.disabled = true;
    status.textContent = '正在核对文件位置…';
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
          throw new Error('子目录需要填写相对路径');
        }
        if (target !== '@local' && prefix && (await readKinds(target, [prefix]))[0] !== 'dir') {
          throw new Error('找不到所选子目录或无法读取，请核对目录位置');
        }
        for (let start = 0; start < names.length; start += 256) {
          const batch = names.slice(start, start + 256);
          let kinds;
          if (target === '@local') {
            if (!m.localFiles?.size) throw new Error('请选择包含素材的本机文件夹');
            kinds = batch.map(p => m.localFiles.get(p) || 'missing');
          } else {
            const paths = batch.map(p => prefix ? (p === '.' ? prefix : prefix + '/' + p) : p);
            kinds = await readKinds(target, paths);
          }
          if (request !== active) return;
          batch.forEach((p, j) => {
            for (const f of group.get(p)) {
              const actual = kinds[j];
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
    status.textContent = problems.length ? problems.join('；') : '核对完成。未映射或无法读取的位置显示为「待核对」。';
  };
  filter.onchange = () => { page = 0; render(); };
  $('sourcePreviewPrev').onclick = () => { if (page > 0) { page--; showRows(); } };
  $('sourcePreviewNext').onclick = () => { if ((page + 1) * pageSize < view.length) { page++; showRows(); } };
}
