'use strict';

const loadSourceExport = (() => {
  const endpoint = 'api/source-migration/export';
  const search = $('sourceExportSearch'), filter = $('sourceExportFilter'), rows = $('sourceExportRows');
  const review = $('sourceExportReview'), notes = $('sourceExportNotes'), download = $('sourceExportDownload');
  const status = $('sourceExportStatus'), confirm = $('sourceExportConfirm');
  const target = $('sourceExportTarget'), destination = $('sourceExportDestination');
  let formats = [];
  const selected = new Set(), pageSize = 40;
  let items = [], matches = [], page = 0, request, expires;

  function invalidate() {
    clearTimeout(expires);
    request?.abort();
    request = null;
    confirm.hidden = true;
    download.removeAttribute('href');
    status.textContent = '';
    review.disabled = !selected.size || target.disabled || (destination.required && !destination.value.trim());
  }

  function showFormat() {
    const format = formats.find(f => f.id === target.value);
    destination.required = !!format?.destination;
    $('sourceExportDestinationBox').hidden = !destination.required;
    $('sourceExportHelp').textContent = format?.help || '';
    $('sourceExportHelp').classList.toggle('source-preview-warn', target.value === 'nekonekoasset');
    download.textContent = target.value === 'portable' ? uiText('下载通用 ZIP') : uiText('下载 ') + format.name + uiText(' 专用包');
    invalidate();
  }
  target.onchange = showFormat;
  destination.oninput = invalidate;

  function updateCount() {
    $('sourceExportCount').textContent = uiText('筛选到 ') + matches.length + uiText(' 件 · 已选 ') + selected.size + uiText(' 件');
    $('sourceExportSelect').disabled = !matches.length;
    $('sourceExportClear').disabled = !selected.size;
    review.textContent = selected.size ? uiText('核对迁出清单（') + selected.size + uiText(' 件）') : uiText('核对迁出清单');
  }

  function render() {
    const terms = search.value.trim().toLowerCase().split(/\s+/);
    matches = items.filter(a => (filter.value === 'all' || (filter.value === 'selected' ? selected.has(a.id) : a[filter.value])) &&
      terms.every(word => a.search.includes(word)));
    updateCount();
    const pages = Math.ceil(matches.length / pageSize);
    page = Math.min(page, Math.max(0, pages - 1));
    $('sourceExportPages').hidden = pages <= 1;
    $('sourceExportPageCount').textContent = (page + 1) + ' / ' + pages;
    $('sourceExportPrev').disabled = page === 0;
    $('sourceExportNext').disabled = page + 1 >= pages;
    rows.replaceChildren();
    rows.scrollTop = 0;
    if (!matches.length) rows.textContent = items.length ? uiText('没有符合条件的素材。') : uiText('当前没有可迁出的素材。');
    for (const asset of matches.slice(page * pageSize, (page + 1) * pageSize)) {
      const row = document.createElement('label'), input = document.createElement('input');
      input.type = 'checkbox';
      input.checked = selected.has(asset.id);
      const title = document.createElement('span'), detail = document.createElement('small');
      title.textContent = asset.name;
      detail.textContent = [asset.location || asset.category, asset.creator, asset.favorite && uiText('收藏'),
        asset.booth && 'BOOTH #' + asset.booth.split('/').pop()].filter(Boolean).join(' · ');
      if (detail.textContent) title.append(detail);
      row.append(input, title);
      rows.append(row);
      input.onchange = () => {
        if (input.checked) selected.add(asset.id);
        else selected.delete(asset.id);
        invalidate();
        if (filter.value === 'selected') render();
        else updateCount();
      };
    }
  }

  search.oninput = filter.onchange = () => { page = 0; render(); };
  $('sourceExportPrev').onclick = () => { page--; render(); };
  $('sourceExportNext').onclick = () => { page++; render(); };
  $('sourceExportSelect').onclick = () => {
    for (const a of matches) selected.add(a.id);
    invalidate(); render();
  };
  $('sourceExportClear').onclick = () => { selected.clear(); invalidate(); render(); };
  notes.onchange = $('sourceExportBack').onclick = invalidate;
  review.onclick = async () => {
    if (!selected.size) return;
    invalidate();
    const current = request = new AbortController();
    review.disabled = true;
    status.textContent = uiText('正在核对原件和封面…');
    try {
      const data = await api(endpoint, { method: 'POST', signal: current.signal,
        headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [...selected], notes: notes.checked,
          target: target.value, destination: destination.required ? destination.value.trim() : '' }) });
      if (current !== request) return;
      status.textContent = '';
      $('sourceExportSummary').textContent = target.selectedOptions[0].text + ' · ' + data.items + uiText(' 件素材 · ') + data.files + uiText(' 个原件和附带文件 · ') +
        data.covers + uiText(' 件有封面 · 原文件合计 ') + (formatSize(data.bytes) || '0 B') + '。' + (notes.checked ? uiText('包含私人备注。') : '') +
        (data.skipped ? uiText('已跳过 ') + data.skipped + uiText(' 项隐藏、临时或不可用的内容。') : '') +
        (data.notice || '') + uiText('请在 10 分钟内开始下载，下载期间请勿改动原件。');
      confirm.hidden = false;
      download.href = endpoint + '?token=' + encodeURIComponent(data.token);
      download.focus();
      expires = setTimeout(() => { invalidate(); status.textContent = uiText('清单已过期，请重新核对。'); }, 600000);
    } catch (error) {
      if (current === request) { invalidate(); status.textContent = error.message; }
    }
  };
  download.onclick = () => {
    const current = request;
    setTimeout(() => {
      if (current !== request) return;
      invalidate();
      status.textContent = uiText('已请求下载，请查看浏览器下载进度。若下载中断，请重新核对后再试。');
    });
  };

  async function load() {
    invalidate();
    const current = request = new AbortController();
    review.disabled = true;
    status.textContent = uiText('正在读取素材列表…');
    try {
      const data = await api(endpoint, { signal: current.signal });
      if (current !== request) return;
      const previous = target.value;
      formats = data.targets;
      target.replaceChildren(...formats.map(f => new Option(f.name, f.id)));
      if (formats.some(f => f.id === previous)) target.value = previous;
      target.disabled = false;
      showFormat();
      items = data.items;
      const ids = new Set();
      for (const item of items) {
        ids.add(item.id);
        const root = settingsData?.roots?.length > 1 ? settingsData.roots[item.root] : '';
        item.location = [root, item.directory].filter(Boolean).join(' / ');
        item.search = [item.name, item.location, item.category, item.creator, item.booth].join(' ').toLowerCase();
      }
      for (const id of selected) if (!ids.has(id)) selected.delete(id);
      notes.parentElement.hidden = !data.allowNotes;
      if (!data.allowNotes) notes.checked = false;
      invalidate(); render();
    } catch (error) {
      if (current !== request) return;
      items = []; selected.clear(); invalidate(); render();
      status.textContent = error.message;
    }
  }
  $('sourceExportRefresh').onclick = load;
  return () => {
    target.disabled = true; destination.value = '';
    selected.clear(); notes.checked = false; search.value = ''; filter.value = 'all';
    items = []; page = 0; render(); rows.replaceChildren();
    void load();
  };
})();
