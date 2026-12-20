import './assist.js';
import { bindVideoProxy } from './youtube.js';
import { visiblePage } from './visible.js';
import { config, lookup, labels, product, stores, account, api, boothKey, can } from './common.js';

bindVideoProxy();

const badges = {
  confirmed_match: ['已有', '#12735c'], name_match: ['相似', '#b5670b'],
  candidate_match: ['待核', '#b5670b'], no_visible_match: ['—', '#52677b']
};
const pending = new Map();

async function check(tabId, raw, name) {
  const item = product(raw, name);
  const next = Symbol();
  pending.set(tabId, next);
  await chrome.action.setBadgeText({ tabId, text: '' });
  await chrome.action.setTitle({ tabId, title: 'VRC 素材库助手' });
  const { base, auto } = await config();
  if (!auto || !base || !item || item.platform === 'jinxxy') return;
  let text, color, title;
  try {
    const result = await lookup(base, item);
    [text, color] = badges[result.status];
    title = labels[result.status];
  } catch (error) {
    text = '!';
    color = '#c63e48';
    title = error.message;
  }
  if (pending.get(tabId) !== next) return;
  await chrome.action.setBadgeBackgroundColor({ tabId, color });
  await chrome.action.setBadgeText({ tabId, text });
  await chrome.action.setTitle({ tabId, title: 'VRC 素材库 · ' + title });
}

chrome.tabs.onUpdated.addListener((tabId, change, tab) => {
  if (change.url || change.status === 'complete') check(tabId, tab.url, tab.title).catch(() => {});
});
chrome.tabs.onRemoved.addListener(id => pending.delete(id));
chrome.storage.onChanged.addListener((changes, area) => {
  if (area === 'local' && (changes.base || changes.auto)) {
    chrome.tabs.query({}).then(tabs => tabs.forEach(tab => check(tab.id, tab.url, tab.title).catch(() => {})));
  }
});

const alarm = 'sync-owned';
const schedulePage = chrome.runtime.getURL('schedule.html');
let launching = false;

async function due() {
  const { schedule = {}, base } = await chrome.storage.local.get(['schedule', 'base']);
  return Object.entries(schedule).filter(([, task]) => task.base === base && Date.now() - task.last >= 6 * 3600000);
}

async function runDue() {
  if (launching || !(await due()).length) return;
  launching = true;
  try {
    const contexts = await chrome.runtime.getContexts({ contextTypes: ['OFFSCREEN_DOCUMENT'] });
    if (!contexts.length) await chrome.offscreen.createDocument({
      url: 'schedule.html', reasons: ['DOM_PARSER'], justification: '解析用户开启同步的商店购买页'
    });
  } finally { launching = false; }
}

async function setupAlarm() {
  const { schedule = {} } = await chrome.storage.local.get('schedule');
  if (!Object.keys(schedule).length) return chrome.alarms.clear(alarm);
  if (!await chrome.alarms.get(alarm)) await chrome.alarms.create(alarm, { periodInMinutes: 15 });
}

async function result(id, message) {
  const { schedule = {} } = await chrome.storage.local.get('schedule');
  if (!schedule[id]) return;
  const last = Date.now();
  schedule[id] = { ...schedule[id], last, message: new Date(last).toLocaleString() + ' · ' + message };
  await chrome.storage.local.set({ schedule });
}

async function tasks() {
  const work = [];
  for (const [id, task] of await due()) {
    if (!['payhip', 'booth', 'gumroad', 'itch.io'].includes(task.platform)) continue;
    try {
      if (!await chrome.permissions.contains({ origins: stores[task.platform].origins })) throw new Error('请重新授权商店');
      const me = await account(task.base, task.user);
      if (!can(me, 'booth')) throw new Error('没有商品来源权限');
      work.push({ id, platform: task.platform, store: task.store });
    } catch (error) { await result(id, error.message); }
  }
  return work;
}

async function saveRecent({ id, cards, failed }) {
  const { schedule = {}, base } = await chrome.storage.local.get(['schedule', 'base']);
  const task = schedule[id];
  if (!task || task.base !== base) return;
  try {
    if (failed || !cards.length) {
      cards = await visiblePage(task.platform, task.store).catch(() => []);
      cards = cards.filter(Boolean).slice(0, 50);
      if (!cards.length) throw new Error('未读到购买记录，请核对商店登录状态');
    }
    const me = await account(base, task.user);
    if (!can(me, 'booth')) throw new Error('没有商品来源权限');
    const items = cards.map(c => product(c.url, c.name)).filter(c => c?.platform === task.platform);
    const current = await chrome.storage.local.get(['base', 'schedule']);
    if (current.base !== base || !current.schedule?.[id]) return;
    const titles = Object.fromEntries(items.map(c => [c.url, c.name]));
    if (task.platform === 'booth') {
      await chrome.storage.local.set(Object.fromEntries(items.map(c => [boothKey(base, me.name, 'owned', c.url), c])));
    } else {
      await api(base, 'store-shelf', { body: { action: 'import', platform: task.platform, titles, links: Object.keys(titles) } });
    }
    await result(id, '已同步 ' + Object.keys(titles).length + ' 件');
  } catch (error) { await result(id, error.message); }
}

chrome.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== chrome.runtime.id) return;
  let action;
  if (sender.url?.split('?')[0] === chrome.runtime.getURL('panel.html') && message.action === 'runDue') action = runDue();
  if (sender.url === schedulePage) {
    if (message.action === 'scheduledTasks') action = tasks();
    if (message.action === 'saveRecent') action = saveRecent(message);
    if (message.action === 'scheduleDone') action = chrome.offscreen.closeDocument();
  }
  if (!action) return;
  action.then(value => respond(value ?? true), () => respond(false));
  return true;
});
chrome.storage.onChanged.addListener(changes => { if (changes.schedule) setupAlarm(); });
chrome.alarms.onAlarm.addListener(event => { if (event.name === alarm) runDue(); });
chrome.runtime.onStartup.addListener(() => { setupAlarm(); runDue(); });
chrome.runtime.onInstalled.addListener(setupAlarm);
