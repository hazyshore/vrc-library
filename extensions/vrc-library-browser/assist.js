import { api, originPattern, product, stores, assistOrigins, payhipShopOrigins } from './common.js';
import { readProductTab } from './supplement.js';

const alarm = 'product-assist';
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
let controller;

const payhipCatalog = 'https://payhip.com/marketplace/3d';

// 在公开目录内执行。只回传卡片上的公开字段，不读取账号、购物车或浏览器状态。
function readPayhipCatalog(expected) {
  if (location.href !== expected || document.querySelector('#cf-error-details')) return null;
  if (document.querySelector('#challenge-form,#challenge-running')) return [];
  const cards = [];
  const seen = new Set();
  const text = node => node?.innerText?.trim().replace(/\s+/g, ' ').slice(0, 240) || '';
  for (const a of document.querySelectorAll('a[href*="/b/"]')) {
    if (a.closest('header,nav,aside,footer,[role=navigation]')) continue;
    let u;
    try { u = new URL(a.href); } catch { continue; }
    if (u.protocol !== 'https:' || u.username || u.password || u.port || !/^\/b\/[\w-]{1,100}\/?$/.test(u.pathname)) continue;
    const url = u.origin + u.pathname + (u.searchParams.get('layout') === 'mp' ? '?layout=mp' : '');
    if (seen.has(url) || url.length > 420) continue;
    const box = a.closest('.product-card-wrapper,.product-card,.grid-item,.product-wrapper,article') || a;
    const img = box.querySelector('img');
    const name = text(box.querySelector('.product-name,.product-title,.title,h2,h3,h4')) || img?.alt?.trim().slice(0, 240) || text(a);
    if (!name) continue;
    let thumb = '';
    const src = img?.dataset.src || img?.currentSrc || img?.src;
    if (src) {
      try {
        const image = new URL(src, location.href);
        if (image.protocol === 'https:' && !image.username && !image.password && !image.port
            && /(^|\.)payhip\.com$/.test(image.hostname) && image.pathname.length < 1024) {
          thumb = image.origin + image.pathname;
        }
      } catch {}
    }
    cards.push({ url, name, thumb, shop: text(box.querySelector('.store-name,.seller-name,.author')),
      price: text(box.querySelector('.product-price,.price,.card-price')).slice(0, 80) });
    seen.add(url);
    if (cards.length >= 60) break;
  }
  return cards;
}

// 只读取固定商店的公开商品路径和 Payhip 目录。忽略其他域名、查询参数和购买路径。
async function collect(raw, signal) {
  const catalog = raw === payhipCatalog;
  const source = catalog ? { platform: 'payhip', url: raw } : product(raw);
  if (!source || source.platform === 'booth' || !/^https:\/\/[^?#]+$/.test(raw)
      || source.url !== raw.replace(/^https:\/\/www\.jinxxy\.com\//, 'https://jinxxy.com/')
        .replace(/^https:\/\/(?:www|app)\.gumroad\.com\//, 'https://gumroad.com/')) {
    throw new Error('不支持此商品地址');
  }
  const origin = originPattern(raw);
  const origins = payhipShopOrigins.includes(origin) ? [origin] : stores[source.platform].origins;
  if (!await chrome.permissions.contains({ origins })) throw new Error('请重新开启自动补全并授权商店');
  const matches = url => catalog ? url === raw : product(url)?.url === source.url;
  const tabs = await chrome.tabs.query({ url: origins });
  const existing = tabs.find(t => !t.discarded && matches(t.url));
  signal.throwIfAborted();
  const tab = existing || await chrome.tabs.create({ url: source.url, active: false });
  let keep = Boolean(existing || tab.active);
  const activated = info => { if (info.tabId === tab.id) keep = true; };
  chrome.tabs.onActivated.addListener(activated);
  try {
    const deadline = Date.now() + 12500;
    while (Date.now() < deadline) {
      signal.throwIfAborted();
      const current = await chrome.tabs.get(tab.id);
      if (current.status === 'complete') {
        if (!matches(current.url)) throw new Error('商品页已跳转，请在原站核对');
        if (catalog) {
          const [page] = await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: readPayhipCatalog, args: [raw] });
          if (!page?.result) throw new Error('请在浏览器打开 Payhip 目录并检查访问状态');
          const cards = page.result.flatMap(row => {
            const item = product(row.url);
            return item?.platform === 'payhip' ? [{ ...row, url: item.url }] : [];
          });
          if (cards.length) return { cards };
        } else {
          const card = await readProductTab(tab.id, source);
          if (card) return { card };
        }
      }
      await pause(450);
    }
    throw new Error('未读到商品资料，请打开原站完成验证');
  } finally {
    chrome.tabs.onActivated.removeListener(activated);
    if (!keep) {
      const current = await chrome.tabs.get(tab.id).catch(() => null);
      if (current && !current.active && !current.pinned && matches(current.url || current.pendingUrl)) {
        await chrome.tabs.remove(tab.id).catch(() => {});
      }
    }
  }
}

async function listen(signal) {
  const { base, assist } = await chrome.storage.local.get(['base', 'assist']);
  if (!base || !assist || assist.base !== base || !assist.user) {
    if (!signal.aborted) await chrome.alarms.clear(alarm);
    return;
  }
  if (!await chrome.alarms.get(alarm)) await chrome.alarms.create(alarm, { periodInMinutes: 1 });
  const send = body => api(base, 'product-assist', { signal, body: { ...body, user: assist.user }, timeout: 25000 });
  const status = message => {
    if (!signal.aborted) return chrome.storage.local.set({ assistStatus: message });
  };
  try {
    if (!await chrome.permissions.contains({ origins: [originPattern(base), ...assistOrigins] })) {
      throw new Error('请重新授权素材库与商店');
    }
    while (!signal.aborted) {
      const { token, url } = await send({ action: 'claim' });
      if (!token) continue;
      let result;
      try {
        result = await collect(url, signal);
      } catch (error) {
        await status('未补全 · ' + error.message + (url === payhipCatalog ? '。请在素材库重新读取目录。' : '。可在商品页点击「补资料」。'));
      }
      signal.throwIfAborted();
      const current = await chrome.storage.local.get(['base', 'assist']);
      if (current.base !== base || current.assist?.base !== base || current.assist.user !== assist.user) return;
      try {
        await send({ action: 'finish', token, url, ...result });
        if (result?.card) await status('已补全 · ' + result.card.name.slice(0, 80));
        if (result?.cards) await status('已读取 Payhip 目录 · ' + result.cards.length + ' 件商品');
      } catch (error) {
        if (error.status !== 409) throw error;
      }
    }
  } catch (error) {
    if (!signal.aborted) await status('自动补全暂停 · ' + error.message + '，稍后自动重连。');
  }
}

// 长轮询由服务端在 18 秒内返回，空闲时不轮询各商店。浏览器回收后台后由闹钟恢复。
function start(reset = false) {
  if (controller && !reset) return;
  controller?.abort();
  const next = new AbortController();
  controller = next;
  listen(next.signal).catch(() => {}).finally(() => { if (controller === next) controller = null; });
}

chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && (changes.base || changes.assist)) start(true);
});
chrome.alarms.onAlarm.addListener(event => { if (event.name === alarm) start(); });
chrome.runtime.onStartup.addListener(() => start());
chrome.runtime.onInstalled.addListener(() => start());
start();
