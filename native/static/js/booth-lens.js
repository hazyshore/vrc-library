'use strict';

const pfLens = { configured: false, settingsBusy: false, crop: null, drag: null, request: null };

function showBoothLensResults(show) {
  $('pfResults').hidden = show;
  $('pfLensResults').hidden = !show;
}

function renderBoothLensControls() {
  const imageReady = Boolean(pf.image && $('pfRef').complete && $('pfRef').naturalWidth);
  $('pfLensSearchControls').hidden = !pfLens.configured;
  $('pfLensCropArea').hidden = !imageReady;
  $('pfLensResetCrop').hidden = !pfLens.crop;
  $('pfLensClearKey').hidden = !pfLens.configured;
  $('pfLensSaveKey').disabled = $('pfLensClearKey').disabled = pfLens.settingsBusy;
  $('pfLensKey').placeholder = pfLens.configured ? '已保存，填写可替换' : 'bl_live_…';
  $('pfLensGo').disabled = !pfLens.configured || !imageReady || !$('pfLensConsent').checked || pfLens.settingsBusy || Boolean(pfLens.request);
}

function boothLensStatus(message, error = false) {
  $('pfLensStatus').textContent = message;
  $('pfLensStatus').classList.toggle('bad', error);
}

async function loadBoothLensSettings() {
  if (pfLens.settingsBusy) return;
  pfLens.settingsBusy = true;
  renderBoothLensControls();
  try {
    const status = await api('api/booth-lens');
    pfLens.configured = status.configured;
    boothLensStatus(pfLens.configured || isAdminUser() ? '' : '请联系管理员配置 BOOTH Lens API Key');
  } catch (error) { boothLensStatus(error.message, true); }
  finally { pfLens.settingsBusy = false; renderBoothLensControls(); paintBoothLensCrop(); }
}

async function saveBoothLensKey(clear) {
  const input = $('pfLensKey');
  if (!clear && !input.value.trim()) { input.focus(); boothLensStatus('请填写 BOOTH Lens API Key', true); return; }
  pfLens.settingsBusy = true;
  renderBoothLensControls();
  try {
    const status = await api('api/booth-lens-settings', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(clear ? { clear: true } : { key: input.value.trim() }) });
    pfLens.configured = status.configured;
    input.value = '';
    $('pfLensConsent').checked = false;
    boothLensStatus(clear ? '已清除 BOOTH Lens API Key' : '已保存 BOOTH Lens API Key');
  } catch (error) { boothLensStatus(error.message, true); }
  finally { pfLens.settingsBusy = false; renderBoothLensControls(); paintBoothLensCrop(); }
}

function boothLensRect(a, b) {
  return { x: Math.min(a.x, b.x), y: Math.min(a.y, b.y), w: Math.abs(a.x - b.x), h: Math.abs(a.y - b.y) };
}

function paintBoothLensCrop() {
  const canvas = $('pfLensCrop'), image = $('pfRef');
  if (!$('pfLens').open || !pfLens.configured || !image.complete || !image.naturalWidth) return;
  const scale = Math.min(1, 380 / image.naturalWidth, 220 / image.naturalHeight);
  const width = Math.max(1, Math.round(image.naturalWidth * scale)), height = Math.max(1, Math.round(image.naturalHeight * scale));
  if (canvas.width !== width) canvas.width = width;
  if (canvas.height !== height) canvas.height = height;
  const ctx = canvas.getContext('2d');
  ctx.drawImage(image, 0, 0, width, height);
  const rect = pfLens.drag ? boothLensRect(pfLens.drag.start, pfLens.drag.end) : pfLens.crop;
  if (!rect?.w || !rect.h) return;
  const x = rect.x * width, y = rect.y * height, w = rect.w * width, h = rect.h * height;
  ctx.beginPath(); ctx.rect(0, 0, width, height); ctx.rect(x, y, w, h);
  ctx.fillStyle = 'rgba(0, 0, 0, .52)'; ctx.fill('evenodd');
  ctx.strokeStyle = '#fff'; ctx.lineWidth = 2; ctx.strokeRect(x, y, w, h);
}

function resetBoothLensImage() {
  pfLens.request?.abort();
  pfLens.request = pfLens.crop = pfLens.drag = null;
  $('pfLensConsent').checked = false;
  $('pfLensHits').replaceChildren();
  showBoothLensResults(false);
  boothLensStatus('');
  renderBoothLensControls();
}

function boothLensQueryImage() {
  if (!pfLens.crop) return pf.image;
  const image = $('pfRef'), canvas = document.createElement('canvas');
  const { x, y, w, h } = pfLens.crop;
  canvas.width = Math.max(1, Math.round(w * image.naturalWidth));
  canvas.height = Math.max(1, Math.round(h * image.naturalHeight));
  canvas.getContext('2d').drawImage(image, x * image.naturalWidth, y * image.naturalHeight,
    w * image.naturalWidth, h * image.naturalHeight, 0, 0, canvas.width, canvas.height);
  return canvas.toDataURL('image/jpeg', .88);
}

function renderBoothLensHits(hits) {
  const target = $('pfLensHits');
  if (!hits.length) { target.innerHTML = '<p class="pf-none">BOOTH Lens 没找到匹配商品</p>'; return; }
  target.innerHTML = `<div class="pf-grid">${hits.map(hit => `<article class="pf-card pf-lens-card">
    <a class="pf-open" href="${esc(catalogLink(hit.url))}" target="_blank" rel="noopener noreferrer" aria-label="在 BOOTH 打开 ${esc(hit.title)}">${hit.thumb ? `<img src="${esc(catalogLink(hit.thumb))}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<span class="pf-noimg">无商品图</span>'}</a>
    <div class="pf-info"><b title="${esc(hit.title)}">${esc(hit.title)}</b>
      <p class="pf-why">余弦相似度 ${Number(hit.score).toFixed(2)}</p>
      ${hit.inLib ? `<button class="btn pf-pick" type="button" data-pf-lens-item="${esc(hit.inLib)}">库里有 · 打开素材</button>` : ''}
    </div></article>`).join('')}</div>`;
}

async function searchBoothLens() {
  if ($('pfLensGo').disabled) return;
  const request = new AbortController();
  pfLens.request = request;
  showBoothLensResults(true);
  renderBoothLensControls();
  const waiting = '正在用 BOOTH Lens 搜图…';
  $('pfLensHits').textContent = waiting;
  boothLensStatus(waiting);
  try {
    const result = await api('api/booth-lens', { method: 'POST', signal: request.signal,
      headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ image: boothLensQueryImage(), pool: $('pfLensPool').value, consent: true }) });
    if (pfLens.request !== request) return;
    renderBoothLensHits(result.hits);
    boothLensStatus(`BOOTH Lens 返回 ${result.hits.length} 个候选`);
  } catch (error) {
    if (pfLens.request !== request) return;
    $('pfLensHits').textContent = error.message;
    boothLensStatus(error.message, true);
  } finally {
    if (pfLens.request === request) { pfLens.request = null; renderBoothLensControls(); }
  }
}

function bindBoothLens() {
  $('pfLens').hidden = isGuestUser() || !can('booth');
  $('pfLensSettings').hidden = !isAdminUser();
  $('pfLens').addEventListener('toggle', () => { if ($('pfLens').open) loadBoothLensSettings(); });
  $('pfRef').addEventListener('load', () => { renderBoothLensControls(); paintBoothLensCrop(); });
  $('pfLensConsent').addEventListener('change', renderBoothLensControls);
  $('pfLensGo').addEventListener('click', searchBoothLens);
  $('pfLensBack').addEventListener('click', () => showBoothLensResults(false));
  $('pfLensSaveKey').addEventListener('click', () => saveBoothLensKey(false));
  $('pfLensClearKey').addEventListener('click', () => saveBoothLensKey(true));
  $('pfLensResetCrop').addEventListener('click', () => {
    pfLens.crop = null;
    $('pfLensConsent').checked = false;
    renderBoothLensControls(); paintBoothLensCrop();
  });
  $('pfLensHits').addEventListener('click', event => {
    const button = event.target.closest('[data-pf-lens-item]');
    if (button) openItemById(button.dataset.pfLensItem);
  });

  const canvas = $('pfLensCrop');
  const pointer = event => {
    const box = canvas.getBoundingClientRect();
    const clamp = value => Math.max(0, Math.min(1, value));
    return { x: clamp((event.clientX - box.left) / box.width), y: clamp((event.clientY - box.top) / box.height) };
  };
  canvas.addEventListener('pointerdown', event => {
    if (event.button !== 0 || pfLens.drag) return;
    const start = pointer(event);
    pfLens.drag = { id: event.pointerId, start, end: start };
    canvas.setPointerCapture(event.pointerId);
  });
  canvas.addEventListener('pointermove', event => {
    if (event.pointerId !== pfLens.drag?.id) return;
    pfLens.drag.end = pointer(event);
    paintBoothLensCrop();
  });
  function finish(event) {
    if (event.pointerId !== pfLens.drag?.id) return;
    if (event.type === 'pointerup') {
      const crop = boothLensRect(pfLens.drag.start, pointer(event));
      if (crop.w >= .02 && crop.h >= .02) {
        pfLens.crop = crop;
        $('pfLensConsent').checked = false;
      }
    }
    pfLens.drag = null;
    renderBoothLensControls(); paintBoothLensCrop();
  }
  canvas.addEventListener('pointerup', finish);
  canvas.addEventListener('pointercancel', finish);
}
