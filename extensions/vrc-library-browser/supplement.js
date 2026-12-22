import { account, api, product } from './common.js';

// 手动与自动补全共用公开商品字段，购买记录与页面状态留在原站。
function readPublicProduct(platform) {
  const invalid = /^(just a moment|attention required!|verify you are human|access denied|error 403|sorry, you have been blocked|page not found|product not found|404\b)/i;
  if (invalid.test(document.title.trim())
      || document.querySelector('#cf-error-details,#challenge-running,#challenge-form,#cf-challenge-running')) return { blocked: true };
  const meta = key => document.querySelector('meta[property="' + key + '"],meta[name="' + key + '"]')?.content?.trim() || '';
  const text = selector => document.querySelector(selector)?.innerText?.trim() || '';
  const card = {
    name: meta('og:title') || text('h1'), shop: meta('author') || text('.store-name,.game_author,.seller-name'),
    price: [meta('product:price:currency'), meta('product:price:amount')].filter(Boolean).join(' '),
    desc: text('.formatted_description,.product-description,.product-description-wrapper') || meta('og:description') || meta('description'),
    images: []
  };
  function image(src) {
    if (typeof src !== 'string' || !src || card.images.length >= 12) return;
    try {
      const u = new URL(src, location.href);
      if (u.protocol !== 'https:' || !/(^|\.)(gumroad\.com|gumroadusercontent\.com|jinxxy-cdn\.com|payhip\.com|itch\.zone)$/.test(u.hostname)) return;
      u.search = u.hash = '';
      if (u.href.length < 2048 && !card.images.includes(u.href)) card.images.push(u.href);
    } catch {}
  }
  // 仅复制商品介绍里的内容与排版，排除账户、表单和页面脚本。服务端再按允许的结构解析。
  function description(markup) {
    if (!markup || markup.length > 256 * 1024) return;
    const template = document.createElement('template');
    template.innerHTML = markup;
    const root = template.content;
    for (const n of root.querySelectorAll('script,style,noscript,template,iframe,svg,form,button,textarea,input,embed,object,video,audio,[hidden]')) n.remove();
    for (const n of root.querySelectorAll('*')) {
      const align = n.style?.textAlign;
      const size = n.style?.fontSize;
      const href = n.getAttribute('href');
      const src = n.getAttribute('src') || n.getAttribute('data-src');
      const alt = n.getAttribute('alt');
      const video = n.getAttribute('data-url');
      const title = n.getAttribute('data-title');
      for (const attribute of [...n.attributes]) n.removeAttribute(attribute.name);
      if (size && /^[\d.]+(px|pt|em|rem|%)$/.test(size)) n.style.fontSize = size;
      if (['left','right','center','justify'].includes(align)) n.style.textAlign = align;
      if (n.tagName === 'A' && /^https?:\/\//i.test(href || '')) n.setAttribute('href', href);
      if (n.tagName === 'IMG' && src) {
        try {
          const u = new URL(src, location.href);
          if (u.protocol === 'https:' && !u.username && !u.password && /(^|\.)(gumroad\.com|gumroadusercontent\.com|jinxxy-cdn\.com|payhip\.com|itch\.zone)$/.test(u.hostname)) {
            n.setAttribute('src', u.origin + u.pathname);
            if (alt) n.setAttribute('alt', alt.slice(0, 160));
          }
        } catch {}
      }
      if (n.tagName === 'DIV' && /^https:\/\/(www\.)?(youtube\.com|youtu\.be)\//.test(video || '')) {
        n.setAttribute('data-url', video);
        if (title) n.setAttribute('data-title', title.slice(0, 150));
      }
    }
    const clean = template.innerHTML;
    if (new TextEncoder().encode(clean).length < 112 * 1024) card.bodyHTML = clean;
    for (const n of root.querySelectorAll('p,div,li,h1,h2,h3,h4,br')) n.after('\n');
    card.desc = root.textContent.trim().replace(/\n{3,}/g, '\n\n') || card.desc;
  }
  image(meta('og:image'));
  if (platform === 'payhip') {
    card.name = text('.product-name,.product-title') || card.name || text('h1');
    card.price ||= text('.product-price,.product-price-value,.product-price-wrapper .price,.price');
    card.shop ||= text('.store-title,.store-name,.store-header .logo,.logo-link') || meta('og:site_name');
  }
  if (location.hostname.endsWith('.itch.io')) card.shop ||= text('.game_info_panel_widget [href*=".itch.io"]');
  if (location.hostname === 'jinxxy.com') card.shop ||= text('.creator-name') || location.pathname.split('/')[1];
  for (const node of document.querySelectorAll('script[type="application/ld+json"]')) {
    try {
      const data = JSON.parse(node.textContent);
      for (const p of data['@graph'] || (Array.isArray(data) ? data : [data])) {
        if (p?.['@type'] !== 'Product') continue;
        card.name = p.name || card.name;
        const offer = Array.isArray(p.offers) ? p.offers[0] : p.offers;
        card.shop = offer?.seller?.name || p.brand?.name || card.shop;
        if (offer?.price != null) card.price = [offer.priceCurrency, offer.price].filter(v => v != null).join(' ');
        if (typeof p.description === 'string' && p.description.length > card.desc.length) card.desc = p.description;
        for (const src of [].concat(p.image || [])) image(src?.url || src);
      }
    } catch {}
  }
  const publicDescription = document.querySelector('.formatted_description,.product-description,.product-description-wrapper');
  if (publicDescription) description(publicDescription.innerHTML);
  if (location.hostname.endsWith('.gumroad.com') || location.hostname === 'gumroad.com') {
    for (const node of document.querySelectorAll('[data-page]')) {
      try {
        const p = JSON.parse(node.tagName === 'SCRIPT' ? node.textContent : node.getAttribute('data-page')).props?.product;
        if (!p) continue;
        card.name = p.name || card.name;
        card.shop = p.seller?.name || card.shop;
        for (const cover of p.covers || []) if (cover.type === 'image') image(cover.url);
        if (p.currency_code && Number.isInteger(p.price_cents)) {
          const currency = p.currency_code.toUpperCase();
          const price = ['JPY', 'KRW', 'VND', 'CLP'].includes(currency) ? p.price_cents : (p.price_cents / 100).toFixed(2);
          card.price = currency + ' ' + price + (p.pwyw ? '+' : '');
        }
        description(p.description_html);
      } catch {}
    }
  }
  for (const node of document.querySelectorAll('.product-gallery img,.product-image img,.product-images img,.product-image-wrapper img,a.screenshot')) image(node.dataset.src || node.currentSrc || node.src || node.href);
  for (const key of ['name', 'shop', 'price', 'desc']) card[key] = String(card[key] || '').slice(0, key === 'desc' ? 24000 : 450);
  if (invalid.test(card.name)) return { blocked: true };
  const marker = new URLSearchParams(location.search).get('layout') === 'mp' ? '?layout=mp' : '';
  return { url: location.origin + location.pathname + marker, card };
}

export async function readProductTab(tabId, source) {
  const [page] = await chrome.scripting.executeScript({ target: { tabId }, func: readPublicProduct, args: [source.platform] });
  if (page?.result?.blocked) throw new Error('商品页不存在或需要验证，请在原站核对');
  if (product(page?.result?.url)?.url !== source.url) throw new Error('商品页发生了变化，请重新打开扩展');
  const card = page.result.card;
  if (!card.name || (!card.desc && !card.price && !card.images.length && !card.bodyHTML)) return null;
  return card;
}

export async function supplement(base, me, tabId, source, itemId) {
  const card = await readProductTab(tabId, source);
  if (!card) throw new Error('页面里没有读到商品资料，请等待商品加载后再试。');
  await account(base, me.name);
  await api(base, 'source-direct', { body: { id: itemId, action: 'supplement', url: source.url, card } });
}
