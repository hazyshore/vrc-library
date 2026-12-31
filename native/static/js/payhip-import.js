'use strict';

// 不把保存的网页挂载到文档。只取公开商品字段，不发送原文、脚本或表单。
async function payhipSavedPage(file) {
  if (file.size > 48 * 1024 * 1024) throw new Error(uiText('网页超过 48 MB，请另存为「仅 HTML」并单独选封面。'));
  const raw = await file.text();
  const template = document.createElement('template');
  template.innerHTML = libraryPageHTML(raw);
  const root = template.content;
  if (root.querySelector('#cf-error-details,#challenge-form,#challenge-running') ||
      /^(just a moment|attention required|verify you are human|access denied|403 forbidden|404|checking your browser)/i.test(root.querySelector('title')?.textContent.trim() || '')) {
    throw new Error(uiText('保存的是验证页或错误页。请在看到商品内容后重新保存。'));
  }
  for (const node of root.querySelectorAll('style,iframe,form,button,input,textarea,object,svg,noscript,[hidden],script:not([type="application/ld+json"])')) node.remove();
  return { root, raw };
}

function payhipPublicImage(raw) {
  const u = savedProductURL(raw);
  return u && /(^|\.)payhip\.com$/.test(u.hostname) && u.pathname.length < 2048 ? u.origin + u.pathname : '';
}

// 单文件网页只提取与封面地址对应的图片，不取头像或任意第一张图。
function payhipSavedCover(raw, urls) {
  const header = raw.slice(0, 8192).split(/\r?\n\r?\n/, 1)[0];
  const boundary = header.match(/boundary\s*=\s*"?([^"\s;]+)/i)?.[1];
  if (!boundary || !/^Content-Type:\s*multipart\/related/im.test(header)) return '';
  for (const part of raw.split('--' + boundary)) {
    const split = part.search(/\r?\n\r?\n/);
    if (split < 0 || split > 16384) continue;
    const fields = part.slice(0, split);
    const type = fields.match(/^Content-Type:\s*(image\/(?:jpeg|png|gif|webp))\b/im)?.[1];
    const location = fields.match(/^Content-Location:\s*(.+)$/im)?.[1]?.trim();
    const cid = fields.match(/^Content-ID:\s*<([^>]+)>/im)?.[1];
    if (!type || !/^Content-Transfer-Encoding:\s*base64/im.test(fields)) continue;
    if (!(location && urls.includes(location)) && !(cid && urls.includes('cid:' + cid))) continue;
    const bytes = part.slice(split).replace(/\s/g, '');
    if (bytes.length <= 2800000 && /^[A-Za-z0-9+/]+=*$/.test(bytes)) return 'data:' + type + ';base64,' + bytes;
  }
  return '';
}

function payhipPageCard({ root, raw }, ref) {
  const text = selector => root.querySelector(selector)?.textContent.trim() || '';
  const meta = key => root.querySelector('meta[property="' + key + '"],meta[name="' + key + '"]')?.content?.trim() || '';
  const target = new URL(ref);
  const original = raw.slice(0, 8192).match(/^Snapshot-Content-Location:\s*(.+)$/im)?.[1] ||
    raw.slice(0, 1024).match(/saved from url=\(\d+\)(https:\/\/\S+?)\s*-->/i)?.[1];
  const address = savedProductURL(original || meta('og:url') || root.querySelector('link[rel=canonical]')?.getAttribute('href'));
  if (address && (address.hostname.replace(/^www\./, '') !== target.hostname.replace(/^www\./, '') ||
      address.pathname.replace(/\/$/, '') !== target.pathname)) {
    throw new Error(uiText('此网页与当前关联的店铺或商品编号不一致，请核对后再选择。'));
  }
  const intro = root.querySelector('.product-description') || root.querySelector('.product-description-wrapper,.product-description-content,.product-description-container');
  if (intro) {
    for (const node of intro.querySelectorAll('script')) node.remove();
    for (const node of intro.querySelectorAll('p,div,li,h1,h2,h3,h4,br')) node.after('\n');
  }
  const card = {
    name: meta('og:title') || text('.product-title,h1.product-name,h1') || text('title'),
    shop: text('.store-title,.store-name,.seller-name,.logo-link') || meta('author') || meta('og:site_name'),
    price: [meta('product:price:currency'), meta('product:price:amount')].join(' ').trim() || text('.product-price,.product-price-value,.price'),
    desc: intro?.textContent.trim().replace(/\n{3,}/g, '\n\n') || meta('og:description') || meta('description')
  };
  const img = root.querySelector('.product-gallery img,.product-image img,.product-images img,.product-image-wrapper img');
  const urls = [meta('og:image'), img?.getAttribute('data-src'), img?.getAttribute('src')].filter(Boolean);
  for (const script of root.querySelectorAll('script[type="application/ld+json"]')) {
    let data;
    try { data = JSON.parse(script.textContent); } catch { continue; }
    for (const p of [].concat(data?.['@graph'] || data)) {
      if (p?.['@type'] !== 'Product') continue;
      const offer = [].concat(p.offers || [])[0];
      if (typeof p.name === 'string') card.name = p.name;
      card.shop = offer?.seller?.name || p.brand?.name || card.shop;
      if (offer?.price != null) card.price = [offer.priceCurrency, offer.price].join(' ').trim();
      if (!intro && typeof p.description === 'string') card.desc = p.description;
      for (const image of [].concat(p.image || [])) urls.push(image?.url || image);
    }
  }
  if (!card.name || !(card.desc || card.price || urls.length)) throw new Error(uiText('没读到完整商品资料。请选公开商品页，或手动填写。'));
  card.thumb = urls.map(payhipPublicImage).find(Boolean) || '';
  card.cover = payhipSavedCover(raw, urls);
  return card;
}

function payhipDirectoryCards(root) {
  const cards = new Map();
  for (const link of root.querySelectorAll('a[href*="/b/"]')) {
    if (link.closest('nav,header,footer,aside')) continue;
    const href = link.getAttribute('href');
    const u = savedProductURL(href.startsWith('/b/') ? 'https://payhip.com' + href : href);
    if (!u || !/^\/b\/[\w-]{1,100}\/?$/.test(u.pathname)) continue;
    const url = u.origin + u.pathname.replace(/\/$/, '') + (u.searchParams.get('layout') === 'mp' ? '?layout=mp' : '');
    const box = link.closest('.product-card-wrapper,.grid-item,.product-card,.product-wrapper,article') || link;
    const img = box.querySelector('img');
    const text = selector => box.querySelector(selector)?.textContent.trim() || '';
    const name = text('.product-name,.product-title,h2,h3,h4,.title') || img?.alt || link.textContent.trim();
    if (!name || cards.has(url)) continue;
    cards.set(url, { url, name: name.slice(0, 240), price: text('.product-price,.price').slice(0, 80),
      shop: text('.store-name,.seller-name').slice(0, 150), thumb: payhipPublicImage(img?.dataset.src || img?.getAttribute('src')) });
    if (cards.size >= 60) break;
  }
  return [...cards.values()];
}

function openPayhipImport(item, source) {
  const dialog = $('payhipImport');
  const form = $('payhipImportForm');
  const save = $('payhipImportSave');
  const status = $('payhipImportStatus');
  const preview = $('payhipCoverPreview');
  const fields = { name: $('payhipImportName'), shop: $('payhipImportShop'), price: $('payhipImportPrice'), desc: $('payhipImportDesc') };
  const fill = card => {
    for (const [key, field] of Object.entries(fields)) field.value = String(card[key] || '').slice(0, field.maxLength);
  };
  let thumb = source.thumb || '';
  let cover = '';
  const showCover = data => {
    cover = data;
    preview.hidden = !cover;
    if (cover) preview.src = cover;
    else preview.removeAttribute('src');
  };
  form.reset();
  fill({ name: source.name === source.url ? '' : source.name, shop: source.shop, price: source.details?.price, desc: source.details?.desc });
  showCover('');
  status.textContent = uiText('网页仅在本机解析，核对后再保存。');
  $('payhipImportLink').href = source.url;
  const busy = on => {
    for (const control of form.elements) control.disabled = on;
  };
  dialog.onkeydown = e => e.stopPropagation();
  dialog.oncancel = e => { if (save.disabled) e.preventDefault(); };
  $('payhipImportCancel').onclick = () => dialog.close();
  $('payhipChoosePage').onclick = () => $('payhipPageFile').click();
  $('payhipChooseCover').onclick = () => $('payhipCoverFile').click();
  $('payhipPageFile').onchange = async e => {
    const file = e.target.files[0];
    e.target.value = '';
    if (!file) return;
    busy(true);
    try {
      const card = payhipPageCard(await payhipSavedPage(file), source.url);
      fill(card);
      thumb = card.thumb;
      showCover(card.cover);
      status.textContent = cover ? uiText('已从网页提取封面和商品资料，请核对。') : uiText('已提取商品资料。网页未包含可用的封面文件，可另选一张图片。');
    } catch (error) { status.textContent = error.message; }
    finally { busy(false); }
  };
  $('payhipCoverFile').onchange = e => {
    const file = e.target.files[0];
    e.target.value = '';
    if (!file) return;
    if (file.size > 2 * 1024 * 1024 || !/^image\/(png|jpeg|gif|webp)$/.test(file.type)) {
      status.textContent = uiText('请选择不超过 2 MB 的 PNG、JPEG、WebP 或 GIF 封面。');
      return;
    }
    busy(true);
    const reader = new FileReader();
    reader.onload = () => { showCover(reader.result); status.textContent = uiText('已选择封面，保存后可离线查看。'); };
    reader.onerror = () => { status.textContent = uiText('无法读取封面。'); };
    reader.onloadend = () => busy(false);
    reader.readAsDataURL(file);
  };
  form.onsubmit = async e => {
    e.preventDefault();
    if (save.disabled) return;
    const card = { url: source.url, thumb };
    for (const [key, field] of Object.entries(fields)) card[key] = field.value.trim();
    busy(true);
    try {
      await sourcePost('api/source-direct?import=payhip', { id: item.id, url: source.url, action: 'import-payhip', card, cover: cover.split(',')[1] });
      productReads.delete(productKey(item, source));
      dialog.close();
      if (state.detail?.id === item.id && !$('detail').hidden) {
        detailProduct.localIntro = false;
        state.imageIndex = 0;
        await openDetail(state.detail, 1);
      }
      softReload();
      toast(uiText('已保存 Payhip 商品资料'));
    } catch (error) { status.textContent = error.message; }
    finally { busy(false); }
  };
  dialog.showModal();
}

function bindPayhipImport() {
  $('payhipCatalogImport').onclick = () => $('payhipCatalogFile').click();
  $('payhipCatalogFile').onchange = async e => {
    const file = e.target.files[0];
    e.target.value = '';
    if (!file) return;
    const seq = catalog.seq;
    try {
      const { root } = await payhipSavedPage(file);
      if (seq !== catalog.seq || catalog.platform !== 'payhip' || $('storeCatalogDialog').hidden) return;
      const cards = payhipDirectoryCards(root);
      if (!cards.length) throw new Error(uiText('请在 Payhip 目录显示商品后按 Ctrl+S 保存网页。'));
      $('catalogQuery').value = '';
      await searchCatalog(1, false, cards);
    } catch (error) { toast(error.message); }
  };
}
