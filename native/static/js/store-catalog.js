'use strict';

// 原生商店页（store_catalog.go）：BOOTH 仿商城（左边筛选、右边商品网格、选中看详情和库内对应）。
// 每次搜索 / 看详情都带序号和 AbortController：新搜索、关闭时取消旧请求，旧结果不会盖掉新的。
// （RipperStore、闲鱼按用户要求在 0.94.0 完全删除。）
// feed=follow 时读「关注店铺新品」、feed=wish 时读愿望单（都带这个账号在「BOOTH 已购」填的登录）；「最近浏览」只存在本机浏览器。
// 卡片上：已购（右上）、适配的素体（左下）、愿望单降价（右下）。

// 左边的常用标签：每组只能选一个，几组之间是「同时带这些标签」。值是 BOOTH 上的标签，后面是显示的名字
const CATALOG_TAG_GROUPS = [
  // 2026-11-03 在 BOOTH 按「VRChat + 这个标签」逐个查过件数：同义的几种写法取件数最多的，模型按件数排、去掉 300 件以下的
  // 模型显示英文名，搜的还是日文标签（多数英文名在 BOOTH 上就是同一个标签，件数一样；Maya、Veil、Haolan、Kokoa、Lzebul 不是）
  { id: 'model', name: uiText('适配模型'), open: true, tags: [['マヌカ', 'Manuka'], ['しなの', 'Shinano'], ['ミルティナ', 'Milltina'], ['セレスティア', 'Selestia'], ['森羅', 'Shinra'], ['ルルネ', 'Rurune'], ['桔梗', 'Kikyo'], ['萌', 'Moe'], ['愛莉', 'Airi'], ['Sio', 'Sio'], ['シフォン', 'Chiffon'], ['ライム', 'Lime'], ['瑞希', 'Mizuki'], ['ラシューシャ', 'Lasyusha'], ['舞夜', 'Maya'], ['カリン', 'Karin'], ['真冬', 'Mafuyu'], ['竜胆', 'Rindo'], ['ラスク', 'Rusk'], ['リーファ', 'Leefa'], ['ヴェール', 'Veil'], ['ミント', 'Mint'], ['ハオラン', 'Haolan'], ['狐雪', 'Koyuki'], ['メリノ', 'Merino'], ['ここあ', 'Kokoa'], ['ルゼブル', 'Lzebul']] },
  { id: 'part', name: uiText('部件类型'), open: true, tags: [['髪型', uiText('头发')], ['靴', uiText('鞋子')], ['アクセサリー', uiText('饰品')], ['帽子', uiText('帽子')], ['メガネ', uiText('眼镜')], ['ピアス', uiText('耳饰')], ['ネイル', uiText('美甲')], ['靴下', uiText('袜子')], ['ケモミミ', uiText('兽耳')], ['尻尾', uiText('尾巴')], ['メイク', uiText('妆容')], ['Blendshape', uiText('形态键')], ['表情', uiText('表情')], ['FaceTracking', uiText('面捕')], ['アイテクスチャ', uiText('眼睛贴图')], ['テクスチャ', uiText('贴图')], ['タトゥー', uiText('纹身')], ['ギミック', uiText('机关')], ['ポーズ', uiText('姿势')]] },
  // 风格按件数排（同上，2026-11-03 查的），去掉了和别的标签重复的（軍服、サンタ、地雷…）和不算风格的（ニット、ランジェリー）
  { id: 'style', name: uiText('风格'), open: false, tags: [['かわいい', uiText('可爱')], ['ハロウィン', uiText('万圣节')], ['ドレス', uiText('礼服')], ['水着', uiText('泳装')], ['ファンタジー', uiText('奇幻')], ['ケモノ', uiText('兽人')], ['サイバーパンク', uiText('赛博')], ['和風', uiText('和风')], ['クリスマス', uiText('圣诞')], ['ゴシック', uiText('哥特')], ['メカ', uiText('机甲')], ['SF', uiText('科幻')], ['制服', uiText('制服')], ['かっこいい', uiText('帅气')], ['ミリタリー', uiText('军装')], ['悪魔', uiText('恶魔')], ['天使', uiText('天使')], ['地雷系', uiText('地雷系')], ['コスプレ', uiText('角色扮演')], ['着物', uiText('和服')], ['メイド', uiText('女仆')], ['カジュアル', uiText('休闲')], ['スーツ', uiText('西装')], ['バレンタイン', uiText('情人节')], ['パンク', uiText('朋克')], ['ホラー', uiText('恐怖')], ['レトロ', uiText('复古')], ['ストリート', uiText('街头')], ['冬服', uiText('冬装')], ['パジャマ', uiText('睡衣')], ['スチームパンク', uiText('蒸汽朋克')], ['夏服', uiText('夏装')], ['アンティーク', uiText('古董风')], ['ロリータ', uiText('洛丽塔')], ['ゆめかわ', uiText('梦幻可爱')], ['浴衣', uiText('浴衣')], ['ギャル', uiText('辣妹')], ['ゴスロリ', uiText('哥特洛丽塔')], ['セーラー服', uiText('水手服')], ['ジャージ', uiText('运动')], ['サブカル', uiText('亚文化')], ['ふわふわ', uiText('蓬松')], ['アイドル', uiText('偶像')], ['チャイナ', uiText('中华风')], ['近未来', uiText('近未来')], ['鎧', uiText('盔甲')], ['ダーク', uiText('暗黑')], ['魔法少女', uiText('魔法少女')], ['量産型', uiText('量产型')], ['騎士', uiText('骑士')], ['Y2K', 'Y2K'], ['ガーリー', uiText('少女风')], ['病みかわ', uiText('病娇可爱')], ['ロック', uiText('摇滚')], ['エレガント', uiText('优雅')], ['パステル', uiText('粉彩')], ['クラシカル', uiText('古典')], ['シスター', uiText('修女')]] },
];
const CATALOG_OWNED_KIND = { purchase: uiText('已购'), gift: uiText('礼物'), free: uiText('免费鸡蛋') };

const catalog = { platform: 'booth', seq: 0, detailSeq: 0, controller: null, detailController: null, query: '', page: 1, more: false, filters: {}, total: null, rows: [], selected: null, detailRow: null, feed: '', priorOverflow: '', focus: null };

function catalogLabel() {
  return sourcePlatform(catalog.platform);
}

const CATALOG_RECENT_KEY = 'vrc-catalog-recent';

function setCatalogPlatform(platform) {
  catalog.platform = platform;
  const booth = platform === 'booth';
  const panel = $('storeCatalogDialog').querySelector('.catalog-panel');
  panel.dataset.storeName = platform;
  for (const tab of $('storeTabs').querySelectorAll('[data-store]')) {
    tab.setAttribute('aria-pressed', String(tab.dataset.store === platform));
  }
  panel.querySelector('.catalog-wordmark').textContent = catalogLabel();
  $('catalogFilters').hidden = $('catalogFilterToggle').hidden = $('catalogSortLabel').hidden = !booth;
  document.querySelector('[data-catalog-feed="follow"]').hidden = !booth;
  document.querySelector('[data-catalog-feed="owned"]').hidden = booth;
  $('catalogQuery').placeholder = booth ? uiText('搜索商品、作者、适配模型…') : ['jinxxy', 'payhip'].includes(platform) ? uiText('筛选当前目录或粘贴商品链接') : uiText('搜索商品或粘贴商品链接');
  $('catalogWishBadge').hidden = !booth || !catalog.owned?.wishDrops;
  $('itchSync').reset();
  setCatalogFeed('');
  renderCatalogRecent();
}

function catalogRecent() {
  if (catalog.platform !== 'booth') return [];
  try {
    const rows = JSON.parse(localStorage.getItem(CATALOG_RECENT_KEY) || '[]');
    return Array.isArray(rows) ? rows.filter((r) => r && /^\d{1,20}$/.test(r.id)) : [];
  } catch {
    return [];
  }
}

// rememberCatalogRecent：看过详情的商品放到「最近浏览」最前面（同一件只留一条，最多 30 件）
function rememberCatalogRecent(row) {
  if (catalog.platform !== 'booth') return;
  const id = String(row.id || row.url?.match(/items\/(\d+)/)?.[1] || '');
  if (!/^\d{1,20}$/.test(id)) return;
  const entry = { id, name: row.name || '', url: 'https://booth.pm/ja/items/' + id, thumb: row.thumb || row.images?.[0] || '', shop: row.shop || '', price: row.price || '' };
  try {
    localStorage.setItem(CATALOG_RECENT_KEY, JSON.stringify([entry, ...catalogRecent().filter((r) => r.id !== id)].slice(0, 30)));
  } catch {}
  renderCatalogRecent();
}

function renderCatalogRecent() {
  const rows = catalogRecent();
  $('catalogRecent').hidden = !rows.length;
  $('catalogRecentRow').innerHTML = rows.map((r, i) => `<button type="button" class="catalog-recent-item" data-catalog-recent="${i}" title="${esc(r.name)}${r.price ? ' · ' + esc(r.price) : ''}">${r.thumb ? catalogImageHTML(r.thumb, r.name) : `<span>${esc(r.name.slice(0, 12))}</span>`}</button>`).join('');
}

// setCatalogFeed：「全部商品 / 关注新品 / 愿望单」切换按钮的状态；后两个不用筛选条件，筛选栏变淡
const CATALOG_FEEDS = {
  owned: { title: uiText('已拥有'), loading: uiText('读取个人记录…'), external: uiText('原站 ↗'), empty: uiText('可在商品详情中标记已拥有。') },
  follow: { title: uiText('关注店铺新品'), loading: uiText('正在读取关注店铺的新品…'), external: uiText('原站新品 ↗'), empty: uiText('关注的店铺最近没有新品。') },
  wish: { title: uiText('愿望单'), loading: uiText('正在读取 BOOTH 愿望单…'), external: uiText('原站愿望单 ↗'), empty: uiText('愿望单是空的。') },
};
function setCatalogFeed(feed) {
  catalog.feed = feed;
  $('payhipCatalogImport').hidden = catalog.platform !== 'payhip' || !!feed;
  for (const b of document.querySelectorAll('[data-catalog-feed]')) b.setAttribute('aria-pressed', String(b.dataset.catalogFeed === feed));
  const seg = document.querySelector('.catalog-feeds');
  seg?.classList.toggle('is-follow', feed === 'follow' || feed === 'owned');
  seg?.classList.toggle('is-wish', feed === 'wish');
  $('storeCatalogDialog').querySelector('.catalog-body').classList.toggle('is-follow', !!feed);
  const booth = catalog.platform === 'booth';
  $('catalogWishRefresh').hidden = !booth || feed !== 'wish';
  $('storeImport').hidden = booth || feed !== 'owned';
  if (!$('storeImport').hidden) showLibraryImport(catalog.platform);
  if ($('storeImport').hidden) {
    $('storeImport').open = false;
    resetLibraryImport();
  }
  showPayhipAccount(catalog.platform === 'payhip' && (feed === 'owned' || feed === 'wish'));
  showStoreFiles(feed === 'owned' && ['itch.io', 'gumroad'].includes(catalog.platform));
}

// 「愿望单」按钮上的降价件数
function renderCatalogWishBadge(n) {
  $('catalogWishBadge').hidden = !n;
  $('catalogWishBadge').textContent = n ? uiText`${n} 降价` : '';
}

function closeCatalog() {
  resetLibraryImport();
  showPayhipAccount(false);
  showStoreFiles(false);
  catalog.seq++;
  catalog.detailSeq++;
  catalog.controller?.abort();
  catalog.detailController?.abort();
  $('storeCatalogDialog').hidden = true;
  $('catalogResults').replaceChildren();
  clearProductBody($('catalogDetail'));
  $('catalogDetail').replaceChildren();
  catalog.rows = [];
  catalog.selected = null;
  catalog.detailRow = null;
  catalog.detailShown = null;
  document.body.style.overflow = catalog.priorOverflow;
  catalog.focus?.focus?.({ preventScroll: true });
}

// catalogLink：只放行 https 和本站链接，其他一律换成 #
function catalogLink(raw) {
  try {
    const u = new URL(raw, location.href);
    return u.protocol === 'https:' || u.origin === location.origin ? u.href : '#';
  } catch {
    return '#';
  }
}

function catalogImageHTML(src, name = '', media) {
  if (!src) return uiMarkup('<span class="catalog-noimage">暂无商品图</span>');
  const original = catalogLink(src);
  const token = media?.[src];
  const url = token ? 'api/store-media?id=' + encodeURIComponent(token) : original;
  return `<img src="${esc(url)}"${token ? ' data-original="' + esc(original) + '"' : ''} alt="${esc(name)}" loading="lazy" referrerpolicy="no-referrer" onload="this.classList.add('loaded')">`;
}

function catalogLibraryHTML(lib) {
  if (!lib) return uiMarkup('<span class="catalog-match">尚未查库</span>');
  const labels = { confirmed_match: uiText('库里已有 · 来源一致'), candidate_match: uiText('来源候选 · 待核对'), name_match: uiText('名称相似 · 待核对'), no_visible_match: uiText('库里未找到') };
  const tone = lib.status === 'confirmed_match' ? ' is-owned' : lib.status === 'no_visible_match' ? ' is-none' : '';
  return `<span class="catalog-match${tone}">${esc(labels[lib.status] || uiText('待核对'))}</span>`;
}

const yen = (n) => '¥ ' + Number(n).toLocaleString(uiLanguage);

// catalogOwnedKind：在「BOOTH 已购」里是买的、别人送的还是领的免费鸡蛋（买的优先）
function catalogOwnedKind(row) {
  const kinds = row.owned || [];
  const kind = ['purchase', 'gift', 'free'].find((k) => kinds.includes(k));
  return kind ? CATALOG_OWNED_KIND[kind] : '';
}

/* ---------- 左边的常用标签 ---------- */

function catalogTagLabel(tag) {
  const model = catalog.models?.find(([value]) => value === tag);
  if (model) return model[1];
  for (const g of CATALOG_TAG_GROUPS) for (const [value, label] of g.tags) if (value === tag) return label;
  return tag;
}

function catalogChips() {
  return [...$('catalogTagGroups').querySelectorAll('[data-catalog-chip][aria-pressed="true"]')];
}

function catalogTagButton([value, label, search], selected = false) {
  return `<button type="button" data-catalog-chip="${esc(value)}" aria-pressed="${selected}"${search ? ` data-model-search="${esc(search)}"` : ''}${value === label ? '' : uiMarkup` title="BOOTH 标签：${esc(value)}"`}>${esc(label)}</button>`;
}

function catalogModelKey(name) {
  return name.normalize('NFKC').trim().toLowerCase();
}

function catalogModelOptions() {
  const models = [], byName = new Map(), byTag = new Map();
  const add = (tag, name) => {
    const model = [tag, name, catalogModelKey(name + ' ' + tag)];
    models.push(model);
    byName.set(catalogModelKey(name), model);
    byTag.set(catalogModelKey(tag), model);
  };
  for (const [tag, name] of CATALOG_TAG_GROUPS[0].tags) add(tag, name);
  for (const avatar of [...(state.avatars || [])].sort((a, b) => nameCompare(a.name, b.name))) {
    const name = avatar.name.trim();
    const tag = avatar.ja?.trim() || name;
    if (!name) continue;
    const known = byName.get(catalogModelKey(name)) || byTag.get(catalogModelKey(tag));
    if (known) {
      // 同一模型保留已核对过的 BOOTH 标签，同时可以输入库内名称或别名找到它。
      known[2] += ' ' + catalogModelKey(name + ' ' + tag);
    } else add(tag, name);
  }
  return models;
}

function refreshCatalogModels() {
  const list = $('catalogModelOptions');
  if (!list) return;
  const active = list.querySelector('[aria-pressed="true"]');
  const tag = active?.dataset.catalogChip;
  const restoreFocus = list.contains(document.activeElement) && document.activeElement.dataset.catalogChip;
  const models = catalogModelOptions();
  if (tag && !models.some(([value]) => value === tag)) models.push([tag, active.textContent, active.dataset.modelSearch]);
  catalog.models = models;
  $('catalogModelCount').textContent = uiText`${models.length} 个`;
  list.innerHTML = models.map((model) => catalogTagButton(model, model[0] === tag)).join('');
  filterCatalogModels();
  if (restoreFocus) {
    [...list.querySelectorAll('button:not([hidden])')].find((button) => button.dataset.catalogChip === restoreFocus)?.focus({ preventScroll: true });
  }
}

function filterCatalogModels(resetScroll = false) {
  const list = $('catalogModelOptions');
  const terms = catalogModelKey($('catalogModelSearch').value).split(/\s+/).filter(Boolean);
  let found = false;
  for (const button of list.querySelectorAll('[data-model-search]')) {
    button.hidden = !terms.every((term) => button.dataset.modelSearch.includes(term));
    found ||= !button.hidden;
  }
  list.hidden = !found;
  $('catalogModelEmpty').textContent = found ? '' : uiText('没有匹配的模型');
  if (resetScroll) list.scrollTop = 0;
}

function renderCatalogTagGroups() {
  $('catalogTagGroups').innerHTML = CATALOG_TAG_GROUPS.map((g) => `<details class="catalog-tag-group" data-group="${g.id}"${g.open ? ' open' : ''}><summary>${esc(g.name)}<span class="catalog-tag-picked"></span>${g.id === 'model' ? '<span class="catalog-model-count" id="catalogModelCount"></span>' : ''}</summary>
    ${g.id === 'model' ? uiMarkup`<input type="search" id="catalogModelSearch" placeholder="搜索模型名" aria-label="筛选适配模型列表" aria-controls="catalogModelOptions" autocomplete="off">
    <div class="catalog-tag-presets catalog-model-options" id="catalogModelOptions" role="group" aria-label="可选模型"></div>
    <p class="catalog-model-empty" id="catalogModelEmpty" role="status"></p>` : `<div class="catalog-tag-presets">${g.tags.map((row) => catalogTagButton(row)).join('')}</div>`}</details>`).join('');
  refreshCatalogModels();
}

// pickCatalogChip：同一组里只留一个；再点一次取消。summary 上写着选了哪个，收起时也看得到
function pickCatalogChip(chip, on = chip.getAttribute('aria-pressed') !== 'true') {
  const group = chip.closest('.catalog-tag-group');
  for (const b of group.querySelectorAll('[data-catalog-chip]')) b.setAttribute('aria-pressed', String(on && b === chip));
  group.querySelector('.catalog-tag-picked').textContent = on ? chip.textContent : '';
}

function clearCatalogChips() {
  for (const b of catalogChips()) pickCatalogChip(b, false);
}

/* ---------- 读取 BOOTH 已购 ---------- */

function renderCatalogOwned(st = catalog.owned) {
  const box = $('catalogOwnedBox');
  if (!st) { box.innerHTML = ''; return; }
  let text, button = '';
  if (!st.hasCookie) {
    text = uiText('连上 BOOTH 账号后，买过的商品会标「已购」');
    button = uiMarkup('<button class="text-btn" type="button" data-catalog-owned>去连接 BOOTH 账号</button>');
  } else if (st.syncing) {
    text = `<span class="catalog-owned-spin" aria-hidden="true"></span>${esc(st.message || uiText('正在读取已购…'))}`;
  } else if (!st.synced) {
    text = st.error ? esc(st.error) : uiText('还没读取过已购');
    button = uiMarkup('<button class="text-btn" type="button" data-catalog-owned-sync>读取 BOOTH 已购</button>');
  } else {
    text = uiMarkup`已购 <b>${st.count.toLocaleString(uiLanguage)}</b> 件 · ${esc(timeAgo(st.synced))}读取${st.error ? `<br><span class="catalog-owned-error">${esc(st.error)}</span>` : ''}`;
    button = uiMarkup('<button class="text-btn" type="button" data-catalog-owned-sync>重新读取</button>');
  }
  box.innerHTML = uiMarkup`<strong>BOOTH 已购</strong><p>${text}</p>${button}${st.wishDrops ? uiMarkup`<button class="text-btn catalog-owned-wish" type="button" data-catalog-feed="wish">愿望单有 ${st.wishDrops} 件降价 →</button>` : ''}`;
  renderCatalogWishBadge(st.wishDrops || 0);
}

// syncCatalogOwned：让后台重新读一遍已购清单，读完把当前这页的已购标记刷新
async function syncCatalogOwned() {
  try {
    await ownedPost({ action: 'sync' });
  } catch (e) {
    toast(e.message);
    return;
  }
  const seq = catalog.seq;
  for (let i = 0; i < 400 && !$('storeCatalogDialog').hidden; i++) {
    const st = await api('api/store-catalog?owned=status').catch(() => null);
    if (!st || $('storeCatalogDialog').hidden) return;
    catalog.owned = st;
    renderCatalogOwned();
    if (!st.syncing) {
      if (seq === catalog.seq && !st.error) searchCatalog(catalog.page, true);
      return;
    }
    await new Promise((resolve) => setTimeout(resolve, 1500));
  }
}

// catalogReadFilters：筛选栏里填了的条件（空的不带）
function catalogReadFilters() {
  const tags = [...catalogChips().map((b) => b.dataset.catalogChip), $('catalogTag').value.trim()].filter(Boolean);
  const out = { category: $('catalogCategory').value, tag: tags.length ? tags : '', sort: $('catalogSort').value, min_price: $('catalogMin').value, max_price: $('catalogMax').value, type: $('catalogType').value };
  if ($('catalogVRChat').checked) out.vrchat = '1';
  if ($('catalogStock').checked) out.in_stock = 'true';
  if ($('catalogAdult').checked && !me.streamer) out.adult = 'include';
  return Object.fromEntries(Object.entries(out).filter(([, v]) => v !== ''));
}

// catalogFilterSummary：结果上方的已选条件标签和标题
function catalogFilterSummary() {
  const f = catalog.filters, labels = [];
  if (f.category) labels.push($('catalogCategory').selectedOptions[0]?.textContent || f.category);
  if (f.vrchat) labels.push('VRChat');
  for (const tag of f.tag || []) labels.push('#' + catalogTagLabel(tag));
  if (f.min_price !== undefined || f.max_price !== undefined) labels.push('¥ ' + (f.min_price || '0') + ' — ' + (f.max_price ?? uiText('不限')));
  if (f.type) labels.push(uiText('下载商品'));
  if (f.in_stock) labels.push(uiText('仅有货'));
  if (f.adult) labels.push(uiText('含 R18'));
  $('catalogActiveFilters').innerHTML = labels.map((v) => `<span>${esc(v)}</span>`).join('');
  if (catalog.feed) labels.length = 0;
  $('catalogActiveFilters').innerHTML = labels.map((v) => `<span>${esc(v)}</span>`).join('');
  $('catalogResultTitle').textContent = catalog.feed ? CATALOG_FEEDS[catalog.feed].title : catalog.query
    ? catalog.query + uiText(' · 搜索结果')
    : f.category ? $('catalogCategory').selectedOptions[0].textContent + uiText(' · 商品') : f.vrchat ? uiText('VRChat 商品') : uiText('全部商品');
}

// catalogShopLayout：选中商品时右边留出详情栏
function catalogShopLayout() {
  const ws = $('storeCatalogDialog').querySelector('.catalog-workspace'), was = ws.classList.contains('has-detail');
  ws.classList.toggle('has-detail', catalog.selected !== null);
  if (!was && catalog.selected !== null) catalogReplay($('catalogDetail'), 'is-entering', 600);
}

/* ---------- 动效（系统开了「减少动态效果」时 CSS 不播放，飞图也跳过） ---------- */

const catalogCalm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

// catalogReplay：重新播放一次 cls 对应的入场动画，ms 后去掉
function catalogReplay(el, cls, ms) {
  if (!el) return;
  el.classList.remove(cls);
  void el.offsetWidth;
  el.classList.add(cls);
  clearTimeout(el[cls + 'Timer']);
  el[cls + 'Timer'] = setTimeout(() => el.classList.remove(cls), ms);
}

// catalogFly：点开商品时，卡片封面「飞」到详情大图的位置（只在两边都在屏幕上时）
function catalogFly(fromImg) {
  const to = $('catalogDetail').querySelector('.cd-main');
  if (!fromImg || !to || catalogCalm() || !fromImg.complete || !fromImg.naturalWidth) return;
  const a = fromImg.getBoundingClientRect(), b = to.getBoundingClientRect();
  if (!a.width || !b.width || b.bottom < 0 || b.top > innerHeight) return;
  const side = Math.min(b.width, b.height);
  const ghost = fromImg.cloneNode();
  ghost.removeAttribute('onload');
  ghost.className = 'catalog-fly';
  Object.assign(ghost.style, { left: a.left + 'px', top: a.top + 'px', width: a.width + 'px', height: a.height + 'px' });
  document.body.append(ghost);
  to.classList.add('is-landing');
  const move = `translate(${b.left + (b.width - side) / 2 - a.left}px, ${b.top + (b.height - side) / 2 - a.top}px) scale(${side / a.width})`;
  ghost.animate([{ transform: 'none' }, { transform: move }], { duration: 460, easing: 'cubic-bezier(.2,.8,.2,1)' })
    .finished.catch(() => {}).finally(() => { ghost.remove(); $('catalogDetail').querySelector('.cd-main')?.classList.remove('is-landing'); });
}

// catalogTilt：鼠标在卡片上移动时轻微 3D 倾斜，封面上的高光跟着鼠标走
function catalogTilt(e) {
  const card = e.target.closest('.catalog-card:not(.is-skeleton)');
  if (catalogTilt.card && catalogTilt.card !== card) catalogTilt.card.style.cssText = '';
  catalogTilt.card = card;
  if (!card || e.pointerType !== 'mouse' || catalogCalm()) return;
  const r = card.getBoundingClientRect(), x = (e.clientX - r.left) / r.width, y = (e.clientY - r.top) / r.height;
  card.style.setProperty('--rx', ((0.5 - y) * 8).toFixed(2) + 'deg');
  card.style.setProperty('--ry', ((x - 0.5) * 10).toFixed(2) + 'deg');
  card.style.setProperty('--gx', (x * 100).toFixed(1) + '%');
  card.style.setProperty('--gy', (y * 100).toFixed(1) + '%');
}

// closeCatalogDetail：收起右边的详情
function closeCatalogDetail() {
  catalog.detailShown = null;
  catalog.detailSeq++;
  catalog.detailController?.abort();
  catalog.detailRow = null;
  catalog.selected = null;
  renderCatalogRows();
  clearProductBody($('catalogDetail'));
  $('catalogDetail').replaceChildren();
}

// catalogKey：商店打开时的键盘——Esc 先收起详情再关商店；看详情时 ← → 换上一件 / 下一件
function catalogKey(event) {
  if (event.key === 'Escape') {
    if (catalog.selected !== null) closeCatalogDetail(); else closeCatalog();
    return;
  }
  if (event.target.closest?.('input, textarea, select') || catalog.selected === null || catalog.selected < 0) return;
  const step = event.key === 'ArrowRight' ? 1 : event.key === 'ArrowLeft' ? -1 : 0;
  const next = catalog.selected + step;
  if (!step || next < 0 || next >= catalog.rows.length) return;
  event.preventDefault();
  selectCatalogCard(next);
  document.querySelector(`[data-catalog-card="${next}"]`)?.scrollIntoView({ block: 'nearest', behavior: catalogCalm() ? 'auto' : 'smooth' });
}

function catalogResetFilters(vrchat = false) {
  $('catalogFilters').reset();
  clearCatalogChips();
  filterCatalogModels(true);
  $('catalogVRChat').checked = vrchat;
  $('catalogSort').value = 'popularity';
}

async function catalogRequest(params, signal) {
  // 数组（几个标签）展开成同名的几个参数
  const query = new URLSearchParams(Object.entries(params).flatMap(([k, v]) => (Array.isArray(v) ? v.map((x) => [k, x]) : [[k, v]])));
  const response = await fetch('api/store-catalog?' + query, { signal, credentials: 'same-origin', headers: { 'X-VRC-Request': '1' } });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || uiText('商店读取失败'));
  if (data.media) for (const card of data.cards || []) card.media = data.media;
  return data;
}

function renderCatalogRows() {
  const enter = catalog.animateRows;
  catalog.animateRows = false;
  // 同一批结果只是换了选中的：原地改选中状态，不重画（重画会让所有封面重新淡入）
  const cards = $('catalogResults').querySelectorAll('[data-catalog-card]');
  if (!enter && catalog.renderedRows === catalog.rows && cards.length === catalog.rows.length && cards.length) {
    cards.forEach((card, i) => {
      card.classList.toggle('selected', catalog.selected === i);
      card.setAttribute('aria-pressed', String(catalog.selected === i));
    });
    catalogShopLayout();
    return;
  }
  catalog.renderedRows = catalog.rows;
  $('catalogResults').innerHTML = catalog.rows.map((row, i) => [
    `<button class="catalog-card${catalog.selected === i ? ' selected' : ''}${enter ? ' enter' : ''}" type="button" data-catalog-card="${i}" aria-pressed="${catalog.selected === i}"${enter ? ` style="--i:${Math.min(i, 24)}"` : ''}>`,
    `<div class="catalog-cover">${catalogImageHTML(row.thumb, '', row.media)}${catalogLibraryHTML(row.library)}${catalogOwnedKind(row) ? `<span class="catalog-owned-tag">${catalogOwnedKind(row)}</span>` : ''}${row.drop ? uiMarkup`<span class="catalog-drop-tag">降 ${yen(row.drop.from - row.drop.to)}</span>` : ''}</div>`,
    `<div class="catalog-card-body"><strong>${esc(row.name)}</strong><span class="catalog-card-meta"><span class="catalog-shop">${esc(row.shop || catalogLabel())}</span><span class="catalog-price">${row.drop ? `<s>${yen(row.drop.from)}</s> ` : ''}${esc(row.price || uiText('详情'))}</span></span></div>`,
    '</button>',
  ].join('')).join('');
  catalogShopLayout();
  $('catalogPrev').disabled = catalog.page <= 1;
  $('catalogNext').disabled = !catalog.more || catalog.page >= 100;
  $('catalogPage').textContent = uiText('第 ') + catalog.page + uiText(' 页');
  $('storeCatalogDialog').querySelector('.catalog-pagination').hidden = !catalog.rows.length;
}

// catalogSkeleton：读取中先摆满一屏灰色占位卡片（按窗口大小估算列数和行数），不让页面看起来像空的
function catalogSkeleton() {
  const count = Math.max(12, Math.ceil(innerWidth / 170) * Math.ceil(innerHeight / 260));
  $('catalogResults').innerHTML = '<div class="catalog-card is-skeleton" aria-hidden="true"><div class="catalog-cover"></div><div class="catalog-card-body"><i></i><i></i></div></div>'.repeat(count);
  $('storeCatalogDialog').querySelector('.catalog-pagination').hidden = true;
}

// renderCatalogDetail：照 BOOTH 商品页的顺序排——大图 + 缩略图、分类、商品名、店铺、价格，
// 再是库内对应、购买选项、标签和商品介绍。标签多时先显示 12 个。
function renderCatalogDetail(row, loading = false) {
  const imgs = row.images?.length ? row.images : row.thumb ? [row.thumb] : [];
  const tags = row.tags || [];
  const matches = row.library?.matches || [];
  const shop = row.shop || '';
  const shown = $('catalogDetail').querySelector('.cd-main img.loaded')?.getAttribute('src'); // 读完资料重画时，同一张大图不再淡入一次
  const again = catalog.detailShown === row.url; // 同一件商品重画（读完资料）：不重播入场、盖章和价格滚动
  catalog.detailShown = row.url;
  const owned = row.library?.status === 'confirmed_match';
  const price = (v) => (v.soldOut ? uiMarkup('<b class="cd-sold">售罄</b>') : v.price ? `<b>¥ ${esc(Number(v.price).toLocaleString(uiLanguage))}</b>` : uiMarkup('<b class="cd-free">免费</b>'));
  clearProductBody($('catalogDetail'));
  $('catalogDetail').innerHTML = [
    uiMarkup('<div class="cd-bar"><button type="button" class="text-btn catalog-detail-close" data-catalog-detail-close>× 收起</button>'),
    uiMarkup`<a class="btn" target="_blank" rel="noopener noreferrer" href="${esc(catalogLink(row.url))}" data-magnet>在 ${esc(catalogLabel())} 打开 ↗</a></div>`,
    `<div class="cd-gallery${owned ? ' has-stamp' : ''}"><div class="cd-main">${catalogImageHTML(imgs[0] || '', row.name, row.media)}</div>`,
    owned ? uiMarkup`<span class="cd-stamp${again ? ' still' : ''}" aria-hidden="true">库里已有</span>` : '',
    imgs.length > 1 ? `<div class="cd-thumbs">${imgs.map((src, i) => uiMarkup`<button type="button" class="${i ? '' : 'on'}" data-catalog-shot="${i}" aria-label="第 ${i + 1} 张图">${catalogImageHTML(src, '', row.media)}</button>`).join('')}</div>` : '',
    '</div>',
    row.category ? `<p class="cd-cat">${esc(row.category)}</p>` : '',
    `<h3 class="cd-title">${esc(row.name)}</h3>`,
    shop ? `<p class="cd-shop"><span class="cd-shop-icon" aria-hidden="true">${esc([...shop][0])}</span><span class="catalog-shop">${esc(shop)}</span></p>` : '',
    row.price ? `<p class="cd-price">${esc(row.price)}</p>` : '',
    loading ? uiMarkup('<p class="cd-loading" role="status">正在读取商品详情…</p>') : '',
    catalog.platform !== 'booth' ? storeShelfActions(row, loading) : catalogOwnedKind(row) ? uiMarkup`<p class="cd-owned">在你的 BOOTH 已购里 · ${catalogOwnedKind(row)}</p>` : '',
    row.drop ? uiMarkup`<p class="cd-drop">愿望单降价：<s>${yen(row.drop.from)}</s> → <b>${yen(row.drop.to)}</b>，便宜了 ${yen(row.drop.from - row.drop.to)}（${esc(new Date(row.drop.at * 1000).toLocaleDateString(uiLanguage))} 发现）</p>` : '',
    uiMarkup`<section class="cd-lib">${catalogLibraryHTML(row.library)}${matches.map((m) => `<a href="${esc(m.libraryUrl)}" target="_blank" rel="noopener">${esc(m.name)}</a>`).join('') || (row.library ? uiMarkup('<p>当前可见素材中未找到对应项。</p>') : '')}<small>名称相似不代表同一商品；版本与来源由你核对。</small></section>`,
    (row.variants || []).length ? uiMarkup`<section class="cd-section"><h4>购买选项 <small>${row.variants.length}</small></h4><div class="catalog-variants">${row.variants.map((v) => `<div class="cd-var"><span>${esc(v.name)}</span>${price(v)}</div>`).join('')}</div></section>` : '',
    tags.length ? uiMarkup`<section class="cd-section"><h4>标签</h4><div class="catalog-detail-tags${tags.length > 12 ? ' is-collapsed' : ''}">${tags.map((t) => `<button type="button" data-catalog-tag="${esc(t)}"># ${esc(t)}</button>`).join('')}${tags.length > 12 ? uiMarkup`<button type="button" class="cd-more" data-catalog-moretags>+${tags.length - 12} 个</button>` : ''}</div></section>` : '',
    row.body?.nodes?.length ? uiMarkup('<section class="cd-section"><h4>商品介绍</h4><div class="catalog-rich"></div></section>') :
    row.desc ? uiMarkup`<section class="cd-section"><h4>商品介绍</h4><p class="catalog-description">${esc(row.desc)}</p></section>` : '',
    `<p class="catalog-detail-message" role="status">${esc(row.notice || '')}</p>`,
  ].join('');
  const rich = $('catalogDetail').querySelector('.catalog-rich');
  if (rich) renderProductBody(rich, row.body, null, row.media);
  const main = $('catalogDetail').querySelector('.cd-main img');
  if (shown && main?.getAttribute('src') === shown) main.classList.add('loaded');
  if (again) $('catalogDetail').classList.remove('is-fresh');
  else catalogCountUp($('catalogDetail').querySelector('.cd-price'));
}

// catalogCountUp：价格从 0 滚到实际金额（「¥ 1,200~」只滚数字部分）
function catalogCountUp(el) {
  const m = el?.textContent.match(/^(\D*)([\d,]+)(.*)$/);
  if (!m || catalogCalm()) return;
  const target = Number(m[2].replace(/,/g, ''));
  if (!target) return;
  const start = performance.now(), dur = Math.min(900, 380 + String(target).length * 80);
  const tick = (now) => {
    if (!el.isConnected) return;
    const t = Math.min(1, (now - start) / dur), v = Math.round(target * (1 - Math.pow(1 - t, 3)));
    el.textContent = m[1] + v.toLocaleString(uiLanguage) + m[3];
    if (t < 1) requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

// catalogMagnet：鼠标靠近带 data-magnet 的按钮时，按钮被轻轻吸过去一点；离开弹回
function catalogMagnet(e) {
  const near = e.pointerType === 'mouse' && !catalogCalm();
  for (const b of $('storeCatalogDialog').querySelectorAll('[data-magnet]')) {
    const r = b.getBoundingClientRect(), dx = e.clientX - (r.left + r.width / 2), dy = e.clientY - (r.top + r.height / 2);
    const pull = near && Math.abs(dx) < r.width / 2 + 28 && Math.abs(dy) < r.height / 2 + 22;
    b.style.transform = pull ? `translate(${(dx * 0.2).toFixed(1)}px, ${(dy * 0.3).toFixed(1)}px)` : '';
  }
}

// selectCatalogCard：选中一个商品，先用卡片上已有的内容画详情，再读完整资料（读过的不再读）
async function selectCatalogCard(index) {
  if (catalog.rows[index]) await selectCatalogRow(catalog.rows[index], index);
}

// selectCatalogRow：index 为 -1 时是网格外的商品（最近浏览），读到的详情存在 catalog.detailRow
async function selectCatalogRow(row, index) {
  catalog.detailController?.abort();
  catalog.detailController = new AbortController();
  const signal = catalog.detailController.signal, seq = ++catalog.detailSeq, parent = catalog.seq;
  const from = index >= 0 && catalog.selected !== index ? document.querySelector(`[data-catalog-card="${index}"] .catalog-cover img`) : null;
  catalog.selected = index;
  catalog.detailRow = row;
  renderCatalogRows();
  catalog.detailShown = null; // 新选的商品：入场、盖章、价格滚动都重新播放
  renderCatalogDetail(row, !row.detailLoaded);
  catalogReplay($('catalogDetail'), 'is-fresh', 700);
  catalogFly(from);
  rememberCatalogRecent(row);
  if (innerWidth <= 700) $('catalogDetail').scrollIntoView({ block: 'start' });
  if (row.detailLoaded) return;
  try {
    const d = await catalogRequest({ platform: catalog.platform, url: row.url }, signal);
    if (seq !== catalog.detailSeq || parent !== catalog.seq) return;
    if (d.status === 'ok' && d.cards?.length) {
      const merged = { ...row, ...d.cards[0], detailLoaded: true, notice: d.notice, changed: Boolean(d.cards[0].changed) };
      if (d.notice && row.name) merged.name = row.name;
      if (!d.notice && (merged.owned?.length || merged.wished) && merged.needsBaseline) {
        const { url, name, shop, thumb, desc, price } = merged;
        try {
          await sourcePost('api/store-shelf', { platform: catalog.platform, action: 'baseline', card: { url, name, shop, thumb, desc, price } });
          if (seq !== catalog.detailSeq || parent !== catalog.seq) return;
          merged.needsBaseline = false;
        } catch (error) {
          if (seq !== catalog.detailSeq || parent !== catalog.seq) return;
          merged.notice = error.message;
        }
      }
      if (index >= 0) catalog.rows[index] = merged;
      catalog.detailRow = merged;
      renderCatalogDetail(merged);
      rememberCatalogRecent(merged);
    } else {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = d.notice || uiText('详情暂时无法读取，请在原站查看');
      $('catalogRetry').hidden = d.status !== 'unavailable';
    }
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.detailSeq && parent === catalog.seq) {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = e.message;
    }
  }
}

// searchCatalog：retain 为真时沿用上次的搜索词和筛选（翻页、重试），否则从表单重新读
async function searchCatalog(page = 1, retain = false, savedPayhipCards = null) {
  $('catalogExternal').textContent = uiText('原站搜索 ↗');
  if (!retain && catalog.platform === 'booth') {
    $('catalogMax').setCustomValidity('');
    if (!$('catalogFilters').reportValidity()) return;
    if ($('catalogMin').value !== '' && $('catalogMax').value !== '' && Number($('catalogMin').value) > Number($('catalogMax').value)) {
      $('catalogMax').setCustomValidity(uiText('最高价格不能低于最低价格'));
      $('catalogMax').reportValidity();
      return;
    }
  }
  catalog.controller?.abort();
  catalog.detailController?.abort();
  catalog.detailSeq++;
  catalog.controller = new AbortController();
  const signal = catalog.controller.signal, seq = ++catalog.seq;
  if (!retain) {
    catalog.query = $('catalogQuery').value.trim();
    catalog.filters = catalog.platform === 'booth' ? catalogReadFilters() : {};
    setCatalogFeed('');
  }
  const feed = CATALOG_FEEDS[catalog.feed], refresh = catalog.wishRefresh;
  catalog.wishRefresh = false;
  catalog.page = page;
  catalog.total = null;
  catalog.more = false;
  catalog.selected = null;
  catalog.rows = [];
  catalogShopLayout();
  catalogFilterSummary();
  $('catalogCount').textContent = '';
  $('catalogBusy').hidden = false;
  $('catalogStatus').textContent = feed ? (catalog.platform === 'booth' ? feed.loading : uiText('正在读取个人记录…')) : uiText('正在搜索 ') + catalogLabel() + '…';
  catalogSkeleton();
  clearProductBody($('catalogDetail'));
  $('catalogDetail').innerHTML = uiMarkup('<p class="catalog-placeholder">选择商品，查看图片、介绍和库里是否已有。</p>');
  $('catalogExternal').removeAttribute('href');
  $('catalogRetry').hidden = true;
  $('catalogPrev').disabled = true;
  $('catalogNext').disabled = true;
  try {
    const d = savedPayhipCards
      ? await sourcePost('api/store-catalog?platform=payhip&import=catalog', { cards: savedPayhipCards })
      : await catalogRequest(feed ? { platform: catalog.platform, feed: catalog.feed, page, ...(refresh ? { refresh: '1' } : {}) } : { platform: catalog.platform, q: catalog.query, page, ...catalog.filters }, signal);
    if (seq !== catalog.seq || $('storeCatalogDialog').hidden) return;
    if (d.owned) { catalog.owned = d.owned; renderCatalogOwned(); }
    catalog.rows = d.cards || [];
    catalog.more = !!d.more;
    catalog.total = Number.isInteger(d.total) && d.total >= 0 ? d.total : null;
    if (d.url) $('catalogExternal').href = catalogLink(d.url);
    if (feed) $('catalogExternal').textContent = catalog.platform === 'booth' ? feed.external : uiText('打开原站 ↗');
    if (d.wish) {
      renderCatalogWishBadge(d.wish.drops);
      if (catalog.owned) catalog.owned.wishDrops = d.wish.drops;
    }
    $('catalogCount').textContent = catalog.total !== null ? uiText('共 ') + catalog.total.toLocaleString(uiLanguage) + uiText(' 件 · 本页 ') + catalog.rows.length + uiText(' 件') : uiText('本页 ') + catalog.rows.length + uiText(' 件');
    catalog.animateRows = true;
    renderCatalogRows();
    $('catalogRetry').hidden = d.status !== 'unavailable';
    $('catalogStatus').textContent = d.notice || (d.wish ? uiText`${d.wish.drops ? uiText`${d.wish.drops} 件降价，排在最前 · ` : ''}${timeAgo(d.wish.synced)}读取${d.wish.error ? uiText(' · 上次自动读取失败：') + d.wish.error : ''}` : catalog.rows.length ? uiText('点击商品查看详情与库内对应；价格以商品页各档位为准') : uiText('没有找到匹配结果'));
    if (d.status === 'need_login') {
      $('catalogStatus').textContent = '';
      $('catalogCount').textContent = '';
    }
    if (d.status === 'need_login') $('catalogResults').innerHTML = uiMarkup`<div class="catalog-empty">${esc(d.notice)}<br><button class="btn" type="button" data-catalog-owned>打开「BOOTH 已购」</button></div>`;
    else if (!catalog.rows.length) $('catalogResults').innerHTML = `<div class="catalog-empty">${esc(d.notice || (feed ? feed.empty : uiText('试试商品名、作者或商品号。')))}</div>`;
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.seq) {
      $('catalogResults').replaceChildren();
      $('catalogStatus').textContent = e.message;
      $('catalogRetry').hidden = false;
    }
  } finally {
    if (seq === catalog.seq) $('catalogBusy').hidden = true;
  }
}

// openStoreBrowser：商店的入口（侧栏「BOOTH 商店」、素材详情「在 BOOTH 查找」）。素材已确认 BOOTH 号时直接打开那件商品的详情，不先搜索
async function openStoreBrowser(item = null) {
  if (!can('booth') || isGuestUser()) {
    toast(uiText('需要商品来源与 BOOTH 权限'));
    return;
  }
  if (!$('storeBrowserDialog').hidden) closeStoreBrowser();
  if ($('storeCatalogDialog').hidden) {
    catalog.priorOverflow = document.body.style.overflow;
    catalog.focus = document.activeElement;
  }
  $('storeCatalogDialog').hidden = false;
  catalogReplay($('storeCatalogDialog'), 'is-opening', 800);
  document.body.style.overflow = 'hidden';
  catalogResetFilters(true);
  refreshCatalogModels();
  setCatalogPlatform('booth');
  $('catalogQuery').value = item ? shopMaterialQuery(item) : '';
  $('catalogMaterial').textContent = item ? uiText('当前素材：') + shownTitle(item) : uiText('搜索商品，核对图片与素材库对应');
  if (item?.booth) {
    catalog.controller?.abort();
    catalog.detailController?.abort();
    catalog.seq++;
    catalog.query = $('catalogQuery').value;
    catalog.filters = catalog.platform === 'booth' ? catalogReadFilters() : {};
    catalog.total = null;
    catalogFilterSummary();
    $('catalogCount').textContent = '';
    catalog.page = 1;
    catalog.more = false;
    catalog.rows = [{ id: String(item.booth), name: item.boothName || shownTitle(item), url: boothURL(item.booth) }];
    $('catalogExternal').href = boothURL(item.booth);
    $('catalogStatus').textContent = uiText('已确认的 BOOTH 商品');
    $('catalogBusy').hidden = true;
    $('catalogRetry').hidden = true;
    await selectCatalogCard(0);
  } else await searchCatalog();
}

function bindStoreCatalog() {
  $('storeTabs').addEventListener('click', (event) => {
    const tab = event.target.closest('[data-store]');
    if (!tab || tab.dataset.store === catalog.platform) return;
    if ($('catalogQuery').value.startsWith('https://')) $('catalogQuery').value = '';
    setCatalogPlatform(tab.dataset.store);
    searchCatalog();
  });
  $('catalogDetail').addEventListener('click', updateStoreShelf);
  bindStoreFiles();
  bindPayhipAccount();
  bindPayhipImport();
  bindLibraryImport();
  $('catalogAdult').disabled = me.streamer;
  renderCatalogTagGroups();
  $('catalogModelSearch').addEventListener('input', () => filterCatalogModels(true));
  $('catalogModelSearch').addEventListener('keydown', (event) => {
    if (event.key === 'Enter' && !event.isComposing) {
      event.preventDefault();
      $('catalogModelOptions').querySelector('button:not([hidden])')?.focus();
    }
  });
  $('storeCatalogDialog').addEventListener('error', (e) => {
    if (e.target.tagName !== 'IMG' || e.target.classList.contains('product-inline-image')) return;
    if (e.target.dataset.original) {
      e.target.src = e.target.dataset.original;
      delete e.target.dataset.original;
      return;
    }
    const span = document.createElement('span');
    span.className = 'catalog-noimage';
    span.textContent = uiText('图片暂时无法加载');
    e.target.replaceWith(span);
  }, true);
  $('catalogClose').addEventListener('click', closeCatalog);
  $('catalogFilterToggle').addEventListener('click', () => {
    const open = $('catalogFilters').classList.toggle('is-open');
    $('catalogFilterToggle').setAttribute('aria-expanded', String(open));
    $('catalogFilterToggle').textContent = open ? uiText('收起商品筛选') : uiText('展开商品筛选');
  });
  $('catalogSearch').addEventListener('submit', (e) => {
    e.preventDefault();
    searchCatalog();
  });
  $('catalogFilters').addEventListener('submit', (e) => {
    e.preventDefault();
    searchCatalog();
  });
  $('catalogMin').addEventListener('input', () => $('catalogMax').setCustomValidity(''));
  $('catalogMax').addEventListener('input', () => $('catalogMax').setCustomValidity(''));
  $('catalogSort').addEventListener('change', () => searchCatalog());
  $('catalogCategory').addEventListener('change', () => searchCatalog());
  $('catalogReset').addEventListener('click', () => {
    catalogResetFilters();
    searchCatalog();
  });
  $('catalogFree').addEventListener('click', () => {
    $('catalogMin').value = '';
    $('catalogMax').value = '0';
    $('catalogMax').setCustomValidity('');
    searchCatalog();
  });
  $('storeCatalogDialog').addEventListener('click', (e) => {
    const tag = e.target.closest('[data-catalog-tag]');
    if (tag && catalog.platform !== 'booth') {
      $('catalogQuery').value = tag.dataset.catalogTag;
      searchCatalog();
      return;
    }
    if (tag) {
      clearCatalogChips();
      const chip = [...$('catalogTagGroups').querySelectorAll('[data-catalog-chip]')].find((b) => b.dataset.catalogChip === tag.dataset.catalogTag);
      $('catalogTag').value = chip ? '' : tag.dataset.catalogTag;
      if (chip) pickCatalogChip(chip, true);
      searchCatalog();
    }
    const chip = e.target.closest('[data-catalog-chip]');
    if (chip) {
      pickCatalogChip(chip);
      searchCatalog();
    }
    if (e.target.closest('[data-catalog-owned-sync]')) {
      catalog.owned = { ...catalog.owned, syncing: true, message: '' };
      renderCatalogOwned();
      syncCatalogOwned();
    }
    const shot = e.target.closest('[data-catalog-shot]');
    if (shot) {
      const img = shot.querySelector('img'), main = $('catalogDetail').querySelector('.cd-main');
      if (img && main) main.innerHTML = catalogImageHTML(img.dataset.original || img.getAttribute('src'), '', catalog.detailRow?.media);
      for (const b of shot.parentElement.children) b.classList.toggle('on', b === shot);
    }
    if (e.target.closest('[data-catalog-moretags]')) {
      const box = e.target.closest('.catalog-detail-tags');
      box.classList.remove('is-collapsed');
      e.target.closest('[data-catalog-moretags]').remove();
    }
    const feed = e.target.closest('[data-catalog-feed]');
    if (feed && feed.dataset.catalogFeed !== catalog.feed) {
      if (feed.dataset.catalogFeed) {
        setCatalogFeed(feed.dataset.catalogFeed);
        searchCatalog(1, true);
      } else searchCatalog();
    }
    const recent = e.target.closest('[data-catalog-recent]');
    if (recent) {
      const row = catalogRecent()[Number(recent.dataset.catalogRecent)];
      const index = row ? catalog.rows.findIndex((r) => String(r.id) === row.id) : -1;
      if (row) selectCatalogRow(index >= 0 ? catalog.rows[index] : { ...row }, index);
    }
    if (e.target.closest('[data-catalog-owned]')) {
      closeCatalog();
      openOwned();
    }
    if (e.target.closest('[data-catalog-detail-close]')) closeCatalogDetail();
  });
  $('catalogRecentClear').addEventListener('click', () => {
    try {
      localStorage.removeItem(CATALOG_RECENT_KEY);
    } catch {}
    renderCatalogRecent();
  });
  $('catalogPrev').addEventListener('click', () => searchCatalog(catalog.page - 1, true));
  $('catalogNext').addEventListener('click', () => searchCatalog(catalog.page + 1, true));
  $('catalogRetry').addEventListener('click', () => searchCatalog(catalog.page, true));
  $('catalogWishRefresh').addEventListener('click', () => {
    catalog.wishRefresh = true;
    searchCatalog(1, true);
  });
  $('catalogResults').addEventListener('pointermove', catalogTilt);
  $('storeCatalogDialog').addEventListener('pointermove', catalogMagnet);
  $('storeCatalogDialog').addEventListener('pointerleave', (e) => catalogMagnet({ pointerType: 'none' }));
  $('catalogResults').addEventListener('pointerleave', () => { if (catalogTilt.card) catalogTilt.card.style.cssText = ''; catalogTilt.card = null; });
  $('catalogResults').addEventListener('click', (e) => {
    const card = e.target.closest('[data-catalog-card]');
    if (card) selectCatalogCard(Number(card.dataset.catalogCard));
  });
}

function storeShelfActions(row, loading) {
  if (loading) return '';
  const owned = Boolean(row.owned?.length);
  const message = row.changed ? uiText('商品名称、价格或介绍有变化') : '';
  const download = {
    gumroad: ['https://gumroad.com/library', uiText('前往购买库下载')],
    'itch.io': ['https://itch.io/my-purchases', uiText('前往购买库下载')],
    payhip: ['https://payhip.com/' + encodeURIComponent(row.payhipShop || '') + '/b-account', uiText('前往购买库下载')],
    jinxxy: ['https://jinxxy.com/my/inventory', uiText('前往购买库下载')],
  }[catalog.platform];
  return uiMarkup`<div class="store-shelf-actions">
    ${row.remoteWish ? uiMarkup('<small>已在 Payhip 愿望单中</small>') : ''}
    ${catalog.platform === 'payhip' ? uiMarkup('<button class="text-btn" type="button" data-payhip-open>在专用浏览器打开</button>') : ''}
    <button class="btn" type="button" data-shelf="wish">${row.wished ? uiText('移出愿望单') : uiText('加入愿望单')}</button>
    ${row.synced ? uiMarkup('<span>已从 ') + esc(catalogLabel()) + uiMarkup(' 同步</span>') : `<button class="btn" type="button" data-shelf="owned">${owned ? uiText('取消已拥有') : uiText('标记已拥有')}</button>`}
    ${owned && catalog.platform === 'payhip' && !row.payhipShop ? uiMarkup('<small>请通过 Payhip 购买邮件中的下载链接获取文件。</small>') : owned ? `<a class="btn" href="${esc(catalogLink(download[0]))}" target="_blank" rel="noopener noreferrer">${download[1]} ↗</a>` : ''}
    ${row.wished || owned ? uiMarkup('<button class="text-btn" type="button" data-shelf="check">检查商品更新</button>') : ''}
    ${message ? uiMarkup`<small>${message}</small><button class="text-btn" type="button" data-shelf="ack">标为已读</button>` : ''}
    <small>愿望单和手动标记仅保存在当前素材库账号。</small>
  </div>`;
}

async function updateStoreShelf(event) {
  const button = event.target.closest('[data-shelf]');
  const row = catalog.detailRow;
  if (!button || !row) return;
  const action = button.dataset.shelf;
  if (action === 'check') {
    row.detailLoaded = false;
    await selectCatalogRow(row, catalog.selected);
    if (catalog.detailRow?.url === row.url && catalog.detailRow.detailLoaded && !catalog.detailRow.notice && !catalog.detailRow.changed) toast(uiText('未检测到商品资料变化'));
    return;
  }
  const platform = catalog.platform;
  const enabled = action === 'wish' ? !row.wished : !row.owned?.length;
  const { url, name, shop, thumb, desc, price } = row;
  button.disabled = true;
  try {
    await sourcePost('api/store-shelf', { platform, action, enabled, card: { url, name, shop, thumb, desc, price } });
    if (catalog.detailRow !== row || catalog.platform !== platform) return;
    if (action === 'wish') row.wished = enabled;
    if (action === 'owned') row.owned = enabled ? ['purchase'] : [];
    if (action === 'ack') row.changed = false;
    if (!enabled && action === catalog.feed) {
      await searchCatalog(catalog.rows.length === 1 ? Math.max(1, catalog.page - 1) : catalog.page, true);
      return;
    }
    catalog.renderedRows = null;
    renderCatalogRows();
    renderCatalogDetail(row);
  } catch (error) { toast(error.message); }
  finally { button.disabled = false; }
}
