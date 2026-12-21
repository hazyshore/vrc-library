import { visiblePage } from './visible.js';
import { account, api, boothKey, can, config, itemURL, labels, panelURL, product, stores } from './common.js';
import { purchases, loadFiles } from './purchases.js';
import { showTransfer } from './transfer.js';

const $ = id => document.getElementById(id);
const params = new URLSearchParams(location.search);
const platform = Object.hasOwn(stores, params.get('shop')) ? params.get('shop') : 'gumroad';
const shop = stores[platform];
const { base } = await config();
let me, controller;
let rows = [];
const boothing = platform === 'booth';

function element(tag, text, cls = '') {
  const node = document.createElement(tag);
  node.textContent = text;
  node.className = cls;
  return node;
}

function link(text, url) {
  const node = element('a', text);
  node.href = url;
  node.target = '_blank';
  node.rel = 'noreferrer';
  return node;
}

function status(text, kind = '') {
  $('syncStatus').hidden = !text;
  $('syncStatus').textContent = text;
  $('syncStatus').className = kind;
}

function mode(id) {
  $(id).hidden = false;
  $(id + 'Nav').classList.add('active');
}

async function showSaved() {
  mode('local');
  const data = await chrome.storage.local.get(null);
  for (const [key, value] of Object.entries(data)) {
    if (!key.startsWith('booth:')) continue;
    const card = product(value?.url, value?.name);
    if (card?.platform !== 'booth') continue;
    const kind = ['wish', 'owned'].find(action => key === boothKey(base, me.name, action, card.url));
    if (!kind) continue;
    const row = element('div', '', 'entry');
    const info = element('div', '');
    info.append(link(card.name || card.url, card.url), element('small', kind === 'wish' ? '收藏' : '已拥有'));
    const remove = element('button', '移除', 'link');
    remove.onclick = async () => {
      await chrome.storage.local.remove(key);
      row.remove();
      if (!$('bookmarks').childElementCount) $('bookmarks').textContent = '还没有本机记录。';
    };
    row.append(info, remove);
    $('bookmarks').append(row);
  }
  if (!$('bookmarks').childElementCount) $('bookmarks').textContent = '还没有本机记录。';
}

function updateSelection() {
  const visible = rows.filter(r => !r.node.hidden);
  const count = visible.filter(r => r.check.checked).length;
  $('all').checked = visible.length > 0 && count === visible.length;
  $('all').indeterminate = count > 0 && count !== visible.length;
  $('import').disabled = !count || Boolean(controller) || !can(me, 'booth');
  $('import').textContent = (boothing ? '保存到本机' : '同步所选') + '（' + count + '）';
}

function renderRow(item, match) {
  const node = element('div', '', 'entry');
  const check = document.createElement('input');
  check.type = 'checkbox';
  check.setAttribute('aria-label', item.name || item.url);
  check.checked = true;
  check.onchange = updateSelection;
  const info = element('div', '');
  info.append(link(item.name || item.url, item.url), element('small', [item.shop, item.variant, item.url.slice(8)].filter(Boolean).join(' · ')));
  const first = match.matches?.[0];
  const flag = first ? link(labels[match.status], itemURL(base, first.itemId)) : element('span', labels[match.status] || '未能查询');
  flag.className = 'flag ' + (match.status === 'confirmed_match' ? 'good' : first ? 'warn' : 'muted');
  node.append(check, info, flag);
  if (can(me, 'upload') && can(me, 'booth')) {
    const action = element('button', item.page ? '选择已购文件' : '文件入库');
    action.onclick = async () => {
      if (controller) return;
      action.disabled = true;
      try {
        const files = item.page ? await loadFiles(item, AbortSignal.timeout(30000)) : [];
        if (item.page && !files.length) {
          status('没有可直接转存的文件，可在原站完成验证或下载后选择本地文件。', 'warn');
          action.textContent = '选择本地文件';
          item.page = null;
          return;
        }
        await showTransfer(base, me, item, files.length ? files : null, true);
      } catch (error) { status(error.message, 'error'); }
      finally { action.disabled = false; }
    };
    node.append(action);
  }
  $('rows').append(node);
  rows.push({ item, check, node });
}

async function lookupBatch(cards, signal) {
  if (!cards.length) return;
  const queries = cards.map(({ url, name }) => ({ url, name }));
  const data = await api(base, 'extension/lookup-batch', { body: { queries, limit: 1 }, signal });
  cards.forEach((item, i) => renderRow(item, data.results[i]));
  $('results').hidden = false;
  updateSelection();
}

function normalizeShop() {
  return $('store').value.trim().replace(/^(?:https:\/\/)?(?:www\.)?payhip\.com\//i, '').replace(/(?:\/b-account)?\/?$/, '');
}

function busy(on) {
  $('read').disabled = $('visible').disabled = $('store').disabled = $('filter').disabled = $('all').disabled = on;
  $('stop').hidden = !on;
  for (const { check } of rows) check.disabled = on;
  updateSelection();
}

async function read(visible) {
  if (controller) return;
  controller = new AbortController();
  const { signal } = controller;
  const store = normalizeShop();
  busy(true);
  let unresolved = 0;
  try {
    if (!await chrome.permissions.request({ origins: shop.origins })) throw new Error('请授权访问 ' + shop.label + ' 的购买库');
    await account(base, me.name);
    rows = [];
    $('filter').value = '';
    $('rows').replaceChildren();
    $('results').hidden = true;
    status('读取 ' + shop.label + '…');
    const source = visible ? await visiblePage(platform, store) : purchases(platform, store, signal, status);
    let batch = [];
    const seen = new Set();
    for await (const card of source) {
      signal.throwIfAborted();
      if (!card) { unresolved++; continue; }
      const key = JSON.stringify([card.url, card.variant]);
      if (seen.has(key)) continue;
      seen.add(key);
      batch.push(card);
      if (batch.length === 50) {
        await lookupBatch(batch, signal);
        batch = [];
      }
    }
    await lookupBatch(batch, signal);
    if (!rows.length) throw new Error('没有识别到商品。请确认原站已登录，并打开正确的购买页。');
    const existing = rows.filter(r => r.node.querySelector('.flag.good')).length;
    status('读取 ' + rows.length + ' 项，库内已匹配 ' + existing + ' 项。' +
      (unresolved ? '另有 ' + unresolved + ' 项缺少公开链接或需要验证。' : '') +
      (boothing ? 'BOOTH 清单仅保存到本机。' : '请核对后同步到「已拥有」。'));
  } catch (error) {
    const fallback = visible ? '' : ' 也可打开购买库后点「读取当前页」。';
    status(signal.aborted ? '读取已停止' : error.message + fallback, 'warn');
  } finally { controller = null; busy(false); }
}

async function saveSelected() {
  if (controller) return;
  const items = new Map(rows.filter(r => !r.node.hidden && r.check.checked).map(r => [r.item.url, r.item.name]));
  controller = new AbortController();
  const { signal } = controller;
  busy(true);
  let count = 0;
  try {
    for (let offset = 0; offset < items.size; offset += 100) {
      if ((await config()).base !== base) throw new Error('素材库已切换，请重新打开扩展');
      await account(base, me.name);
      signal.throwIfAborted();
      const batch = [...items].slice(offset, offset + 100);
      if (boothing) {
        const saved = batch.map(([url, name]) => [boothKey(base, me.name, 'owned', url), { url, name }]);
        await chrome.storage.local.set(Object.fromEntries(saved));
      } else {
        const body = { platform, action: 'import', links: batch.map(([url]) => url), titles: Object.fromEntries(batch) };
        await api(base, 'store-shelf', { body, signal });
      }
      count += batch.length;
      status('已处理 ' + count + ' / ' + items.size);
    }
    status('已将 ' + count + ' 件商品记录到' + (boothing ? ' BOOTH 本机清单。' : '当前账号的「已拥有」。'), 'good');
  } catch (error) { status('已确认 ' + count + ' 件。' + (signal.aborted ? '操作已停止。' : error.message), 'warn'); }
  finally { controller = null; busy(false); }
}

function scheduleID() {
  return JSON.stringify([platform, platform === 'payhip' ? normalizeShop() : '', base, me.name]);
}

async function showSchedule() {
  const { schedule = {} } = await chrome.storage.local.get('schedule');
  const entry = schedule[scheduleID()];
  $('automatic').checked = Boolean(entry);
  $('lastSync').textContent = entry?.message || (entry ? '已启用，首次读取中…' : '只追加最近两页的购买记录，最多 50 件。文件由你手动选择。');
}

async function changeSchedule() {
  const input = $('automatic');
  const store = platform === 'payhip' ? normalizeShop() : '';
  input.disabled = true;
  $('store').disabled = true;
  try {
    if (input.checked) {
      if (platform === 'payhip' && !/^[\w-]{1,100}$/.test(store)) throw new Error('请先填写 Payhip 店铺名');
      if (!await chrome.permissions.request({ origins: shop.origins })) throw new Error('未获得商店访问权限');
      await account(base, me.name);
    }
    const { schedule = {} } = await chrome.storage.local.get('schedule');
    if (input.checked) schedule[scheduleID()] = { base, user: me.name, platform, store, last: 0 };
    else delete schedule[scheduleID()];
    await chrome.storage.local.set({ schedule });
    if (input.checked) await chrome.runtime.sendMessage({ action: 'runDue' });
  } catch (error) { status(error.message, 'error'); }
  finally {
    input.disabled = false;
    $('store').disabled = false;
    await showSchedule();
  }
}

chrome.storage.onChanged.addListener((changes, area) => {
  if (me && area === 'local' && changes.schedule) showSchedule();
});

async function init() {
  if (!base) { location.replace('settings.html'); return; }
  $('library').href = base;
  $('library').textContent = '打开素材库 ↗';
  $('library').hidden = false;
  me = await account(base);
  $('library').textContent = me.name + ' · 素材库 ↗';
  $('status').textContent = '';
  if (params.has('local')) return showSaved();
  if (params.has('url') || params.has('upload')) {
    if (!can(me, 'upload')) throw new Error('当前账号没有上传权限');
    const item = product(params.get('url'), params.get('name'));
    if (params.has('url') && !item) throw new Error('请使用公开商品链接');
    mode('transfer');
    await showTransfer(base, me, item);
    return;
  }
  mode('sync');
  Object.entries(stores).forEach(([id, store]) => {
    const node = element('a', store.label, id === platform ? 'active' : '');
    node.style.setProperty('--spot', store.color);
    node.style.setProperty('--store-icon', `url("store-icons/${store.icon}")`);
    node.href = panelURL({ shop: id });
    $('shops').append(node);
  });
  $('shopTitle').textContent = shop.label + (platform === 'jinxxy' ? ' 库存' : ' 购买库');
  $('login').href = shop.home;
  $('store').hidden = platform !== 'payhip';
  $('store').value = params.get('store') || '';
  $('store').oninput = () => {
    const store = normalizeShop();
    $('login').href = /^[\w-]{1,100}$/.test(store) ? 'https://payhip.com/' + store + '/b-account' : shop.home;
  };
  if (platform === 'payhip') $('store').oninput();
  $('visible').hidden = platform === 'jinxxy';
  $('read').hidden = platform === 'jinxxy';
  $('hint').textContent = platform === 'jinxxy' ? '在原站打开商品，点击扩展图标可手动标记拥有和上传文件。' : '在同一浏览器登录商店。查库仅提交公开商品链接和名称。';
  if (platform !== 'jinxxy' && can(me, 'booth')) {
    $('schedule').hidden = false;
    await showSchedule();
    $('automatic').onchange = changeSchedule;
    $('store').addEventListener('input', showSchedule);
  }
  $('readForm').onsubmit = event => { event.preventDefault(); read(false); };
  $('visible').onclick = () => read(true);
  $('stop').onclick = () => controller?.abort();
  $('all').onchange = () => {
    for (const row of rows) if (!row.node.hidden) row.check.checked = $('all').checked;
    updateSelection();
  };
  $('filter').oninput = () => {
    const q = $('filter').value.trim().toLowerCase();
    for (const row of rows) row.node.hidden = !row.node.textContent.toLowerCase().includes(q);
    updateSelection();
  };
  $('import').onclick = saveSelected;
}

init().catch(error => {
  $('status').className = 'error';
  $('status').textContent = error.message;
});
