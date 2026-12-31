'use strict';
// 「标签」页：按分组浏览整理过的中文标签（tagdict.go），点一个筛出本地带这个标签的素材；
// 另有「店铺」「模型素材表」两栏。还有搜索框下面的标签提示、列表上方的标签条、「随机」排序。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const tagPage = { data: null, filter: '', tab: 'tags', shops: null, gap: null };

// 当季：月份 → 「季节」组里的标签（有素材的才显示）
const SEASON_TAGS = {
  1: ['新年', '冬天', '旧历新年'], 2: ['情人节', '冬天', '旧历新年'], 3: ['春天'], 4: ['春天'], 5: ['春天', '夏天'],
  6: ['夏天'], 7: ['夏天', '夏日祭'], 8: ['夏天', '夏日祭'], 9: ['秋天'], 10: ['万圣节', '秋天'], 11: ['秋天', '冬天'], 12: ['圣诞', '冬天'],
};

async function loadTagData() {
  tagPage.data = await api('api/tags');
  return tagPage.data;
}

async function openTagPage() {
  $('tagPage').hidden = false;
  document.body.style.overflow = 'hidden';
  $('tagSearch').value = tagPage.filter = '';
  showTagTab(tagPage.tab);
  $('tagSearch').focus({ preventScroll: true });
}

function closeTagPage() {
  $('tagPage').hidden = true;
  document.body.style.overflow = '';
}

const TAG_TAB_HINT = {
  tags: uiText('找标签：如 猫耳、白、lilToon、メイド'),
  shops: uiText('找店铺：店铺名或标签'),
  gap: uiText('找模型'),
};

async function showTagTab(tab) {
  tagPage.tab = tab;
  for (const b of document.querySelectorAll('[data-tag-tab]')) b.setAttribute('aria-selected', String(b.dataset.tagTab === tab));
  $('tagSearch').placeholder = TAG_TAB_HINT[tab];
  $('tagNav').hidden = tab !== 'tags';
  $('tagShuffle').hidden = tab !== 'tags';
  $('tagBody').innerHTML = uiMarkup('<p class="set-help">读取中…</p>');
  $('tagBody').scrollTop = 0;
  try {
    if (tab === 'tags') await loadTagData();
    else if (tab === 'shops') tagPage.shops = await api('api/shops');
    else tagPage.gap = await api('api/gap');
  } catch (error) {
    $('tagBody').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
    return;
  }
  if (tagPage.tab === tab) renderTagTab();
}

function renderTagTab() {
  if (tagPage.tab === 'shops') renderShopTab();
  else if (tagPage.tab === 'gap') renderGapTab();
  else renderTagPage();
}

function tagPill(t) {
  const tip = [t.hint, t.raw && t.raw.length ? uiText`BOOTH 标签：${t.raw.join('、')}` : uiText('按商品名和介绍里的关键词')].filter(Boolean).join('\n');
  return `<button class="tag-pill" type="button" data-ctag="${esc(t.key)}" data-name="${esc(t.name)}" title="${esc(tip)}">${esc(t.name)}<span>${t.count.toLocaleString(uiLanguage)}</span></button>`;
}

function tagCard(t, small) {
  return `
    <button class="tag-card" type="button" data-ctag="${esc(t.key)}" data-name="${esc(t.name)}" title="${esc(t.hint || '')}">
      <img src="${thumbURL({ id: t.coverId }, t.cover, 480)}" alt="" loading="lazy">
      <span class="tag-card-text"><small>${esc(small || t.key.split('/')[0])}</small><b>${esc(t.name)}</b><em>${t.count.toLocaleString(uiLanguage)}</em></span>
    </button>`;
}

function renderTagPage() {
  const d = tagPage.data;
  if (!d) return;
  const q = tagPage.filter.trim().toLowerCase();
  const match = (t) => !q || t.name.toLowerCase().includes(q) || (t.raw || []).some((r) => r.toLowerCase().includes(q));
  const groups = d.groups.map((g) => ({ name: g.name, tags: g.tags.filter(match) })).filter((g) => g.tags.length);
  $('tagSummary').textContent = d.total
    ? uiText`本地 ${d.total.toLocaleString(uiLanguage)} 个素材里，${d.tagged.toLocaleString(uiLanguage)} 个有整理过的标签（来自 BOOTH 标签和商品名、介绍里的关键词）`
    : uiText('还没有素材');
  // 当季
  const month = new Date().getMonth() + 1;
  const seasonGroup = d.groups.find((g) => g.name === '季节');
  const season = q || !seasonGroup ? [] : SEASON_TAGS[month].map((n) => seasonGroup.tags.find((t) => t.name === n)).filter((t) => t && t.coverId);
  $('tagNav').innerHTML = (season.length ? uiMarkup('<button type="button" data-tag-jump="season">当季</button>') : '')
    + (q ? '' : uiMarkup('<button type="button" data-tag-jump="featured">热门</button>'))
    + groups.map((g) => `<button type="button" data-tag-jump="${esc(g.name)}">${esc(g.name)}<span>${g.tags.length}</span></button>`).join('');
  const seasonHTML = season.length
    ? uiMarkup`<section class="tag-sec" id="tagSec-season"><h3>当季<small>${month} 月</small></h3><div class="tag-cards">${season.map((t) => tagCard(t, uiText('季节'))).join('')}</div></section>`
    : '';
  const featured = !q && d.featured.length
    ? uiMarkup`<section class="tag-sec" id="tagSec-featured"><h3>热门标签</h3><div class="tag-cards">${d.featured.map((t) => tagCard(t)).join('')}</div></section>`
    : '';
  const sections = groups.map((g) => `<section class="tag-sec" id="tagSec-${esc(g.name)}">
      <h3>${esc(g.name)}<small>${g.tags.length}</small></h3>
      ${g.name === '其他' ? uiMarkup('<p class="set-help">还没整理进上面分组的 BOOTH 原始标签（本地至少 3 个素材在用的）。</p>') : ''}
      <div class="tag-pills">${g.tags.map(tagPill).join('')}</div>
    </section>`).join('');
  $('tagBody').innerHTML = seasonHTML + featured + sections || uiMarkup('<p class="set-help">没有符合的标签。</p>');
}

function renderShopTab() {
  const shops = (tagPage.shops && tagPage.shops.shops) || [];
  const q = tagPage.filter.trim().toLowerCase();
  const list = shops.filter((s) => !q || s.name.toLowerCase().includes(q) || s.tags.some((t) => t.toLowerCase().includes(q)));
  $('tagSummary').textContent = uiText`本地素材来自 ${shops.length.toLocaleString(uiLanguage)} 个 BOOTH 店铺（只算绑了 Booth 号、读到店铺名的），按素材数排`;
  // 一家一行：左边店名、素材数、主要类型、最新一个、常见标签（点了筛出这家），右边最新的 3 张封面（点了打开那个素材）
  $('tagBody').innerHTML = list.length ? `<div class="shop-rows">${list.map((s) => uiMarkup`
    <div class="shop-row">
      <button class="shop-row-info" type="button" data-shop-pick="${esc(s.name)}" title="筛出「${esc(s.name)}」的全部素材">
        <b class="shop-row-name">${esc(s.name)}</b>
        <span class="shop-row-meta"><span>${s.count.toLocaleString(uiLanguage)} 个素材</span>${s.types.length ? `<span class="shop-row-type">${esc(s.types[0])}</span>` : ''}</span>
        ${s.latest ? uiMarkup`<span class="shop-row-latest">最新：${esc(s.latest)}</span>` : ''}
        ${s.tags.length ? `<span class="shop-row-tags">${s.tags.map((t) => `<span>#${esc(t)}</span>`).join('')}</span>` : ''}
      </button>
      <div class="shop-row-covers">${[0, 1, 2].map((i) => {
        const c = s.covers[i];
        return c ? uiMarkup`<button type="button" data-open-id="${esc(c.id)}" aria-label="打开这个素材"><img src="${thumbURL({ id: c.id }, c.cover, 320)}" alt="" loading="lazy"></button>` : '<span></span>';
      }).join('')}</div>
    </div>`).join('')}</div>` : `<p class="set-help">${shops.length ? uiText('没有符合的店铺。') : uiText('还没有读到店铺：素材绑上 Booth 号、打开「设置 → 识别与分类 → BOOTH」读取资料后就有。')}</p>`;
}

function renderGapTab() {
  const g = tagPage.gap;
  if (!g) return;
  const q = tagPage.filter.trim().toLowerCase();
  const rows = g.avatars.filter((a) => !q || a.name.toLowerCase().includes(q) || avatarLabel(a.name).toLowerCase().includes(q));
  $('tagSummary').textContent = g.mine
    ? uiText('我的模型 × 素材类型：每格是本地适配这个模型的这类素材数，越深越多，「—」是还没有')
    : uiText('素材最多的 12 个模型 × 素材类型（在「适配模型」菜单里把模型标成「我的」，这里就只列你的模型）');
  if (!g.cats.length || !rows.length) {
    $('tagBody').innerHTML = uiMarkup('<p class="set-help">还没有能对上模型的素材。</p>');
    return;
  }
  const colMax = g.cats.map((c) => Math.max(1, ...g.avatars.map((a) => a.cells[c.name] || 0)));
  $('tagBody').innerHTML = uiMarkup`<div class="gap-wrap"><table class="gap-table">
    <thead><tr><th scope="col">模型</th>${g.cats.map((c) => `<th scope="col">${esc(c.name)}</th>`).join('')}<th scope="col">合计</th></tr></thead>
    <tbody>${rows.map((a) => `<tr>
      <th scope="row"><button class="text-btn" type="button" data-gap-avatar="${esc(a.name)}" data-gap-cat="">${esc(avatarLabel(a.name))}</button></th>
      ${g.cats.map((c, i) => {
        const n = a.cells[c.name] || 0;
        const level = n ? Math.ceil((n / colMax[i]) * 4) : 0;
        return `<td><button class="gap-cell lv${level}" type="button" data-gap-avatar="${esc(a.name)}" data-gap-cat="${esc(c.name)}" title="${esc(avatarLabel(a.name))} · ${esc(c.name)}：${n}"${n ? '' : ' disabled'}>${n ? n.toLocaleString(uiLanguage) : '—'}</button></td>`;
      }).join('')}
      <td class="gap-total">${a.total.toLocaleString(uiLanguage)}</td>
    </tr>`).join('')}</tbody></table></div>`;
}

// 点标签：回到全部素材，按这个标签筛选（和适配模型、类型等筛选叠加）
function pickCanonTag(key, name) {
  closeTagPage();
  state.ctags = [{ key, name }];
  state.cat = '';
  state.tag = '';
  state.shop = '';
  renderRelChip();
  go('');
}

// 「随机」排序：换一个 seed 就是换一批
function setRandomSort() {
  state.sort = 'random';
  state.seed = Math.random().toString(36).slice(2, 10);
  $('sortSelect').value = 'random';
  store.set('sort', 'random');
}

// 「随便看看」：随机挑一个标签（有搜索词时在符合的里面挑），结果也随机排
function shuffleTag() {
  const d = tagPage.data;
  if (!d) return;
  const q = tagPage.filter.trim().toLowerCase();
  const pool = d.groups.filter((g) => g.name !== '其他').flatMap((g) => g.tags)
    .filter((t) => t.count >= 2 && (!q || t.name.toLowerCase().includes(q) || (t.raw || []).some((r) => r.toLowerCase().includes(q))));
  if (!pool.length) return;
  const t = pool[Math.floor(Math.random() * pool.length)];
  setRandomSort();
  pickCanonTag(t.key, t.name);
}

// api/items 的标签、类型、随机参数（list.js 的 reload / loadMore 用）
function addFilterParams(params) {
  if (!state.ctags.length && !state.avatar) state.cat = '';
  for (const t of state.ctags) params.append('ctag', t.key);
  if (state.cat) params.set('cat', state.cat);
  if (state.sort === 'random') params.set('seed', state.seed);
  if (state.avatar && store.get('sameBody', true)) params.set('family', '1');
}

// 列表上方的「同素体 N 件」：点一下决定要不要带上同素体模型的素材（native/bodygroups.go）
function renderSameBody(count) {
  const chip = $('sameBodyChip');
  chip.hidden = !state.avatar || state.avatar === '@mine' || !count;
  chip.textContent = uiText`同素体 ${Number(count || 0).toLocaleString(uiLanguage)} 件`;
  chip.setAttribute('aria-pressed', String(store.get('sameBody', true)));
}

// 列表上方的标签条（选了标签或适配模型时显示）：已选的标签（可逐个取消）、类型（点一下只看这类）、
// 常一起出现的标签（点一下再缩小一层）、常适配哪些模型（点模型名按它筛选）、「随便看看」。
// facets 来自 api/items 的第一页。
function renderCtagBar(facets) {
  const bar = $('ctagBar');
  if (!facets || (!state.ctags.length && !state.avatar && !state.cat)) { bar.hidden = true; bar.innerHTML = ''; return; }
  const x = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>';
  const chosen = state.ctags.map((t, i) => uiMarkup`<button class="filter-chip" type="button" data-ctag-del="${i}" aria-label="取消标签 ${esc(t.name)}">${esc(t.name)}${x}</button>`).join('');
  const types = (facets.types || []).map((t) => t.name === state.cat
    ? uiMarkup`<button class="filter-chip" type="button" data-cat="" aria-label="取消只看 ${esc(t.name)}">${esc(t.name)} ${t.count.toLocaleString(uiLanguage)}${x}</button>`
    : uiMarkup`<button class="tag-pill" type="button" data-cat="${esc(t.name)}" title="只看「${esc(t.name)}」">${esc(t.name)}<span>${t.count.toLocaleString(uiLanguage)}</span></button>`).join('');
  const paired = (facets.paired || []).map((p) => uiMarkup`<button class="tag-pill" type="button" data-ctag-add="${esc(p.key)}" data-name="${esc(p.name)}" title="加上「${esc(p.name)}」：剩 ${p.count} 个">+ ${esc(p.name)}<span>${p.count.toLocaleString(uiLanguage)}</span></button>`).join('');
  const avatars = state.avatar ? '' : (facets.avatars || []).map((a) => uiMarkup`<button class="text-btn" type="button" data-facet-avatar="${esc(a.name)}" title="只看适配 ${esc(avatarLabel(a.name))} 的">${esc(avatarLabel(a.name))} ${a.count.toLocaleString(uiLanguage)}</button>`).join('');
  const shuffle = `<button class="text-btn ctag-shuffle" type="button" data-shuffle>${state.sort === 'random' ? uiText('换一组') : uiText('随机浏览')}</button>`;
  const showTypes = types && ((facets.types || []).length > 1 || state.cat);
  bar.hidden = false;
  bar.innerHTML = `
    ${chosen ? uiMarkup`<div class="ctag-row"><span class="ctag-label">标签</span>${chosen}${state.ctags.length > 1 ? uiMarkup('<button class="text-btn" type="button" data-ctag-clear>全部取消</button>') : ''}${shuffle}</div>` : ''}
    ${showTypes ? uiMarkup`<div class="ctag-row"><span class="ctag-label">类型</span><div class="ctag-pills">${types}</div>${chosen ? '' : shuffle}</div>` : ''}
    ${paired ? `<div class="ctag-row"><span class="ctag-label">${chosen ? uiText('再加一个') : uiText('常见标签')}</span><div class="ctag-pills">${paired}</div></div>` : ''}
    ${avatars ? uiMarkup`<div class="ctag-row ctag-facts"><span class="ctag-avatars">常配 ${avatars}</span></div>` : ''}`;
  if (!chosen && !showTypes && !paired && !avatars) { bar.hidden = true; bar.innerHTML = ''; }
}

function bindCtagBar() {
  $('ctagBar').addEventListener('click', (event) => {
    const add = event.target.closest('[data-ctag-add]');
    const del = event.target.closest('[data-ctag-del]');
    const cat = event.target.closest('[data-cat]');
    const av = event.target.closest('[data-facet-avatar]');
    if (add) state.ctags = [...state.ctags, { key: add.dataset.ctagAdd, name: add.dataset.name }];
    else if (del) state.ctags = state.ctags.filter((_, i) => i !== Number(del.dataset.ctagDel));
    else if (event.target.closest('[data-ctag-clear]')) state.ctags = [];
    else if (cat) state.cat = cat.dataset.cat;
    else if (event.target.closest('[data-shuffle]')) setRandomSort();
    else if (av) { setAvatar(av.dataset.facetAvatar); return; }
    else return;
    reload();
  });
}

/* ---------- 搜索框下面的标签提示 ---------- */

const suggest = { items: [], active: -1 };

function suggestTags(q) {
  const d = tagPage.data;
  q = q.trim().toLowerCase();
  if (!d || !q) return [];
  const out = [];
  for (const g of d.groups) {
    for (const t of g.tags) {
      if (state.ctags.some((c) => c.key === t.key)) continue;
      const name = t.name.toLowerCase();
      const score = name === q ? 0 : name.startsWith(q) ? 1 : name.includes(q) ? 2 : (t.raw || []).some((r) => r.toLowerCase().includes(q)) ? 3 : -1;
      if (score >= 0) out.push({ t, group: g.name, score });
    }
  }
  out.sort((a, b) => a.score - b.score || b.t.count - a.t.count);
  return out.slice(0, 6);
}

function renderSuggest() {
  const box = $('searchSuggest');
  const list = suggestTags($('searchInput').value);
  suggest.items = list;
  suggest.active = Math.min(suggest.active, list.length - 1);
  box.hidden = !list.length;
  box.innerHTML = list.length
    ? uiMarkup('<div class="suggest-head">按标签筛选</div>') + list.map((s, i) => `<button type="button" role="option" class="${i === suggest.active ? 'active' : ''}" data-sug="${i}" aria-selected="${i === suggest.active}">
        <svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3 12V4h8l9 9-8 8-9-9z"/><circle cx="7.5" cy="8.5" r="1.5"/></svg>
        <b>${esc(s.t.name)}</b><small>${esc(s.group)} · ${s.t.count.toLocaleString(uiLanguage)}</small></button>`).join('')
    : '';
}

function hideSuggest() {
  $('searchSuggest').hidden = true;
  suggest.active = -1;
}

function pickSuggest(i) {
  const s = suggest.items[i];
  if (!s) return;
  hideSuggest();
  $('searchInput').value = '';
  state.q = '';
  state.ctags = [...state.ctags, { key: s.t.key, name: s.t.name }];
  state.tag = '';
  state.shop = '';
  renderRelChip();
  go('');
}

function bindSearchSuggest() {
  const input = $('searchInput');
  const ensure = () => { if (!tagPage.data) loadTagData().then(() => { if (document.activeElement === input) renderSuggest(); }).catch(() => {}); };
  input.addEventListener('focus', () => { ensure(); renderSuggest(); });
  input.addEventListener('input', () => { suggest.active = -1; ensure(); renderSuggest(); });
  input.addEventListener('blur', () => setTimeout(hideSuggest, 120));
  input.addEventListener('keydown', (event) => {
    if ($('searchSuggest').hidden) return;
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const n = suggest.items.length;
      suggest.active = event.key === 'ArrowDown' ? (suggest.active + 1) % n : (suggest.active - 1 + n) % n;
      renderSuggest();
    } else if (event.key === 'Enter' && suggest.active >= 0) {
      event.preventDefault();
      pickSuggest(suggest.active);
    } else if (event.key === 'Escape') {
      hideSuggest();
    }
  });
  const box = $('searchSuggest');
  box.addEventListener('pointerdown', (event) => event.preventDefault()); // 不让输入框失去焦点
  box.addEventListener('click', (event) => {
    const b = event.target.closest('[data-sug]');
    if (b) pickSuggest(Number(b.dataset.sug));
  });
}

function bindTagPage() {
  bindCtagBar();
  bindSearchSuggest();
  $('tagPageBtn').addEventListener('click', openTagPage);
  $('tagPage').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-tags]')) { closeTagPage(); return; }
    const tab = event.target.closest('[data-tag-tab]');
    if (tab) { showTagTab(tab.dataset.tagTab); return; }
    if (event.target.closest('#tagShuffle')) { shuffleTag(); return; }
    const jump = event.target.closest('[data-tag-jump]');
    if (jump) {
      const sec = document.getElementById('tagSec-' + jump.dataset.tagJump);
      if (sec) sec.scrollIntoView({ behavior: 'smooth', block: 'start' });
      return;
    }
    const open = event.target.closest('[data-open-id]');
    if (open) { closeTagPage(); openItemById(open.dataset.openId); return; }
    const shop = event.target.closest('[data-shop-pick]');
    if (shop) { closeTagPage(); setRelFilter('shop', shop.dataset.shopPick); return; }
    const gap = event.target.closest('[data-gap-avatar]');
    if (gap) {
      closeTagPage();
      state.ctags = [];
      state.cat = gap.dataset.gapCat;
      state.tag = '';
      state.shop = '';
      state.dir = '';
      store.set('dir', '');
      renderRelChip();
      renderTree();
      setAvatar(gap.dataset.gapAvatar);
      return;
    }
    const pick = event.target.closest('[data-ctag]');
    if (pick) pickCanonTag(pick.dataset.ctag, pick.dataset.name);
  });
  $('tagSearch').addEventListener('input', () => { tagPage.filter = $('tagSearch').value; renderTagTab(); });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('tagPage').hidden) { event.stopImmediatePropagation(); closeTagPage(); }
  }, true);
}
