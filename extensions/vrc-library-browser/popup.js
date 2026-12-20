import { config, product, storeForPage, stores, labels, can, account, lookup, saveShelf, panelURL, itemURL, libraryBase } from './common.js';

const $ = id => document.getElementById(id);
const open = url => chrome.tabs.create({ url });
const { base } = await config();
const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
const shop = storeForPage(tab?.url);
const card = product(tab?.url, tab?.title);
const colors = { booth: '#fc4d50', gumroad: '#bd438b', payhip: '#536ce1', jinxxy: '#e7842f', 'itch.io': '#438049' };

function configure() {
  const settings = new URL(chrome.runtime.getURL('settings.html'));
  if (!base && !shop && /^https?:\/\//.test(tab?.url || '') && /VRC.*素材库/i.test(tab.title)) {
    settings.searchParams.set('base', libraryBase(tab.url));
  }
  open(settings.href);
}

$('settings').onclick = configure;
$('connect').onclick = configure;
$('home').href = base || chrome.runtime.getURL('settings.html');
$('sync').onclick = () => {
  const params = { shop: shop || 'gumroad' };
  if (shop === 'payhip') {
    const match = new URL(tab.url).pathname.match(/^\/([\w-]+)\/b-account(?:\/|$)/);
    if (match) params.store = match[1];
  }
  open(panelURL(params));
};

function status(text, kind = '') {
  $('status').textContent = text;
  $('status').className = kind;
}

function matches(data, me) {
  $('stamp').textContent = labels[data.status] || '待核对';
  $('stamp').className = data.status === 'confirmed_match' ? 'good' : data.matches.length ? 'warn' : '';
  for (const row of data.matches) {
    const link = document.createElement('a');
    link.target = '_blank';
    link.href = itemURL(base, row.itemId);
    const text = document.createElement('span');
    const name = document.createElement('b');
    const details = document.createElement('small');
    name.textContent = row.name;
    details.textContent = [row.categoryLabel, ...row.versions || []].filter(Boolean).join(' · ');
    text.append(name, details);
    link.append(text);
    const entry = document.createElement('div');
    entry.className = 'match-row';
    entry.append(link);
    if (me.productSupplement && can(me, 'booth') && shop !== 'booth' && row.matchKind === 'confirmed') {
      const fill = document.createElement('button');
      fill.className = 'link';
      fill.textContent = '补资料';
      fill.title = '从当前商品页补全这件素材的介绍、价格和商品图';
      fill.onclick = async () => {
        fill.disabled = true;
        try {
          const { supplement } = await import('./supplement.js');
          await supplement(base, me, tab.id, card, row.itemId);
          fill.textContent = '已补全';
          status('商品资料已保存，重新打开素材详情即可查看。', 'good');
        } catch (error) {
          fill.disabled = false;
          status(error.message, 'error');
        }
      };
      entry.append(fill);
    }
    $('matches').append(entry);
  }
  if (data.scanning) status('素材库正在扫描，结果可能还会变化。');
  else if (data.status === 'name_match' || data.status === 'candidate_match') status('请打开素材详情核对商品和版本。', 'warn');
  else status(data.hasMore ? '显示前 5 项，共 ' + data.total + ' 个匹配。' : '');
}

async function run() {
  if (card) {
    $('ticket').hidden = false;
    $('site').textContent = stores[shop].label;
    $('ticket').style.setProperty('--brand', colors[shop]);
    $('source').textContent = card.url.slice(8);
    $('title').textContent = card.name || card.url;
    try {
      const [result] = await chrome.scripting.executeScript({ target: { tabId: tab.id }, func: () => ({
        url: location.href, title: (document.querySelector('meta[property="og:title"]')?.content || document.querySelector('h1')?.textContent || '').trim().slice(0, 240)
      }) });
      if (result.result.title && product(result.result.url)?.url === card.url) card.name = result.result.title;
      $('title').textContent = card.name || card.url;
    } catch { /* 标题不可读时仍可按商品链接查询。 */ }
  } else {
    $('empty').hidden = false;
    if (shop) {
      $('empty').querySelector('h1').textContent = stores[shop].label + ' · 购买库';
      $('empty').querySelector('p').textContent = shop === 'jinxxy' ? '打开具体商品页，查库、收藏或上传素材。' : '用当前浏览器登录的账号读取购买记录，核对后同步到素材库。';
    }
  }
  if (!base) {
    $('connect').hidden = false;
    $('stamp').textContent = '未连接';
    status('在素材库首页打开扩展，可自动填入连接地址。');
    return;
  }
  const me = await account(base);
  $('who').textContent = me.name;
  status('');
  $('sync').hidden = false;
  $('sync').firstChild.textContent = '已购同步与文件入库 ';
  if (!card) return;
  const result = await lookup(base, card);
  matches(result, me);
  $('actions').hidden = !can(me, 'booth');
  $('upload').hidden = !can(me, 'upload');
  $('upload').onclick = () => open(panelURL({ url: card.url, name: card.name }));
  for (const action of ['wish', 'owned']) {
    const button = $(action);
    if (shop === 'booth') button.textContent = action === 'wish' ? '本机收藏' : '本机标记';
    button.onclick = async () => {
      button.disabled = true;
      try {
        await saveShelf(base, me, card, action);
        button.textContent = action === 'wish' ? '♥ 已收藏' : '✓ 已拥有';
        status(shop === 'booth' ? '已保存到当前浏览器的 BOOTH 清单。' : '已保存到「商店 → ' + stores[shop].label + (action === 'wish' ? ' → 愿望单」' : ' → 已拥有」'), 'good');
      } catch (error) { button.disabled = false; status(error.message, 'error'); }
    };
  }
}

run().catch(error => {
  $('stamp').className = 'warn';
  $('stamp').textContent = '查询失败';
  status(error.message, 'error');
  $('connect').hidden = false;
  if (error.status === 401) {
    $('connect').textContent = '打开素材库登录 ↗';
    $('connect').onclick = () => open(base);
  } else $('connect').textContent = '检查连接';
});
