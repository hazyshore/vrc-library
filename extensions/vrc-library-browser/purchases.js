import { product } from './common.js';

export const wait = ms => new Promise(resolve => setTimeout(resolve, ms));

function parseURL(value, origin) {
  if (typeof value !== 'string' || !value) return null;
  try {
    const url = new URL(value, origin);
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port) return url;
  } catch {}
  return null;
}

function toDOM(html) {
  const template = document.createElement('template');
  template.innerHTML = html;
  return template.content;
}

async function shopPage(url, signal) {
  const res = await fetch(url, { credentials: 'include', cache: 'no-store', signal: AbortSignal.any([signal, AbortSignal.timeout(30000)]) });
  const landing = new URL(res.url);
  if (!res.ok || landing.hostname !== url.hostname || /\/(login|sign_in|auth)(\/|$)/.test(landing.pathname)) {
    throw new Error('请在原站登录或完成页面验证，然后重新读取。');
  }
  const dom = toDOM(await res.text());
  if (dom.querySelector('#challenge-form, #challenge-running, form input[type=password]')) {
    throw new Error('商店需要登录或验证，请先在原站完成。');
  }
  return dom;
}

function pageProps(root) {
  for (const node of root.querySelectorAll('[data-page]')) {
    const raw = node.matches('script[type="application/json"]') ? node.textContent : node.getAttribute('data-page');
    try {
      const data = JSON.parse(raw);
      if (data?.props) return data.props;
    } catch { /* 同一页可能还有其他 data-page 属性。 */ }
  }
  throw new Error('未读到 Gumroad 购买信息，请登录后重新打开购买库。');
}

export function gumroadProduct(p, purchase = {}) {
  const name = p.name || purchase.product_name;
  for (const raw of [purchase.product_long_url, p.long_url, p.url]) {
    const item = product(raw, name);
    if (item?.platform === 'gumroad') return item;
  }
  const code = purchase.product_permalink || p.custom_permalink || p.permalink || p.unique_permalink;
  if (typeof code !== 'string' || !/^[\w-]+$/.test(code)) return null;
  const host = parseURL(p.creator?.profile_url)?.hostname || '';
  const creator = /^[\w-]+\.gumroad\.com$/.test(host) ? host : 'gumroad.com';
  return product('https://' + creator + '/l/' + code, name);
}

function purchasePage(raw) {
  const url = parseURL(raw, 'https://gumroad.com');
  if (!url || !['gumroad.com', 'app.gumroad.com'].includes(url.hostname) || !/^\/d\/[\w=-]+\/?$/.test(url.pathname)) return null;
  return new URL(url.pathname, 'https://gumroad.com');
}

export function gumroadFiles(props, items = props.content?.content_items, dirs = []) {
  const files = [];
  if (!Array.isArray(items) || dirs.length > 12 || !/^[\w=-]{1,256}$/.test(props.token || '')) return files;
  for (const file of items) {
    if (file.type === 'folder') {
      const folder = String(file.name || 'Folder').replace(/[\\/:*?"<>|\x00-\x1f]/g, '_').replace(/^[.#@]+|[. ]+$/g, '').slice(0, 70) || 'Folder';
      files.push(...gumroadFiles(props, file.children || [], [...dirs, folder]));
    } else if (file.type === 'file' && file.download_url && file.id && Number.isSafeInteger(file.file_size) && file.file_size > 0) {
      let name = String(file.file_name || '').trim();
      const ext = String(file.extension || '').replace(/^\./, '').toLowerCase();
      if (ext && !name.toLowerCase().endsWith('.' + ext)) name += '.' + ext;
      if (!name || /[/\\:*?"<>|\x00-\x1f]/.test(name) || !/\.(zip|7z|rar|unitypackage|vrca|vrcw|tar|tgz|gz|xz|pdf|png|webp|jpe?g|txt)$/i.test(name)) continue;
      files.push({ id: String(file.id), name, size: file.file_size, dir: dirs.join('/'), token: props.token });
    }
  }
  return files;
}

async function gumroadDetail(page, signal) {
  if (!page) throw new Error('购买记录没有可用的文件页，请在 Gumroad 核对。');
  const props = pageProps(await shopPage(page, signal));
  return { purchase: props.purchase, files: gumroadFiles(props) };
}

export async function loadFiles(item, signal) {
  if (!item.files) {
    const detail = await gumroadDetail(item.page, signal);
    item.files = detail.files;
  }
  return item.files;
}

async function* gumroad(signal, progress, quick) {
  const seen = new Set();
  for (const archived of quick ? [false] : [false, true]) {
    for (let page = 1; page <= 500; page++) {
      progress((archived ? '归档购买' : '购买库') + ' · 第 ' + page + ' 页');
      const url = new URL('https://gumroad.com/library');
      url.search = new URLSearchParams({ page, sort: 'purchase_date', show_archived_only: archived });
      const props = pageProps(await shopPage(url, signal));
      if (!Array.isArray(props.results)) throw new Error('请确认 Gumroad 已登录，购买库页面结构可能有变化。');
      for (const row of props.results) {
        const p = row.product, order = row.purchase;
        if (!p || !order || seen.has(order.id)) continue;
        if (order.id) seen.add(order.id);
        const pageURL = purchasePage(order.download_url);
        let card = gumroadProduct(p);
        let detail;
        if (!card && pageURL) {
          progress('核对商品链接 · ' + (p.name || 'Gumroad'));
          await wait(600);
          try {
            detail = await gumroadDetail(pageURL, signal);
            card = gumroadProduct(p, detail.purchase);
          } catch (error) { if (signal.aborted) throw error; }
        }
        if (!card) { yield null; continue; }
        yield { ...card, page: pageURL, files: detail?.files, variant: order.variants || '', shop: p.creator?.name || '' };
      }
      if ((quick && page >= 2) || page >= (props.pagination?.pages || 1)) break;
      if (page === 500) throw new Error('购买库页数过多，已保留前 500 页。');
      await wait(600);
    }
  }
}

export function readCards(platform, root, pageURL) {
  const rows = new Map();
  function add(raw, name) {
    const link = parseURL(raw, pageURL);
    const card = link && product(link.href, name);
    if (card?.platform === platform && !rows.has(card.url)) rows.set(card.url, card);
  }
  if (platform === 'payhip') {
    for (const a of root.querySelectorAll('a[href*="/b-account/"]')) {
      if (a.closest('header,footer,nav,aside')) continue;
      const u = parseURL(a.getAttribute('href'), pageURL);
      const code = u?.pathname.match(/\/b-account\/(?:digital|products?|downloads?)\/([\w-]+)\/?$/i)?.[1];
      if (!code) continue;
      const name = a.closest('.product-card-wrapper,.grid-item')?.querySelector('.product-name')?.textContent || a.textContent;
      add('https://payhip.com/b/' + code, name.trim());
    }
  } else if (platform === 'itch.io') {
    for (const cell of root.querySelectorAll('.game_cell[data-game_id]')) {
      if (!cell.closest('.user_game_grid') && !cell.querySelector('.download_btn')) continue;
      const a = cell.querySelector('a.game_link.title[href],.game_title a[href]') || cell.querySelector('a.game_link[href]');
      if (a) add(a.getAttribute('href'), a.textContent.trim());
    }
  } else if (platform === 'booth') {
    for (const a of root.querySelectorAll('a[href*="/items/"]')) {
      const card = a.closest('.bg-white,article,li') || a.parentElement;
      const title = card.querySelector('.font-bold.text-16')?.textContent || a.textContent || a.querySelector('img')?.alt;
      add(a.getAttribute('href'), title?.trim());
    }
  }
  return [...rows.values()];
}

export async function* purchases(platform, store, signal, progress, quick = false) {
  if (platform === 'gumroad') {
    yield* gumroad(signal, progress, quick);
    return;
  }
  if (platform === 'payhip' && !/^[\w-]{1,100}$/.test(store)) throw new Error('请填写 payhip.com 下的店铺名');
  const paths = {
    payhip: ['https://payhip.com/' + store + '/b-account'],
    'itch.io': ['https://itch.io/my-purchases'],
    booth: ['https://accounts.booth.pm/library', 'https://accounts.booth.pm/library/gifts', 'https://accounts.booth.pm/library/free_downloads']
  };
  for (const path of paths[platform]) {
    const url = new URL(path);
    const seen = new Set();
    for (let page = 1; page <= 200; page++) {
      progress('读取购买记录 · 第 ' + page + ' 页');
      if (page > 1) url.searchParams.set('page', page);
      const root = await shopPage(url, signal);
      const rows = readCards(platform, root, url);
      const previous = seen.size;
      for (const card of rows) {
        if (seen.has(card.url)) continue;
        seen.add(card.url);
        yield card;
      }
      if (seen.size === previous || (quick && page >= 2)) break;
      const more = [...root.querySelectorAll('a[href]')].some(a => {
        const next = parseURL(a.getAttribute('href'), url);
        return next?.origin === url.origin && next.pathname === url.pathname && Number(next.searchParams.get('page')) === page + 1;
      });
      if (!more) break;
      await wait(600);
    }
  }
}

// 购买页和临时文件地址仅在当前扩展页内使用，向素材库只上传文件和公开商品信息。
export async function gumroadDownload(file, signal) {
  const url = new URL('/r/' + file.token + '/product_files.json', 'https://gumroad.com');
  url.searchParams.set('product_file_ids[]', file.id);
  const res = await fetch(url, { credentials: 'include', cache: 'no-store', redirect: 'error', signal, headers: { Accept: 'application/json' } });
  if (!res.ok) throw new Error('Gumroad 没有提供文件，请在购买库中完成验证。');
  const data = await res.json();
  const signed = parseURL(data.files?.[0]?.url);
  if (!signed || !/(\.|^)(gumroad\.com|gumroadusercontent\.com|amazonaws\.com|cloudfront\.net)$/.test(signed.hostname)) {
    throw new Error('此文件需在原站下载，再通过「文件入库」上传。');
  }
  const origin = signed.origin + '/*';
  if (!await chrome.permissions.contains({ origins: [origin] })) {
    throw Object.assign(new Error('需要授权文件服务器 ' + signed.hostname), { origin });
  }
  const download = await fetch(signed, { credentials: 'omit', cache: 'no-store', redirect: 'error', signal });
  if (!download.ok || /^(text\/html|application\/json)/i.test(download.headers.get('Content-Type') || '')) throw new Error('文件下载失败，请刷新购买库重试。');
  const blob = await download.blob();
  if (blob.size !== file.size) throw new Error('文件大小与商店记录不一致，已停止入库。');
  return new File([blob], file.name, { type: blob.type });
}
