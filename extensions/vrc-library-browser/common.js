export const stores = {
  booth: { label: 'BOOTH', icon: 'booth.ico', color: '#fc4d50', home: 'https://accounts.booth.pm/library', origins: ['https://*.booth.pm/*'] },
  gumroad: { label: 'Gumroad', icon: 'gumroad.png', color: '#f09be2', home: 'https://gumroad.com/library', origins: ['https://*.gumroad.com/*'] },
  payhip: { label: 'Payhip', icon: 'payhip.ico', color: 'var(--payhip-mark,#1a214d)', home: 'https://payhip.com/auth/login', origins: ['https://payhip.com/*'] },
  'itch.io': { label: 'itch.io', icon: 'itch.ico', color: '#e96a61', home: 'https://itch.io/my-purchases', origins: ['https://*.itch.io/*'] },
  jinxxy: { label: 'Jinxxy', icon: 'jinxxy.png', color: 'var(--jinxxy-mark,#0a0a0a)', home: 'https://jinxxy.com/my/inventory', origins: ['https://jinxxy.com/*'] }
};

export const assistOrigins = ['gumroad', 'payhip', 'itch.io', 'jinxxy'].flatMap(key => stores[key].origins);
// 旧版已授权的主站仍可使用。独立店铺只在用户再次开启补全时请求授权。
export const payhipShopOrigins = ['https://novapies.com/*', 'https://www.novapies.com/*'];

export const labels = {
  confirmed_match: '已入库', candidate_match: '来源待核对', name_match: '名称相似', no_visible_match: '未查到匹配'
};

export function libraryBase(raw) {
  let u;
  try { u = new URL(raw.trim()); } catch { throw new Error('请输入包含 http:// 或 https:// 的完整素材库地址'); }
  if (!['https:', 'http:'].includes(u.protocol) || u.username || u.password) throw new Error('请填写不含用户名和密码的素材库地址');
  const path = u.pathname.replace(/\/(?:index\.html|login)\/?$/, '/').replace(/\/+$/, '');
  return u.origin + path + '/';
}

export function originPattern(base) {
  const url = new URL(base);
  return url.protocol + '//' + url.hostname + '/*';
}

// 只接受公开商品地址。私有购买页、订单、下载链接和查询参数都不能作为来源提交。
export function product(raw, name = '') {
  let u;
  try { u = new URL(raw); } catch { return null; }
  if (u.protocol !== 'https:' || u.port || u.username || u.password || u.pathname.length > 1024) return null;
  const host = u.hostname;
  const path = u.pathname.replace(/\/$/, '');
  let platform, url;
  const booth = path.match(/^\/(?:[a-z-]+\/)?items\/(\d{4,9})$/i);
  if (/^(?:[\w-]+\.)?booth\.pm$/.test(host) && booth) {
    platform = 'booth';
    url = 'https://booth.pm/ja/items/' + booth[1];
  } else if (/^(?:[\w-]+\.)?gumroad\.com$/.test(host) && /^\/l\/[\w-]+$/.test(path)) {
    platform = 'gumroad';
    url = 'https://' + host.replace(/^(app|www)\./, '') + path;
  } else if (/^(?:www\.)?payhip\.com$/.test(host) && /^\/b\/[\w-]{1,100}$/.test(path)) {
    platform = 'payhip';
    url = 'https://payhip.com' + path;
  } else if (/^[\w-]+\.itch\.io$/.test(host) && /^\/[\w-]+$/.test(path)) {
    platform = 'itch.io';
    url = u.origin + path;
  } else if (/^(www\.)?jinxxy\.com$/.test(host) && /^\/[\w.-]+\/[\w.-]+$/.test(path)
      && !/^\/(market|my|auth|api|settings|dashboard|admin|login|user|orders|checkout|search|collections|notifications|account|store|help|products)\//i.test(path)) {
    platform = 'jinxxy';
    url = 'https://jinxxy.com' + path;
  } else if (/^\/b\/[\w-]{1,100}$/.test(path) && !/(^|\.)(booth\.pm|gumroad\.com|itch\.io|jinxxy\.com)$/.test(host)
      && (payhipShopOrigins.includes(originPattern(raw)) || u.searchParams.get('layout') === 'mp')) {
    platform = 'payhip';
    url = u.origin + path + (payhipShopOrigins.includes(originPattern(raw)) ? '' : '?layout=mp');
  }
  if (!platform) return null;
  return { platform, url, name: String(name || '').replace(/\s+/g, ' ').trim().slice(0, 240) };
}

export function storeForPage(raw) {
  let url;
  try { url = new URL(raw); } catch { return ''; }
  if (url.protocol !== 'https:') return '';
  return Object.keys(stores).find(key => {
    const domain = key === 'booth' ? 'booth.pm' : key === 'itch.io' ? key : key + '.com';
    return url.hostname === domain || url.hostname.endsWith('.' + domain);
  }) || '';
}

export const config = () => chrome.storage.local.get({ base: '', auto: false });

export async function api(base, path, { body, chunk, signal, timeout = 30000 } = {}) {
  const headers = { 'X-VRC-Request': '1' };
  const controller = new AbortController();
  const abort = () => controller.abort();
  const timer = setTimeout(abort, timeout);
  if (signal?.aborted) abort();
  signal?.addEventListener('abort', abort, { once: true });
  try {
    if (body) headers['Content-Type'] = 'application/json';
    const res = await fetch(base + 'api/' + path, {
      method: chunk ? 'PUT' : body ? 'POST' : 'GET', headers,
      credentials: 'include', redirect: 'error', cache: 'no-store', signal: controller.signal,
      body: chunk || (body ? JSON.stringify(body) : undefined)
    });
    const data = await res.json().catch(() => null);
    if (!res.ok) {
      const message = res.status === 401 ? '请在这个浏览器中登录素材库' : data?.error || '素材库请求失败（' + res.status + '）';
      throw Object.assign(new Error(message), { status: res.status, data });
    }
    if (!data) throw new Error('没有收到素材库数据，请核对地址和登录状态');
    return data;
  } catch (error) {
    if (signal?.aborted) throw new DOMException('操作已停止', 'AbortError');
    if (error instanceof TypeError || error.name === 'AbortError') throw new Error('连接素材库失败，请检查网络、证书和扩展权限');
    throw error;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
  }
}

export async function account(base, expected = '') {
  if (!base) throw new Error('请先连接素材库');
  if (!await chrome.permissions.contains({ origins: [originPattern(base)] })) throw new Error('请在连接设置中重新授权素材库地址');
  const info = await api(base, 'extension/info');
  if (info.protocolVersion !== 1) throw new Error('素材库查询协议不兼容');
  const me = await api(base, 'me');
  if (!me.name || (expected && expected !== me.name)) throw new Error('素材库账号已变化，请重新打开扩展');
  return { ...me, productSupplement: Boolean(info.productSupplement), productAssist: Boolean(info.productAssist) };
}

export function can(me, permission) {
  return me.role === 'admin' || (me.role !== 'guest' && Boolean(me.perms?.[permission]));
}

export function lookup(base, item) {
  const params = new URLSearchParams({ url: item.url, name: item.name, limit: '5' });
  return api(base, 'extension/lookup?' + params);
}

export function panelURL(params = {}) {
  return chrome.runtime.getURL('panel.html') + '?' + new URLSearchParams(params);
}

export function itemURL(base, id) {
  return base + '?' + new URLSearchParams({ item: id });
}

export function boothKey(base, name, action, url) {
  return 'booth:' + JSON.stringify([base, name, action, url]);
}

export async function saveShelf(base, me, item, action) {
  await account(base, me.name);
  if (!can(me, 'booth')) throw new Error('需要商品来源权限');
  if (item.platform === 'booth') {
    const key = boothKey(base, me.name, action, item.url);
    await chrome.storage.local.set({ [key]: item });
  } else {
    await api(base, 'store-shelf', { body: { action, enabled: true, platform: item.platform, card: { name: item.name, url: item.url } } });
  }
}
