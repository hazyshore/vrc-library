'use strict';

const pointShop = { titleIcon: '', iconCrop: null, iconRequest: 0, iconLoading: false, imageLoading: false, data: null, view: 'all', request: 0, orderPage: 0, pendingOnly: true, busy: false, editing: null, image: '', crop: null, imageRequest: 0, buying: null, pending: store.get('pointShopPending', null) };
const shopImageURL = id => 'api/shop/image?id=' + encodeURIComponent(id);
const shopDate = value => new Date(value * 1000).toLocaleString(uiLanguage);
const shopDuration = p => p.kind === 'title' ? (p.days ? p.days + uiText(' 天 · 可续期') : uiText('永久称号')) : (p.delivery === 'auto' ? uiText('自动交付') : uiText('手动发放'));
function shopText(text) {
  return esc(text || '').replace(/https?:\/\/[^\s<>]+/g, url => `<a href="${url}" target="_blank" rel="noopener noreferrer">${url}</a>`);
}
function shopPending() { return pointShop.pending?.user === me.name ? pointShop.pending : null; }
function clearShopPending() { pointShop.pending = null; store.set('pointShopPending', null, true); $('pointShopRetry').hidden = true; }

async function loadPointShop() {
  const request = ++pointShop.request;
  $('pointShopStatus').textContent = uiText('正在加载商店…');
  try {
    const data = await api('api/shop');
    if (request !== pointShop.request) return;
    pointShop.data = data;
    $('pointShopStatus').textContent = '';
    renderPointShop();
  } catch (error) { if (request === pointShop.request) $('pointShopStatus').textContent = error.message; }
}

function renderPointShop() {
  const d = pointShop.data;
  if (!d) return;
  $('pointShopBalance').innerHTML = isGuestUser() ? uiText('访客可浏览商品，兑换需要成员账号。') : uiMarkup`${esc(me.name)}${shopTitleHTML(d.title, d.titleStyle)} · 可用积分 <strong>${d.balance.toLocaleString(uiLanguage)}</strong>`;
  $('pointShopRetry').hidden = !shopPending();
  for (const b of $('pointShopTabs').querySelectorAll('[data-shop-view]')) b.setAttribute('aria-pressed', String(b.dataset.shopView === pointShop.view));
  const box = $('pointShopContent');
  if (pointShop.editing) { box.hidden = true; return; }
  box.hidden = false;
  if (pointShop.view === 'orders' || pointShop.view === 'fulfill') { loadShopOrders(); return; }
  if (pointShop.view === 'owned') {
    box.innerHTML = uiMarkup`<h3>我的称号</h3><p class="set-help">每次佩戴一个称号，显示在贡献排行榜和商店账号旁。到期后自动停止展示。</p>` + (d.titles.length ? `<div class="shop-owned">${d.titles.map(t => {
      const expired = t.expires && t.expires <= d.now;
      return `<div class="shop-owned-row"><div>${shopTitleHTML(t.title, t.titleStyle)}<p class="set-help">${t.expires ? (expired ? uiText('已到期 · ') : uiText('有效至 ')) + shopDate(t.expires) : uiText('永久拥有')}</p></div><button class="btn${t.equipped ? ' primary' : ''}" type="button" data-shop-equip="${t.equipped ? '' : esc(t.id)}"${expired || pointShop.busy ? ' disabled' : ''}>${expired ? uiText('已到期') : t.equipped ? uiText('取消佩戴') : uiText('佩戴')}</button></div>`;
    }).join('')}</div>` : uiMarkup('<p class="set-help">还没有称号，可以在商店兑换。</p>'));
    return;
  }
  const products = d.products.filter(p => pointShop.view === 'manage' || p.active && (pointShop.view === 'all' || p.kind === pointShop.view));
  box.innerHTML = products.length ? `<div class="shop-products">${products.map(p => {
    const owned = d.titles.find(t => t.id === p.id);
    const permanent = owned && !owned.expires;
    const unavailable = !p.active || p.stock === 0 || permanent;
    return uiMarkup`<article class="shop-product">${p.image ? `<img class="shop-product-image" src="${shopImageURL(p.image)}" alt="${esc(p.name)}" loading="lazy">` : `<div class="shop-product-image shop-image-empty">${p.kind === 'title' ? shopTitleHTML(p.title, p.titleStyle) : uiText('无商品图片')}</div>`}
      <div class="shop-product-body"><h4>${esc(p.name)}</h4><p class="set-help">${shopDuration(p)}${!p.active ? uiText(' · 已下架') : p.stock === 0 ? uiText(' · 已售罄') : p.stock > 0 ? uiText(' · 剩余 ') + p.stock : ''}</p>
      ${p.kind === 'title' && p.image ? shopTitleHTML(p.title, p.titleStyle) : ''}<p class="shop-description">${esc(p.description)}</p>
      <div class="shop-product-footer"><strong>${p.price.toLocaleString(uiLanguage)} <small>积分</small></strong>${pointShop.view === 'manage' ? uiMarkup`<button class="btn" type="button" data-shop-edit="${esc(p.id)}">编辑</button>` : `<button class="btn${unavailable || isGuestUser() ? '' : ' primary'}" type="button" data-shop-buy="${esc(p.id)}"${unavailable || isGuestUser() || pointShop.busy ? ' disabled' : ''}>${permanent ? uiText('已永久拥有') : !p.active ? uiText('已下架') : p.stock === 0 ? uiText('已售罄') : isGuestUser() ? uiText('成员可兑换') : owned && owned.expires > d.now && p.days ? uiText('续期') : uiText('兑换')}</button>`}</div></div></article>`;
  }).join('')}</div>` : `<p class="shop-empty">${pointShop.view === 'manage' ? uiText('还没有商品，点击「上架商品」添加。') : uiText('这里还没有上架商品。')}</p>`;
}

async function shopMutation(body) {
  ++pointShop.request;
  const response = await fetch('api/shop', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const data = await response.json();
  if (!response.ok) { const e = new Error(data.error || uiText('操作失败')); e.status = response.status; throw e; }
  pointShop.data = data;
  return data;
}

function openShopPurchase(p) {
  if (shopPending()) { $('pointShopRetry').hidden = false; $('pointShopStatus').textContent = uiText('请先核对上次兑换结果。'); return; }
  pointShop.buying = p;
  $('shopBuyHeading').textContent = uiText('兑换「') + p.name + '」';
  $('shopBuySummary').innerHTML = uiMarkup`${p.kind === 'title' ? shopTitleHTML(p.title, p.titleStyle) : ''}<p>${shopDuration(p)}</p><p>将扣除 <strong>${p.price.toLocaleString(uiLanguage)} 积分</strong>，当前可用 ${pointShop.data.balance.toLocaleString(uiLanguage)} 积分。</p><p class="set-help">${p.kind === 'title' ? uiText('兑换后自动佩戴。限时称号从现在或当前到期时间起顺延。') : p.delivery === 'manual' ? uiText('兑换后进入待发放，可在「我的兑换」查看处理结果。') : uiText('兑换后在「我的兑换」查看领取内容。')}</p>`;
  $('shopBuyConfirm').disabled = pointShop.data.balance < p.price;
  $('shopBuyStatus').textContent = pointShop.data.balance < p.price ? uiText('可用积分不足。') : '';
  $('shopBuyDialog').showModal();
}

async function buyShopProduct(retry = false) {
  if (pointShop.busy) return;
  let pending = shopPending();
  if (!pending) {
    const p = pointShop.buying;
    if (retry || !p) return;
    const id = [...crypto.getRandomValues(new Uint8Array(16))].map(n => n.toString(16).padStart(2, '0')).join('');
    pending = { user: me.name, action: 'buy', id: p.id, revision: p.revision, requestId: id };
    pointShop.pending = pending; store.set('pointShopPending', pending, true);
  }
  pointShop.busy = true;
  $('shopBuyConfirm').disabled = true; $('pointShopRetryBtn').disabled = true;
  $('shopBuyStatus').textContent = uiText('正在兑换…');
  try {
    await shopMutation(pending);
    clearShopPending();
    $('shopBuyDialog').close();
    pointShop.view = 'orders'; pointShop.orderPage = 0;
    $('pointShopStatus').textContent = uiText('兑换成功，可在下方查看详情。');
    toast(uiText('兑换成功'));
  } catch (error) {
    if (error.status >= 400 && error.status < 500) clearShopPending();
    $('shopBuyStatus').textContent = error.message;
    $('pointShopStatus').textContent = error.message + (shopPending() ? uiText('，可核对并重试上次兑换。') : '');
  } finally {
    pointShop.busy = false; $('shopBuyConfirm').disabled = false; $('pointShopRetryBtn').disabled = false;
    renderPointShop();
  }
}

async function loadShopOrders() {
  const request = ++pointShop.request;
  const manage = pointShop.view === 'fulfill';
  const box = $('pointShopContent');
  box.innerHTML = uiMarkup('<p class="set-help">正在加载兑换记录…</p>');
  try {
    const d = await api(`api/shop/orders?page=${pointShop.orderPage}${manage ? '&all=1' + (pointShop.pendingOnly ? '&pending=1' : '') : ''}`);
    if (request !== pointShop.request || pointShop.editing) return;
    box.innerHTML = `${manage ? uiMarkup`<div class="shop-heading"><h3>发放管理</h3><label class="shop-check"><input id="shopPendingOnly" type="checkbox"${pointShop.pendingOnly ? ' checked' : ''}>仅看待发放</label></div>` : uiMarkup('<h3>我的兑换</h3>')}` + (d.orders.length ? d.orders.map(o => uiMarkup`<article class="shop-order"><div class="shop-heading"><h4>${esc(o.product.name)}</h4><span>${{ pending: uiText('待发放'), delivered: uiText('已完成'), refunded: uiText('已退款') }[o.status]}</span></div>
      <p class="set-help">${manage ? esc(o.user) + ' · ' : ''}${shopDate(o.time)} · ${o.product.price.toLocaleString(uiLanguage)} 积分</p>
      ${o.product.kind === 'title' ? `<p>${shopTitleHTML(o.product.title, o.product.titleStyle)} ${o.expires ? uiText('本次兑换有效至 ') + shopDate(o.expires) : uiText('永久拥有')}</p>` : o.product.delivery === 'auto' ? `<div class="shop-delivery">${shopText(o.product.content)}</div>` : '<p class="set-help">' + (o.status === 'pending' ? uiText('等待管理员发放。') : '') + '</p>'}
      ${o.note ? `<div class="shop-delivery">${shopText(o.note)}</div>` : ''}
      ${manage && o.status === 'pending' ? uiMarkup`<form class="shop-fulfill" data-shop-order="${esc(o.id)}" data-shop-user="${esc(o.user)}"><label>发放说明／退款原因<textarea rows="2" maxlength="2000" required placeholder="填写领取方式、发放结果或退款原因"></textarea></label><p class="set-help" role="status" data-shop-order-status></p><div class="set-actions"><button class="btn" type="submit" value="refund">退回积分</button><button class="btn primary" type="submit" value="fulfill">确认已发放</button></div></form>` : ''}</article>`).join('') : uiMarkup('<p class="shop-empty">暂无兑换记录。</p>')) + uiMarkup`<div class="shop-pagination"><button class="btn" type="button" data-shop-page="-1"${pointShop.orderPage === 0 ? ' disabled' : ''}>上一页</button><span>${d.total} 笔 · ${pointShop.orderPage + 1} / ${Math.max(1, Math.ceil(d.total / 30))}</span><button class="btn" type="button" data-shop-page="1"${(pointShop.orderPage + 1) * 30 >= d.total ? ' disabled' : ''}>下一页</button></div>`;
  } catch (error) { if (request === pointShop.request) box.textContent = error.message; }
}

function shopEditorTypes() {
  const title = $('shopKind').value === 'title';
  $('titleStyleFields').hidden = !title;
  $('shopTitleFields').hidden = !title; $('shopCustomFields').hidden = title;
  $('shopTitleText').required = title;
  $('shopContentField').hidden = title || $('shopDelivery').value !== 'auto';
  $('shopContent').required = !title && $('shopDelivery').value === 'auto';
}
function openShopEditor(p = null) {
  ++pointShop.request;
  pointShop.editing = p || {};
  $('pointShopEditor').reset();
  $('pointShopSave').disabled = false;
  pointShop.image = p?.image || '';
  clearShopCrop();
  clearTitleIconCrop(); pointShop.titleIcon = p?.titleStyle?.iconImage || '';
  for (const [id, value] of Object.entries({ shopName: p?.name || '', shopKind: p?.kind || 'title', shopPrice: p?.price || '', shopStock: p?.stock ?? -1, shopDescription: p?.description || '', shopTitleText: p?.title || '', shopDays: p?.days || 0, shopDelivery: p?.delivery || 'auto', shopContent: p?.content || '' })) $(id).value = value;
  $('shopActive').checked = p?.active ?? true;
  $('shopKind').disabled = !!p;
  $('shopEditorStatus').textContent = '';
  $('shopEditorHeading').textContent = p ? uiText('编辑商品') : uiText('上架商品');
  $('pointShopEditor').hidden = false; $('pointShopContent').hidden = true;
  shopEditorTypes(); renderShopImage(); setTitleStyleForm(p?.titleStyle);
  $('shopName').focus();
  $('pointShopStatus').textContent = '';
}
function closeShopEditor() {
  if (pointShop.busy) return;
  pointShop.editing = null; clearShopCrop(); clearTitleIconCrop(); $('pointShopEditor').hidden = true; renderPointShop();
}
function clearShopCrop() {
  ++pointShop.imageRequest;
  pointShop.crop?.image.close?.(); pointShop.crop = null; pointShop.imageLoading = false;
  $('shopImageFile').value = ''; $('shopCropTools').hidden = true; $('shopImageStatus').textContent = '';
}
function renderShopImage() {
  $('shopExistingImage').hidden = !pointShop.image || !!pointShop.crop;
  if (pointShop.image) $('shopExistingImage').src = shopImageURL(pointShop.image);
  else $('shopExistingImage').removeAttribute('src');
  $('shopImageRemove').hidden = !pointShop.image && !pointShop.crop;
  $('shopCropTools').hidden = !pointShop.crop;
}
async function selectShopImage(file) {
  if (!file) return;
  if (!['image/jpeg', 'image/png', 'image/webp'].includes(file.type) || file.size > 20 * 1024 * 1024) { $('shopImageStatus').textContent = uiText('请选择 20 MB 以内的 JPG、PNG 或 WebP 图片。'); return; }
  const request = ++pointShop.imageRequest;
  pointShop.imageLoading = true; $('shopImageStatus').textContent = uiText('正在读取图片…'); $('pointShopSave').disabled = true;
  try {
    // 解码时限制工作图尺寸，裁剪过程不保留超大原始位图。
    const image = await createImageBitmap(file, { resizeWidth: 2048, resizeQuality: 'high' });
    if (request !== pointShop.imageRequest) { image.close(); return; }
    if (image.height > 16384 || image.width < 1 || image.height < 1) { image.close(); throw new Error(uiText('图片比例过于狭长，请换一张图片。')); }
    pointShop.crop?.image.close?.();
    pointShop.crop = { image, zoom: 1, x: 0, y: 0 };
    $('shopCropZoom').value = 1;
    renderShopImage(); drawShopCrop(); $('shopImageStatus').textContent = uiText('拖动图片选择保留区域，保存商品时完成裁剪压缩。');
  } catch (error) { if (request === pointShop.imageRequest) $('shopImageStatus').textContent = uiText('读取图片失败：') + error.message; }
  finally { if (request === pointShop.imageRequest) { pointShop.imageLoading = false; $('pointShopSave').disabled = !!pointShop.iconLoading; } }
}
function drawShopCrop() {
  const c = pointShop.crop; if (!c) return;
  const canvas = $('shopCropCanvas'), size = canvas.width;
  const scale = Math.max(size / c.image.width, size / c.image.height) * c.zoom;
  const w = c.image.width * scale, h = c.image.height * scale;
  c.x = Math.max(-(w - size) / 2, Math.min((w - size) / 2, c.x));
  c.y = Math.max(-(h - size) / 2, Math.min((h - size) / 2, c.y));
  const ctx = canvas.getContext('2d'); ctx.fillStyle = '#fff'; ctx.fillRect(0, 0, size, size);
  ctx.drawImage(c.image, (size - w) / 2 + c.x, (size - h) / 2 + c.y, w, h);
}
async function saveShopProduct(event) {
  event.preventDefault();
  if (pointShop.busy) return;
  if (pointShop.imageLoading || pointShop.iconLoading) return;
  pointShop.busy = true; $('shopEditorFields').disabled = true; $('pointShopSave').disabled = true; $('shopEditCancel').disabled = true;
  $('pointShopStatus').textContent = '';
  $('shopEditorStatus').textContent = uiText('正在保存商品…');
  try {
    if (pointShop.crop) {
      const blob = await new Promise(resolve => $('shopCropCanvas').toBlob(resolve, 'image/jpeg', 0.82));
      if (!blob) throw new Error(uiText('图片裁剪失败，请重新选择'));
      const image = await api('api/shop/image', { method: 'POST', headers: { 'Content-Type': 'image/jpeg' }, body: blob });
      pointShop.image = image.image;
    }
    await saveTitleIcon();
    const p = { titleStyle: $('shopKind').value === 'title' ? readTitleStyleForm() : {}, id: pointShop.editing.id || '', revision: pointShop.editing.revision || 0, name: $('shopName').value, kind: $('shopKind').value, price: Number($('shopPrice').value), stock: Number($('shopStock').value), description: $('shopDescription').value, title: $('shopTitleText').value, days: Number($('shopDays').value), delivery: $('shopDelivery').value, content: $('shopContent').value, active: $('shopActive').checked, image: pointShop.image };
    await shopMutation({ action: 'save', product: p });
    pointShop.editing = null; clearShopCrop(); clearTitleIconCrop(); $('pointShopEditor').hidden = true; pointShop.view = 'manage';
    $('pointShopStatus').textContent = uiText('商品已保存。');
  } catch (error) { $('shopEditorStatus').textContent = error.message + uiText('。当前填写内容已保留，请按提示修正后重试保存。'); }
  finally { pointShop.busy = false; $('shopEditorFields').disabled = false; $('pointShopSave').disabled = false; $('shopEditCancel').disabled = false; renderPointShop(); }
}

function bindPointShop() {
  bindTitleStyles();
  $('pointShopTabs').addEventListener('click', e => {
    const button = e.target.closest('[data-shop-view]'); if (!button || pointShop.busy) return;
    if (pointShop.editing) { $('pointShopStatus').textContent = uiText('请先保存或取消当前商品编辑。'); return; }
    ++pointShop.request; pointShop.view = button.dataset.shopView; pointShop.orderPage = 0; renderPointShop();
  });
  $('pointShopNew').addEventListener('click', () => { if (!pointShop.busy && !pointShop.editing) openShopEditor(); });
  $('pointShopEditor').addEventListener('submit', saveShopProduct);
  $('shopEditCancel').addEventListener('click', closeShopEditor);
  $('shopKind').addEventListener('change', shopEditorTypes); $('shopDelivery').addEventListener('change', shopEditorTypes);
  $('shopImageFile').addEventListener('change', () => selectShopImage($('shopImageFile').files[0]));
  $('shopImageRemove').addEventListener('click', () => { clearShopCrop(); pointShop.image = ''; $('pointShopSave').disabled = !!pointShop.iconLoading; renderShopImage(); });
  $('shopCropZoom').addEventListener('input', () => { if (pointShop.crop) { pointShop.crop.zoom = Number($('shopCropZoom').value); drawShopCrop(); } });
  $('shopCropReset').addEventListener('click', () => { if (pointShop.crop) { Object.assign(pointShop.crop, { zoom: 1, x: 0, y: 0 }); $('shopCropZoom').value = 1; drawShopCrop(); } });
  const canvas = $('shopCropCanvas'); let drag = null;
  canvas.addEventListener('pointerdown', e => { if (!pointShop.crop || pointShop.busy) return; drag = { x: e.clientX, y: e.clientY }; canvas.setPointerCapture(e.pointerId); });
  canvas.addEventListener('pointermove', e => { if (!drag || !pointShop.crop) return; const ratio = canvas.width / canvas.getBoundingClientRect().width; pointShop.crop.x += (e.clientX - drag.x) * ratio; pointShop.crop.y += (e.clientY - drag.y) * ratio; drag = { x: e.clientX, y: e.clientY }; drawShopCrop(); });
  for (const type of ['pointerup', 'pointercancel', 'lostpointercapture']) canvas.addEventListener(type, () => { drag = null; });
  canvas.addEventListener('keydown', e => { if (!pointShop.crop || pointShop.busy) return; const move = { ArrowLeft: [-10, 0], ArrowRight: [10, 0], ArrowUp: [0, -10], ArrowDown: [0, 10] }[e.key]; if (move) { e.preventDefault(); pointShop.crop.x += move[0]; pointShop.crop.y += move[1]; drawShopCrop(); } });
  $('shopBuyCancel').addEventListener('click', () => { if (!pointShop.busy) $('shopBuyDialog').close(); });
  $('shopBuyDialog').addEventListener('cancel', e => { if (pointShop.busy) e.preventDefault(); });
  $('shopBuyConfirm').addEventListener('click', () => buyShopProduct());
  $('pointShopRetryBtn').addEventListener('click', () => buyShopProduct(true));
  $('pointShopContent').addEventListener('click', async e => {
    if (pointShop.busy) return;
    const buy = e.target.closest('[data-shop-buy]'), edit = e.target.closest('[data-shop-edit]'), equip = e.target.closest('[data-shop-equip]'), page = e.target.closest('[data-shop-page]');
    if (buy) { const p = pointShop.data.products.find(p => p.id === buy.dataset.shopBuy); if (p) openShopPurchase(p); }
    if (edit) openShopEditor(pointShop.data.products.find(p => p.id === edit.dataset.shopEdit));
    if (page) { pointShop.orderPage += Number(page.dataset.shopPage); loadShopOrders(); }
    if (equip) {
      pointShop.busy = true; equip.disabled = true;
      try { await shopMutation({ action: 'equip', id: equip.dataset.shopEquip }); }
      catch (error) { $('pointShopStatus').textContent = error.message; }
      finally { pointShop.busy = false; renderPointShop(); }
    }
  });
  $('pointShopContent').addEventListener('change', e => { if (e.target.id === 'shopPendingOnly') { pointShop.pendingOnly = e.target.checked; pointShop.orderPage = 0; loadShopOrders(); } });
  $('pointShopContent').addEventListener('submit', async e => {
    const form = e.target.closest('[data-shop-order]'); if (!form) return;
    e.preventDefault(); if (pointShop.busy) return;
    pointShop.busy = true; form.querySelectorAll('button').forEach(b => { b.disabled = true; });
    let done = false;
    try { await shopMutation({ action: e.submitter?.value || 'fulfill', id: form.dataset.shopOrder, user: form.dataset.shopUser, note: form.querySelector('textarea').value }); $('pointShopStatus').textContent = uiText('兑换记录已处理。'); done = true; }
    catch (error) { form.querySelector('[data-shop-order-status]').textContent = error.message; }
    finally { pointShop.busy = false; if (done) renderPointShop(); else form.querySelectorAll('button').forEach(b => { b.disabled = false; }); }
  });
}
