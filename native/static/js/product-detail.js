'use strict';

// 商店图片仅用于展示，不能成为删除、移动或改名操作的本地文件。
const detailProduct = { itemId: '', active: null, data: null, localIntro: false };
const productReads = new Map();

function resetDetailProduct() {
  Object.assign(detailProduct, { itemId: '', active: null, data: null, localIntro: false });
}

function productKey(item, source) {
  return item.id + '/' + source.id;
}

function localPreviewCount(item) {
  return item.images?.length || (item.packagePreview ? 1 : 0);
}

function productShots(item) {
  const source = detailProduct.active;
  if (detailProduct.itemId !== item?.id || !source || !can('booth') || isGuestUser()) return [];
  const shots = source.details?.images || [];
  if (!shots.length) return source.thumb || source.preview ? [productPreviewURL({ id: item.id, source })] : [];
  return shots.map((_, image) => 'api/source-image?' + new URLSearchParams({
    id: item.id, candidate: source.id, image, v: source.details.fetched || 0, saved: detailProduct.data?.productArchive?.version || '',
  }));
}

function fallbackProductImage(img, index) {
  const source = detailProduct.active;
  const raw = source?.details?.images?.[index] || (index === 0 && source?.thumb);
  if (!raw) return false;
  try {
    const url = new URL(raw);
    if (url.protocol !== 'https:' || url.port || url.username || url.password || !/(^|\.)(gumroad\.com|gumroadusercontent\.com|jinxxy-cdn\.com|payhip\.com|itch\.zone)$/.test(url.hostname)) return false;
    if (img.src === url.href) return false;
    img.referrerPolicy = 'no-referrer';
    img.src = url.href;
    return true;
  } catch { return false; }
}

function productIntros(data) {
  const c = detailProduct.active;
  const intros = data.intros || [];
  if (!c) return intros;
  const content = c.details?.body?.nodes?.length || c.details?.desc;
  const local = intros.filter(b => Object.hasOwn(INTRO_SOURCE, b.source));
  const tabs = $('introTabs');
  if (local.length && content) {
    tabs.hidden = false;
    tabs.innerHTML = [sourcePlatform(c.platform), uiText('本地说明')].map((name, i) =>
      `<button type="button" data-intro-view="${i}" aria-pressed="${Boolean(i) === detailProduct.localIntro}">${esc(name)}</button>`).join('');
  }
  if (local.length && (detailProduct.localIntro || !content)) return local;
  return content ? [{ source: c.platform, url: c.url, text: c.details.desc, body: c.details.body }] : [];
}

// 刚绑定时扩展可能还在连接。仅在这件商品仍显示时补试一次。
function productReadFailed(item, source, message) {
  const key = productKey(item, source);
  const read = { at: Date.now(), error: message };
  productReads.set(key, read);
  setTimeout(() => {
    if (productReads.get(key) !== read || $('detail').hidden || state.detail?.id !== item.id ||
        detailProduct.active?.id !== source.id || detailProduct.active.details?.fetched || !can('booth') || isGuestUser()) return;
    refreshDetailProduct(state.detail, detailProduct.active, true);
    renderProductSources(state.detail, detailProduct.data);
  }, 16000);
}

function renderProductSources(item, data) {
  if (detailProduct.itemId !== item.id) resetDetailProduct();
  detailProduct.itemId = item.id;
  detailProduct.data = data;
  const box = $('productSources');
  const source = item.source?.platform === 'booth' ? null : item.source;
  if (detailProduct.active?.id !== source?.id) detailProduct.localIntro = false;
  detailProduct.active = source || null;
  box.hidden = !source;
  $('detailPanel').classList.toggle('with-product', Boolean(source));
  if (!source) { box.replaceChildren(); return; }
  const canEdit = can('booth') && !isGuestUser();
  const name = sourcePlatform(source.platform);
  const d = source.details;
  const key = productKey(item, source);
  if (d?.fetched && productReads.get(key)?.at < d.fetched * 1000) productReads.delete(key);
  const read = productReads.get(key);
  const missing = !d?.fetched || !d.bodyVersion;
  const supported = ['gumroad', 'jinxxy', 'payhip', 'itch.io'].includes(source.platform);
  const auto = canEdit && data && data.boothEnabled !== false && supported && missing && !read?.busy && (!read || Date.now() - read.at > 15000);
  const loading = !data || read?.busy || auto;
  const shots = productShots(item);
  const label = source.name && source.name !== source.url ? source.name : source.url.replace(/^https:\/\//, '');
  const offline = source.platform === 'payhip' && canEdit && !loading && (!d || read?.error);
  const message = offline
    ? (read?.error || uiText('暂未读到商品资料。')) + uiText(' 可在原站按 Ctrl+S 保存商品页，再点「导入网页」。')
    : loading ? uiText('正在读取商品资料…') : read?.error || (!d ? uiText('已关联链接，暂未读到商品资料。可重试，或在原站用浏览器扩展补全。') : '');
  const saved = data?.productArchive;
  const shop = source.shop && source.shop.toLowerCase() !== name.toLowerCase() ? source.shop : '';
  box.innerHTML = uiMarkup`<div class="product-source-body">
    <div class="product-source-top">
      <span class="product-store" data-store-name="${esc(source.platform)}">${esc(name)}</span>
      ${d?.price ? `<strong>${esc(d.price)}</strong>` : ''}
    </div>
    <a class="product-source-name" href="${esc(source.url)}" target="_blank" rel="noopener noreferrer">${esc(label)}</a>
    ${shop || shots.length || d?.fetched ? `<div class="product-source-meta">
      ${shop ? `<b>${esc(shop)}</b>` : ''}
      ${shots.length ? uiMarkup`<button class="text-btn" type="button" data-product-gallery>商品图 ${shots.length} 张</button>` : ''}
      ${saved ? uiMarkup`<span title="${esc(saved.path)}">离线图片 ${saved.images}/${saved.total}</span>` : ''}
      ${d?.fetched ? `<span title="${esc(new Date(d.fetched * 1000).toLocaleString(uiLanguage))}">${Date.now() / 1000 - d.fetched < 60 ? uiText('刚刚') : timeAgo(d.fetched)}${d.imported ? uiText('本地导入') : d.viaBrowser ? uiText('由扩展补全') : uiText('更新')}</span>` : ''}
    </div>` : ''}
    ${message ? `<p role="status" class="product-source-message${loading ? '' : ' failed'}">${esc(message)}</p>` : ''}
    <div class="product-source-actions">
      <a class="btn primary" target="_blank" rel="noopener noreferrer" href="${esc(source.url)}">${ICON.open}打开原站</a>
      ${canEdit ? uiMarkup`<button class="btn" type="button" data-product-refresh ${loading ? 'disabled' : ''}>${REFRESH_ICON}${d ? uiText('刷新资料') : uiText('重新读取')}</button>
      ${source.platform === 'payhip' ? uiMarkup('<button class="btn" type="button" data-payhip-import>导入网页</button>') : ''}
      <button type="button" class="text-btn" data-product-unlink>解除</button>` : ''}
    </div></div>`;
  if (auto) refreshDetailProduct(item, source, true);
}

async function refreshDetailProduct(item, c, automatic = false) {
  const key = productKey(item, c);
  if (productReads.get(key)?.busy) return;
  const read = { busy: true, at: Date.now() };
  productReads.set(key, read);
  if (!automatic) renderProductSources(item, detailProduct.data);
  try {
    const result = await sourcePost('api/source-direct', { id: item.id, url: c.url, action: 'refresh' });
    if (!automatic) toast(result.source?.details?.gone ? uiText('商品页已下架，已保留原资料') : uiText('已刷新 ') + sourcePlatform(c.platform) + uiText(' 商品资料'));
    read.busy = false;
    if (state.detail?.id === item.id && !$('detail').hidden) await openDetail(state.detail, 1);
    softReload();
  } catch (error) {
    read.at = Date.now();
    read.error = error.message + (c.details ? uiText(' 已保留上次资料。') : '');
  } finally {
    read.busy = false;
    if (state.detail?.id === item.id && detailProduct.active?.id === c.id) renderProductSources(state.detail, detailProduct.data);
  }
}

function bindProductDetail() {
  $('introTabs').addEventListener('click', event => {
    const tab = event.target.closest('[data-intro-view]');
    if (!tab || !state.detail) return;
    detailProduct.localIntro = tab.dataset.introView === '1';
    renderIntro(state.detail, detailProduct.data);
  });
  $('productSources').addEventListener('click', async event => {
    const item = state.detail;
    const source = detailProduct.active;
    const button = event.target.closest('button');
    if (!button || !item || !source) return;
    if (button.hasAttribute('data-product-gallery')) {
      showImage(localPreviewCount(item));
      $('stageImg').closest('.stage').scrollIntoView({ block: 'nearest' });
    } else if (button.hasAttribute('data-product-refresh')) {
      await refreshDetailProduct(item, source);
    } else if (button.hasAttribute('data-payhip-import')) {
      openPayhipImport(item, source);
    } else if (button.hasAttribute('data-product-unlink')) {
      if (!confirm(uiText('解除「') + (source.name || source.url) + uiText('」的商品关联？本地素材文件会保留。'))) return;
      button.disabled = true;
      try {
        await sourcePost('api/source-review', { id: item.id, action: 'unconfirm', expected: source.id });
        productReads.delete(productKey(item, source));
        if (state.detail?.id === item.id) {
          state.imageIndex = 0;
          await openDetail(state.detail, 1);
        }
        softReload();
        toast(uiText('已解除商品关联'));
      } catch (error) { toast(error.message); }
      finally { button.disabled = false; }
    }
  });
}
