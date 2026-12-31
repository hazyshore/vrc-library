'use strict';

const TITLE_PRESETS = {
  classic: { name: uiText('经典蓝'), color: '#1167a4', color2: '#1167a4', background: '#dcecf9', border: '#9ebed6', outlineColor: '#ffffff', frame: 'soft', icon: '', bold: true },
  ice: { name: uiText('冰蓝'), color: '#075b78', color2: '#164e99', background: '#e1f4fb', border: '#92c9df', outlineColor: '#ffffff', frame: 'soft', icon: 'spark', bold: true, gradient: true },
  rose: { name: uiText('玫瑰'), color: '#98224f', color2: '#6b287c', background: '#fbe4ed', border: '#da99b1', outlineColor: '#ffffff', frame: 'soft', icon: 'heart', bold: true, gradient: true },
  amethyst: { name: uiText('紫晶'), color: '#6844a2', color2: '#523b93', background: '#eee6fa', border: '#bc9edb', outlineColor: '#ffffff', frame: 'soft', icon: 'gem', bold: true },
  gold: { name: uiText('鎏金'), color: '#ffe4a0', color2: '#f7c862', background: '#352919', border: '#b78b40', outlineColor: '#20180f', frame: 'solid', icon: 'crown', bold: true, gradient: true, glow: true },
};
const TITLE_ICONS = {
  star: '<path d="m12 3 2.8 5.7 6.2.9-4.5 4.4 1.1 6.2-5.6-3-5.6 3 1.1-6.2L3 9.6l6.2-.9z"/>',
  crown: '<path d="m3 7 4 4 5-7 5 7 4-4-2 11H5zM5 21h14"/>',
  gem: '<path d="m3 9 4-5h10l4 5-9 12zM3 9h18M7 4l5 17 5-17"/>',
  spark: '<path d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5z"/>',
  heart: '<path d="M20 5c-3-3-7-1-8 2-1-3-5-5-8-2-5 5 1 10 8 15 7-5 13-10 8-15z"/>',
};

function safeTitleStyle(value) {
  if (!value?.color) return null;
  const fallback = TITLE_PRESETS.classic;
  const s = { ...fallback, ...value };
  for (const key of ['color', 'color2', 'background', 'border', 'outlineColor']) if (!/^#[0-9a-f]{6}$/i.test(s[key])) s[key] = fallback[key];
  if (!['soft', 'outline', 'plain', 'solid'].includes(s.frame)) s.frame = 'soft';
  if (!(s.icon in TITLE_ICONS) && s.icon !== 'custom') s.icon = '';
  s.iconImage = /^[0-9a-f]{64}$/.test(s.iconImage || '') ? s.iconImage : '';
  return s;
}

// 所有展示位置共用此渲染器；CSS 变量仅由校验后的颜色生成。
function shopTitleHTML(text, style, previewIcon = '') {
  if (!text) return '';
  const s = safeTitleStyle(style);
  if (!s) return `<span class="shop-title">${esc(text)}</span>`;
  let icon = '';
  if (s.icon === 'custom') {
    const src = /^data:image\/png;base64,[a-z0-9+/=]+$/i.test(previewIcon) ? previewIcon : s.iconImage ? 'api/shop/image?kind=icon&id=' + s.iconImage : '';
    if (src) icon = `<img class="title-custom-icon" src="${src}" alt="" loading="lazy">`;
  } else if (TITLE_ICONS[s.icon]) icon = `<svg class="title-symbol" viewBox="0 0 24 24" aria-hidden="true">${TITLE_ICONS[s.icon]}</svg>`;
  const vars = `--title-ink:${s.color};--title-ink2:${s.color2};--title-bg:${s.background};--title-border:${s.border};--title-outline:${s.outlineColor};--title-weight:${s.bold ? 700 : 500}`;
  return `<span class="shop-title styled-title title-frame-${s.frame}${s.gradient ? ' title-gradient' : ''}${s.outline ? ' title-outline' : ''}${s.glow ? ' title-glow' : ''}" style="${vars}">${icon}${s.outline ? `<span class="title-text"><span class="title-outline-copy" aria-hidden="true">${esc(text)}</span><span class="title-lettering">${esc(text)}</span></span>` : `<span class="title-lettering">${esc(text)}</span>`}</span>`;
}

function readTitleStyleForm() {
  return { preset: $('titleStylePreset').value, color: $('titleStyleColor').value, color2: $('titleStyleColor2').value, background: $('titleStyleBackground').value, border: $('titleStyleBorder').value, outlineColor: $('titleStyleOutlineColor').value, frame: $('titleStyleFrame').value, icon: $('titleStyleIcon').value, iconImage: pointShop.titleIcon || '', gradient: $('titleStyleGradient').checked, bold: $('titleStyleBold').checked, outline: $('titleStyleOutline').checked, glow: $('titleStyleGlow').checked };
}
function setTitleStyleForm(value) {
  const s = safeTitleStyle(value) || { ...TITLE_PRESETS.classic, preset: 'classic' };
  $('titleStylePreset').value = Object.hasOwn(TITLE_PRESETS, s.preset) ? s.preset : 'custom';
  for (const [id, key] of Object.entries({ titleStyleColor: 'color', titleStyleColor2: 'color2', titleStyleBackground: 'background', titleStyleBorder: 'border', titleStyleOutlineColor: 'outlineColor', titleStyleFrame: 'frame', titleStyleIcon: 'icon' })) $(id).value = s[key] || '';
  for (const [id, key] of Object.entries({ titleStyleGradient: 'gradient', titleStyleBold: 'bold', titleStyleOutline: 'outline', titleStyleGlow: 'glow' })) $(id).checked = !!s[key];
  updateTitleStylePreview();
}

function titleContrast(a, b) {
  const luma = hex => {
    const rgb = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255).map(v => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4);
    return rgb[0] * .2126 + rgb[1] * .7152 + rgb[2] * .0722;
  };
  const x = luma(a), y = luma(b); return (Math.max(x, y) + .05) / (Math.min(x, y) + .05);
}
function updateTitleStylePreview() {
  const s = readTitleStyleForm(), text = $('shopTitleText').value.trim() || uiText('称号预览');
  const previewIcon = pointShop.iconCrop ? $('titleIconCanvas').toDataURL('image/png') : '';
  const html = shopTitleHTML(text, s, previewIcon);
  $('titleStylePreviewLight').innerHTML = uiMarkup`<span>浅色背景</span>${html}`;
  $('titleStylePreviewDark').innerHTML = uiMarkup`<span>深色背景</span>${html}`;
  $('titleStyleColor2Field').hidden = !s.gradient;
  $('titleStyleBackgroundField').hidden = ['plain', 'outline'].includes(s.frame);
  $('titleStyleBorderField').hidden = ['plain', 'soft'].includes(s.frame);
  $('titleStyleOutlineColorField').hidden = !s.outline;
  $('titleStyleIconUpload').hidden = s.icon !== 'custom';
  // 无底色时需同时看两种背景；自选配色只提示，不强制改写。
  const backgrounds = ['plain', 'outline'].includes(s.frame) ? ['#ffffff', '#151a21'] : [s.background];
  const colors = s.gradient ? [s.color, s.color2] : [s.color];
  $('titleStyleContrast').textContent = backgrounds.some(bg => colors.some(c => titleContrast(c, bg) < 4.5)) ? uiText('部分配色对比度较低，建议调整文字或底色，并对照浅色、深色预览。') : '';
}

function clearTitleIconCrop() {
  pointShop.iconRequest = (pointShop.iconRequest || 0) + 1;
  pointShop.iconCrop?.image.close?.(); pointShop.iconCrop = null; pointShop.iconLoading = false;
  $('titleIconFile').value = ''; $('titleIconTools').hidden = true; $('titleIconStatus').textContent = '';
}
async function selectTitleIcon(file) {
  if (!file) return;
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type) || file.size > 20 * 1024 * 1024) { $('titleIconStatus').textContent = uiText('请选择 20 MB 以内的 PNG、JPG 或 WebP 图片。'); return; }
  const request = ++pointShop.iconRequest;
  pointShop.iconLoading = true; $('pointShopSave').disabled = true; $('titleIconStatus').textContent = uiText('正在读取图标…');
  try {
    const image = await createImageBitmap(file, { resizeWidth: 512, resizeQuality: 'high' });
    if (request !== pointShop.iconRequest) { image.close(); return; }
    if (image.height > 4096 || image.height < 1) { image.close(); throw new Error(uiText('图片过于狭长，请换一张图片')); }
    pointShop.iconCrop?.image.close?.();pointShop.iconCrop = { image, zoom: 1, x: 0, y: 0 };
    $('titleIconZoom').value = 1; $('titleIconTools').hidden = false;
    drawTitleIcon(); $('titleIconStatus').textContent = uiText('拖动裁剪取景，保存为 128×128 PNG，保留透明背景。');
  } catch (error) { if (request === pointShop.iconRequest) $('titleIconStatus').textContent = uiText('读取失败：') + error.message; }
  finally { if (request === pointShop.iconRequest) { pointShop.iconLoading = false; $('pointShopSave').disabled = !!pointShop.imageLoading; } }
}
function drawTitleIcon() {
  const c = pointShop.iconCrop; if (!c) return;
  const canvas = $('titleIconCanvas'), size = canvas.width;
  const scale = Math.max(size / c.image.width, size / c.image.height) * c.zoom, w = c.image.width * scale, h = c.image.height * scale;
  c.x = Math.max(-(w - size) / 2, Math.min((w - size) / 2, c.x)); c.y = Math.max(-(h - size) / 2, Math.min((h - size) / 2, c.y));
  const ctx = canvas.getContext('2d');ctx.clearRect(0, 0, size, size);ctx.drawImage(c.image, (size - w) / 2 + c.x, (size - h) / 2 + c.y, w, h);
  updateTitleStylePreview();
}
async function saveTitleIcon() {
  if ($('shopKind').value !== 'title' || $('titleStyleIcon').value !== 'custom' || !pointShop.iconCrop) return;
  const blob = await new Promise(resolve => $('titleIconCanvas').toBlob(resolve, 'image/png'));
  if (!blob) throw new Error(uiText('图标裁剪失败，请重新选择'));
  const data = await api('api/shop/image?kind=icon', { method: 'POST', headers: { 'Content-Type': 'image/png' }, body: blob });
  pointShop.titleIcon = data.image;
}

function bindTitleStyles() {
  $('titleStylePreset').addEventListener('change', () => {
    const id = $('titleStylePreset').value;
    if (TITLE_PRESETS[id]) setTitleStyleForm({ ...TITLE_PRESETS[id], preset: id });
  });
  const update = e => {
    if (e.target.id === 'titleStylePreset' || !e.target.id.startsWith('titleStyle')) return;
    $('titleStylePreset').value = 'custom'; updateTitleStylePreview();
  };
  $('titleStyleFields').addEventListener('input', update);
  $('titleStyleFields').addEventListener('change', update);
  $('shopTitleText').addEventListener('input', updateTitleStylePreview);
  $('titleIconFile').addEventListener('change', () => selectTitleIcon($('titleIconFile').files[0]));
  $('titleIconZoom').addEventListener('input', () => { if (pointShop.iconCrop) { pointShop.iconCrop.zoom = Number($('titleIconZoom').value);drawTitleIcon(); } });
  $('titleIconReset').addEventListener('click', () => { if (pointShop.iconCrop) { Object.assign(pointShop.iconCrop, { x: 0, y: 0, zoom: 1 });$('titleIconZoom').value = 1;drawTitleIcon(); } });
  $('titleIconRemove').addEventListener('click', () => { clearTitleIconCrop();pointShop.titleIcon = '';$('titleStyleIcon').value = '';$('titleStylePreset').value = 'custom';updateTitleStylePreview();$('pointShopSave').disabled = !!pointShop.imageLoading; });
  const canvas = $('titleIconCanvas');let drag = null;
  canvas.addEventListener('pointerdown', e => { if (!pointShop.iconCrop || pointShop.busy) return;drag = { x: e.clientX, y: e.clientY };canvas.setPointerCapture(e.pointerId); });
  canvas.addEventListener('pointermove', e => { if (!drag || !pointShop.iconCrop || pointShop.busy) return;const r = canvas.width / canvas.getBoundingClientRect().width;pointShop.iconCrop.x += (e.clientX - drag.x) * r;pointShop.iconCrop.y += (e.clientY - drag.y) * r;drag = { x: e.clientX, y: e.clientY };drawTitleIcon(); });
  for (const event of ['pointerup', 'pointercancel', 'lostpointercapture']) canvas.addEventListener(event, () => { drag = null; });
  canvas.addEventListener('keydown', e => { if (!pointShop.iconCrop || pointShop.busy) return;const m = { ArrowLeft: [-2, 0], ArrowRight: [2, 0], ArrowUp: [0, -2], ArrowDown: [0, 2] }[e.key];if (m) { e.preventDefault();pointShop.iconCrop.x += m[0];pointShop.iconCrop.y += m[1];drawTitleIcon(); } });
}
