'use strict';
// 左侧分类树、顶部路径与子分类标签、封面墙（卡片）、重复素材的弹出框。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 分类树 ---------- */

function nodeLabel(node) {
  return node.name;
}

function renderTree() {
  const tree = state.tree;
  const container = $('tree');
  if (!tree || !tree.children) { container.innerHTML = ''; return; }
  state.singleRoot = tree.children.length === 1;
  const top = state.singleRoot ? tree.children[0].children || [] : tree.children;
  const allNode = { name: uiText('全部素材'), path: '', count: tree.count };
  container.innerHTML = '<ul>' + renderNode(allNode, true) + top.map((n) => renderNode(n)).join('') + '</ul>';
}

function renderNode(node, isAll, depth = 0) {
  const children = isAll ? [] : node.children || [];
  const open = state.expanded.has(node.path);
  const active = state.dir === node.path || (isAll && state.singleRoot && state.dir === '0');
  // 当前所在分支：从顶层到正在看的文件夹，整条路径都标出来
  const onPath = !isAll && !active && state.dir && state.dir.startsWith(node.path + '/');
  const ava = !isAll && avatarByDir(node.path);
  const thumb = isAll ? '' : ava ? avatarFace(ava, 48, 'xs') : node.coverId
    ? `<span class="node-thumb"><img src="${thumbURL({ id: node.coverId }, node.cover, 48)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')"></span>`
    : `<span class="node-thumb none">${ICON.folder}</span>`;
  const cls = ['tree-li', `d${Math.min(depth, 3)}`, children.length && open ? 'open' : '', onPath ? 'on-path' : ''].filter(Boolean).join(' ');
  return uiMarkup`<li class="${cls}" style="--d:${depth}">
    <div class="node${active ? ' active' : ''}">
      <button class="twisty${children.length ? '' : ' leaf'}" type="button" data-toggle="${esc(node.path)}" aria-expanded="${open}" aria-label="展开 ${esc(node.name)}" tabindex="${children.length ? 0 : -1}">${ICON.chevron}</button>
      <button class="node-link" type="button" data-dir="${esc(node.path)}" title="${esc(node.name)}${planRule(node.name) ? uiText('\n放：') + esc(planRule(node.name)) : ''}">
        ${thumb}<span class="node-name">${esc(nodeLabel(node))}</span><span class="node-count">${node.count}</span>
      </button>
    </div>
    ${children.length && open ? '<ul>' + children.map((c) => renderNode(c, false, depth + 1)).join('') + '</ul>' : ''}
  </li>`;
}

function findNode(path) {
  if (!state.tree) return null;
  if (!path) return state.tree;
  const walk = (node) => {
    if (node.path === path) return node;
    for (const child of node.children || []) {
      if (path === child.path || path.startsWith(child.path + '/')) return walk(child);
    }
    return null;
  };
  return walk(state.tree);
}

function expandTo(path) {
  const parts = path.split('/');
  for (let i = 1; i < parts.length; i++) state.expanded.add(parts.slice(0, i).join('/'));
  store.set('expanded', [...state.expanded]);
}

/* ---------- 位置与子文件夹 ---------- */

function renderLocation(subdirs) {
  $('dupReviewBtn').hidden = state.kind !== 'dup' || !can('delete') || isGuestUser();
  state.lastSubdirs = subdirs;
  const crumbs = $('crumbs');
  const parts = state.dir ? state.dir.split('/') : [];
  const start = state.singleRoot ? 1 : 0;
  const trail = [{ name: uiText('全部素材'), path: '' }];
  for (let i = start; i < parts.length; i++) {
    const path = parts.slice(0, i + 1).join('/');
    const node = findNode(path);
    trail.push({ name: node ? node.name : parts[i], path });
  }
  crumbs.innerHTML = trail.map((c, i) => i < trail.length - 1
    ? `<button type="button" data-dir="${esc(c.path)}">${esc(c.name)}</button><span class="sep">/</span>`
    : `<span class="here">${esc(c.name)}</span>`).join('');

  let dirs = subdirs || [];
  if (!state.dir && state.singleRoot && dirs.length === 1) dirs = dirs[0].children || [];
  // 按名称：A–Z（与左侧分类相同，见 nameCompare）；按数量：多的在前
  dirs = store.get('subdirSort', 'name') === 'count'
    ? [...dirs].sort((a, b) => (b.count || 0) - (a.count || 0) || nameCompare(a.name, b.name))
    : [...dirs].sort((a, b) => nameCompare(a.name, b.name));
  // 「未分到子分类」：直接放在这一层、没进任何子分类的素材数 = 本层总数 − 各子分类之和
  const node = state.dir ? findNode(state.dir) : null;
  const direct = node && dirs.length ? node.count - dirs.reduce((sum, d) => sum + (d.count || 0), 0) : 0;
  const directChip = direct > 0 || state.direct
    ? uiMarkup`<button class="folder-chip direct-chip" type="button" data-direct aria-pressed="${state.direct}" title="只看直接放在「${esc(node ? node.name : '')}」这一层、还没分到子分类的素材">${INBOX_ICON}<span>未归类</span>${state.avatar ? '' : `<small>${direct}</small>`}</button>`
    : '';
  // 大多是模型文件夹（「单模型适配」这一层）时，子分类显示成带头像的模型卡片
  const avaDirs = dirs.filter((d) => avatarByDir(d.path)).length;
  const avaGrid = !state.q && avaDirs >= 2 && avaDirs >= dirs.length * 0.6;
  $('subdirs').classList.toggle('ava-grid', avaGrid);
  $('subdirs').innerHTML = state.q ? '' : directChip + dirs.map((d) => {
    const a = avaGrid && avatarByDir(d.path);
    if (a) return `<button class="folder-chip ava-card${d.count ? '' : ' is-empty'}" type="button" data-dir="${esc(d.path)}" title="${esc(d.name)}${a.ja ? ' ' + esc(a.ja) : ''}">${avatarFace(a, 240, 'card')}<span class="ava-card-name">${esc(d.name)}</span>${state.avatar ? '' : `<small>${d.count}</small>`}</button>`;
    return `<button class="folder-chip${d.count ? '' : ' is-empty'}" type="button" data-dir="${esc(d.path)}" title="${esc(d.name)}${d.count ? '' : uiText('（空文件夹）')}${planRule(d.name) ? uiText('\n放：') + esc(planRule(d.name)) : ''}">${ICON.folder}<span>${esc(d.name)}</span>${state.avatar ? '' : `<small>${d.count}</small>`}</button>`;
  }).join('');
  updateSubdirsCollapse(state.q ? 0 : dirs.length);
}

// 子分类超过两行时收起，显示「展开全部」；子分类较多时可以按名称 / 数量排序
function updateSubdirsCollapse(count) {
  const box = $('subdirs');
  const bar = $('subdirsBar');
  const open = store.get('subdirsOpen', false);
  box.classList.remove('collapsed');
  const overflow = box.scrollHeight > (box.classList.contains('ava-grid') ? 330 : 72);
  box.classList.toggle('collapsed', overflow && !open);
  bar.hidden = !(overflow || count > 8);
  $('subdirsToggle').hidden = !overflow;
  $('subdirsToggle').textContent = open ? uiText('收起') : uiText`展开全部 ${count} 个子分类`;
  $('subdirsToggle').setAttribute('aria-expanded', String(open));
  const sort = store.get('subdirSort', 'name');
  bar.querySelectorAll('[data-subsort]').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.subsort === sort)));
  updateSubdirsCollapse.count = count;
}

const INBOX_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 13h4l1.5 2.5h5L16 13h4"/><path d="M5.5 6h13l1.5 7v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-5z"/></svg>';

/* ---------- 封面墙 ---------- */

// 触屏（手机、平板）：浏览器自带的拖放不可用，改用长按拖动（见 bindTouchDrag）
const TOUCH = window.matchMedia('(hover: none) and (pointer: coarse)').matches;
// 能触摸的设备（含接了触控板 / 键盘、报告为精确指针的 iPad，和触屏笔记本）：长按拖动也要启用，鼠标拖放同时保留
const CAN_TOUCH = TOUCH || navigator.maxTouchPoints > 0 || 'ontouchstart' in window;

function productPreviewURL(item) {
  if (!can('booth') || !(item.source?.thumb || item.source?.preview)) return '';
  return 'api/source-image?' + new URLSearchParams({ id: item.id, candidate: item.source.id, v: item.source.details?.fetched || item.storeCoverVersion || 0 });
}

function cardHTML(item, index) {
  const exts = uniqueExts(item);
  const dirLabel = cardDirLabel(item);
  const packagePreview = !item.cover && !item.importCover && item.packagePreview;
  const previewLabel = packagePreview ? packagePreviewLabel(item) : '';
  let cover;
  if (item.cover) {
    cover = `<img src="${thumbURL(item, item.cover, 360)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')" onerror="retryCardThumbnail(this)">`;
  } else if (item.importCover) {
    cover = uiMarkup`<img src="${importCoverURL(item)}" alt="旧库封面" loading="lazy" decoding="async" onload="this.classList.add('loaded')">`;
  } else if (packagePreview) {
    cover = `<img src="${packagePreviewURL(item, window.devicePixelRatio > 1 ? 720 : 360)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')" onerror="retryCardThumbnail(this)">`;
  } else if (!item.storeCoverOff && productPreviewURL(item)) {
    cover = uiMarkup`<img src="${esc(productPreviewURL(item))}" alt="商品封面" loading="lazy" decoding="async" onload="this.classList.add('loaded')" onerror="this.hidden=true">`;
  } else {
    cover = `<div class="placeholder">${esc((exts[0] || uiText('无图')).toUpperCase())}<small>${item.booth && !item.previewWriteDenied ? uiText('没有预览图 · 打开可从 BOOTH 补图') : uiText('没有预览图')}</small></div>`;
  }
  const purchased = item.boothPurchase === 'self' ? uiText('已购') : item.boothPurchase === 'member' ? uiText('成员已购') : '';
  let badges = purchased ? `<span class="purchase-badge${item.boothPurchase === 'member' ? ' member' : ''}">${purchased}</span>` : '';
  if (item.previewWriteDenied) badges += uiMarkup('<span class="preview-write-badge" title="素材库无权写入预览图，请检查素材所在目录的写入权限或只读挂载。">补图无权限</span>');
  // 只有一个文件时不显示文件数，各类型统一
  if ((item.kind === 'folder' || item.kind === 'pair') && item.files.length >= 2) badges += uiMarkup`<span class="badge">${ICON.stack}${item.files.length} 个文件</span>`;
  else if (item.kind === 'extracted') badges += uiMarkup`<span class="badge">${ICON.folder}解压文件夹 · ${item.count || 0} 个文件</span>`;
  else if (item.kind === 'pack') badges += uiMarkup`<span class="badge">${ICON.image}图片包 · ${item.files.filter(isProductImage).length || item.images.length} 张</span>`;
  else if (item.kind === 'image') badges += uiMarkup`<span class="badge">${ICON.image}仅图片</span>`;
  let badge = badges ? `<div class="cover-badges">${badges}</div>` : '';
  const problems = (item.health || []).filter((h) => h.kind !== 'encrypted');
  if (problems.length) badge += `<span class="health-badge" title="${esc(problems.map((h) => `${h.file}：${h.msg}`).join('\n'))}">⚠ ${esc(HEALTH_LABEL[problems[0].kind])}</span>`;
  if (item.dup) badge += uiMarkup`<button class="dup-badge${item.dup.kind === 'merge' ? ' merge' : ''}" type="button" data-dup-pop="${index}" aria-haspopup="dialog" aria-controls="dupPop" aria-expanded="false" title="${DUP_KIND[item.dup.kind]}也在：\n${esc((item.dup.others || []).map((o) => pathLabel(o.path)).join('\n'))}\n点一下查看">${item.dup.kind === 'merge' ? uiText`可补全 ×${item.dup.count}` : uiText`重复 ×${item.dup.count}`}</button>`;
  // 右下角直达商品页：BOOTH 号，或已确认的其他商店来源（Payhip、Gumroad 等）
  const store = !item.booth && item.source && item.source.platform !== 'booth' ? sourcePlatform(item.source.platform) : '';
  const booth = item.booth
    ? uiMarkup`<a class="booth-link" href="${boothURL(item.booth)}" target="_blank" rel="noopener" title="在 BOOTH 打开商品 #${esc(item.booth)}" aria-label="在 BOOTH 打开 ${esc(item.title)}">${ICON.open}BOOTH</a>`
    : store
      ? uiMarkup`<a class="booth-link store-link" href="${esc(item.source.url)}" target="_blank" rel="noopener noreferrer" title="在 ${esc(store)} 打开商品${item.source.name ? '：' + esc(item.source.name) : ''}" aria-label="在 ${esc(store)} 打开 ${esc(item.title)}">${ICON.open}${esc(store)}</a>`
      : '';
  return `<div class="card${pendingMoves.has(item.id) ? ' moved' : ''}" role="button" tabindex="0" data-index="${index}" aria-label="${esc(item.title)}${purchased ? '，' + purchased : ''}${item.previewWriteDenied ? uiText('，补图无权限') : ''}${previewLabel ? '，' + previewLabel : ''}"${TOUCH || (item.parts && item.parts.length) ? '' : ' draggable="true"'}>
    <div class="cover">${cover}${isNewItem(item) ? uiMarkup('<span class="new-dot" title="上次来过以后新入库的"></span>') : ''}${favButton(item, index)}${quickButtons(item)}${badge}${booth}${previewLabel ? `<span class="package-preview-tag">${previewLabel}</span>` : ''}</div>
    <div class="card-title" title="${esc(item.title)}">${esc(shownTitle(item))}</div>
    <div class="card-meta"><span class="meta-chips">${spellBadge(item)}${adultBadge(item)}${exts.slice(0, 3).map((e) => `<span class="ext ${esc(e)}">${esc(e)}</span>`).join('')}${item.update ? uiMarkup`<span class="upd-chip" title="${esc(item.update.note)}">有更新</span>` : ''}${item.gone ? uiMarkup('<span class="gone-chip" title="商店商品页已下架">已下架</span>') : ''}${item.stray ? uiMarkup`<span class="gone-chip stray-chip" title="${esc(uiText`压缩包「${item.stray.title}」在「${pathLabel(item.stray.path)}」，可在 质量检查 → 残留图片 里并回或删除`)}">残留</span>` : ''}${mineBadge(item)}${fitBadge(item)}${typeof deskBadge === 'function' ? deskBadge(item) : ''}${typeTags(item)}</span><span class="size">${formatSize(item.size)}</span></div>
    ${dirLabel ? `<div class="card-dir" title="${esc(item.dir)}">${esc(dirLabel)}</div>` : ''}
    ${item.suggest?.length ? uiMarkup`<button class="suggest-chip" type="button" data-suggest="${index}" title="建议移到「${esc(item.suggest[0].name)}」${item.suggest[0].why ? uiText('\n依据：') + esc(item.suggest[0].why.join('、')) : ''}\n点一下直接移过去">→ ${esc(item.suggest[0].name)}</button>` : ''}
  </div>`;
}

// 「衣服 Clothes」→「衣服」：中文名后面跟英文的只显示中文部分，完整名称放在提示里。
function shortName(name) {
  const m = /^(.*?[　-鿿＀-￯）)]+)\s+[A-Za-z].*$/.exec(name || '');
  return m ? m[1] : name;
}

const PERSON_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="8" r="3.5"/><path d="M5 20c.8-3.6 3.6-5.5 7-5.5s6.2 1.9 7 5.5"/></svg>';

// 自定义名称优先。BOOTH 商品名和本地标题各有自己的精简版本。
function shownTitle(item, clean = prefs.cleanTitle) {
  if (item.customName) return item.customName;
  const name = item.booth && item.boothName?.trim();
  if (name) return clean && item.boothDisplay ? item.boothDisplay : name;
  return clean && item.display ? item.display : item.title;
}

function retryCardThumbnail(img) {
  if (!img.isConnected) return;
  const attempted = img.src;
  const url = new URL(attempted);
  const attempt = Number(url.searchParams.get('_retry') || 0);
  if (attempt >= 2) {
    const fallback = document.createElement('div');
    fallback.className = 'placeholder';
    fallback.innerHTML = uiMarkup('<small>预览图无法读取</small>');
    img.replaceWith(fallback);
    return;
  }
  url.searchParams.set('_retry', String(attempt + 1));
  setTimeout(() => {
    if (img.isConnected && img.src === attempted) img.src = url.href;
  }, 700 * (attempt + 1));
}

// 卡片底部的位置：只显示比当前浏览的分类更深、且类型标签里没显示过的部分（模型、顶层分类 / 单模型的类型文件夹）
function cardDirLabel(item) {
  if (!item.dir || item.path === state.dir) return '';
  const segs = item.path.split('/'); // 第一段是资源库序号
  const cur = state.dir ? state.dir.split('/') : [];
  let rest = cur.length && cur.every((s, i) => segs[i] === s) ? segs.slice(cur.length) : segs.slice(1);
  if (item.model) {
    const at = rest.indexOf(item.model);
    if (at >= 0) rest = rest.slice(at + 1);
  }
  if (rest[0] === item.category) rest = rest.slice(1);
  return rest.join(' / ');
}

function typeTags(item) {
  const tags = [];
  if (item.model) tags.push(uiMarkup`<span class="tag-model" title="单模型适配：${esc(item.model)}">${PERSON_ICON}${esc(item.model)}</span>`);
  if (item.category) tags.push(`<span class="tag-type" title="${esc(item.category)}">${esc(shortName(item.category))}</span>`);
  return tags.join('');
}

function mineBadge(item) {
  const mine = mineSet();
  if (!mine.size) return '';
  const hit = (item.avatars || []).map((a) => a.name).filter((n) => mine.has(n));
  if (!hit.length) return '';
  return uiMarkup`<span class="mine-fit" title="适配你的：${esc(hit.join('、'))}">✓ ${esc(hit[0])}${hit.length > 1 ? ` +${hit.length - 1}` : ''}</span>`;
}

function fitBadge(item) {
  const same = item.sameBody;
  if (same) return uiMarkup`<span class="fit same-body" title="${esc(uiText`共通素体「${same.group}」：这件是给 ${same.from} 的，不是正式适配${same.note ? '。' + same.note : ''}`)}">同素体 ${esc(same.from)}${same.scale ? ' ' + esc(same.scale) : ''}</span>`;
  const n = (item.avatars || []).length;
  return n >= 2 ? uiMarkup`<span class="fit" title="${esc(item.avatars.map((a) => a.name).join('、'))}">${n} 模型</span>` : '';
}

function refreshCard(item) {
  const index = state.items.indexOf(item);
  const card = document.querySelector(`.card[data-index="${index}"]`);
  if (index >= 0 && card) card.outerHTML = cardHTML(item, index);
}

// 新加载的卡片依次从下往上淡入（每张晚 25 毫秒，最多排到第 16 张，后面的一起出来）；播完去掉，不影响拖动等效果
function cardsEnter(grid, start) {
  if (window.matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  let n = 0;
  for (const card of grid.querySelectorAll('.card[data-index]')) {
    if (Number(card.dataset.index) < start) continue;
    card.style.setProperty('--enter', Math.min(n++, 16));
    card.classList.add('enter');
    const done = (e) => {
      if (e.target !== card) return; // 卡片里别的小动画（收藏星标等）冒泡上来的不算
      card.classList.remove('enter'); card.style.removeProperty('--enter');
      card.removeEventListener('animationend', done);
    };
    card.addEventListener('animationend', done);
  }
}

function skeleton(count) {
  return Array.from({ length: count }, () => '<div class="card skeleton" aria-hidden="true"><div class="cover"></div><div class="card-title">&nbsp;</div></div>').join('');
}

async function reload() {
  state.token++;
  state.items = [];
  state.total = 0;
  state.done = false;
  state.loading = false;
  $('grid').innerHTML = skeleton(12);
  $('main').scrollTop = 0;
  await loadMore();
}

// 扫描完成后原位刷新：重新取回已加载的那么多项，按滚动位置最上面那张卡片对齐，不回到顶部。
async function softReload(onlyChanged = false) {
  if (!state.started) return false;
  const main = $('main');
  const want = Math.max(state.items.length, PAGE);
  const token = ++state.token;
  state.loading = true;
  try {
    const items = [];
    let data = null;
    let facets = null;
    while (items.length < want) {
      const params = new URLSearchParams({ dir: state.dir, q: state.q, kind: state.kind, sort: state.sort, avatar: state.avatar, offset: items.length, limit: Math.min(500, want - items.length) });
      if (state.direct && state.dir) params.set('direct', '1');
      if (state.tag) params.set('tag', state.tag);
      addFilterParams(params);
      if (state.shop) params.set('shop', state.shop);
      data = await api('api/items?' + params);
      if (token !== state.token) return;
      if (items.length === 0) facets = data.facets;
      items.push(...data.items);
      if (data.items.length === 0 || items.length >= data.total) break;
    }
    if (drag.ids || drag.touching) return false;
    const top = main.getBoundingClientRect().top;
    let anchor = null;
    let offset = 0;
    for (const card of main.scrollTop > 0 ? document.querySelectorAll('.card[data-index]') : []) {
      const rect = card.getBoundingClientRect();
      if (rect.bottom > top + 1) {
        anchor = state.items[Number(card.dataset.index)]?.id;
        offset = rect.top - top;
        break;
      }
    }
    const scroll = main.scrollTop;
    const previous = state.items;
    state.items = items;
    state.total = data.total;
    state.done = items.length >= data.total;
    renderLocation(data.subdirs);
    renderCtagBar(facets);
    renderSameBody(data.sameBody);
    renderTemps(data.temps);
    renderBatchBar(data.total);
    renderRenameBar(data.total);
    renderStrayBar(data.total);
    refreshSuggestAll();
    if (onlyChanged === true && items.length && previous.length === items.length && items.every((item, i) => item.id === previous[i].id)) {
      items.forEach((item, i) => {
        if (JSON.stringify(item) !== JSON.stringify(previous[i])) refreshCard(item);
      });
    } else {
      $('grid').innerHTML = data.total === 0 ? emptyHTML() : items.map((item, i) => cardHTML(item, i)).join('');
    }
    $('count').textContent = uiText`${data.total.toLocaleString(uiLanguage)} 项`;
    if (selection.on) refreshSelection();
    const at = anchor ? items.findIndex((i) => i.id === anchor) : -1;
    const card = at >= 0 && document.querySelector(`.card[data-index="${at}"]`);
    if (card) main.scrollTop += card.getBoundingClientRect().top - top - offset;
    else main.scrollTop = scroll;
  } catch {
    return false;
  } finally {
    if (token === state.token) state.loading = false;
  }
  if (token === state.token && !state.done && sentinelVisible()) loadMore();
  return token === state.token;
}

async function loadMore() {
  // 启动完成前不加载：列表底部的「自动加载下一页」在页面刚打开、列表还空着时就会触发，
  // 抢在 init 之前加载一遍，随后 init 又清空重画，前几秒卡片被换掉、拖不动
  if (!state.started || state.loading || state.done) return;
  state.loading = true;
  const token = state.token;
  const params = new URLSearchParams({ dir: state.dir, q: state.q, kind: state.kind, sort: state.sort, avatar: state.avatar, offset: state.items.length, limit: PAGE });
  if (state.direct && state.dir) params.set('direct', '1');
  if (state.tag) params.set('tag', state.tag);
  addFilterParams(params);
  if (state.shop) params.set('shop', state.shop);
  try {
    const data = await api('api/items?' + params);
    if (token !== state.token) return;
    const grid = $('grid');
    if (state.items.length === 0) {
      grid.innerHTML = '';
      renderLocation(data.subdirs);
      renderCtagBar(data.facets);
      renderSameBody(data.sameBody);
      renderTemps(data.temps);
      renderBatchBar(data.total);
      renderRenameBar(data.total);
      renderStrayBar(data.total);
      refreshSuggestAll();
    }
    const start = state.items.length;
    state.items.push(...data.items);
    state.total = data.total;
    state.done = state.items.length >= data.total || data.items.length === 0;
    grid.insertAdjacentHTML('beforeend', data.items.map((item, i) => cardHTML(item, start + i)).join(''));
    cardsEnter(grid, start);
    if (selection.on) refreshSelection();
    $('count').textContent = uiText`${data.total.toLocaleString(uiLanguage)} 项`;
    if (data.total === 0) grid.innerHTML = emptyHTML();
  } catch (error) {
    if (token === state.token) $('grid').innerHTML = uiMarkup`<div class="empty">${mascotHTML('error')}<strong>没能读取素材列表</strong>${esc(error.message)}</div>`;
  } finally {
    if (token === state.token) state.loading = false;
  }
  if (token === state.token && !state.done && sentinelVisible()) loadMore();
}

function sentinelVisible() {
  const rect = $('sentinel').getBoundingClientRect();
  return rect.top < window.innerHeight + 600;
}

function emptyHTML() {
  if (lastState && !lastState.ready) return uiMarkup`<div class="empty">${mascotHTML('busy')}<strong>正在建立素材索引</strong>首次扫描完成后会自动显示。</div>`;
  if (lastState && (!lastState.roots || lastState.roots.length === 0)) return uiMarkup`<div class="empty">${mascotHTML('empty')}<strong>还没有授权资源库目录</strong>在飞牛「应用中心 → VRC 素材库 → 应用设置 → 授权目录」中添加 VRChat Resource Library，保存后重启应用。</div>`;
  if (state.avatar) return uiMarkup`<div class="empty">${mascotHTML('search')}<strong>这里没有识别到适配 ${esc(state.avatar)} 的素材</strong>压缩包读取或 BOOTH 补充还在进行时，结果会继续增加；也可以取消模型筛选或换个分类。</div>`;
  if (state.q) {
    companionReact('searchEmpty');
    return uiMarkup`<div class="empty">${mascotHTML('search')}<strong>没有找到“${esc(state.q)}”</strong>换个关键词，或回到全部素材再搜。</div>`;
  }
  return uiMarkup`<div class="empty">${mascotHTML('empty')}<strong>这个文件夹里没有素材</strong>可以从左侧选择其他分类。</div>`;
}

function go(dir) {
  const from = state.dir;
  const update = () => {
    state.dir = dir;
    state.direct = false;
    if (dir) companionNote(uiText`进入分类「${pathLabel(dir)}」`, 'dir');
    if (dir) expandTo(dir + '/x');
    store.set('dir', dir);
    closeSidebar();
    renderTree();
    return reload();
  };
  // 往子分类走：内容区往左滑出、新的从右边进；回上一级（或回全部素材）反过来
  const back = !dir || Boolean(from && from.startsWith(dir + '/'));
  return navTransition(back ? 'back' : 'fwd', from !== dir, update);
}

// navTransition：用浏览器的 View Transitions 给内容区（#main）做一次左右滑动的切换。
// 不支持、页面在后台、开了「减少动态效果」或列表还是空的时候直接切换。
function navTransition(way, changed, update) {
  if (!changed || !document.startViewTransition || document.hidden || !state.items.length || matchMedia('(prefers-reduced-motion: reduce)').matches) return update();
  document.documentElement.dataset.nav = way;
  let result;
  const t = document.startViewTransition(() => { result = update(); });
  t.finished.catch(() => {}).finally(() => delete document.documentElement.dataset.nav);
  return t.updateCallbackDone.then(() => result, () => result || update());
}

// 「0/多模型适配衣服 FullSet/连衣裙」→「多模型适配衣服 FullSet / 连衣裙」
function pathLabel(path) {
  const parts = (path || '').split('/');
  const names = [];
  for (let i = 0; i < parts.length; i++) {
    if (i === 0 && state.singleRoot) continue;
    const node = findNode(parts.slice(0, i + 1).join('/'));
    names.push(node ? node.name : parts[i]);
  }
  return names.join(' / ') || uiText('资源库');
}

/* ---------- 重复素材：其他位置 ---------- */

const DUP_KIND = { file: uiText('同一个压缩包'), booth: uiText('同一个 BOOTH 商品'), merge: uiText('同一个 BOOTH 商品的其他款式'), unzip: uiText('压缩包 / 解压出来的文件夹') };

function dupPopHTML(item, others) {
  const merge = item.dup.kind === 'merge';
  const reason = merge ? uiText('同一 BOOTH 商品') : DUP_KIND[item.dup.kind] || uiText('其他位置');
  return uiMarkup`<header class="dup-pop-header">
    <div><h2 id="dupPopTitle">${merge ? uiText('合并补全') : uiText('疑似重复')}</h2><p>${reason} · 另有 ${others.length} 份素材</p></div>
    <button class="icon-btn" type="button" data-close-dup-pop aria-label="关闭"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
  </header>
  ${others.length ? `<ul class="dup-pop-list">${others.map((o, i) => uiMarkup`<li>
    <div class="dup-pop-item-title"><b>${esc(prefs.cleanTitle && o.display ? o.display : o.title)}</b><span>${formatSize(o.size)}</span></div>
    <div class="dup-pop-item-path">${ICON.folder}<span>${esc(pathLabel(o.path))}</span></div>
    <div class="dup-pop-item-actions"><button class="btn" type="button" data-dup-open="${i}">打开素材</button><button class="btn" type="button" data-dup-locate="${i}">所在文件夹</button></div>
  </li>`).join('')}</ul>` : uiMarkup('<p class="dup-pop-empty">没有其他可查看的素材。</p>')}
  ${item.booth ? uiMarkup`<footer class="dup-pop-footer"><button class="btn primary" type="button" data-dup-merge>查看合并方案${ICON.chevron}</button></footer>` : ''}`;
}

function showDupPop(item, anchor) {
  const pop = $('dupPop');
  if (!item?.dup) return;
  if (!pop.hidden && showDupPop.anchor === anchor) { hideDupPop(true); return; }
  hideDupPop();
  const others = item.dup.others || [];
  pop.innerHTML = dupPopHTML(item, others);
  pop.hidden = false;
  showDupPop.others = others;
  showDupPop.item = item;
  showDupPop.anchor = anchor;
  anchor.setAttribute('aria-expanded', 'true');
  const r = anchor.getBoundingClientRect();
  const w = pop.offsetWidth;
  const h = pop.offsetHeight;
  pop.style.left = `${Math.max(12, Math.min(r.left, innerWidth - w - 12))}px`;
  const below = r.bottom + 6;
  const top = below + h <= innerHeight - 12 ? below : r.top - h - 6;
  pop.style.top = `${Math.max(12, Math.min(top, innerHeight - h - 12))}px`;
  pop.focus({ preventScroll: true });
}

function hideDupPop(restoreFocus = false) {
  $('dupPop').hidden = true;
  const anchor = showDupPop.anchor;
  if (!anchor) return;
  showDupPop.anchor = null;
  anchor.setAttribute('aria-expanded', 'false');
  if (restoreFocus) anchor.focus({ preventScroll: true });
}

async function openItemById(id) {
  if (me.streamer) return openDetail(state.items.find(item => item.id === id) || { id });
  try {
    const data = await api('api/item?id=' + encodeURIComponent(id));
    openDetail(data.item);
  } catch (error) { toast(error.message); }
}

// 进入素材所在的文件夹，滚到那张卡片并闪一下
async function locateItem(id, path) {
  if (!$('detail').hidden) closeDetail();
  await go(path);
  let at = state.items.findIndex((i) => i.id === id);
  for (let guard = 0; at < 0 && !state.done && guard < 50; guard++) {
    await loadMore();
    at = state.items.findIndex((i) => i.id === id);
  }
  const card = at >= 0 && document.querySelector(`.card[data-index="${at}"]`);
  if (!card) { toast(uiText('已打开所在文件夹，但没找到这个素材（可能刚被移动）')); return; }
  card.scrollIntoView({ block: 'center' });
  card.classList.remove('flash');
  void card.offsetWidth;
  card.classList.add('flash');
}
