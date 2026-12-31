'use strict';

const pfLens = {
  configured: false, shared: false, personal: false, remaining: null, dailyLimit: 0,
  builtinAvailable: false, builtinShared: false,
  settingsBusy: false, crop: null, drag: null, request: null, instances: [],
};

function updateBoothLensAccess(status) {
  pfLens.configured = status.configured;
  pfLens.shared = status.shared;
  pfLens.personal = status.personal;
  pfLens.remaining = status.remaining;
  pfLens.dailyLimit = status.dailyLimit;
  pfLens.builtinAvailable = Boolean(status.builtinAvailable);
  pfLens.builtinShared = Boolean(status.builtinShared);
}

function renderBoothLensControls() {
  const imageReady = Boolean(pf.image && $('pfRef').complete && $('pfRef').naturalWidth);
  const exhausted = pfLens.shared && !pfLens.personal && pfLens.remaining === 0;
  const busy = pfLens.settingsBusy || Boolean(pfLens.request);
  $('pfLensQuota').textContent = pfLens.personal ? uiText('使用个人 Key') : pfLens.shared
    ? uiText`今日剩余 ${pfLens.remaining}/${pfLens.dailyLimit} 次` : '';
  $('pfLensExhausted').hidden = !exhausted;
  $('pfLensSearchControls').hidden = !pfLens.configured || exhausted;
  $('pfLensCropArea').hidden = !imageReady || $('pfLensPool').value === 'outfit';
  $('pfLensResetCrop').hidden = !pfLens.crop;
  $('pfLensClearKey').hidden = !pfLens.shared;
  $('pfLensRestoreBuiltin').hidden = !pfLens.builtinAvailable || pfLens.builtinShared;
  $('pfLensClearPersonal').hidden = !pfLens.personal;
  $('pfLensSaveKey').disabled = $('pfLensClearKey').disabled = busy;
  $('pfLensRestoreBuiltin').disabled = busy;
  $('pfLensSavePersonal').disabled = $('pfLensClearPersonal').disabled = busy;
  $('pfLensKey').placeholder = pfLens.builtinShared ? uiText('正在使用内置 Key') : pfLens.shared ? uiText('已保存，填写可替换') : 'bl_live_…';
  $('pfLensPersonal').placeholder = pfLens.personal ? uiText('已保存，填写可替换') : 'bl_live_…';
  $('pfLensPool').disabled = $('pfLensConsent').disabled = Boolean(pfLens.request) || exhausted;
  $('pfLensGo').disabled = $('pfLens').hidden || !pfLens.configured || exhausted || !imageReady || !$('pfLensConsent').checked || busy;
  $('pfGo').textContent = $('pfLensGo').disabled ? uiText('开始拆解') : uiText('开始拆解 + Lens');
}

function boothLensStatus(message, error = false) {
  $('pfLensStatus').textContent = message;
  $('pfLensStatus').classList.toggle('bad', error);
}

async function loadBoothLensSettings() {
  if ($('pfLens').hidden || pfLens.settingsBusy) return;
  pfLens.settingsBusy = true;
  renderBoothLensControls();
  try {
    updateBoothLensAccess(await api('api/booth-lens'));
  } catch (error) { boothLensStatus(error.message, true); }
  finally { pfLens.settingsBusy = false; renderBoothLensControls(); paintBoothLensCrop(); }
}

async function saveBoothLensKey(clear, personal, useBuiltin = false) {
  const input = $(personal ? 'pfLensPersonal' : 'pfLensKey');
  const label = personal ? uiText('个人 Key') : uiText('共享 Key');
  const key = clear || useBuiltin ? '' : input.value.trim();
  if (!clear && !useBuiltin && !key) { input.focus(); boothLensStatus(uiText('请填写 BOOTH Lens ') + label, true); return; }
  pfLens.settingsBusy = true;
  renderBoothLensControls();
  try {
    const status = await api('api/booth-lens-settings', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ personal, clear, key, useBuiltin }) });
    updateBoothLensAccess(status);
    input.value = '';
    $('pfLensConsent').checked = false;
    if (useBuiltin) boothLensStatus(uiText('已恢复 BOOTH Lens 内置共享 Key'));
    else if (clear && !personal) boothLensStatus(uiText('已停用 BOOTH Lens 共享 Key'));
    else boothLensStatus((clear ? uiText('已清除') : uiText('已保存')) + ' BOOTH Lens ' + label);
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
  pfLens.instances = [];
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

// 全图拆解与手动框选共用上传确认。框选只发送选区，点位映射回原图。
async function searchBoothLens() {
  if ($('pfLensGo').disabled) return;
  const request = new AbortController();
  const pool = $('pfLensPool').value;
  const decompose = pool === 'outfit';
  const crop = decompose ? null : pfLens.crop;
  const scope = pf.scope;
  pfLens.request = request;
  $('pfLens').open = false;
  renderBoothLensControls();
  boothLensStatus(decompose ? uiText('BOOTH Lens 正在拆解穿搭…') : uiText('BOOTH Lens 正在搜图…'));
  try {
    const result = await api('api/booth-lens', { method: 'POST', signal: request.signal,
      headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(decompose
        ? { image: pf.image, decompose, consent: true }
        : { image: boothLensQueryImage(), pool, consent: true }) });
    if (pfLens.request !== request) return;
    const instances = decompose ? result.instances.filter(x => !scope || (x.pool === 'hair') === (scope === 'hair'))
      : [{ group: 'custom', pool, hits: result.hits, box: crop && [crop.x, crop.y, crop.x + crop.w, crop.y + crop.h] }];
    // 手动补搜时保留整图的拆解，只替换同一类别的上次框选。
    const previous = pfLens.instances.filter(x => x.group !== 'custom' || x.pool !== pool);
    pfLens.instances = decompose ? instances : [...previous, ...instances];
    const n = instances.reduce((sum, x) => sum + x.hits.length, 0);
    boothLensStatus(n ? uiText`BOOTH Lens${decompose ? '' : uiText(' 框选')} · ${instances.length} 个部位，${n} 个候选` : uiText('BOOTH Lens 没找到匹配商品，可以换个范围或手动框选。'));
    renderPartResults();
  } catch (error) {
    if (pfLens.request === request) boothLensStatus(error.message, true);
  } finally {
    if (pfLens.request === request) {
      if (!pfLens.personal) await loadBoothLensSettings();
      if (pfLens.request !== request) return;
      pfLens.request = null;
      $('pfLensConsent').checked = false;
      renderBoothLensControls();
    }
  }
}

function bindBoothLens() {
  $('pfLens').hidden = isGuestUser() || !can('booth');
  $('pfLensHint').hidden = $('pfLens').hidden;
  $('pfLensSettings').hidden = !isAdminUser();
  $('pfLens').addEventListener('toggle', () => {
    if ($('pfLens').open && !pfLens.request) loadBoothLensSettings();
  });
  $('pfLensUsePersonal').addEventListener('click', () => {
    $('pfLens').open = true;
    $('pfLensPersonal').focus();
  });
  $('pfRef').addEventListener('load', () => { renderBoothLensControls(); paintBoothLensCrop(); });
  $('pfLensConsent').addEventListener('change', renderBoothLensControls);
  $('pfLensGo').addEventListener('click', searchBoothLens);
  $('pfLensPool').addEventListener('change', () => {
    pfLens.crop = null;
    $('pfLensConsent').checked = false;
    renderBoothLensControls(); paintBoothLensCrop();
  });
  $('pfLensSaveKey').addEventListener('click', () => saveBoothLensKey(false, false));
  $('pfLensClearKey').addEventListener('click', () => saveBoothLensKey(true, false));
  $('pfLensRestoreBuiltin').addEventListener('click', () => saveBoothLensKey(false, false, true));
  $('pfLensSavePersonal').addEventListener('click', () => saveBoothLensKey(false, true));
  $('pfLensClearPersonal').addEventListener('click', () => saveBoothLensKey(true, true));
  $('pfLensResetCrop').addEventListener('click', () => {
    pfLens.crop = null;
    $('pfLensConsent').checked = false;
    renderBoothLensControls(); paintBoothLensCrop();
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
