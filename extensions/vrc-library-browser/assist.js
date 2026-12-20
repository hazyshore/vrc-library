import { api, originPattern, product, stores, assistOrigins } from './common.js';
import { readProductTab } from './supplement.js';

const alarm = 'product-assist';
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));
let controller;

// 只读取固定商店的公开商品路径。忽略素材库传来的其他域名、查询参数和购买路径。
async function collect(raw, signal) {
  const source = product(raw);
  if (!source || source.platform === 'booth' || !/^https:\/\/[^?#]+$/.test(raw)
      || source.url !== raw.replace(/^https:\/\/www\.jinxxy\.com\//, 'https://jinxxy.com/')
        .replace(/^https:\/\/(?:www|app)\.gumroad\.com\//, 'https://gumroad.com/')) {
    throw new Error('不支持此商品地址');
  }
  const origins = stores[source.platform].origins;
  if (!await chrome.permissions.contains({ origins })) throw new Error('请重新授权商店');
  const tabs = await chrome.tabs.query({ url: origins });
  const existing = tabs.find(t => !t.discarded && product(t.url)?.url === source.url);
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
        if (product(current.url)?.url !== source.url) throw new Error('商品页已跳转，请在原站核对');
        const card = await readProductTab(tab.id, source);
        if (card) return card;
      }
      await pause(450);
    }
    throw new Error('未读到商品资料，请打开原站完成验证');
  } finally {
    chrome.tabs.onActivated.removeListener(activated);
    if (!keep) {
      const current = await chrome.tabs.get(tab.id).catch(() => null);
      if (current && !current.active && !current.pinned && product(current.url || current.pendingUrl)?.url === source.url) {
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
      let card;
      try {
        card = await collect(url, signal);
      } catch (error) {
        await status('未补全 · ' + error.message + '。可在商品页点击「补资料」。');
      }
      signal.throwIfAborted();
      const current = await chrome.storage.local.get(['base', 'assist']);
      if (current.base !== base || current.assist?.base !== base || current.assist.user !== assist.user) return;
      try {
        await send({ action: 'finish', token, url, card });
        if (card) await status('已补全 · ' + card.name.slice(0, 80));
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
