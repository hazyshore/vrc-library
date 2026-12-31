'use strict';

const storageGroups = [
  { name: uiText('素材数据'), color: '#3188e7', parts: [
    ['archives', uiText('压缩包')], ['unity', uiText('Unity 安装包')], ['models', uiText('模型与世界')],
    ['images', uiText('图片与贴图')], ['productOffline', uiText('商品离线资料')], ['misc', uiText('其他素材文件')],
  ] },
  { name: uiText('缓存数据'), color: '#21b39b', parts: [
    ['thumbnails', uiText('缩略图')], ['previews', uiText('素材与来源预览')], ['booth', uiText('BOOTH 商品资料')],
  ] },
  { name: uiText('回收站'), color: '#efaa42', parts: [['trash', uiText('已移入回收站的文件')]] },
  { name: uiText('自动备份'), color: '#9675dc', parts: [['backups', uiText('自动备份文件')]] },
  { name: uiText('其他数据'), color: '#8999ad', parts: [
    ['indexes', uiText('素材索引与文件清单')], ['boards', uiText('搭配图与商店图片')], ['transfers', uiText('传输中的临时文件')], ['app', uiText('设置、记录与其他应用数据')],
  ] },
];

let storageRequest = null;
let storageFrame = 0;

function stopStorage() {
  storageRequest?.abort();
  storageRequest = null;
  cancelAnimationFrame(storageFrame);
}

async function loadStorage() {
  if (storageRequest) return;
  cancelAnimationFrame(storageFrame);
  const request = new AbortController();
  storageRequest = request;
  const status = $('storageStatus');
  $('storageRefresh').disabled = true;
  $('storageOverview').hidden = $('storageDetails').hidden = true;
  $('storageLibrary').textContent = uiText('当前素材库');
  $('storageScope').textContent = '';
  status.classList.remove('warn');
  status.textContent = uiText('正在分析储存空间…');
  try {
    const [library, device] = await Promise.allSettled([
      api('api/storage', { signal: request.signal }),
      inDesktop ? deskFetch('/api/mod/cache-usage', undefined, request.signal) : null,
    ]);
    if (request.signal.aborted) return;
    const report = library.value;
    const cache = device.value;
    const hasCache = Number.isFinite(cache?.bytes) && Number.isFinite(cache?.files);
    const warnings = [];
    if (!report) warnings.push(uiText('未能读取当前素材库的占用。'));
    if (inDesktop && !hasCache) warnings.push(uiText('未能读取本机 Unity 导入缓存。'));
    const skipped = (report?.skipped || 0) + (cache?.skipped || 0);
    if (skipped) warnings.push(uiText`已跳过 ${skipped.toLocaleString(uiLanguage)} 个无法读取的文件或目录。`);
    status.classList.toggle('warn', warnings.length > 0);
    status.textContent = warnings.join('');
    if (report || hasCache) renderStorage(report, hasCache ? cache : null);
  } finally {
    if (storageRequest === request) {
      storageRequest = null;
      $('storageRefresh').disabled = false;
    }
  }
}

function storageSize(value) {
  return formatBytes(value) || '0 B';
}

function finishStorageReveal(total) {
  cancelAnimationFrame(storageFrame);
  storageFrame = 0;
  $('storageChart').style.maskImage = '';
  $('storageTotal').textContent = storageSize(total);
}

function revealStorage(total) {
  finishStorageReveal(total);
  const chart = $('storageChart');
  const label = $('storageTotal');
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');
  if (!total || reduced.matches) return;

  // Keep the final unit throughout the sweep so the number stays steady.
  const [amount, unit] = label.textContent.split(' ');
  const decimals = amount.includes('.') ? 1 : 0;
  const start = performance.now();
  function draw(now) {
    const elapsed = Math.max(0, now - start);
    if (elapsed >= 800 || reduced.matches) {
      finishStorageReveal(total);
      return;
    }
    const progress = 1 - (1 - elapsed / 800) ** 3;
    // The SVG itself is rotated -90 degrees.
    chart.style.maskImage = `conic-gradient(from 90deg, black ${progress * 360}deg, transparent 0)`;
    label.textContent = `${(Number(amount) * progress).toFixed(decimals)} ${unit}`;
    storageFrame = requestAnimationFrame(draw);
  }
  draw(start);
}

function renderStorage(report, cache) {
  const parts = report?.parts;
  const groups = (report ? storageGroups : []).map(group => {
    const rows = group.parts.map(([key, name]) => ({
      name, color: group.color, bytes: parts[key]?.bytes || 0, files: parts[key]?.files || 0,
    }));
    return { ...group, rows, bytes: rows.reduce((sum, row) => sum + row.bytes, 0) };
  });
  const libraryBytes = groups.reduce((sum, group) => sum + group.bytes, 0);
  const deployment = { fnos: uiText('飞牛 NAS'), docker: 'Docker' }[me.deployment];
  const library = report?.local ? uiText('本地素材库') : inDesktop ? uiText('远程素材库') : uiText('当前素材库');
  const host = report?.local || me.streamer ? '' : location.host + ' · ';
  $('storageLibrary').textContent = deployment ? library + ' · ' + deployment : library;
  $('storageScope').textContent = host + uiText('仅统计当前库的素材目录和应用数据目录。');
  if (cache) {
    const name = uiText('本机 Unity 导入缓存');
    const color = '#e36b88';
    const row = { name, color, bytes: cache.bytes, files: cache.files };
    groups.push({ name, color, rows: [row], bytes: cache.bytes });
    $('storageScope').textContent = report
      ? uiText`${host}当前库 ${storageSize(libraryBytes)} + 本机共用导入缓存 ${storageSize(cache.bytes)}`
      : uiText('仅统计本机共用的 Unity 导入缓存。');
  }
  const total = libraryBytes + (cache?.bytes || 0);
  const all = { name: uiText('全部'), bytes: total, rows: groups.flatMap(group => group.rows) };
  const legend = $('storageLegend');
  const chart = $('storageChart');
  $('storageOverview').hidden = $('storageDetails').hidden = false;
  let offset = 0;
  let slices = '';
  legend.replaceChildren();
  groups.forEach((group, i) => {
    const share = total ? group.bytes / total * 100 : 0;
    const percent = share > 0 && share < 0.1 ? '<0.1%' : +share.toFixed(1) + '%';
    if (share) {
      const gap = share === 100 ? 0 : Math.min(0.55, share / 5);
      slices += `<circle data-slice="${i}" cx="110" cy="110" r="94" pathLength="100" stroke="${group.color}"
        stroke-dasharray="${share - gap} 100" stroke-dashoffset="${-offset - gap / 2}"></circle>`;
      offset += share;
    }
    const button = document.createElement('button');
    button.type = 'button';
    button.style.setProperty('--storage-color', group.color);
    button.style.setProperty('--delay', i * 45 + 'ms');
    button.setAttribute('aria-controls', 'storageDetails');
    button.innerHTML = `<span>${group.name}</span><small>${esc(percent)}</small><b>${storageSize(group.bytes)}</b>`;
    button.onclick = () => selectGroup(i);
    legend.appendChild(button);
  });
  chart.innerHTML = slices || '<circle cx="110" cy="110" r="94" stroke="var(--sunken)"></circle>';
  for (const slice of chart.querySelectorAll('[data-slice]')) {
    const button = legend.children[slice.dataset.slice];
    const highlight = active => {
      slice.classList.toggle('highlight', active);
      button.classList.toggle('highlight', active);
    };
    for (const element of [slice, button]) {
      element.onpointerenter = event => { if (event.pointerType !== 'touch') highlight(true); };
      element.onpointerleave = () => highlight(false);
    }
    button.onfocus = () => { if (button.matches(':focus-visible')) highlight(true); };
    button.onblur = () => highlight(false);
  }
  let selected;
  function selectGroup(i = null) {
    if (selected !== undefined && storageFrame) finishStorageReveal(total);
    if (selected === i) return;
    selected = i;
    $('storageAll').setAttribute('aria-pressed', String(i === null));
    [...legend.children].forEach((button, index) => button.setAttribute('aria-pressed', String(index === i)));
    for (const slice of chart.children) slice.classList.toggle('selected', slice.dataset.slice === String(i));
    renderStorageDetails(i === null ? all : groups[i]);
  }
  $('storageAll').onclick = () => selectGroup();
  chart.onclick = event => {
    const slice = event.target.dataset.slice;
    if (slice !== undefined) selectGroup(Number(slice));
  };
  selectGroup();
  revealStorage(total);
}

function renderStorageDetails(group) {
  const count = group.rows.reduce((sum, row) => sum + row.files, 0);
  $('storageDetailTitle').textContent = group.name + uiText('明细');
  $('storageCount').textContent = uiText`${count.toLocaleString(uiLanguage)} 个文件 · ${storageSize(group.bytes)}`;
  const list = $('storageRows');
  list.innerHTML = group.rows.sort((a, b) => b.bytes - a.bytes).map((row, index) => {
    const percent = group.bytes ? row.bytes / group.bytes * 100 : 0;
    return uiMarkup`<li style="--delay:${Math.min(index, 6) * 28}ms"><span>${row.name}</span><small>${row.files.toLocaleString(uiLanguage)} 个文件</small>
      <span class="bar" aria-hidden="true"><i style="width:${percent}%;background:${row.color}"></i></span><b>${storageSize(row.bytes)}</b></li>`;
  }).join('');
}

$('storageRefresh').addEventListener('click', loadStorage);
$('storagePage').closest('.settings-body').addEventListener('click', event => {
  if ($('storagePage').hidden || $('storageOverview').hidden || $('storageAll').getAttribute('aria-pressed') === 'true') return;
  if (event.target.closest('button, [data-slice], h3, p, span, small, b, .bar') || !window.getSelection().isCollapsed) return;
  $('storageAll').click();
});
