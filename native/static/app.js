'use strict';

const $ = (id) => document.getElementById(id);
const PAGE = 120;
const state = {
  dir: '', q: '', kind: '', sort: 'new',
  items: [], total: 0, loading: false, done: false, token: 0,
  tree: null, singleRoot: false, expanded: new Set(),
  detail: null, imageIndex: 0,
  avatar: '', avatars: [], direct: false,
};

const store = {
  get(key, fallback) { try { const v = localStorage.getItem('vrclib.' + key); return v === null ? fallback : JSON.parse(v); } catch { return fallback; } },
  set(key, value) { try { localStorage.setItem('vrclib.' + key, JSON.stringify(value)); } catch { /* 隐私模式下忽略 */ } },
};

const ICON = {
  folder: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>',
  chevron: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg>',
  download: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 19h14"/></svg>',
  stack: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 4 8 4-8 4-8-4zM4 12l8 4 8-4M4 16l8 4 8-4"/></svg>',
  open: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 4h6v6M20 4l-9 9M18 14v5H5V6h5"/></svg>',
  image: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="14" rx="2"/><path d="m4 16 5-5 4 4 2-2 5 5"/></svg>',
  search: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="6.5"/><path d="m16 16 4 4"/></svg>',
  trash: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4.5 7h15M9.5 7V4.8h5V7M6.5 7l.9 12.2h9.2l.9-12.2M10.2 10.5v5.5M13.8 10.5v5.5"/></svg>',
};

function esc(text) {
  return String(text ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function formatSize(bytes) {
  if (!bytes) return '';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let value = bytes, unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  return (value >= 100 || unit === 0 ? value.toFixed(0) : value.toFixed(1)) + ' ' + units[unit];
}

function formatDate(seconds) {
  if (!seconds) return '';
  const d = new Date(seconds * 1000);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function thumbURL(item, name, width) {
  return `thumb?id=${encodeURIComponent(item.id)}&n=${encodeURIComponent(name)}&w=${width}`;
}
function boothURL(id) {
  return `https://booth.pm/ja/items/${encodeURIComponent(id)}`;
}
function rawURL(item, name, download) {
  return `raw?id=${encodeURIComponent(item.id)}&n=${encodeURIComponent(name)}${download ? '&dl=1' : ''}`;
}

// 标题里的 "46アバター対応"、"10 avatars" 等，是 VRChat 素材最常用的适配信息。
function avatarSupport(title) {
  const m = /(\d{1,3})\s*(?:アバター|avatars?|体)\s*(?:対応|对应|support)/i.exec(title);
  return m ? Number(m[1]) : 0;
}

function uniqueExts(item) {
  return [...new Set((item.files || []).map((f) => f.e.toLowerCase()))];
}

async function api(path, options) {
  const response = await fetch(path, options);
  if (!response.ok) {
    let message = `请求失败（${response.status}）`;
    try { message = (await response.json()).error || message; } catch { /* 非 JSON */ }
    throw new Error(message);
  }
  return response.json();
}

// quiet：后台状态类提示（如「扫描完成」），带操作按钮的提示（撤销）显示期间不顶掉它
function toast(message, quiet) {
  if (quiet && Date.now() < (toast.lockedUntil || 0)) return;
  toast.lockedUntil = 0;
  const el = $('toast');
  el.textContent = message;
  el.hidden = false;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { el.hidden = true; }, 2200);
}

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
  const allNode = { name: '全部素材', path: '', count: tree.count };
  container.innerHTML = '<ul>' + renderNode(allNode, true) + top.map((n) => renderNode(n)).join('') + '</ul>';
}

function renderNode(node, isAll) {
  const children = isAll ? [] : node.children || [];
  const open = state.expanded.has(node.path);
  const active = state.dir === node.path || (isAll && state.singleRoot && state.dir === '0');
  return `<li>
    <div class="node${active ? ' active' : ''}">
      <button class="twisty${children.length ? '' : ' leaf'}" type="button" data-toggle="${esc(node.path)}" aria-expanded="${open}" aria-label="展开 ${esc(node.name)}" tabindex="${children.length ? 0 : -1}">${ICON.chevron}</button>
      <button class="node-link" type="button" data-dir="${esc(node.path)}" title="${esc(node.name)}${planRule(node.name) ? '\n放：' + esc(planRule(node.name)) : ''}">
        <span class="node-name">${esc(nodeLabel(node))}</span><span class="node-count">${node.count}</span>
      </button>
    </div>
    ${children.length && open ? '<ul>' + children.map((c) => renderNode(c)).join('') + '</ul>' : ''}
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
  const crumbs = $('crumbs');
  const parts = state.dir ? state.dir.split('/') : [];
  const start = state.singleRoot ? 1 : 0;
  const trail = [{ name: '全部素材', path: '' }];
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
  if (store.get('subdirSort', 'name') === 'count') dirs = [...dirs].sort((a, b) => (b.count || 0) - (a.count || 0));
  // 「未分到子分类」：直接放在这一层、没进任何子分类的素材数 = 本层总数 − 各子分类之和
  const node = state.dir ? findNode(state.dir) : null;
  const direct = node && dirs.length ? node.count - dirs.reduce((sum, d) => sum + (d.count || 0), 0) : 0;
  const directChip = direct > 0 || state.direct
    ? `<button class="folder-chip direct-chip" type="button" data-direct aria-pressed="${state.direct}" title="只看直接放在「${esc(node ? node.name : '')}」这一层、还没分到子分类的素材">${INBOX_ICON}<span>未分到子分类</span>${state.avatar ? '' : `<small>${direct}</small>`}</button>`
    : '';
  $('subdirs').innerHTML = state.q ? '' : directChip + dirs.map((d) =>
    `<button class="folder-chip${d.count ? '' : ' empty'}" type="button" data-dir="${esc(d.path)}" title="${esc(d.name)}${d.count ? '' : '（空文件夹）'}${planRule(d.name) ? '\n放：' + esc(planRule(d.name)) : ''}">${ICON.folder}<span>${esc(d.name)}</span>${state.avatar ? '' : `<small>${d.count}</small>`}</button>`).join('');
  updateSubdirsCollapse(state.q ? 0 : dirs.length);
}

// 子分类超过两行时收起，显示「展开全部」；子分类较多时可以按名称 / 数量排序
function updateSubdirsCollapse(count) {
  const box = $('subdirs');
  const bar = $('subdirsBar');
  const open = store.get('subdirsOpen', false);
  box.classList.remove('collapsed');
  const overflow = box.scrollHeight > 72;
  box.classList.toggle('collapsed', overflow && !open);
  bar.hidden = !(overflow || count > 8);
  $('subdirsToggle').hidden = !overflow;
  $('subdirsToggle').textContent = open ? '收起' : `展开全部 ${count} 个子分类`;
  $('subdirsToggle').setAttribute('aria-expanded', String(open));
  const sort = store.get('subdirSort', 'name');
  bar.querySelectorAll('[data-subsort]').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.subsort === sort)));
  updateSubdirsCollapse.count = count;
}

const INBOX_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 13h4l1.5 2.5h5L16 13h4"/><path d="M5.5 6h13l1.5 7v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-5z"/></svg>';

/* ---------- 封面墙 ---------- */

// 触屏（手机、平板）：浏览器自带的拖放不可用，改用长按拖动（见 bindTouchDrag）
const TOUCH = window.matchMedia('(hover: none) and (pointer: coarse)').matches;

function cardHTML(item, index) {
  const exts = uniqueExts(item);
  const dirLabel = cardDirLabel(item);
  let cover;
  if (item.cover) {
    cover = `<img src="${thumbURL(item, item.cover, 360)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')" onerror="this.replaceWith(Object.assign(document.createElement('div'),{className:'placeholder',innerHTML:'<small>预览图无法读取</small>'}))">`;
  } else {
    cover = `<div class="placeholder">${esc((exts[0] || '无图').toUpperCase())}<small>${item.booth ? '没有预览图 · 打开可从 BOOTH 补图' : '没有预览图'}</small></div>`;
  }
  let badge = '';
  // 只有一个文件时不显示文件数，各类型统一
  if ((item.kind === 'folder' || item.kind === 'pair') && item.files.length >= 2) badge = `<span class="badge">${ICON.stack}${item.files.length} 个文件</span>`;
  else if (item.kind === 'extracted') badge = `<span class="badge">${ICON.folder}解压文件夹 · ${item.count || 0} 个文件</span>`;
  else if (item.kind === 'pack') badge = `<span class="badge">${ICON.image}图片包 · ${item.images.length} 张</span>`;
  else if (item.kind === 'image') badge = `<span class="badge">${ICON.image}仅图片</span>`;
  const problems = (item.health || []).filter((h) => h.kind !== 'encrypted');
  if (problems.length) badge += `<span class="health-badge" title="${esc(problems.map((h) => `${h.file}：${h.msg}`).join('\n'))}">⚠ ${esc(HEALTH_LABEL[problems[0].kind])}</span>`;
  if (item.dup) badge += `<button class="dup-badge${item.dup.kind === 'merge' ? ' merge' : ''}" type="button" data-dup-pop="${index}" title="${DUP_KIND[item.dup.kind]}也在：\n${esc((item.dup.others || []).map((o) => pathLabel(o.path)).join('\n'))}\n点一下查看">${item.dup.kind === 'merge' ? `可补全 ×${item.dup.count}` : `重复 ×${item.dup.count}`}</button>`;
  const booth = item.booth
    ? `<a class="booth-link" href="${boothURL(item.booth)}" target="_blank" rel="noopener" title="在 BOOTH 打开商品 #${esc(item.booth)}" aria-label="在 BOOTH 打开 ${esc(item.title)}">${ICON.open}BOOTH</a>`
    : '';
  return `<div class="card" role="button" tabindex="0" data-index="${index}" aria-label="${esc(item.title)}"${TOUCH || (item.parts && item.parts.length) ? '' : ' draggable="true"'}>
    <div class="cover">${cover}${badge}${booth}</div>
    <div class="card-title" title="${esc(item.title)}">${esc(shownTitle(item))}</div>
    <div class="card-meta">${exts.slice(0, 3).map((e) => `<span class="ext ${esc(e)}">${esc(e)}</span>`).join('')}${item.update ? `<span class="upd-chip" title="${esc(item.update.note)}">有更新</span>` : ''}${item.gone ? '<span class="gone-chip" title="BOOTH 商品页已删除">已下架</span>' : ''}${mineBadge(item)}${fitBadge(item)}${typeTags(item)}<span class="size">${formatSize(item.size)}</span></div>
    ${dirLabel ? `<div class="card-dir" title="${esc(item.dir)}">${esc(dirLabel)}</div>` : ''}
    ${item.suggest && item.suggest.length ? `<button class="suggest-chip" type="button" data-suggest="${index}" title="建议移到「${esc(item.suggest[0].name)}」${item.suggest[0].why ? '\n依据：' + esc(item.suggest[0].why.join('、')) : ''}\n点一下直接移过去">→ ${esc(item.suggest[0].name)}</button>` : ''}
  </div>`;
}

// 「衣服 Clothes」→「衣服」：中文名后面跟英文的只显示中文部分，完整名称放在提示里。
function shortName(name) {
  const m = /^(.*?[　-鿿＀-￯）)]+)\s+[A-Za-z].*$/.exec(name || '');
  return m ? m[1] : name;
}

const PERSON_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="12" cy="8" r="3.5"/><path d="M5 20c.8-3.6 3.6-5.5 7-5.5s6.2 1.9 7 5.5"/></svg>';

// 卡片和详情标题：默认显示精简标题（去掉促销、适配人数、FULL SET 等），可在设置里关闭
function shownTitle(item) {
  return prefs.cleanTitle && item.display ? item.display : item.title;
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
  if (item.model) tags.push(`<span class="tag-model" title="单模型适配：${esc(item.model)}">${PERSON_ICON}${esc(item.model)}</span>`);
  if (item.category) tags.push(`<span class="tag-type" title="${esc(item.category)}">${esc(shortName(item.category))}</span>`);
  return tags.join('');
}

function mineBadge(item) {
  const mine = mineSet();
  if (!mine.size) return '';
  const hit = (item.avatars || []).map((a) => a.name).filter((n) => mine.has(n));
  if (!hit.length) return '';
  return `<span class="mine-fit" title="适配你的：${esc(hit.join('、'))}">✓ ${esc(hit[0])}${hit.length > 1 ? ` +${hit.length - 1}` : ''}</span>`;
}

function fitBadge(item) {
  const n = (item.avatars || []).length;
  return n >= 2 ? `<span class="fit" title="${esc(item.avatars.map((a) => a.name).join('、'))}">${n} 模型</span>` : '';
}

function refreshCard(item) {
  const index = state.items.indexOf(item);
  const card = document.querySelector(`.card[data-index="${index}"]`);
  if (index >= 0 && card) card.outerHTML = cardHTML(item, index);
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
async function softReload() {
  if (!state.items.length) return reload();
  const main = $('main');
  const top = main.getBoundingClientRect().top;
  let anchor = null;
  let offset = 0;
  for (const card of document.querySelectorAll('.card[data-index]')) {
    const rect = card.getBoundingClientRect();
    if (rect.bottom > top + 1) {
      anchor = state.items[Number(card.dataset.index)]?.id;
      offset = rect.top - top;
      break;
    }
  }
  const scroll = main.scrollTop;
  const want = Math.max(state.items.length, PAGE);
  const token = ++state.token;
  state.loading = true;
  try {
    const items = [];
    let data = null;
    while (items.length < want) {
      const params = new URLSearchParams({ dir: state.dir, q: state.q, kind: state.kind, sort: state.sort, avatar: state.avatar, offset: items.length, limit: Math.min(500, want - items.length) });
      if (state.direct && state.dir) params.set('direct', '1');
      if (state.tag) params.set('tag', state.tag);
      if (state.shop) params.set('shop', state.shop);
      data = await api('api/items?' + params);
      if (token !== state.token) return;
      items.push(...data.items);
      if (data.items.length === 0 || items.length >= data.total) break;
    }
    state.items = items;
    state.total = data.total;
    state.done = items.length >= data.total;
    renderLocation(data.subdirs);
    refreshSuggestAll();
    $('grid').innerHTML = data.total === 0 ? emptyHTML() : items.map((item, i) => cardHTML(item, i)).join('');
    $('count').textContent = `${data.total.toLocaleString()} 项`;
    if (selection.on) refreshSelection();
    const at = anchor ? items.findIndex((i) => i.id === anchor) : -1;
    const card = at >= 0 && document.querySelector(`.card[data-index="${at}"]`);
    if (card) main.scrollTop += card.getBoundingClientRect().top - top - offset;
    else main.scrollTop = scroll;
  } catch {
    /* 保留当前列表，下次扫描再刷新 */
  } finally {
    if (token === state.token) state.loading = false;
  }
  if (token === state.token && !state.done && sentinelVisible()) loadMore();
}

async function loadMore() {
  if (state.loading || state.done) return;
  state.loading = true;
  const token = state.token;
  const params = new URLSearchParams({ dir: state.dir, q: state.q, kind: state.kind, sort: state.sort, avatar: state.avatar, offset: state.items.length, limit: PAGE });
  if (state.direct && state.dir) params.set('direct', '1');
  if (state.tag) params.set('tag', state.tag);
  if (state.shop) params.set('shop', state.shop);
  try {
    const data = await api('api/items?' + params);
    if (token !== state.token) return;
    const grid = $('grid');
    if (state.items.length === 0) {
      grid.innerHTML = '';
      renderLocation(data.subdirs);
      renderTemps(data.temps);
      renderBatchBar(data.total);
      renderRenameBar(data.total);
      refreshSuggestAll();
    }
    const start = state.items.length;
    state.items.push(...data.items);
    state.total = data.total;
    state.done = state.items.length >= data.total || data.items.length === 0;
    grid.insertAdjacentHTML('beforeend', data.items.map((item, i) => cardHTML(item, start + i)).join(''));
    if (selection.on) refreshSelection();
    $('count').textContent = `${data.total.toLocaleString()} 项`;
    if (data.total === 0) grid.innerHTML = emptyHTML();
  } catch (error) {
    if (token === state.token) $('grid').innerHTML = `<div class="empty"><strong>没能读取素材列表</strong>${esc(error.message)}</div>`;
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
  if (lastState && !lastState.ready) return '<div class="empty"><strong>正在建立素材索引</strong>首次扫描完成后会自动显示。</div>';
  if (lastState && (!lastState.roots || lastState.roots.length === 0)) return '<div class="empty"><strong>还没有授权资源库目录</strong>在飞牛「应用中心 → VRC 素材库 → 应用设置 → 授权目录」中添加 VRChat Resource Library，保存后重启应用。</div>';
  if (state.avatar) return `<div class="empty"><strong>这里没有识别到适配 ${esc(state.avatar)} 的素材</strong>压缩包读取或 BOOTH 补充还在进行时，结果会继续增加；也可以取消模型筛选或换个分类。</div>`;
  if (state.q) return `<div class="empty"><strong>没有找到“${esc(state.q)}”</strong>换个关键词，或回到全部素材再搜。</div>`;
  return '<div class="empty"><strong>这个文件夹里没有素材</strong>可以从左侧选择其他分类。</div>';
}

function go(dir) {
  state.dir = dir;
  state.direct = false;
  if (dir) expandTo(dir + '/x');
  store.set('dir', dir);
  closeSidebar();
  renderTree();
  return reload();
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
  return names.join(' / ') || '资源库';
}

/* ---------- 重复素材：其他位置 ---------- */

const DUP_KIND = { file: '同一个压缩包', booth: '同一个 BOOTH 商品', merge: '同一个 BOOTH 商品的其他款式' };

function showDupPop(item, anchor) {
  const pop = $('dupPop');
  const others = (item.dup && item.dup.others) || [];
  pop.innerHTML = `<h4>${DUP_KIND[item.dup.kind]}也在这里<small>共 ${item.dup.count} 处</small></h4>
    <ul>${others.map((o, i) => `<li>
      <div class="where">${ICON.folder}<span>${esc(pathLabel(o.path))}</span></div>
      <div class="what">${esc(prefs.cleanTitle && o.display ? o.display : o.title)} · ${formatSize(o.size)}</div>
      <div class="acts"><button type="button" data-dup-open="${i}">打开</button><button type="button" data-dup-locate="${i}">去这个文件夹</button></div>
    </li>`).join('')}</ul>${item.booth ? '<div class="acts merge-acts"><button type="button" data-dup-merge>合并补全…</button></div>' : ''}`;
  pop.hidden = false;
  showDupPop.others = others;
  showDupPop.item = item;
  const r = anchor.getBoundingClientRect();
  const w = pop.offsetWidth;
  const h = pop.offsetHeight;
  pop.style.left = `${Math.max(12, Math.min(r.left, innerWidth - w - 12))}px`;
  pop.style.top = `${r.bottom + 6 + h > innerHeight - 12 ? Math.max(12, r.top - h - 6) : r.bottom + 6}px`;
}

function hideDupPop() { $('dupPop').hidden = true; }

async function openItemById(id) {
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
  if (!card) { toast('已打开所在文件夹，但没找到这个素材（可能刚被移动）'); return; }
  card.scrollIntoView({ block: 'center' });
  card.classList.remove('flash');
  void card.offsetWidth;
  card.classList.add('flash');
}

/* ---------- 详情 ---------- */

async function openDetail(item, attempt) {
  if (!item) return;
  updateItemNav(item);
  item.images = item.images || [];
  item.files = item.files || [];
  state.detail = item;
  if (!attempt) {
    state.imageIndex = Math.max(0, item.images.indexOf(item.cover));
    $('detail').hidden = false;
    document.body.style.overflow = 'hidden';
    $('detailPanel').scrollTop = 0;
    $('productScroll').scrollTop = 0;
    document.querySelector('.info').scrollTop = 0;
    renderDetail(item, null);
  }
  try {
    const data = await api('api/item?id=' + encodeURIComponent(item.id));
    if (state.detail !== item) return;
    // 打开时刚从 BOOTH 补了图：更新这条素材和列表里的卡片
    const gotCover = !item.cover && data.item.cover;
    Object.assign(item, data.item, { images: data.item.images || [], files: data.item.files || [] });
    if (gotCover) {
      state.imageIndex = 0;
      refreshCard(item);
      toast('已从 BOOTH 补上预览图，存进了素材文件夹');
    }
    renderDetail(item, data);
    // 后台正好在补这一个时，隔几秒再查，补好就显示
    if (((!item.cover && item.booth && data.boothEnabled) || data.galleryPending) && (attempt || 0) < 4) {
      setTimeout(() => { if (state.detail === item) openDetail(item, (attempt || 0) + 1); }, 5000);
    }
  } catch (error) {
    if (state.detail === item) {
      $('detailPath').textContent = error.message;
      $('introBody').innerHTML = `<p class="intro-empty">${esc(error.message)}</p>`;
    }
  }
}

const INTRO_SOURCE = { note: '来自下载说明', 'note-booth': '来自下载说明（BOOTH 补充）', page: '来自保存的 BOOTH 网页', booth: 'BOOTH 补充（暂存在应用里，尚未写进下载说明）' };

// 介绍原文按空行分段；单独一行的「【标题】」作为小标题；网址转成链接（只认 http / https）。
function linkify(text) {
  const parts = String(text).split(/(https?:\/\/[^\s<>"'（）「」]+)/g);
  return parts.map((part, i) => (i % 2
    ? `<a href="${esc(part)}" target="_blank" rel="noopener noreferrer">${esc(part)}</a>`
    : esc(part))).join('');
}

function introHTML(text) {
  return String(text).split(/\n{2,}/).map((block) => {
    const lines = block.split('\n');
    let head = '';
    if (/^\s*【[^】]{1,40}】\s*$/.test(lines[0]) || /^\s*[■◆◇●★☆▼▽]\s*\S.{0,38}$/.test(lines[0]) && lines.length > 1) {
      head = `<h4>${esc(lines.shift().trim())}</h4>`;
    }
    const body = lines.join('\n').trim();
    return head + (body ? `<p>${linkify(body)}</p>` : '');
  }).join('');
}

function renderIntro(item, data) {
  const body = $('introBody');
  const source = $('introSource');
  source.textContent = '';
  if (!data) {
    body.innerHTML = '<p class="intro-loading">正在读取商品介绍…</p>';
    return;
  }
  const intros = data.intros || [];
  if (intros.length) {
    const kinds = [...new Set(intros.map((b) => INTRO_SOURCE[b.source] || b.source))];
    source.textContent = kinds.join('、');
    body.innerHTML = intros.map((b) => `<div class="intro-part">
        ${intros.length > 1 && b.url ? `<a class="part-link" href="${esc(b.url)}" target="_blank" rel="noopener noreferrer">${esc(b.url)}</a>` : ''}
        ${introHTML(b.text)}
      </div>`).join('');
    return;
  }
  if (!item.booth) {
    body.innerHTML = `<div class="intro-empty">下载说明里没有商品介绍，也没有 Booth 商品号，无法自动补充。<br>
      <button class="btn" type="button" data-booth-find>${ICON.search}在 BOOTH 上找</button></div>`;
  } else if (!data.boothEnabled) {
    body.innerHTML = `<div class="intro-empty">这个素材的下载说明里还没有商品介绍。打开「从 BOOTH 补充」后，应用会按 Booth #${esc(item.booth)} 自动补上，以后打开就能看到。<br>
      <button class="btn" type="button" data-open-settings>打开适配识别设置</button></div>`;
  } else if (data.booth && data.booth.status === 'gone') {
    body.innerHTML = '<p class="intro-empty">BOOTH 上这个商品已经下架或删除，读不到商品介绍。</p>';
  } else {
    body.innerHTML = '<p class="intro-empty">暂时没能从 BOOTH 读到商品介绍（可能被暂停或网络不通），后台会稍后重试。</p>';
  }
}

const KIND_LABEL = { folder: '素材文件夹', pair: '同名配对', image: '仅图片', extracted: '解压文件夹', pack: '图片素材包' };

// 详情里的手动纠正：解压文件夹 / 图片包可以拆开；其他素材可以把所在文件夹整体当作一个素材。
function renderFix(item, data) {
  const modes = (data && data.folderModes) || {};
  const box = $('fixActions');
  const last = (p) => (p || '').split('/').pop();
  const rows = [];
  if (modes.base) {
    rows.push(`<button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(modes.basePath)}">恢复自动判断「${esc(last(item.base))}」</button>`);
  } else if (item.kind === 'extracted' || item.kind === 'pack' || item.kind === 'folder') {
    rows.push(`<button class="text-btn" type="button" data-folder-mode="category" data-folder-path="${esc(modes.basePath)}">拆开显示：把「${esc(last(item.base))}」当作分类文件夹</button>`);
  }
  if (item.dir && (item.kind === 'pair' || item.kind === 'image')) {
    rows.push(modes.dir
      ? `<button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(modes.dirPath)}">恢复自动判断「${esc(last(item.dir))}」</button>`
      : `<button class="text-btn" type="button" data-folder-mode="item" data-folder-path="${esc(modes.dirPath)}">把所在文件夹「${esc(last(item.dir))}」整体当作一个素材</button>`);
  }
  const folderRows = rows.length;
  if (item.booth) rows.push(`<button class="text-btn" type="button" data-booth-find>${item.bound ? `Booth #${esc(item.booth)} 是手动绑定的，不对？重新绑定` : 'Booth 号不对？重新绑定'}</button>`);
  $('fixBlock').hidden = !data || rows.length === 0;
  box.innerHTML = rows.join('') + (folderRows ? '<small>修改后会重新扫描资源库，记录在应用设置里。</small>' : '');
}

async function setFolderMode(folderPath, mode) {
  try {
    await api('api/folder-mode', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path: folderPath, mode }) });
    toast(mode === 'item' ? '已设为整体一个素材，正在重新扫描' : mode === 'category' ? '已设为分类文件夹，正在重新扫描' : '已恢复自动判断，正在重新扫描');
    closeDetail();
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    if (!$('settings').hidden) loadMergePreview();
  } catch (error) {
    toast(error.message);
  }
}

function renderDetail(item, data) {
  const booth = data && data.booth;
  $('detailTitle').textContent = shownTitle(item);
  const raw = shownTitle(item) !== item.title;
  $('detailRaw').hidden = !raw;
  $('detailRaw').textContent = raw ? item.title : '';
  $('detailPath').textContent = data ? data.nasPath : '读取中…';

  const shop = [];
  if (booth && booth.shop) shop.push(booth.shopUrl ? `<a href="${esc(booth.shopUrl)}" target="_blank" rel="noopener noreferrer">${esc(booth.shop)}</a>` : `<span>${esc(booth.shop)}</span>`);
  if (booth && booth.category) shop.push(`<span class="dot">·</span><span class="cat">${esc(booth.category)}</span>`);
  $('shopLine').innerHTML = shop.join('');

  const boothName = booth && booth.name && booth.name.trim() !== item.title.trim() && booth.name.trim() !== shownTitle(item) ? booth.name : '';
  $('boothName').hidden = !boothName;
  $('boothName').textContent = boothName ? 'BOOTH：' + boothName : '';

  const price = $('priceRow');
  if (booth && booth.status === 'gone') {
    price.hidden = false;
    price.innerHTML = '<span class="gone">BOOTH 商品已下架</span>';
  } else if (booth && booth.price) {
    price.hidden = false;
    price.innerHTML = `${esc(booth.price)}<small>BOOTH 售价${booth.adult ? ' · R18' : ''}</small>`;
  } else {
    price.hidden = true;
  }

  const chips = [];
  if (item.booth) chips.push(`<span class="chip accent">Booth #${esc(item.booth)}</span>`);
  const declared = avatarSupport(item.title);
  if (declared) chips.push(`<span class="chip">标题：${declared} 个模型适配</span>`);
  chips.push(`<span class="chip">${KIND_LABEL[item.kind] || item.kind}</span>`);
  if (item.added || item.mtime) chips.push(`<span class="chip">入库 ${formatDate(item.added || item.mtime)}</span>`);
  if (booth && booth.published) chips.push(`<span class="chip">发售 ${esc(booth.published.slice(0, 10))}</span>`);
  $('detailChips').innerHTML = chips.join('');

  const actions = [];
  if (item.booth) actions.push(`<a class="btn primary" href="${boothURL(item.booth)}" target="_blank" rel="noopener">${ICON.open}在 BOOTH 打开</a>`);
  if (!(item.parts && item.parts.length)) actions.push(`<button class="btn" type="button" data-move-one>${MOVE_ICON}移动到…</button>`);
  if (!item.booth) actions.push(`<button class="btn" type="button" data-booth-find title="按标题搜 BOOTH，比对封面后选出对应的商品">${ICON.search}在 BOOTH 上找</button>`);
  if (item.booth) actions.push(`<button class="btn" type="button" id="boothRefresh" title="立即重新获取这个商品的 BOOTH 资料与介绍、写回下载说明、补预览图，并下载全部商品图">${REFRESH_ICON}从 BOOTH 重新获取</button>`);
  if (deleteOn() && !(item.parts && item.parts.length)) actions.push(`<button class="btn danger" type="button" data-delete-one title="移进回收站（Delete 键），可以在 设置 → 回收站 里恢复">${ICON.trash}删除</button>`);
  if (item.images.length) actions.push(`<a class="btn" id="rawLink" href="${rawURL(item, item.images[state.imageIndex])}" target="_blank" rel="noopener">${ICON.image}查看原图</a>`);
  $('detailActions').innerHTML = actions.join('');

  const options = (booth && booth.options) || [];
  $('optionsBlock').hidden = options.length < 2;
  $('optionList').innerHTML = options.slice(0, 14).map((o) => `<li><span class="opt-name">${esc(o.name || '（未命名）')}</span><span class="opt-price">${o.price ? '¥ ' + o.price.toLocaleString() : '免费'}</span></li>`).join('')
    + (options.length > 14 ? `<li class="more">还有 ${options.length - 14} 个选项，见 BOOTH 页面</li>` : '');

  const passwords = (data && data.passwords) || [];
  $('passwordBlock').hidden = !passwords.length;
  $('passwordList').innerHTML = passwords.map((p) => `<li><code>${esc(p)}</code><button class="text-btn" type="button" data-copy="${esc(p)}">复制</button></li>`).join('');

  const extracted = item.kind === 'extracted' || item.kind === 'pack';
  const files = (item.files || []).map((f) => extracted
    ? `<li class="file plain">
      <span class="ext ${esc(f.e.toLowerCase())}">${esc(f.e)}</span>
      <span class="file-name">${esc(f.n)}</span>
      <span class="file-size">${formatSize(f.s)}</span>
    </li>`
    : `<li class="file">
      <span class="ext ${esc(f.e.toLowerCase())}">${esc(f.e)}</span>
      <span class="file-name">${esc(f.n)}</span>
      <span class="file-size">${formatSize(f.s)}</span>
      ${deleteOn() && item.files.length >= 2 ? `<button class="file-del" type="button" data-del-file="${esc(f.n)}" title="只删除这个压缩包（移进回收站）" aria-label="删除 ${esc(f.n)}">${ICON.trash}</button>` : ''}
      <a href="${rawURL(item, f.n, true)}" download title="下载 ${esc(f.n)}" aria-label="下载 ${esc(f.n)}">${ICON.download}</a>
    </li>`);
  const notes = (item.notes || []).map((n) => `<li class="file">
      <span class="ext">${esc(n.split('.').pop())}</span>
      <span class="file-name">${esc(n)}</span>
      <span class="file-size">说明</span>
      <a href="${rawURL(item, n)}" target="_blank" rel="noopener" title="打开 ${esc(n)}" aria-label="打开 ${esc(n)}">${ICON.open}</a>
    </li>`);
  $('filesTitle').textContent = extracted
    ? `${KIND_LABEL[item.kind]} · ${item.count || 0} 个文件 · ${formatSize(item.size)}（不提供下载，可复制 NAS 位置到文件管理打开）`
    : item.files && item.files.length ? `文件 · ${item.files.length} 个 · ${formatSize(item.size)}` : '文件';
  $('detailFiles').innerHTML = files.concat(notes).join('') || '<li class="file-size">只有图片，没有压缩包</li>';

  $('tagBlock').hidden = true; // 标签改在左侧商品介绍下方显示
  renderRelated(item, data);

  renderFit(item);
  renderUpdate(item);
  renderHealth(item);
  renderDups(item, data);
  renderSuggest(item);
  renderRename(item);
  renderFix(item, data);
  renderIntro(item, data);
  renderStage();
}

// 复制文字（原样，不合并空格）。用 http 访问 NAS 时浏览器不提供剪贴板接口，退回到隐藏文本框 + 复制命令。
async function copyText(text, label) {
  let ok = false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      ok = true;
    }
  } catch { /* 改用下面的方法 */ }
  if (!ok) {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;';
    document.body.appendChild(area);
    area.select();
    try { ok = document.execCommand('copy'); } catch { ok = false; }
    area.remove();
  }
  toast(ok ? `已复制${label}` : `浏览器不允许直接复制，请手动选中${label}`);
  return ok;
}

function renderStage() {
  const item = state.detail;
  const images = item.images || [];
  const img = $('stageImg');
  const many = images.length > 1;
  $('prevImg').hidden = $('nextImg').hidden = !many;
  $('stageIndex').textContent = many ? `${state.imageIndex + 1} / ${images.length}` : '';
  if (!images.length) {
    $('stageBg').style.backgroundImage = 'none';
    img.hidden = true;
    $('stageEmpty').hidden = false;
    $('stageEmpty').innerHTML = `<span>${esc((uniqueExts(item)[0] || '').toUpperCase() || '无图')}<small>${item.booth ? (lastState?.analysis?.booth?.enabled ? '正在从 BOOTH 补预览图…' : '打开「从 BOOTH 补充」后可补预览图') : '没有预览图'}</small></span>`;
    $('strip').innerHTML = '';
    return;
  }
  img.hidden = false;
  $('stageEmpty').hidden = true;
  const name = images[state.imageIndex];
  img.alt = name;
  img.src = thumbURL(item, name, 1600);
  $('stageBg').style.backgroundImage = `url("${thumbURL(item, name, 360)}")`;
  img.onerror = () => { img.onerror = null; img.src = rawURL(item, name); };
  const raw = $('rawLink');
  if (raw) raw.href = rawURL(item, name);
  // 同一个素材里切图只更新选中的缩略图，不重建整排（避免切换动画时缩略图条闪动）
  const strip = $('strip');
  const stripKey = many ? item.id + '|' + images.length : '';
  if (strip.dataset.key !== stripKey) {
    strip.dataset.key = stripKey;
    strip.innerHTML = many ? images.map((n, i) =>
      `<button type="button" data-image="${i}" aria-current="false" aria-label="第 ${i + 1} 张"><img src="${thumbURL(item, n, 360)}" alt="" loading="lazy"></button>`).join('') : '';
  }
  strip.querySelectorAll('[data-image]').forEach((b) => b.setAttribute('aria-current', String(Number(b.dataset.image) === state.imageIndex)));
  const current = strip.querySelector('[aria-current="true"]');
  if (current) current.scrollIntoView({ block: 'nearest', inline: 'center' });
}

// 切换预览图的左右滑动：当前图朝反方向滑出淡去，新图解码完成后从行进方向滑入。
// direction：1 = 下一张（新图从右边进来），-1 = 上一张。
function slideStage(direction, apply) {
  const img = $('stageImg');
  const reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  document.querySelectorAll('.stage-ghost').forEach((g) => g.remove());
  if (img.getAnimations) img.getAnimations().forEach((a) => a.cancel());
  img.style.opacity = '';
  if (!direction || reduce || !prefs.slide || img.hidden || !img.getAttribute('src') || !img.animate) {
    apply();
    return;
  }
  const distance = Math.min(140, img.offsetWidth * 0.12);
  const ghost = img.cloneNode(false);
  ghost.removeAttribute('id');
  ghost.className = 'stage-ghost';
  ghost.setAttribute('aria-hidden', 'true');
  ghost.style.top = img.offsetTop + 'px';
  ghost.style.height = img.offsetHeight + 'px';
  img.after(ghost);
  ghost.animate([{ transform: 'translateX(0)', opacity: 1 }, { transform: `translateX(${-direction * distance}px)`, opacity: 0 }],
    { duration: 240, easing: 'cubic-bezier(.4, 0, .2, 1)', fill: 'forwards' })
    .finished.then(() => ghost.remove(), () => ghost.remove());
  img.style.opacity = '0';
  apply();
  const enter = () => {
    if (!img.isConnected) return;
    img.style.opacity = '';
    img.animate([{ transform: `translateX(${direction * distance}px)`, opacity: 0 }, { transform: 'translateX(0)', opacity: 1 }],
      { duration: 300, easing: 'cubic-bezier(.2, .8, .2, 1)' });
  };
  const ready = img.decode ? img.decode() : Promise.resolve();
  ready.then(enter, enter);
  // 保险：页面在后台时动画不推进；到时间强制收尾，保证新图显示、旧图移除
  clearTimeout(slideStage.timer);
  slideStage.timer = setTimeout(() => {
    ghost.remove();
    img.style.opacity = '';
    if (img.getAnimations) img.getAnimations().forEach((a) => a.finish());
  }, 1200);
}

function stepImage(delta) {
  const images = state.detail?.images || [];
  if (images.length < 2) return;
  state.imageIndex = (state.imageIndex + delta + images.length) % images.length;
  slideStage(Math.sign(delta), renderStage);
}

function showImage(index) {
  const direction = Math.sign(index - state.imageIndex);
  if (!direction) return;
  state.imageIndex = index;
  slideStage(direction, renderStage);
}

function closeDetail() {
  $('detail').hidden = true;
  document.body.style.overflow = '';
  $('stageImg').removeAttribute('src');
  const at = state.detail ? state.items.findIndex((i) => i.id === state.detail.id) : -1;
  const card = document.querySelector(`.card[data-index="${at}"]`);
  state.detail = null;
  if (card) card.focus({ preventScroll: true });
}

async function copyPath() {
  const box = $('detailPath');
  if (await copyText(box.textContent, ' NAS 路径')) return;
  const range = document.createRange();
  range.selectNodeContents(box);
  const selection = getSelection();
  selection.removeAllRanges();
  selection.addRange(range);
}

/* ---------- 扫描状态 ---------- */

let lastState = null;
let pollTimer = 0;

async function refreshState() {
  try {
    const s = await api('api/state');
    const wasScanning = lastState && (lastState.scanning || lastState.settling);
    const wasAnalyzing = lastState && lastState.analysis && (lastState.analysis.running || (lastState.analysis.booth && lastState.analysis.booth.running));
    const deleteChanged = Boolean(lastState && lastState.allowDelete) !== Boolean(s.allowDelete);
    lastState = s;
    if (deleteChanged) applyDeleteUI();
    const analyzing = s.analysis && (s.analysis.running || (s.analysis.booth && s.analysis.booth.running));
    renderProgress();
    if (wasAnalyzing && !analyzing) {
      loadAvatars();
      if (!$('settings').hidden) api('api/insights').then((d) => { insightsData = d; renderInsights(); }).catch(() => {});
    }
    $('rescanBtn').classList.toggle('spinning', Boolean(s.scanning || s.settling));
    updateCheckCounts(s);
    $('scanState').textContent = s.scanning ? `扫描中 · ${s.walked} 个文件夹` : s.settling ? '等待导入完成' : '';
    const roots = (s.roots || []).map((r) => esc(r)).join('<br>');
    $('libraryFoot').innerHTML = s.ready
      ? `${roots}<br>${(s.count || 0).toLocaleString()} 项 · ${new Date(s.scanTime).toLocaleString()} 更新`
      : roots || '未授权目录';
    const notice = $('notice');
    const problems = [].concat(s.errors || [], s.error ? [s.error] : []);
    notice.hidden = problems.length === 0;
    notice.className = 'notice warn';
    notice.textContent = problems.length ? `有 ${problems.length} 个目录无法读取：${problems.slice(0, 3).join('；')}` : '';
    const busy = s.scanning || s.settling;
    renderScanBar();
    if (wasScanning && !busy) {
      await loadTree();
      softReload();
      const ls = s.lastScan;
      const changes = ls && (ls.added || ls.removed)
        ? `新增 ${ls.added.toLocaleString()} 个${ls.removed ? `、移走 ${ls.removed.toLocaleString()} 个` : ''}${ls.added && s.analysis?.booth?.enabled ? '，后台开始补介绍与图片' : ''}`
        : `共 ${(s.count || 0).toLocaleString()} 项`;
      toast(`扫描完成，${changes}`, true);
      if (!$('settings').hidden) loadMergePreview();
    } else if (!state.tree && s.ready) {
      await loadTree();
    }
    clearTimeout(pollTimer);
    if (busy) pollTimer = setTimeout(refreshState, 1500);
    else if (analyzing) pollTimer = setTimeout(refreshState, !$('settings').hidden ? 3000 : !$('scanBar').hidden ? 6000 : 15000);
  } catch {
    clearTimeout(pollTimer);
    pollTimer = setTimeout(refreshState, 5000);
  }
}

// 扫描状态条：扫描中、等待导入完成、后台为新素材补资料
function renderScanBar() {
  const s = lastState || {};
  const bar = $('scanBar');
  const action = $('scanBarAction');
  clearInterval(renderScanBar.timer);
  const fresh = s.fresh;
  const booth = s.analysis?.booth;
  const freshBooth = fresh && booth?.enabled && fresh.booth > fresh.boothDone;
  const listing = s.analysis?.running;
  let title = '';
  let detail = () => '';
  let mode = '';
  action.hidden = true;
  if (s.scanning || s.settling) {
    // 本地时钟走秒，只有和服务器差得较多时才校正，避免每次轮询时数字来回跳
    const now = Date.now();
    const start = now - (s.elapsed || 0) * 1000;
    if (!renderScanBar.start || Math.abs(renderScanBar.start - start) > 2500) renderScanBar.start = start;
    const until = now + (s.settleIn || 0) * 1000;
    if (s.scanning || !renderScanBar.until || Math.abs(renderScanBar.until - until) > 2500) renderScanBar.until = until;
    const clock = (sec) => { const t = Math.max(0, Math.round(sec)); return t >= 60 ? `${Math.floor(t / 60)} 分 ${t % 60} 秒` : `${t} 秒`; };
    const added = s.freshCount ? `新增 ${s.freshCount.toLocaleString()} 个` : '';
    if (s.scanning) {
      mode = 'scanning';
      title = s.round > 1 ? `正在扫描资源库（第 ${s.round} 轮）` : '正在扫描资源库';
      detail = () => [`已读 ${(s.walked || 0).toLocaleString()} 个文件夹`, added, `用时 ${clock((Date.now() - renderScanBar.start) / 1000)}`].filter(Boolean).join(' · ');
    } else {
      mode = 'settling';
      title = '资源库还在变化，等文件写完再扫一遍';
      detail = () => [added, `${clock((renderScanBar.until - Date.now()) / 1000)}后第 ${(s.round || 1) + 1} 轮`].filter(Boolean).join(' · ');
      action.textContent = '现在就扫';
      action.hidden = false;
      action.dataset.act = 'rescan';
    }
    renderScanBar.timer = setInterval(() => { $('scanBarDetail').textContent = detail(); }, 1000);
  } else if (freshBooth || (fresh && listing)) {
    mode = 'background';
    title = `后台为 ${fresh.total.toLocaleString()} 个新素材补充资料`;
    const parts = [];
    if (freshBooth) parts.push(`BOOTH 介绍 ${fresh.boothDone}/${fresh.booth}`);
    if (listing) parts.push('读取压缩包内文件');
    if (booth.pausedUntil && new Date(booth.pausedUntil) > new Date()) parts.push('BOOTH 暂停中');
    detail = () => parts.join(' · ');
    action.textContent = '查看进度';
    action.hidden = false;
    action.dataset.act = 'settings';
  }
  if (mode !== 'scanning' && mode !== 'settling') renderScanBar.start = 0;
  bar.hidden = !mode;
  bar.className = `scanbar ${mode}`;
  $('scanBarTitle').textContent = title;
  $('scanBarDetail').textContent = detail();
}

// 从文件管理切回来时比对分类文件夹，有改动就自动重新扫描（10 秒内最多一次）
async function checkDiskChanges() {
  if (Date.now() - (checkDiskChanges.last || 0) < 10000) return;
  checkDiskChanges.last = Date.now();
  try {
    const data = await api('api/check', { method: 'POST' });
    if (data.changed) {
      toast('发现资源库有改动，正在重新扫描', true);
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    }
  } catch { /* 忽略 */ }
}

async function loadTree() {
  state.tree = sortTree(await api('api/tree'));
  renderTree();
}

// 文件夹名按 A–Z 排：中文取拼音首字母、英文取首字母，同一个字母里中英文混排（按拼音 / 字母）；
// 数字开头的排最前，日文等其他文字排最后。
const zhCollator = new Intl.Collator('zh-Hans-CN', { numeric: true, sensitivity: 'base' });
const PINYIN_LETTERS = 'ABCDEFGHJKLMNOPQRSTWXYZ';
const PINYIN_BOUNDS = '阿八嚓哒妸发旮哈讥咔垃妈拏噢妑七呥仨他屲夕丫帀'; // 各拼音首字母的第一个字
function nameInitial(name) {
  const ch = String(name).trim().charAt(0);
  if (/[0-9]/.test(ch)) return '0';
  if (/[a-z]/i.test(ch)) return ch.toUpperCase();
  if (/\p{Script=Han}/u.test(ch)) {
    let letter = '';
    for (let i = 0; i < PINYIN_BOUNDS.length; i++) {
      if (zhCollator.compare(ch, PINYIN_BOUNDS[i]) >= 0) letter = PINYIN_LETTERS[i];
    }
    if (letter) return letter;
  }
  return '~';
}
function nameCompare(a, b) {
  const ia = nameInitial(a), ib = nameInitial(b);
  return ia === ib ? zhCollator.compare(a, b) : ia < ib ? -1 : 1;
}
function sortTree(node) {
  if (node && node.children && node.children.length) {
    node.children.sort((a, b) => nameCompare(a.name, b.name));
    node.children.forEach(sortTree);
  }
  return node;
}


/* ---------- 适配模型 ---------- */

const SRC_LABEL = { folder: '单模型文件夹', name: '素材名', archive: '压缩包内文件', booth: 'BOOTH' };

async function loadAvatars() {
  try {
    state.avatars = await api('api/avatars');
  } catch {
    state.avatars = [];
  }
  renderAvatarList();
  // 有「我的模型」时给已显示的卡片补上「✓ 模型」标记
  if (mineSet().size) document.querySelectorAll('.card[data-index]').forEach((card) => refreshCard(state.items[Number(card.dataset.index)]));
}

function avatarLabel(name) {
  return name === '@mine' ? '我的模型' : name;
}

async function toggleMine(name) {
  const mine = new Set((state.avatars || []).filter((a) => a.mine).map((a) => a.name));
  if (mine.has(name)) mine.delete(name); else mine.add(name);
  try {
    await api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ myAvatars: [...mine] }) });
    await loadAvatars();
    if (state.avatar === '@mine' && mine.size === 0) setAvatar('');
    else if (state.avatar === '@mine') reload();
    else document.querySelectorAll('.card[data-index]').forEach((card) => refreshCard(state.items[Number(card.dataset.index)]));
    toast(mine.has(name) ? `已把 ${name} 加入「我的模型」` : `已把 ${name} 移出「我的模型」`);
  } catch (error) { toast(error.message); }
}

function mineSet() {
  return new Set((state.avatars || []).filter((a) => a.mine).map((a) => a.name));
}

function setAvatar(name) {
  state.avatar = name;
  store.set('avatar', name);
  $('avatarLabel').textContent = avatarLabel(name) || '适配模型';
  $('avatarBtn').classList.toggle('active', Boolean(name));
  const chip = $('avatarChip');
  chip.hidden = !name;
  chip.innerHTML = name ? `适配 ${esc(avatarLabel(name))}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>` : '';
  chip.setAttribute('aria-label', name ? `取消适配 ${name} 的筛选` : '');
  closeAvatarPop();
  reload();
}

function renderAvatarList() {
  const list = $('avatarList');
  if (!list) return;
  const q = $('avatarSearch').value.trim().toLowerCase();
  const rows = (state.avatars || []).filter((a) => !q || a.name.toLowerCase().includes(q) || (a.ja || '').toLowerCase().includes(q));
  const byCount = [...rows].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  const item = (a) => `<li class="row"><button type="button" role="option" data-avatar="${esc(a.name)}" aria-selected="${a.name === state.avatar}">
      <span class="name">${esc(a.name)}${a.ja ? `<span class="ja">${esc(a.ja)}</span>` : ''}</span><span class="num">${a.count}</span></button><button class="star${a.mine ? ' on' : ''}" type="button" data-star="${esc(a.name)}" title="${a.mine ? '从「我的模型」移除' : '加入「我的模型」'}" aria-label="${a.mine ? '从我的模型移除' : '加入我的模型'} ${esc(a.name)}">${a.mine ? '★' : '☆'}</button></li>`;
  const html = [];
  const mine = (state.avatars || []).filter((a) => a.mine).map((a) => a.name);
  if (!q && mine.length) html.push(`<li><button class="mine-all" type="button" role="option" data-avatar="@mine" aria-selected="${state.avatar === '@mine'}"><span class="name">只看我的模型能用的<small>${esc(mine.join('、'))}</small></span></button></li>`);
  if (!q) html.push(`<li><button type="button" role="option" data-avatar="" aria-selected="${!state.avatar}"><span class="name">全部模型（不筛选）</span></button></li>`);
  if (!q && !mine.length) html.push('<li class="hint">点模型右边的 ☆ 加入「我的模型」，就能一键只看你能用的素材，卡片上也会标出来。</li>');
  html.push(...byCount.map(item));
  if (!rows.length) html.push('<li class="group">没有匹配的模型</li>');
  list.innerHTML = html.join('');
}

function openAvatarPop() {
  $('avatarPop').hidden = false;
  $('avatarBtn').setAttribute('aria-expanded', 'true');
  $('avatarSearch').value = '';
  renderAvatarList();
  $('avatarSearch').focus();
}

function closeAvatarPop() {
  $('avatarPop').hidden = true;
  $('avatarBtn').setAttribute('aria-expanded', 'false');
}

function avatarJa(name) {
  return ((state.avatars || []).find((a) => a.name === name) || {}).ja || '';
}

function renderFit(item) {
  const refs = item.avatars || [];
  const declared = avatarSupport(item.title);
  $('fitTitle').textContent = refs.length ? `适配模型 · ${refs.length}` : '适配模型';
  const mine = mineSet();
  $('fitChips').innerHTML = refs.map((r) => `<button type="button" data-fit="${esc(r.name)}"${mine.has(r.name) ? ' class="mine"' : ''} title="${mine.has(r.name) ? '你的模型。' : ''}来源：${r.src.map((s) => SRC_LABEL[s] || s).join('、')}。点击只看适配 ${esc(r.name)} 的素材">
      <span class="src-dots">${r.src.map((s) => `<i class="src-dot ${esc(s)}"></i>`).join('')}</span>${esc(r.name)}${avatarJa(r.name) ? `<span class="ja">${esc(avatarJa(r.name))}</span>` : ''}</button>`).join('');
  const used = [...new Set(refs.flatMap((r) => r.src))];
  const notes = [];
  if (!refs.length) {
    notes.push(item.kind === 'image' ? '仅图片，没有可识别的压缩包。' : '还没识别到适配模型。压缩包读取或 BOOTH 补充完成后会更新；也可以在设置里给模型补充别名。');
  } else {
    notes.push(used.map((s) => `<span class="legend"><i class="src-dot ${esc(s)}"></i>${SRC_LABEL[s] || s}</span>`).join(''));
  }
  if (declared && declared > refs.length) notes.push(`<span class="warn">标题写 ${declared} 个模型适配，已识别 ${refs.length} 个，可能不全。</span>`);
  $('fitNote').innerHTML = notes.join('<br>');
}

/* ---------- 设置 ---------- */

let settingsData = null;
let insightsData = null;

async function openSettings() {
  $('settings').hidden = false;
  document.body.style.overflow = 'hidden';
  try {
    [settingsData, insightsData] = await Promise.all([api('api/settings'), api('api/insights')]);
  } catch (error) {
    toast(error.message);
    return;
  }
  $('boothToggle').checked = settingsData.boothEnabled;
  $('aliasText').value = settingsData.aliases;
  $('singleDirName').textContent = settingsData.singleDir || '单模型适配 Single';
  $('boothStore').innerHTML = '补到的资料写进各素材自己的下载说明末尾（「BOOTH 资料」区块，原有内容不动；没有说明的素材新建 <code>包名-下载说明.txt</code> 或文件夹里的 <code>下载说明.txt</code>）。应用数据丢失或重装后，从说明里读回，不用重新访问 BOOTH。需要把授权目录设为「读写」。';
  $('mergeToggle').checked = Boolean(settingsData.mergeFolders);
  renderSettingsExtras();
  showSettingsTab(store.get('settingsTab', 'general'));
  renderInsights();
  renderProgress();
  loadMergePreview();
}

async function loadMergePreview() {
  const box = $('mergePreview');
  let data;
  try {
    data = await api('api/preview');
  } catch (error) {
    box.textContent = error.message;
    return;
  }
  $('mergeToggle').checked = Boolean(data.enabled);
  const p = data.preview;
  if (!p) {
    box.innerHTML = '<p class="set-help">还没有对比数据，扫描完成后显示。</p>';
    return;
  }
  const stat = (n, label) => `<div class="merge-stat"><b>${n.toLocaleString()}</b><span>${label}</span></div>`;
  const folder = (s) => {
    const parts = s.path.split('/');
    const name = parts.pop();
    return `<span class="path" title="${esc(s.path)}">${esc(parts.slice(-2).join(' / '))}${parts.length ? ' / ' : ''}<b>${esc(name)}</b></span>`;
  };
  const samples = p.samples.map((s) => `<li>${folder(s)}<span class="num">${s.kind === 'pack' ? '图片包' : '解压文件夹'} · ${s.merged ? '合并 ' + s.merged + ' 个' : '新出现'}</span></li>`).join('');
  const kept = p.keptImages.map((s) => `<li>${folder({ path: s.path || '（根目录）' })}<span class="num">${s.merged} 张</span></li>`).join('');
  const modes = data.folderModes.map((m) => `<li>${folder({ path: m.path.replace(/^\d+\//, '') })}<span class="num">${m.mode === 'item' ? '整体一个素材' : '当作分类'} · <button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(m.path)}">取消</button></span></li>`).join('');
  box.innerHTML = `
    <div class="merge-stats">
      ${stat(p.extracted, '个解压文件夹')}
      ${stat(p.packs, '个图片素材包')}
      ${stat(p.mergedItems, '个零散素材被合并')}
      ${stat(p.imagesBefore - p.imagesAfter, '个「仅图片」不再单独显示')}
    </div>
    <p class="set-help">${data.enabled ? '已启用' : '未启用'}：素材总数 ${p.before.toLocaleString()} → ${p.after.toLocaleString()}；「仅图片」${p.imagesBefore.toLocaleString()} → ${p.imagesAfter.toLocaleString()}。${p.newItems ? `另有 ${p.newItems} 个解压文件夹此前完全没显示，启用后会出现。` : ''}</p>
    ${samples ? `<h4>会合并的文件夹（按合并数量排序，最多 60 个）</h4><ul class="merge-list">${samples}</ul>` : ''}
    ${kept ? `<h4>启用后仍是「仅图片」最多的文件夹（检查有没有漏掉的贴图）</h4><ul class="merge-list">${kept}</ul>` : ''}
    ${modes ? `<h4>手动指定的文件夹</h4><ul class="merge-list">${modes}</ul>` : ''}`;
}

function closeSettings() {
  $('settings').hidden = true;
  document.body.style.overflow = '';
}

function progressRow(label, done, total, extra) {
  const pct = total ? Math.min(100, Math.round((done / total) * 100)) : 0;
  return `<div class="progress"><span>${label}</span><span class="bar"><i style="width:${pct}%"></i></span><span class="num">${done.toLocaleString()} / ${total.toLocaleString()}${extra ? ' · ' + extra : ''}</span></div>`;
}

function renderProgress() {
  if ($('settings').hidden || !lastState || !lastState.analysis) return;
  const a = lastState.analysis;
  $('progressRows').innerHTML = progressRow('压缩包内文件', a.listed, a.total, a.running ? '读取中' : '');
  const b = a.booth;
  const rows = [];
  if (b) rows.push(progressRow('BOOTH 资料', b.done, b.total, b.enabled ? (b.running ? '获取中' : '') : '未开启'));
  if (b && (b.noteWritten || b.notePending)) rows.push(progressRow('写进下载说明', b.done - (b.notePending || 0), b.done, b.noteError ? '已暂停' : ''));
  if (b && (b.coversAdded || b.coverPending)) rows.push(progressRow('补预览图', b.coversAdded || 0, (b.coversAdded || 0) + (b.coverPending || 0), b.noteError ? '已暂停' : ''));
  $('boothProgress').innerHTML = rows.join('');
  if (b) {
    $('galleryStatus').textContent = b.gallery
      ? `本次已下载 ${(b.galleryAdded || 0).toLocaleString()} 张，还有 ${(b.galleryPending || 0).toLocaleString()} 个素材待补。`
      : (b.galleryPending ? `开启后约有 ${(b.galleryPending || 0).toLocaleString()} 个素材可以补图。` : '');
  }
  const status = $('boothStatus');
  status.className = 'set-status';
  if (b && b.noteError) {
    status.className = 'set-status warn';
    status.textContent = b.noteError;
  } else if (b && b.error) {
    status.className = 'set-status warn';
    status.textContent = b.error;
  } else if (b && b.enabled) {
    status.textContent = b.done >= b.total ? `已获取全部 ${b.total.toLocaleString()} 个商品的资料。` : `剩余约 ${(b.total - b.done).toLocaleString()} 个商品，预计 ${Math.ceil(((b.total - b.done) * 3) / 60)} 分钟。关闭页面不影响后台获取。`;
  } else {
    status.textContent = '';
  }
}

function renderInsights() {
  if (!insightsData) return;
  const rows = insightsData.coverage || [];
  $('coverageTable').innerHTML = rows.length
    ? `<thead><tr><th>分类（不含单模型）</th><th class="num">已识别</th><th class="num">素材</th><th class="num">比例</th></tr></thead><tbody>${rows.map((r) =>
      `<tr><td><button type="button" data-cover-dir="${esc(r.path)}">${esc(r.dir)}</button></td><td class="num">${r.matched.toLocaleString()}</td><td class="num">${r.total.toLocaleString()}</td><td class="num">${r.total ? Math.round((r.matched / r.total) * 100) : 0}%</td></tr>`).join('')}</tbody>`
    : '';
  const options = ['<option value="">归入模型…</option>'].concat((insightsData.avatars || []).map((a) => `<option value="${esc(a)}">${esc(a)}</option>`)).join('');
  const list = insightsData.candidates || [];
  $('candidateList').innerHTML = list.length
    ? list.slice(0, 120).map((c) => `<li data-token="${esc(c.token)}">
        <span class="cand-token">${esc(c.token)}<small>${c.booth && c.count < 2 ? 'BOOTH 选项' : c.count + ' 处'}</small><span class="cand-example" title="${esc(c.example)}">${esc(c.example)}</span></span>
        <select aria-label="把 ${esc(c.token)} 归入模型">${options}</select>
        <button class="text-btn" type="button" data-ignore>忽略</button>
      </li>`).join('')
    : `<li class="empty-row">${lastState && lastState.analysis && lastState.analysis.running ? '压缩包还在读取中，读完后这里会列出候选名。' : '没有需要处理的候选名。'}</li>`;
}

async function resolveCandidate(token, avatar) {
  try {
    await api('api/candidate', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token, avatar }) });
    toast(avatar ? `已把「${token}」归入 ${avatar}` : `已忽略「${token}」`);
    [settingsData, insightsData] = await Promise.all([api('api/settings'), api('api/insights')]);
    $('aliasText').value = settingsData.aliases;
    renderInsights();
    loadAvatars();
  } catch (error) {
    toast(error.message);
  }
}

async function saveSettings(patch, message) {
  try {
    settingsData = await api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch) });
    renderSettingsExtras();
    if (message) toast(message);
    if ('aliases' in patch) {
      $('aliasText').value = settingsData.aliases;
      insightsData = await api('api/insights');
      renderInsights();
      loadAvatars();
      reload();
    }
    refreshState();
  } catch (error) {
    toast(error.message);
  }
}

function bindFit() {
  $('avatarBtn').addEventListener('click', () => ($('avatarPop').hidden ? openAvatarPop() : closeAvatarPop()));
  $('avatarSearch').addEventListener('input', renderAvatarList);
  $('avatarSearch').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') {
      const first = $('avatarList').querySelector('[data-avatar]');
      if (first) setAvatar(first.dataset.avatar);
    }
  });
  $('avatarList').addEventListener('click', (event) => {
    const star = event.target.closest('[data-star]');
    if (star) { event.stopPropagation(); toggleMine(star.dataset.star); return; }
    const button = event.target.closest('[data-avatar]');
    if (button) setAvatar(button.dataset.avatar);
  });
  document.addEventListener('click', (event) => {
    if (!$('avatarPop').hidden && !event.target.closest('.avatar-picker')) closeAvatarPop();
  });
  $('avatarChip').addEventListener('click', () => setAvatar(''));
  $('fitChips').addEventListener('click', (event) => {
    const chip = event.target.closest('[data-fit]');
    if (chip) { closeDetail(); setAvatar(chip.dataset.fit); }
  });

  $('settingsBtn').addEventListener('click', openSettings);
  $('settings').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-settings]')) closeSettings();
    const cover = event.target.closest('[data-cover-dir]');
    if (cover) { closeSettings(); go(cover.dataset.coverDir); }
    const ignore = event.target.closest('[data-ignore]');
    if (ignore) resolveCandidate(ignore.closest('li').dataset.token, '');
  });
  $('candidateList').addEventListener('change', (event) => {
    if (event.target.tagName === 'SELECT' && event.target.value) resolveCandidate(event.target.closest('li').dataset.token, event.target.value);
  });
  $('boothToggle').addEventListener('change', (event) => {
    saveSettings({ boothEnabled: event.target.checked }, event.target.checked ? '已开启 BOOTH 补充，后台开始获取' : '已关闭 BOOTH 补充');
  });
  $('aliasSave').addEventListener('click', () => saveSettings({ aliases: $('aliasText').value }, '别名已保存，已重新匹配'));
  $('aliasReset').addEventListener('click', () => saveSettings({ aliases: '' }, '已恢复内置别名'));
  $('mergeToggle').addEventListener('change', async (event) => {
    await saveSettings({ mergeFolders: event.target.checked }, event.target.checked ? '已启用整体识别，正在重新扫描' : '已关闭整体识别，正在重新扫描');
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  });
  // 详情和设置里的「整体 / 拆开 / 恢复自动」按钮
  document.addEventListener('click', (event) => {
    const button = event.target.closest('[data-folder-mode]');
    if (button) setFolderMode(button.dataset.folderPath, button.dataset.folderMode);
  });
}


/* ---------- 移动素材 ---------- */

const MOVE_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/><path d="M10 13h6m-2.5-2.5L16 13l-2.5 2.5"/></svg>';
const CHECK_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>';

const selection = { on: false, ids: new Set(), last: -1 };
const mover = { ids: [], path: '', single: false, all: false };

function setSelecting(on) {
  selection.on = on;
  selection.last = -1;
  if (!on) selection.ids.clear();
  $('app').classList.toggle('selecting', on);
  $('selectBtn').setAttribute('aria-pressed', String(on));
  $('selectBtn').querySelector('span').textContent = on ? '完成' : '选择';
  refreshSelection();
}

function refreshSelection() {
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    card.classList.toggle('selected', Boolean(item && selection.ids.has(item.id)));
  });
  const n = selection.ids.size;
  $('selectBar').hidden = !selection.on;
  $('selectCount').textContent = n ? `已选 ${n} 个素材` : '点卡片选择要移动的素材，按住 Shift 可连选';
  $('selectMove').disabled = n === 0;
  $('selectDelete').hidden = !deleteOn();
  $('selectDelete').disabled = n === 0;
}

function toggleCard(index, range) {
  const item = state.items[index];
  if (!item) return;
  if (range && selection.last >= 0) {
    const [a, b] = [Math.min(selection.last, index), Math.max(selection.last, index)];
    const select = !selection.ids.has(item.id);
    for (let i = a; i <= b; i++) {
      if (state.items[i]) select ? selection.ids.add(state.items[i].id) : selection.ids.delete(state.items[i].id);
    }
  } else if (selection.ids.has(item.id)) {
    selection.ids.delete(item.id);
  } else {
    selection.ids.add(item.id);
  }
  selection.last = index;
  refreshSelection();
}

async function openMover(ids, startPath) {
  mover.ids = ids;
  $('moveDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  $('moveTitle').textContent = `移动 ${ids.length} 个素材`;
  $('moveError').hidden = true;
  $('newFolderName').value = '';
  let start = startPath || state.dir || '';
  try {
    const top = await api('api/dirs?path=');
    mover.single = top.single;
    if (!start && top.single) start = '0';
  } catch { /* 留在根 */ }
  mover.all = !prefs.moveCategories;
  loadMoveDir(start);
  renderMoveRecent();
}

// 最近移动到的几个文件夹，点一下直接定位过去
async function renderMoveRecent() {
  const box = $('moveRecent');
  box.hidden = true;
  let batches = [];
  try { batches = await api('api/moves'); } catch { return; }
  const seen = new Set();
  const targets = [];
  for (const b of batches) {
    const target = `${b.root || 0}/${b.target || ''}`.replace(/\/$/, ''); // 记录里是相对授权目录的路径
    if (b.undone || b.kind === 'rename' || seen.has(target)) continue;
    seen.add(target);
    targets.push(target);
    if (targets.length >= 6) break;
  }
  if (!targets.length) return;
  box.innerHTML = '<span>最近移到</span>' + targets.map((t) => {
    const parts = t.split('/');
    const label = parts.length > 1 ? parts.at(-1) : (findNode(t)?.name || '资源库');
    const full = parts.slice(1).join(' / ') || label;
    return `<button type="button" data-move-dir="${esc(t)}" title="${esc(full)}">${esc(label)}</button>`;
  }).join('');
  box.hidden = false;
}

function closeMover() {
  $('moveDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
}

async function loadMoveDir(path) {
  const list = $('moveList');
  list.innerHTML = '<li class="move-empty">读取中…</li>';
  let data;
  try {
    data = await api('api/dirs?path=' + encodeURIComponent(path) + (mover.all ? '' : '&only=category'));
  } catch (error) {
    list.innerHTML = `<li class="move-empty">${esc(error.message)}</li>`;
    return;
  }
  mover.path = data.path;
  // 面包屑：根 / 一级 / 二级 …
  const parts = data.path ? data.path.split('/') : [];
  const crumbs = [{ name: '授权目录', path: '' }];
  for (let i = 0; i < parts.length; i++) {
    const p = parts.slice(0, i + 1).join('/');
    const node = findNode(p);
    crumbs.push({ name: i === 0 ? (node ? node.name : '资源库') : parts[i], path: p });
  }
  const shown = mover.single ? crumbs.slice(1) : crumbs;
  $('moveCrumbs').innerHTML = shown.map((c, i) => i < shown.length - 1
    ? `<button type="button" data-move-dir="${esc(c.path)}">${esc(c.name)}</button><span class="sep">/</span>`
    : `<span class="here">${esc(c.name)}</span>`).join('');
  data.dirs.sort((a, b) => nameCompare(a.name, b.name));
  list.innerHTML = data.dirs.length
    ? data.dirs.map((d) => `<li><button type="button" data-move-dir="${esc(d.path)}">${ICON.folder}<span class="name">${esc(d.name)}${planRule(d.name) ? `<small class="rule">放：${esc(planRule(d.name))}</small>` : ''}</span>${d.count ? `<span class="num">${d.count}</span>` : ''}${ICON.chevron}</button></li>`).join('')
    : '<li class="move-empty">这里没有子文件夹。可以直接移到这里，或在下面新建一个。</li>';
  const hiddenNote = $('moveHidden');
  hiddenNote.hidden = !(data.hidden || (mover.all && prefs.moveCategories));
  hiddenNote.innerHTML = mover.all
    ? '正在显示全部文件夹。<button type="button" data-move-toggle>只看分类文件夹</button>'
    : `已隐藏 ${data.hidden} 个素材文件夹。<button type="button" data-move-toggle>显示全部</button>`;
  const here = shown.at(-1)?.name || '';
  const canMove = Boolean(data.path);
  $('moveHere').disabled = !canMove;
  $('moveHere').textContent = canMove ? `移到「${here}」` : '先选择一个文件夹';
  $('newFolderRow').hidden = !canMove;
}

function showMoveError(message) {
  const box = $('moveError');
  box.textContent = message;
  box.hidden = false;
}

async function createFolder() {
  const name = $('newFolderName').value.trim();
  if (!name) { showMoveError('先输入新文件夹的名字'); $('newFolderName').focus(); return; }
  try {
    const data = await api('api/mkdir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: mover.path, name }) });
    $('newFolderName').value = '';
    $('moveError').hidden = true;
    toast(`已新建文件夹「${name}」`);
    loadMoveDir(data.path);
  } catch (error) {
    showMoveError(error.message);
  }
}

async function doMove() {
  const button = $('moveHere');
  button.disabled = true;
  try {
    await moveItemsTo(mover.ids, mover.path);
    closeMover();
  } catch (error) {
    showMoveError(error.message);
  } finally {
    button.disabled = false;
  }
}

const HEALTH_LABEL = { broken: '可能损坏', volumes: '分卷不全', empty: '空文件', encrypted: '加密' };

const REFRESH_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 0 0-14.3-4.9L4 8m0-4v4h4M4 13a8 8 0 0 0 14.3 4.9L20 16m0 4v-4h-4"/></svg>';

// ---------- 合并补全 ----------
// 同一个 BOOTH 商品分几次下载存成了几份：合并成一个「<商品号> <精简标题>」文件夹。同名文件逐个选怎么处理。

const mergeState = { item: null, plan: null };

async function openMergeDialog(item) {
  mergeState.item = item;
  mergeState.plan = null;
  $('mergeBody').innerHTML = '<p class="set-help">正在计算合并方案…</p>';
  $('mergeApply').disabled = true;
  $('mergeDialog').hidden = false;
  try {
    const plan = await api('api/merge?id=' + encodeURIComponent(item.id));
    if (mergeState.item !== item) return;
    mergeState.plan = plan;
    renderMergePlan(plan);
  } catch (error) {
    $('mergeBody').innerHTML = `<p class="move-error">${esc(error.message)}</p>`;
  }
}

function closeMergeDialog() {
  mergeState.item = null;
  $('mergeDialog').hidden = true;
}

function renderMergePlan(plan) {
  const date = (s) => (s ? formatDate(s) : '');
  const parts = plan.targetPath.split('/');
  const parent = pathLabel(parts.slice(0, -1).join('/'));
  const vars = plan.variations || [];
  const haveN = vars.filter((v) => v.have).length;
  const missing = vars.filter((v) => !v.have).map((v) => v.name);
  const sameDefault = plan.allowDelete ? 'delete-new' : 'rename';
  const html = [];
  html.push(`<p class="set-help">把同一个 BOOTH 商品（#${esc(plan.booth)}）的 ${plan.members.length} 份合并成一个素材。全部只是移动，可以撤销；删掉的东西进回收站。</p>`);
  html.push(`<div class="merge-target">${plan.targetExists ? '并入已有的文件夹' : '新建文件夹'}：<b>${esc(parts[parts.length - 1])}</b><br><small>位置：${esc(parent)}</small></div>`);
  if (vars.length) {
    html.push(`<section class="merge-sec"><h4>BOOTH 款式 · 合并后 ${haveN}/${vars.length}<small>${missing.length ? '还缺：' + esc(missing.join('、')) : '全都有了'}</small></h4>
      <div class="merge-vars">${vars.map((v) => `<span class="${v.have ? 'have' : ''}" title="${esc(v.avatars.join('、'))}">${v.have ? '✓ ' : ''}${esc(v.name)}</span>`).join('')}</div></section>`);
  }
  html.push(`<section class="merge-sec"><h4>各份内容<small>按入库先后</small></h4>${plan.members.map((m) => `<div class="merge-member">
      <header><b title="${esc(m.title)}">${esc(prefs.cleanTitle && m.display ? m.display : m.title)}</b><small>${m.isTarget ? '目标文件夹 · ' : ''}入库 ${esc(date(m.added))}</small></header>
      <div class="where">${esc(pathLabel(m.path))}</div>
      <ul class="merge-files">${m.files.map((f) => `<li><span class="n" title="${esc(f.name)}">${esc(f.name)}</span><span class="s">${formatSize(f.size)}</span>${(f.avatars || []).length ? `<span class="av">${f.avatars.map((a) => `<i>${esc(a)}</i>`).join('')}</span>` : ''}</li>`).join('')}</ul>
    </div>`).join('')}</section>`);
  if (plan.conflicts.length) {
    html.push(`<section class="merge-sec"><h4>同名文件 · ${plan.conflicts.length} 个<small>放进同一个文件夹会重名，逐个选怎么处理</small></h4>${plan.conflicts.map((c, i) => {
      const def = c.same ? sameDefault : 'rename';
      const off = plan.allowDelete ? '' : ' off';
      const dis = plan.allowDelete ? '' : ' disabled';
      return `<div class="merge-conflict">
        <b>${esc(c.name)}</b>${c.same ? '<small>（大小完全一样，多半是同一个文件）</small>' : ''}
        <div class="cmp"><b>旧</b><span>${esc(pathLabel(c.older.path))}${c.older.added ? ` · 入库 ${esc(date(c.older.added))}` : ''}</span><span>${formatSize(c.older.size)}</span><b>新</b><span>${esc(pathLabel(c.newer.path))} · 入库 ${esc(date(c.newer.added))}</span><span>${formatSize(c.newer.size)}</span></div>
        <label><input type="radio" name="mc${i}" value="rename" data-key="${esc(c.key)}"${def === 'rename' ? ' checked' : ''}> 两个都留：新的改名为「${esc(c.renamed)}」</label>
        <label class="${off}"><input type="radio" name="mc${i}" value="delete-new" data-key="${esc(c.key)}"${def === 'delete-new' ? ' checked' : ''}${dis}> 删掉新的，留旧的</label>
        <label class="${off}"><input type="radio" name="mc${i}" value="delete-old" data-key="${esc(c.key)}"${dis}> 删掉旧的，留新的</label>
      </div>`;
    }).join('')}${plan.allowDelete ? '' : '<p class="set-help">要删除其中一个，先在 设置 → 回收站 里打开「允许删除」。</p>'}</section>`);
  }
  if (plan.redundant.length) {
    html.push(`<section class="merge-sec merge-extra"><h4>合并后多余的压缩包<small>里面的模型别的包都有，可能是重复下载或旧版本</small></h4>
      ${plan.redundant.map((r) => `<label><input type="checkbox" data-extra="${esc(r.from)}"${plan.allowDelete ? '' : ' disabled'}> 同时删掉 ${esc(r.name)} <small>${formatSize(r.size)} · ${esc(r.avatars.join('、'))}</small></label>`).join('')}
      ${plan.allowDelete ? '' : '<p class="set-help">打开「允许删除」后可以在这里顺手删掉。不删也没关系，合并后它们照样在一个文件夹里。</p>'}</section>`);
  }
  $('mergeBody').innerHTML = html.join('');
  $('mergeApply').disabled = false;
  $('mergeApply').textContent = plan.targetExists ? '并入' : '合并';
}

async function applyMerge() {
  const plan = mergeState.plan;
  const item = mergeState.item;
  if (!plan || !item) return;
  const choices = {};
  $('mergeBody').querySelectorAll('input[type=radio]:checked').forEach((r) => { choices[r.dataset.key] = r.value; });
  const extra = [...$('mergeBody').querySelectorAll('input[data-extra]:checked')].map((c) => c.dataset.extra);
  $('mergeApply').disabled = true;
  try {
    const response = await fetch('api/merge', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, choices, extra }) });
    const data = await response.json();
    if (!response.ok && !data.batch) throw new Error(data.error || `合并失败（${response.status}）`);
    closeMergeDialog();
    if (!$('detail').hidden) closeDetail();
    const name = plan.targetPath.split('/').pop();
    toastAction(response.ok ? `已合并到「${name}」${data.trashed ? `，删掉 ${data.trashed} 个（在回收站里）` : ''}` : data.error, '撤销', async () => {
      try {
        if (data.batch) await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: data.batch }) });
        if (data.trashBatch) await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', id: data.trashBatch }) });
        toast('已撤销合并，正在重新扫描');
      } catch (error) { toast(error.message); }
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    });
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
    $('mergeApply').disabled = false;
  }
}

function bindMerge() {
  $('mergeDialog').addEventListener('click', (event) => { if (event.target.closest('[data-close-merge]')) closeMergeDialog(); });
  $('mergeApply').addEventListener('click', applyMerge);
  $('dupMerge').addEventListener('click', () => { if (state.detail) openMergeDialog(state.detail); });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('mergeDialog').hidden) { event.stopImmediatePropagation(); closeMergeDialog(); }
  }, true);
}

// ---------- 删除与回收站 ----------
// 删除 = 移进资源库里的隐藏文件夹 .vrc-回收站，可以恢复；默认关闭，在 设置 → 回收站 里打开。

function deleteOn() {
  return Boolean((lastState && lastState.allowDelete) || (settingsData && settingsData.allowDelete));
}

// 开关变化后：多选栏、空文件夹按钮、打开着的详情跟着变
function applyDeleteUI() {
  if (selection.on) refreshSelection();
  $('planEmptyDelete').hidden = !deleteOn();
  if (state.detail && !$('detail').hidden) openDetail(state.detail, 1);
}

let deleteResolve = null;

// 确认窗口：列出要删的东西和总大小；超过 20 项或 5 GB、以及彻底删除时要输入「删除」两个字
function confirmDelete({ title, intro, lines, total, permanent }) {
  if (deleteResolve) deleteResolve(false);
  return new Promise((resolve) => {
    const typed = permanent || lines.length > 20 || (total || 0) > 5 * 1024 ** 3;
    $('deleteTitle').textContent = title;
    $('deleteIntro').textContent = intro;
    $('deleteList').innerHTML = lines.slice(0, 300).map((l) => `<li><span title="${esc(l.name)}">${esc(l.name)}</span><small>${l.size != null ? formatSize(l.size) : ''}</small></li>`).join('')
      + (lines.length > 300 ? `<li><span>……还有 ${lines.length - 300} 项</span></li>` : '');
    $('deleteTypeWrap').hidden = !typed;
    $('deleteTypeHint').textContent = permanent ? '彻底删除后无法恢复，请输入「删除」两个字确认' : '数量较多，请输入「删除」两个字确认';
    $('deleteType').value = '';
    $('deleteConfirm').textContent = permanent ? '彻底删除' : '删除';
    $('deleteConfirm').disabled = typed;
    $('deleteDialog').hidden = false;
    (typed ? $('deleteType') : $('deleteConfirm')).focus();
    deleteResolve = (ok) => {
      deleteResolve = null;
      $('deleteDialog').hidden = true;
      resolve(ok);
    };
  });
}

function itemByID(id) {
  return state.items.find((i) => i.id === id) || (state.detail && state.detail.id === id ? state.detail : null);
}

async function deleteItems(ids) {
  const items = ids.map(itemByID).filter(Boolean);
  if (!items.length) return;
  const total = items.reduce((sum, i) => sum + (i.size || 0), 0);
  const ok = await confirmDelete({
    title: items.length > 1 ? `删除 ${items.length} 个素材` : '删除素材',
    intro: `连同预览图、下载说明一起移进回收站，共 ${formatSize(total)}。可以在 设置 → 回收站 里恢复。`,
    lines: items.map((i) => ({ name: shownTitle(i), size: i.size })),
    total,
  });
  if (!ok) return;
  let data;
  try {
    data = await api('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }) });
  } catch (error) {
    toast(error.message);
    return;
  }
  const fromDetail = !$('detail').hidden && state.detail && ids.length === 1 && ids[0] === state.detail.id;
  if (!$('detail').hidden && !fromDetail) closeDetail();
  setSelecting(false);
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && ids.includes(item.id)) card.classList.add('moved');
  });
  toastAction(`已删除 ${data.batch.items.length} 个素材（在回收站里）`, '撤销', () => restoreTrash(data.batch.id));
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  if (fromDetail) {
    const at = detailIndex(state.detail);
    const hasNext = state.items.slice(at + 1).some((_, k) => !document.querySelector(`.card[data-index="${at + 1 + k}"]`)?.classList.contains('moved')) || !state.done;
    if (hasNext) stepItem(1); else closeDetail();
  }
}

// 只删除素材里的一个压缩包
async function deleteFile(item, name) {
  const file = (item.files || []).find((f) => f.n === name);
  const ok = await confirmDelete({
    title: '删除压缩包',
    intro: `只删除「${shownTitle(item)}」里的这一个压缩包，其余文件不动。移进回收站，可以恢复。`,
    lines: [{ name, size: file ? file.s : null }],
    total: file ? file.s : 0,
  });
  if (!ok) return;
  try {
    const data = await api('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, file: name }) });
    toastAction(`已删除 ${name}（在回收站里）`, '撤销', () => restoreTrash(data.batch.id));
    item.files = item.files.filter((f) => f.n !== name);
    item.size = item.files.reduce((sum, f) => sum + f.s, 0);
    if (state.detail === item) renderDetail(item, null);
    refreshCard(item);
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(() => { if (state.detail === item) openDetail(item, 1); }, 3000);
  } catch (error) {
    toast(error.message);
  }
}

// 空文件夹：真正空的直接删，只有系统小文件的进回收站
async function deleteEmptyDirs(treePaths, names) {
  if (!treePaths.length) return false;
  const ok = await confirmDelete({
    title: `删除 ${treePaths.length} 个空文件夹`,
    intro: '这些文件夹里已经没有素材。真正空的直接删掉；只剩 Thumbs.db 这类系统小文件的移进回收站。有内容的不会动。',
    lines: names.map((name) => ({ name })),
    total: 0,
  });
  if (!ok) return false;
  try {
    const response = await fetch('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ emptyDirs: treePaths }) });
    const data = await response.json();
    toast(response.ok ? `已删除 ${data.removed} 个空文件夹` : (data.error || `删除失败（${response.status}）`));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    return (data.removed || 0) > 0;
  } catch (error) {
    toast(error.message);
    return false;
  }
}

async function restoreTrash(id) {
  try {
    const data = await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', id }) });
    toast(`已恢复 ${data.restored} 项，正在重新扫描`);
  } catch (error) {
    toast(error.message);
  }
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  if (!$('settings').hidden) loadTrash();
}

const trashState = { batches: [] };

async function loadTrash() {
  let data;
  try {
    data = await api('api/trash');
  } catch (error) {
    $('trashSummary').textContent = error.message;
    return;
  }
  trashState.batches = data.batches;
  $('allowDeleteToggle').checked = data.allowDelete;
  const count = data.batches.reduce((sum, b) => sum + b.items.length, 0);
  $('trashSummary').textContent = data.batches.length
    ? `共 ${count} 项，${formatSize(data.size)}。不会自动清理；「彻底删除」后无法恢复。`
    : '回收站是空的。';
  $('trashPurgeAll').hidden = !data.batches.length || !data.allowDelete;
  const where = (entry) => {
    const dir = entry.from.split('/').slice(0, -1).join('/');
    return dir || '资源库根目录';
  };
  $('trashList').innerHTML = data.batches.map((b) => `<li class="trash-batch">
      <div class="trash-head">
        <span>${esc(new Date(b.time).toLocaleString())} 删除 · ${b.items.length} 项 · ${formatSize(b.size)}</span>
        <span class="trash-acts">
          <button class="text-btn" type="button" data-trash-restore="${esc(b.id)}">恢复</button>
          ${data.allowDelete ? `<button class="text-btn danger" type="button" data-trash-purge="${esc(b.id)}">彻底删除</button>` : ''}
        </span>
      </div>
      <ul>${b.items.map((it) => `<li>
        ${it.cover ? `<img src="api/trash-file?root=${b.root}&p=${encodeURIComponent(it.cover)}" alt="" loading="lazy" onerror="this.replaceWith(Object.assign(document.createElement('div'),{className:'noimg'}))">` : '<div class="noimg"></div>'}
        <div><b title="${esc(it.title)}">${esc(it.title)}</b><small title="${esc(where(it.entries[0]))}">原位置：${esc(where(it.entries[0]))}${it.entries.length > 1 ? ` · ${it.entries.length} 个文件` : ''}</small></div>
      </li>`).join('')}</ul>
    </li>`).join('');
}

async function purgeTrash(id) {
  const batches = id ? trashState.batches.filter((b) => b.id === id) : trashState.batches;
  if (!batches.length) return;
  const lines = batches.flatMap((b) => b.items.map((it) => ({ name: it.title, size: it.entries.reduce((sum, e) => sum + e.size, 0) })));
  const total = batches.reduce((sum, b) => sum + b.size, 0);
  const ok = await confirmDelete({
    title: id ? '彻底删除这一批' : '清空回收站',
    intro: `从 NAS 上彻底删除，共 ${formatSize(total)}，之后无法恢复。`,
    lines,
    total,
    permanent: true,
  });
  if (!ok) return;
  try {
    await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(id ? { action: 'purge', id } : { action: 'purgeAll' }) });
    toast(id ? '已彻底删除' : '回收站已清空');
  } catch (error) {
    toast(error.message);
  }
  loadTrash();
}

function bindTrash() {
  $('allowDeleteToggle').addEventListener('change', async (event) => {
    await saveSettings({ allowDelete: event.target.checked }, event.target.checked ? '已允许删除（删除的东西会进回收站）' : '已关闭删除');
    lastState = { ...(lastState || {}), allowDelete: event.target.checked };
    applyDeleteUI();
    loadTrash();
  });
  $('trashList').addEventListener('click', (event) => {
    const restore = event.target.closest('[data-trash-restore]');
    if (restore) restoreTrash(restore.dataset.trashRestore);
    const purge = event.target.closest('[data-trash-purge]');
    if (purge) purgeTrash(purge.dataset.trashPurge);
  });
  $('trashPurgeAll').addEventListener('click', () => purgeTrash(''));
  $('deleteDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-delete]') && deleteResolve) deleteResolve(false);
  });
  $('deleteConfirm').addEventListener('click', () => { if (deleteResolve) deleteResolve(true); });
  $('deleteType').addEventListener('input', (event) => { $('deleteConfirm').disabled = event.target.value.trim() !== '删除'; });
  $('deleteType').addEventListener('keydown', (event) => { if (event.key === 'Enter' && !$('deleteConfirm').disabled && deleteResolve) deleteResolve(true); });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('deleteDialog').hidden) { event.stopImmediatePropagation(); if (deleteResolve) deleteResolve(false); }
  }, true);
  $('selectDelete').addEventListener('click', () => { if (selection.ids.size) deleteItems([...selection.ids]); });
  $('detail').addEventListener('click', (event) => {
    if (event.target.closest('[data-delete-one]') && state.detail) deleteItems([state.detail.id]);
    const file = event.target.closest('[data-del-file]');
    if (file && state.detail) deleteFile(state.detail, file.dataset.delFile);
  });
}

// 在 BOOTH 上找：按标题搜索，比对封面后由用户确认绑定；也可以粘贴链接或商品号
const findState = { item: null, seq: 0 };

function openBoothFind() {
  const item = state.detail;
  if (!item) return;
  findState.item = item;
  $('findQuery').value = '';
  $('findRef').value = '';
  $('boothFindDialog').hidden = false;
  searchBoothFor('');
}

function closeBoothFind() {
  findState.seq++;
  findState.item = null;
  $('boothFindDialog').hidden = true;
}

async function searchBoothFor(query) {
  const item = findState.item;
  if (!item) return;
  const seq = ++findState.seq;
  $('findStatus').textContent = '正在搜索 BOOTH，并比对封面…';
  $('findResults').innerHTML = '';
  $('findSearch').disabled = true;
  try {
    const data = await api(`api/booth-search?id=${encodeURIComponent(item.id)}${query ? '&q=' + encodeURIComponent(query) : ''}`);
    if (seq !== findState.seq) return;
    $('findQuery').value = data.query;
    const results = data.results || [];
    const matched = results.filter((c) => c.coverMatch).length;
    $('findStatus').textContent = !results.length
      ? '没有搜到。可以把搜索词改短一点（比如只留商品名的主要部分）再搜，或者直接在下面粘贴商品链接。'
      : `搜到 ${results.length} 个结果。` + (!data.hasCover ? '这个素材没有预览图，只能按标题判断，请点开商品页确认。'
        : matched ? `其中 ${matched} 个封面和本地预览图一致，排在最前。` : '没有封面一致的，请点开商品页仔细确认，或换个搜索词。');
    $('findResults').innerHTML = results.map((c) => {
      const tags = [];
      if (c.current) tags.push('<b class="cur">当前</b>');
      if (c.coverMatch) tags.push('<b class="ok">封面一致</b>');
      else if (c.coverDist >= 0) tags.push('<b>封面不同</b>');
      if (c.titleScore >= 0.8) tags.push('<b class="ok">标题相符</b>');
      return `<li class="find-card${c.coverMatch ? ' match' : ''}">
        ${c.thumb ? `<img src="${esc(c.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<div class="noimg"></div>'}
        <div class="find-info">
          <a class="t" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 打开">${esc(c.name || '#' + c.id)}</a>
          <small>${esc(c.shop || '')}${c.price ? ' · ' + esc(c.price) : ''} · #${esc(c.id)}</small>
          <span class="find-tags">${tags.join('')}</span>
        </div>
        <button class="btn${c.coverMatch ? ' primary' : ''}" type="button" data-bind-booth="${esc(c.id)}"${c.current ? ' disabled' : ''}>选择</button>
      </li>`;
    }).join('');
  } catch (error) {
    if (seq === findState.seq) $('findStatus').textContent = error.message;
  } finally {
    if (seq === findState.seq) $('findSearch').disabled = false;
  }
}

async function bindBooth(ref) {
  const item = findState.item;
  if (!item) return;
  $('findStatus').textContent = ref ? '正在绑定并从 BOOTH 读取资料…' : '正在解除绑定…';
  const buttons = [...$('boothFindDialog').querySelectorAll('button')];
  buttons.forEach((b) => { b.disabled = true; });
  try {
    const data = await api('api/booth-bind', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, booth: ref }) });
    closeBoothFind();
    if (data.unbound) {
      toast('已解除绑定，正在重新扫描');
      closeDetail();
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
      return;
    }
    item.booth = data.booth;
    item.bound = true;
    toast(data.fetchError ? `已绑定 Booth #${data.booth}，这次没能读到资料：${data.fetchError}（之后会自动重试）`
      : data.gone ? `已绑定 Booth #${data.booth}，但这个商品已经下架`
        : `已绑定 Booth #${data.booth}，资料已补上${data.coverError ? `；补预览图失败：${data.coverError}` : '，商品图在后台下载'}`);
    if (state.detail === item) await openDetail(item, 1);
    refreshCard(item);
    for (const wait of [6000, 15000]) {
      setTimeout(async () => { if (state.detail === item) { await openDetail(item, 9); refreshCard(item); } }, wait);
    }
  } catch (error) {
    $('findStatus').textContent = error.message;
  } finally {
    buttons.forEach((b) => { b.disabled = false; });
  }
}

// 手动补全单个素材的 BOOTH 资料与商品图
async function refreshFromBooth() {
  const item = state.detail;
  const button = $('boothRefresh');
  if (!item || !button) return;
  button.disabled = true;
  button.classList.add('refreshing');
  button.lastChild.textContent = '获取中…';
  try {
    const data = await api('api/booth-refresh', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id }) });
    toast(data.gone ? 'BOOTH 商品已下架，保留之前的资料' : `已从 BOOTH 重新获取资料${data.coverError ? `；补预览图失败：${data.coverError}` : '，商品图在后台下载，几秒后出现'}`);
    if (state.detail === item) await openDetail(item, 1);
    refreshCard(item);
    // 后台下载商品图：稍后再刷新两次
    for (const wait of [6000, 15000]) {
      setTimeout(async () => { if (state.detail === item) { await openDetail(item, 9); refreshCard(item); } }, wait);
    }
  } catch (error) {
    toast(error.message);
    if ($('boothRefresh')) {
      $('boothRefresh').disabled = false;
      $('boothRefresh').classList.remove('refreshing');
      $('boothRefresh').lastChild.textContent = '从 BOOTH 重新获取';
    }
  }
}

function renderUpdate(item) {
  const block = $('updateBlock');
  block.hidden = !item.update && !item.gone;
  if (block.hidden) return;
  block.classList.toggle('gone', Boolean(item.gone));
  $('updateTitle').textContent = item.gone ? 'BOOTH 已下架' : 'BOOTH 可能有新版本';
  $('updateNote').textContent = item.gone
    ? '商品页已经删除，现在买不到了。这份是你的备份，建议保留好。'
    : `${item.update.note}。重新下载后提示会自动消失。`;
  $('updateOpen').href = boothURL(item.booth);
  $('updateOpen').hidden = Boolean(item.gone);
  $('updateIgnore').hidden = Boolean(item.gone);
}

function renderHealth(item) {
  const list = item.health || [];
  $('healthBlock').hidden = list.length === 0;
  $('healthList').innerHTML = list.map((h) => `<li class="${esc(h.kind)}"><b>${esc(h.file)}</b><span>${esc(h.msg)}</span></li>`).join('');
}

function renderDups(item, data) {
  const others = (data && data.dups) || [];
  state.detailDups = others;
  $('dupBlock').hidden = !item.dup || others.length === 0;
  if ($('dupBlock').hidden) return;
  $('dupTitle').textContent = item.dup.kind === 'merge' ? `可补全 · 共 ${item.dup.count} 份` : `可能重复 · 共 ${item.dup.count} 处`;
  $('dupNote').textContent = {
    file: '同名、同大小的压缩包也在下面这些位置。',
    booth: '同一个 BOOTH 商品也在下面这些位置（可能是不同版本，或者模型都已经有了）。可以「合并补全」到一个商品文件夹，顺便清理多余的包。',
    merge: '同一个 BOOTH 商品分几次下载，各份装了不同的模型。「合并补全」把它们放进一个商品文件夹，变成一个素材。',
  }[item.dup.kind] || '';
  $('dupMergeWrap').hidden = !item.booth;
  $('dupList').innerHTML = others.map((o, i) => `<li><button type="button" data-dup-index="${i}" title="${esc(o.title)}">
    ${o.cover ? `<img src="${thumbURL(o, o.cover, 120)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
    <span class="t"><b>${esc(shownTitle(o))}</b><small>${esc(pathLabel(o.path))}</small></span>
    <span class="size">${formatSize(o.size)}</span></button></li>`).join('');
}

function boothTagURL(t) {
  return `https://booth.pm/ja/items?tags%5B%5D=${encodeURIComponent(t)}`;
}

// 商品介绍下方：每个标签一张本地素材的封面 + 本地数量；同店铺的其他商品
function renderRelated(item, data) {
  const cards = (data && data.tagCards) || [];
  $('tagSection').hidden = cards.length === 0;
  $('tagStrip').innerHTML = cards.map((c) => {
    const bg = c.coverId ? ` style="background-image:url('${thumbURL({ id: c.coverId }, c.cover, 240)}')"` : '';
    return `<button class="tag-tile${c.count ? '' : ' empty'}" type="button" data-tag="${esc(c.tag)}"${bg} title="${c.count ? `本地还有 ${c.count} 个带「${esc(c.tag)}」标签的素材，点一下筛选` : `本地没有其他带「${esc(c.tag)}」的素材，点一下在 BOOTH 搜索`}">
      <span class="name">${esc(c.tag)}</span><span class="num">${c.count ? `本地 ${c.count} 个` : '在 BOOTH 搜索'}</span>
      <a class="ext-link" href="${boothTagURL(c.tag)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 搜索「${esc(c.tag)}」" aria-label="在 BOOTH 搜索 ${esc(c.tag)}">${ICON.open}</a>
    </button>`;
  }).join('');
  const shopItems = (data && data.shopItems) || [];
  const shopName = data && data.booth && data.booth.shop;
  $('shopSection').hidden = !shopName || shopItems.length === 0;
  if (!$('shopSection').hidden) {
    state.shopItems = shopItems;
    $('shopTitle').innerHTML = `${esc(shopName)} <small>同店铺 · 本地 ${data.shopTotal} 个商品</small>`;
    $('shopAll').textContent = '查看全部';
    $('shopAll').dataset.shop = shopName;
    $('shopStrip').innerHTML = shopItems.map((o, i) => `<button class="shop-card" type="button" data-shop-index="${i}" title="${esc(o.title)}">
      <div class="img">${o.cover ? `<img src="${thumbURL(o, o.cover, 360)}" alt="" loading="lazy">` : ''}</div>
      <span class="t">${esc(shownTitle(o))}</span><span class="d">${esc(pathLabel(o.path))}</span></button>`).join('');
  }
  requestAnimationFrame(updateRelArrows);
}

function updateRelArrows() {
  document.querySelectorAll('.rel-scroller').forEach((box) => {
    const strip = box.querySelector('.tag-strip, .shop-strip');
    const max = strip.scrollWidth - strip.clientWidth;
    box.querySelector('.prev').disabled = strip.scrollLeft <= 2;
    box.querySelector('.next').disabled = strip.scrollLeft >= max - 2;
  });
}

// 按标签 / 店铺筛选全部素材
function setRelFilter(kind, value) {
  state.tag = kind === 'tag' ? value : '';
  state.shop = kind === 'shop' ? value : '';
  closeDetail();
  renderRelChip();
  go('');
}

function renderRelChip() {
  const chip = $('tagChip');
  const label = state.tag ? `标签 ${state.tag}` : state.shop ? `店铺 ${state.shop}` : '';
  chip.hidden = !label;
  chip.innerHTML = label ? `${esc(label)}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>` : '';
  chip.setAttribute('aria-label', label ? `取消筛选：${label}` : '');
}

function bindRelated() {
  $('tagStrip').addEventListener('click', (event) => {
    if (event.target.closest('.ext-link')) return; // 角上的 ↗ 直接去 BOOTH
    const tile = event.target.closest('[data-tag]');
    if (!tile) return;
    if (tile.classList.contains('empty')) window.open(boothTagURL(tile.dataset.tag), '_blank', 'noopener');
    else setRelFilter('tag', tile.dataset.tag);
  });
  $('shopStrip').addEventListener('click', (event) => {
    const card = event.target.closest('[data-shop-index]');
    if (card) openDetail(state.shopItems[Number(card.dataset.shopIndex)]);
  });
  $('shopAll').addEventListener('click', (event) => setRelFilter('shop', event.currentTarget.dataset.shop));
  $('tagChip').addEventListener('click', () => { state.tag = ''; state.shop = ''; renderRelChip(); reload(); });
  document.querySelectorAll('.rel-scroller').forEach((box) => {
    const strip = box.querySelector('.tag-strip, .shop-strip');
    strip.addEventListener('scroll', updateRelArrows, { passive: true });
    box.addEventListener('click', (event) => {
      const arrow = event.target.closest('[data-scroll]');
      if (arrow) strip.scrollBy({ left: Number(arrow.dataset.scroll) * strip.clientWidth * 0.8 });
    });
  });
}

// 「全部 / 有压缩包 / 仅图片」与「检查…」下拉共用一个筛选
const CHECK_KINDS = ['problem', 'dup', 'merge', 'gone', 'updated', 'nobooth', 'rename'];
function syncKindControls() {
  const check = CHECK_KINDS.includes(state.kind);
  for (const b of $('kindGroup').children) b.setAttribute('aria-pressed', String(!check && b.dataset.kind === state.kind));
  $('checkSelect').value = check ? state.kind : '';
  $('checkSelect').classList.toggle('active', check);
  $('filterSelect').value = state.kind;
  $('filterSelect').classList.toggle('active', state.kind !== '');
}

function updateCheckCounts(s) {
  const counts = { problem: s.problems, dup: s.dupGroups, merge: s.mergeGroups, gone: s.goneCount, updated: s.updatedCount, nobooth: s.noBoothCount, rename: s.renameCount };
  const labels = { problem: '压缩包有问题', dup: '可能重复', merge: '可补全', gone: '已下架', updated: 'BOOTH 有更新', nobooth: '没有 Booth 号', rename: '文件名不一致' };
  for (const option of [...$('checkSelect').options, ...$('filterSelect').options]) {
    if (!(option.value in counts)) continue;
    const n = counts[option.value];
    option.textContent = n ? `${labels[option.value]}（${n.toLocaleString()}）` : labels[option.value];
  }
}

// 「压缩包有问题」时，顺便列出没下载完的临时文件
function renderTemps(temps) {
  const box = $('tempNotice');
  box.hidden = !(state.kind === 'problem' && temps && temps.length);
  if (box.hidden) return;
  box.innerHTML = `另有 ${temps.length} 个没下载完的临时文件（浏览器下载中断留下的，素材列表里不显示）：<ul>${temps.slice(0, 50).map((t) => `<li>${esc(pathLabel(t.path))} · ${formatSize(t.size)}</li>`).join('')}</ul>`;
}

/* ---------- 窄屏：滚动时收起顶栏 ---------- */

// 手机、平板竖屏上顶栏盖在列表上面：往下滚动时收起，往上滚动或回到顶部时出现
function bindTopbarTuck(topbar) {
  const main = document.querySelector('.main');
  const narrow = window.matchMedia('(max-width: 860px)');
  const app = $('app');
  let last = 0;
  const show = () => app.classList.remove('tucked');
  main.addEventListener('scroll', () => {
    const top = main.scrollTop;
    if (main.dataset.keepTop || document.body.classList.contains('dragging-items')) {
      delete main.dataset.keepTop;
      last = top;
      return;
    }
    const delta = top - last;
    if (!narrow.matches || top < topbar.offsetHeight || !$('avatarPop').hidden || topbar.contains(document.activeElement) && document.activeElement.tagName === 'INPUT') {
      show();
    } else if (delta > 6) {
      app.classList.add('tucked');
    } else if (delta < -6) {
      show();
    }
    if (Math.abs(delta) > 6 || top < topbar.offsetHeight) last = top;
  }, { passive: true });
  narrow.addEventListener?.('change', show);
  topbar.addEventListener('focusin', show);
}

/* ---------- 统一文件名 ---------- */

function renderRenameBar(total) {
  const bar = $('renameBar');
  bar.hidden = state.kind !== 'rename' || !total;
  if (bar.hidden) return;
  $('renameBarText').textContent = `${state.dir ? '这个分类里' : ''}有 ${total.toLocaleString()} 个素材的图片名被截短或多出一截。可以把图片和下载说明改成压缩包的名字，只在原文件夹里改名，不动压缩包，可以撤销。`;
}

function renderRename(item) {
  const list = item.renames || [];
  $('renameBlock').hidden = list.length === 0;
  $('renameList').innerHTML = list.map((r) => `<li>${esc(r.from.split('/').pop())}<br>→ <b>${esc(r.to.split('/').pop())}</b></li>`).join('');
}

// ids 为空：全部（在「文件名不一致」里点「全部统一文件名」时只改当前分类里的）
async function fixNames(ids) {
  try {
    const data = await api('api/fix-names', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }) });
    const message = `已统一 ${data.renamed} 个素材的文件名${data.skipped ? `，${data.skipped} 个因为文件已变化跳过` : ''}${data.error ? '；' + data.error : ''}`;
    toastAction(message, '撤销', async () => {
      try {
        await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [...data.batches].reverse() }) });
        toast('已撤销，文件名改回原样，正在重新扫描');
        lastState = { ...(lastState || {}), scanning: true };
        setTimeout(refreshState, 400);
      } catch (error) { toast(error.message); }
    });
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
  }
}

async function fixAllNames() {
  const btn = $('renameAllBtn');
  btn.disabled = true;
  try {
    // 只改当前列表（当前分类）里的
    const ids = [];
    for (let offset = 0; ; offset += 500) {
      const params = new URLSearchParams({ dir: state.dir, kind: 'rename', limit: 500, offset });
      const data = await api('api/items?' + params);
      ids.push(...data.items.map((i) => i.id));
      if (ids.length >= data.total || !data.items.length) break;
    }
    if (!ids.length) return;
    if (!confirm(`把 ${ids.length} 个素材里名字不一致的图片和下载说明改成压缩包的名字？\n（只在原文件夹里改名，之后可以撤销）`)) return;
    await fixNames(ids);
  } catch (error) {
    toast(error.message);
  } finally {
    btn.disabled = false;
  }
}

/* ---------- 批量找 Booth 号 ---------- */

const batchState = { timer: 0, checked: new Map(), shown: '' };

// 「检查… → 没有 Booth 号」时，列表上方显示批量找的入口
function renderBatchBar(total) {
  const bar = $('batchBar');
  bar.hidden = state.kind !== 'nobooth' || !total;
  if (bar.hidden) return;
  $('batchBarText').textContent = `${state.dir ? '这个分类里' : ''}有 ${total.toLocaleString()} 个有压缩包、还没有 Booth 号的素材。可以逐个在 BOOTH 上搜，把封面一致的汇总起来一次绑定。`;
}

function openBatchDialog() {
  batchState.shown = '';
  $('batchResults').innerHTML = '';
  $('batchDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  pollBatch();
}

function closeBatchDialog() {
  clearTimeout(batchState.timer);
  $('batchDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
}

async function pollBatch() {
  clearTimeout(batchState.timer);
  if ($('batchDialog').hidden) return;
  try {
    renderBatch(await api('api/booth-batch'));
  } catch (error) {
    $('batchStatus').textContent = error.message;
  }
  if (!$('batchDialog').hidden) batchState.timer = setTimeout(pollBatch, 2000);
}

function renderBatch(b) {
  const found = b.hits.length;
  let text;
  if (b.running) {
    text = `正在找第 ${Math.min(b.done + 1, b.total)} / ${b.total} 个${b.current ? `「${b.current}」` : ''}`;
  } else if (b.total) {
    text = (b.message ? b.message + '。' : b.done >= b.total ? '找完了。' : '') + `已找 ${b.done} / ${b.total} 个`;
  } else {
    text = b.message || '还没开始。';
  }
  if (b.total) {
    const parts = [`封面一致 ${found} 个`];
    if (b.misses) parts.push(`没找到 ${b.misses} 个`);
    if (b.skipped) parts.push(`没有预览图跳过 ${b.skipped} 个`);
    if (b.errors) parts.push(`搜索失败 ${b.errors} 个`);
    text += '。' + parts.join('，') + '。';
  }
  $('batchStatus').textContent = text;
  $('batchStart').hidden = b.running;
  $('batchStart').textContent = b.total && b.done < b.total ? '继续' : b.total ? '再找一遍' : '开始';
  $('batchStart').title = state.dir ? '只找当前分类里的' : '找资源库里全部没有 Booth 号的';
  $('batchStop').hidden = !b.running;

  const key = b.hits.map((h) => h.id).join('|');
  if (key === batchState.shown) return;
  batchState.shown = key;
  for (const h of b.hits) if (!batchState.checked.has(h.id)) batchState.checked.set(h.id, h.titleMatch);
  $('batchResults').innerHTML = b.hits.map((h) => {
    const c = h.cand;
    const tags = ['<b class="ok">封面一致</b>', h.titleMatch ? '<b class="ok">标题相符</b>' : '<b>标题不太像</b>'];
    if (h.others) tags.push(`<b>另有 ${h.others} 个封面一致</b>`);
    return `<li><label class="batch-row">
      <input type="checkbox" data-batch-id="${esc(h.id)}"${batchState.checked.get(h.id) ? ' checked' : ''}>
      ${h.cover ? `<img src="${thumbURL(h, h.cover, 160)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
      <span class="batch-side"><span class="t">${esc(h.title)}</span><small>${esc(pathLabel(h.path))}</small></span>
      <span class="arrow" aria-hidden="true">→</span>
      ${c.thumb ? `<img src="${esc(c.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<div class="noimg"></div>'}
      <span class="batch-side">
        <a class="t" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 打开">${esc(c.name || '#' + c.id)}</a>
        <small>${esc(c.shop || '')}${c.price ? ' · ' + esc(c.price) : ''} · #${esc(c.id)}</small>
        <span class="find-tags">${tags.join('')}</span>
      </span>
    </label></li>`;
  }).join('');
  updateBatchBind();
}

function updateBatchBind() {
  const n = document.querySelectorAll('#batchResults input:checked').length;
  $('batchBind').disabled = n === 0;
  $('batchBind').textContent = n ? `绑定 ${n} 个` : '绑定';
}

async function batchAction(body) {
  try {
    renderBatch(await api('api/booth-batch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }));
  } catch (error) {
    toast(error.message);
  }
}

async function bindBatch() {
  const ids = [...document.querySelectorAll('#batchResults input:checked')].map((box) => box.dataset.batchId);
  if (!ids.length) return;
  $('batchBind').disabled = true;
  try {
    const data = await api('api/booth-batch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'bind', ids }) });
    for (const id of ids) batchState.checked.delete(id);
    toast(`已绑定 ${data.bound} 个，商品资料和商品图在后台逐个补上`);
    batchState.shown = '';
    pollBatch();
    reload();
    refreshState();
  } catch (error) {
    toast(error.message);
    updateBatchBind();
  }
}

function renderSuggest(item) {
  const list = item.suggest || [];
  $('suggestBlock').hidden = list.length === 0;
  $('suggestOptions').innerHTML = list.map((s) => `<button class="suggest-option" type="button" data-suggest-path="${esc(s.path)}">
    <b>${esc(s.name)}</b><small>${s.why && s.why.length ? '依据：' + esc(s.why.join('、')) : ''}</small><span class="go">移过去</span></button>`).join('');
}

/* ---------- 按建议整理 ---------- */

const suggestState = { items: [], batches: [] };

// 当前文件夹里有建议的素材数，显示「按建议整理」按钮
async function refreshSuggestAll() {
  const btn = $('suggestAllBtn');
  btn.hidden = true;
  if (!state.dir || state.q || state.avatar) return;
  const dir = state.dir;
  try {
    const data = await api('api/suggestions?dir=' + encodeURIComponent(dir));
    if (dir !== state.dir) return;
    suggestState.items = data.items;
    btn.hidden = data.items.length === 0;
    btn.textContent = `按建议整理 ${data.items.length} 个`;
  } catch { /* 忽略 */ }
}

function openSuggestDialog() {
  const groups = new Map();
  for (const it of suggestState.items) {
    if (!groups.has(it.target.path)) groups.set(it.target.path, { name: it.target.name, items: [] });
    groups.get(it.target.path).items.push(it);
  }
  const sorted = [...groups.entries()].sort((a, b) => b[1].items.length - a[1].items.length);
  $('suggestGroups').innerHTML = sorted.map(([path, g]) => `<section class="suggest-group">
    <h4>→ ${esc(g.name)} <small>${g.items.length} 个</small></h4>
    <ul>${g.items.map((it) => `<li><label title="${esc(it.title)}">
      <input type="checkbox" checked data-suggest-id="${esc(it.id)}" data-suggest-target="${esc(path)}">
      ${it.cover ? `<img src="${thumbURL(it, it.cover, 240)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
      <span class="t">${esc(prefs.cleanTitle && it.display ? it.display : it.title)}</span>
      <span class="why">${it.target.why && it.target.why.length ? '依据：' + esc(it.target.why.join('、')) : ''}</span>
    </label></li>`).join('')}</ul></section>`).join('');
  updateSuggestApply();
  $('suggestDialog').hidden = false;
  document.body.style.overflow = 'hidden';
}

function updateSuggestApply() {
  const n = document.querySelectorAll('#suggestGroups input:checked').length;
  $('suggestApply').disabled = n === 0;
  $('suggestApply').textContent = n ? `移动 ${n} 个` : '移动';
}

function closeSuggestDialog() {
  $('suggestDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
}

async function applySuggestions() {
  const byTarget = new Map();
  document.querySelectorAll('#suggestGroups input:checked').forEach((box) => {
    const t = box.dataset.suggestTarget;
    if (!byTarget.has(t)) byTarget.set(t, []);
    byTarget.get(t).push(box.dataset.suggestId);
  });
  const button = $('suggestApply');
  button.disabled = true;
  const batches = [];
  let moved = 0;
  const errors = [];
  try {
    const groups = [...byTarget].map(([target, ids]) => ({ target, ids }));
    const data = await api('api/move', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ groups }) });
    for (const b of data.batches || []) { batches.push(b.id); moved += b.items.length; }
    errors.push(...(data.errors || []));
  } catch (error) {
    errors.push(error.message);
  }
  closeSuggestDialog();
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && [...byTarget.values()].some((ids) => ids.includes(item.id))) card.classList.add('moved');
  });
  const message = `已按建议移动 ${moved} 个素材到 ${byTarget.size} 个分类${errors.length ? `；${errors.length} 组没有移动：${errors[0]}` : ''}`;
  if (batches.length) {
    toastAction(message, '全部撤销', async () => {
      try {
        await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: batches.reverse() }) });
      } catch (error) { toast(error.message); return; }
      toast('已撤销，素材搬回原位置，正在重新扫描');
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    });
  } else {
    toast(message);
  }
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  button.disabled = false;
}

function bindSubdirsBar() {
  $('subdirsToggle').addEventListener('click', () => {
    store.set('subdirsOpen', !store.get('subdirsOpen', false));
    updateSubdirsCollapse(updateSubdirsCollapse.count || 0);
  });
  $('subdirsBar').addEventListener('click', (event) => {
    const b = event.target.closest('[data-subsort]');
    if (!b) return;
    store.set('subdirSort', b.dataset.subsort);
    const node = state.dir ? findNode(state.dir) : state.tree;
    renderLocation(node ? node.children : []);
  });
  let timer = 0;
  window.addEventListener('resize', () => { clearTimeout(timer); timer = setTimeout(() => updateSubdirsCollapse(updateSubdirsCollapse.count || 0), 150); });
}

function bindSuggest() {
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('#boothRefresh')) refreshFromBooth();
  });
  $('updateIgnore').addEventListener('click', async () => {
    const item = state.detail;
    if (!item || !item.update) return;
    try {
      await api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ignoreUpdate: { booth: item.booth, sig: item.update.sig } }) });
      item.update = null;
      renderUpdate(item);
      refreshCard(item);
      toast('已忽略这次更新；BOOTH 再有新变化时会重新提示');
      setTimeout(refreshState, 1500);
    } catch (error) { toast(error.message); }
  });
  $('dupPop').addEventListener('click', (event) => {
    const open = event.target.closest('[data-dup-open]');
    const locate = event.target.closest('[data-dup-locate]');
    const others = showDupPop.others || [];
    if (open) { hideDupPop(); openItemById(others[Number(open.dataset.dupOpen)].id); }
    if (locate) { hideDupPop(); const o = others[Number(locate.dataset.dupLocate)]; locateItem(o.id, o.path); }
    if (event.target.closest('[data-dup-merge]') && showDupPop.item) { hideDupPop(); openMergeDialog(showDupPop.item); }
  });
  document.addEventListener('mousedown', (event) => {
    if (!$('dupPop').hidden && !event.target.closest('#dupPop, [data-dup-pop]')) hideDupPop();
  });
  document.addEventListener('keydown', (event) => { if (event.key === 'Escape' && !$('dupPop').hidden) { event.stopImmediatePropagation(); hideDupPop(); } }, true);
  document.addEventListener('scroll', () => { if (!$('dupPop').hidden) hideDupPop(); }, { capture: true, passive: true });
  $('dupList').addEventListener('click', (event) => {
    const button = event.target.closest('[data-dup-index]');
    if (button) openDetail(state.detailDups[Number(button.dataset.dupIndex)]);
  });
  $('suggestAllBtn').addEventListener('click', openSuggestDialog);
  $('batchBarBtn').addEventListener('click', openBatchDialog);
  $('renameAllBtn').addEventListener('click', fixAllNames);
  $('renameOne').addEventListener('click', () => { if (state.detail) fixNames([state.detail.id]); });
  $('batchDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-batch]')) closeBatchDialog();
  });
  $('batchResults').addEventListener('change', (event) => {
    const box = event.target.closest('[data-batch-id]');
    if (box) batchState.checked.set(box.dataset.batchId, box.checked);
    updateBatchBind();
  });
  $('batchStart').addEventListener('click', () => batchAction({ action: 'start', dir: state.dir }));
  $('batchStop').addEventListener('click', () => batchAction({ action: 'stop' }));
  $('batchBind').addEventListener('click', bindBatch);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('batchDialog').hidden) { event.stopImmediatePropagation(); closeBatchDialog(); }
  }, true);
  $('suggestDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-suggest]')) closeSuggestDialog();
  });
  $('suggestGroups').addEventListener('change', updateSuggestApply);
  // 详情里所有「在 BOOTH 上找 / 重新绑定」按钮（操作栏、商品介绍、识别不对？）
  $('detail').addEventListener('click', (event) => { if (event.target.closest('[data-booth-find]')) openBoothFind(); });
  $('boothFindDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-find]')) closeBoothFind();
    const bind = event.target.closest('[data-bind-booth]');
    if (bind) bindBooth(bind.dataset.bindBooth);
  });
  $('findForm').addEventListener('submit', (event) => { event.preventDefault(); searchBoothFor($('findQuery').value.trim()); });
  $('findRefForm').addEventListener('submit', (event) => {
    event.preventDefault();
    const ref = $('findRef').value.trim();
    if (ref) bindBooth(ref);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('boothFindDialog').hidden) { event.stopImmediatePropagation(); closeBoothFind(); }
  }, true);
  $('suggestApply').addEventListener('click', applySuggestions);
  $('suggestOptions').addEventListener('click', (event) => {
    const option = event.target.closest('[data-suggest-path]');
    if (option && state.detail) moveItemsTo([state.detail.id], option.dataset.suggestPath).catch((error) => toast(error.message));
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('suggestDialog').hidden) { event.stopImmediatePropagation(); closeSuggestDialog(); }
  }, true);
}

// 详情里切换上一个 / 下一个素材（按当前列表顺序，到末尾时自动加载更多）
function detailIndex(item) {
  return item ? state.items.findIndex((i) => i.id === item.id) : -1;
}

function updateItemNav(item) {
  const at = detailIndex(item);
  $('prevItem').disabled = at <= 0;
  $('nextItem').disabled = at < 0 || (at >= state.items.length - 1 && state.done);
  $('itemPos').textContent = at >= 0 ? `${at + 1} / ${state.total.toLocaleString()}` : '';
}

async function stepItem(delta) {
  let at = detailIndex(state.detail);
  if (at < 0) return;
  // 刚移走的素材跳过（列表还没刷新时）
  const moved = (i) => document.querySelector(`.card[data-index="${i}"]`)?.classList.contains('moved');
  do {
    at += delta;
    if (at >= state.items.length && !state.done) await loadMore();
  } while (at >= 0 && at < state.items.length && moved(at));
  if (at < 0 || at >= state.items.length) return;
  const card = document.querySelector(`.card[data-index="${at}"]`);
  if (card) card.scrollIntoView({ block: 'nearest' });
  openDetail(state.items[at]);
}

// 把素材移到目标文件夹（树路径）；失败时抛出错误。
async function moveItemsTo(ids, path) {
  const response = await fetch('api/move', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, target: path }) });
  const data = await response.json();
  if (!response.ok && !data.batch) throw new Error(data.error || `移动失败（${response.status}）`);
  const batch = data.batch;
  const target = findNode(path)?.name || path.split('/').pop() || '资源库';
  const fromDetail = !$('detail').hidden && state.detail && ids.length === 1 && ids[0] === state.detail.id;
  if (!$('detail').hidden && !fromDetail) closeDetail();
  setSelecting(false);
  // 立即从列表里拿掉已移动的卡片，扫描完成后会整体刷新
  const movedTitles = new Set(batch.items.map((i) => i.title));
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && ids.includes(item.id) && movedTitles.has(item.title)) card.classList.add('moved');
  });
  toastAction(response.ok ? `已移动 ${batch.items.length} 个素材到「${target}」` : data.error, '撤销', () => undoMove(batch.id));
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  if (fromDetail) {
    // 在详情里整理：移完直接看下一个，没有下一个就关闭
    const at = detailIndex(state.detail);
    const hasNext = state.items.slice(at + 1).some((_, k) => !document.querySelector(`.card[data-index="${at + 1 + k}"]`)?.classList.contains('moved')) || !state.done;
    if (hasNext) stepItem(1); else closeDetail();
  }
}

/* ---------- 拖到分类标签 / 左侧分类上移动 ---------- */

const drag = { ids: null, over: null, springTimer: 0 };

// 拖放目标：子分类标签、「未分到子分类」（= 当前文件夹）、左侧分类树、顶部路径
function dropPath(el) {
  const target = el.closest('#subdirs [data-dir], #subdirs [data-direct], #tree [data-dir], #crumbs [data-dir]');
  if (!target) return null;
  let path = target.hasAttribute('data-direct') ? state.dir : target.dataset.dir;
  if (!path && state.singleRoot) path = '0'; // 「全部素材」= 唯一的授权目录本身
  if (!path) return null;
  return { el: target, path };
}

function setDropOver(target) {
  if (drag.over === target?.el) return;
  drag.over?.classList.remove('drop-over');
  clearTimeout(drag.springTimer);
  drag.over = target?.el || null;
  if (!drag.over) return;
  drag.over.classList.add('drop-over');
  // 在左侧分类上停一会儿自动展开，方便拖进更深的子分类
  const toggle = drag.over.closest('.node')?.querySelector('[data-toggle]');
  if (toggle && toggle.getAttribute('aria-expanded') === 'false' && !toggle.classList.contains('leaf')) {
    drag.springTimer = setTimeout(() => {
      state.expanded.add(toggle.dataset.toggle);
      store.set('expanded', [...state.expanded]);
      renderTree();
    }, 700);
  }
}

function endDrag() {
  setDropOver(null);
  document.querySelectorAll('.card.drag-source').forEach((c) => c.classList.remove('drag-source'));
  document.body.classList.remove('dragging-items');
  $('dragGhost').hidden = true;
  drag.ids = null;
}

function bindDragMove() {
  $('grid').addEventListener('dragstart', (event) => {
    const card = event.target.closest('.card[data-index]');
    const item = card && state.items[Number(card.dataset.index)];
    if (!item || (item.parts && item.parts.length)) { event.preventDefault(); return; }
    // 选择模式下拖已选中的卡片：移动全部已选
    drag.ids = selection.on && selection.ids.has(item.id) ? [...selection.ids] : [item.id];
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', item.title);
    const ghost = $('dragGhost');
    const cover = card.querySelector('.cover img');
    ghost.innerHTML = `${cover ? `<img src="${esc(cover.src)}" alt="">` : ''}<span>${drag.ids.length > 1 ? `移动 ${drag.ids.length} 个素材` : esc(item.title)}</span>`;
    ghost.hidden = false;
    event.dataTransfer.setDragImage(ghost, 24, 24);
    requestAnimationFrame(() => { ghost.hidden = true; });
    document.querySelectorAll('.card[data-index]').forEach((c) => {
      const it = state.items[Number(c.dataset.index)];
      if (it && drag.ids.includes(it.id)) c.classList.add('drag-source');
    });
    document.body.classList.add('dragging-items');
  });
  $('grid').addEventListener('dragend', endDrag);
  document.addEventListener('dragover', (event) => {
    if (!drag.ids) return;
    const target = dropPath(event.target);
    setDropOver(target);
    if (!target) return;
    event.preventDefault();
    event.dataTransfer.dropEffect = 'move';
  });
  document.addEventListener('dragleave', (event) => {
    if (drag.ids && drag.over && !drag.over.contains(event.relatedTarget)) setDropOver(null);
  });
  document.addEventListener('drop', async (event) => {
    if (!drag.ids) return;
    const target = dropPath(event.target);
    const ids = drag.ids;
    endDrag();
    if (!target) return;
    event.preventDefault();
    try {
      await moveItemsTo(ids, target.path);
    } catch (error) {
      toast(error.message);
    }
  });
}

// 触屏：长按卡片浮起后拖到子分类标签、顶部路径或左侧分类上松手移动；
// 拖到屏幕最左边停一下会拉出分类菜单（窄屏），靠近上下边缘自动滚动；长按后不拖直接松手弹出菜单
const EDGE_ZONE = 56; // 左侧投放条的宽度（px）

function bindTouchDrag() {
  if (!TOUCH) return;
  document.body.classList.add('touch');
  const narrow = window.matchMedia('(max-width: 860px)');
  let press = null;
  let scroll = { el: null, speed: 0, frame: 0 };
  const ghost = $('dragGhost');
  const main = document.querySelector('.main');
  // 拖动时上面收起的子分类标签会全部展开（收回时又折起来），把列表的滚动位置补回来，手指下的卡片不跳
  const keepPlace = (card, change) => {
    const before = card.getBoundingClientRect().top;
    change();
    const delta = card.getBoundingClientRect().top - before;
    if (Math.abs(delta) < 1) return;
    main.dataset.keepTop = '1'; // 这次滚动是补位置，顶栏不跟着收起或出现
    main.scrollTop += delta;
  };

  const stopScroll = () => { cancelAnimationFrame(scroll.frame); scroll = { el: null, speed: 0, frame: 0 }; };
  const runScroll = () => {
    if (!scroll.el || !scroll.speed) { scroll.frame = 0; return; }
    scroll.el.scrollTop += scroll.speed;
    if (press) moveTo(press.cx, press.cy);
    scroll.frame = requestAnimationFrame(runScroll);
  };
  const cancel = () => {
    if (!press) return;
    clearTimeout(press.timer);
    clearTimeout(press.edgeTimer);
    $('dragEdge').hidden = true;
    $('dragEdge').classList.remove('active');
    if (press.lifted) {
      ghost.classList.remove('touch-ghost');
      const card = press.card;
      keepPlace(card, endDrag);
      if (press.openedSidebar) closeSidebar();
    }
    stopScroll();
    press = null;
  };
  const lift = () => {
    const { card, item } = press;
    press.lifted = true;
    drag.ids = selection.on && selection.ids.has(item.id) ? [...selection.ids] : [item.id];
    const cover = card.querySelector('.cover img');
    ghost.innerHTML = `${cover ? `<img src="${esc(cover.src)}" alt="">` : ''}<span>${drag.ids.length > 1 ? `移动 ${drag.ids.length} 个素材` : esc(item.title)}</span>`;
    ghost.classList.add('touch-ghost');
    ghost.hidden = false;
    document.querySelectorAll('.card[data-index]').forEach((c) => {
      const it = state.items[Number(c.dataset.index)];
      if (it && drag.ids.includes(it.id)) c.classList.add('drag-source');
    });
    keepPlace(card, () => document.body.classList.add('dragging-items'));
    navigator.vibrate?.(15);
    if (narrow.matches && !$('sidebar').classList.contains('open')) $('dragEdge').hidden = false;
    moveTo(press.cx, press.cy);
  };
  function moveTo(x, y) {
    ghost.style.transform = `translate(${Math.round(x - 24)}px, ${Math.round(y - 72)}px)`;
    const el = document.elementFromPoint(x, y);
    setDropOver(el ? dropPath(el) : null);
    // 靠近上下边缘时自动滚动：在左侧分类里滚分类树，否则滚列表
    const box = el?.closest('#tree') || document.querySelector('.main');
    const rect = box.getBoundingClientRect();
    const covered = box.id === 'tree' || $('app').classList.contains('tucked') ? 0 : parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--top-h')) || 0;
    const top = rect.top + covered; // 列表的上沿被顶栏盖住
    const edge = 56;
    // 刚浮起、手指还没动时不自动滚动（长按的位置可能本来就靠近边缘）
    const speed = !press.moved ? 0 : y < top + edge ? -Math.ceil((top + edge - y) / 4) : y > rect.bottom - edge ? Math.ceil((y - rect.bottom + edge) / 4) : 0;
    scroll.el = box;
    scroll.speed = speed;
    if (speed && !scroll.frame) scroll.frame = requestAnimationFrame(runScroll);
    // 窄屏：拖到左边的「分类」投放条上停一下，拉出分类菜单。
    // 不能要求拖到屏幕最边上：iPhone 左边缘是系统「滑动返回」手势区，手指到那里会被系统接管、拖动被取消
    const edgeBar = $('dragEdge');
    if (narrow.matches && !$('sidebar').classList.contains('open')) {
      const over = press.moved && x < EDGE_ZONE && !drag.over; // 下面是子分类标签等投放目标时以它为准
      edgeBar.classList.toggle('active', over);
      if (over) {
        if (!press.edgeTimer) press.edgeTimer = setTimeout(() => {
          $('sidebar').classList.add('open');
          $('scrim').hidden = false;
          edgeBar.hidden = true;
          if (press) press.openedSidebar = true;
        }, 300);
      } else {
        clearTimeout(press.edgeTimer);
        press.edgeTimer = 0;
      }
    }
  }

  $('grid').addEventListener('touchstart', (event) => {
    if (event.touches.length !== 1 || !$('detail').hidden) { cancel(); return; }
    const card = event.target.closest('.card[data-index]');
    const item = card && state.items[Number(card.dataset.index)];
    if (!item || (item.parts && item.parts.length) || event.target.closest('.booth-link, [data-dup-pop], [data-suggest]')) return;
    const t = event.touches[0];
    press = { card, item, x: t.clientX, y: t.clientY, cx: t.clientX, cy: t.clientY, lifted: false, moved: false, timer: 0, edgeTimer: 0, openedSidebar: false };
    press.timer = setTimeout(lift, 450);
  }, { passive: true });
  document.addEventListener('touchmove', (event) => {
    if (!press) return;
    const t = event.touches[0];
    press.cx = t.clientX;
    press.cy = t.clientY;
    const far = Math.hypot(t.clientX - press.x, t.clientY - press.y) > 10;
    if (!press.lifted) {
      if (far) { clearTimeout(press.timer); press = null; } // 是在滚动
      return;
    }
    event.preventDefault();
    if (far) press.moved = true;
    moveTo(t.clientX, t.clientY);
  }, { passive: false });
  document.addEventListener('touchend', (event) => {
    if (!press) return;
    clearTimeout(press.timer);
    if (!press.lifted) { press = null; return; }
    event.preventDefault(); // 不再触发点击（打开详情）
    const p = press;
    const target = drag.over ? dropPath(drag.over) : null;
    const ids = drag.ids;
    if (!p.moved) {
      cancel();
      showMenu(cardMenu(p.item, Number(p.card.dataset.index)), p.x, p.y);
      return;
    }
    cancel();
    if (target) {
      if (p.openedSidebar) closeSidebar();
      moveItemsTo(ids, target.path).catch((error) => toast(error.message));
    }
  }, { passive: false });
  document.addEventListener('touchcancel', cancel);
}

async function undoMove(id) {
  try {
    await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id }) });
    toast('已撤销，素材搬回原位置，正在重新扫描');
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    if (!$('settings').hidden) loadMoves();
  } catch (error) {
    toast(error.message);
  }
}

function toastAction(message, label, action) {
  const el = $('toast');
  el.innerHTML = `<span>${esc(message)}</span><button type="button" class="toast-action">${esc(label)}</button>`;
  el.querySelector('button').addEventListener('click', () => { el.hidden = true; action(); });
  el.hidden = false;
  clearTimeout(toast.timer);
  toast.lockedUntil = Date.now() + 10000;
  toast.timer = setTimeout(() => { el.hidden = true; toast.lockedUntil = 0; }, 10000);
}

async function loadMoves() {
  const list = $('moveLog');
  let batches = [];
  try { batches = await api('api/moves'); } catch { /* 忽略 */ }
  list.innerHTML = batches.length
    ? batches.map((b) => {
      const names = b.items.map((i) => i.title);
      const target = b.target.split('/').pop() || '资源库';
      return `<li>
        <span class="path" title="${esc(names.join('、'))}">${new Date(b.time).toLocaleString()} · ${b.items.length} 个${b.kind === 'rename' ? ' · <b>统一文件名</b>' : ` → <b>${esc(target)}</b>`}<small>${esc(names.slice(0, 3).join('、'))}${names.length > 3 ? ' 等' : ''}${b.partial ? ' · 中途停止：' + esc(b.partial) : ''}</small></span>
        <span class="num">${b.undone ? '已撤销' : `<button class="text-btn" type="button" data-undo="${esc(b.id)}">撤销</button>`}</span>
      </li>`;
    }).join('')
    : '<li><span class="path">还没有移动过素材</span></li>';
}

function bindMover() {
  $('selectBtn').addEventListener('click', () => setSelecting(!selection.on));
  $('selectCancel').addEventListener('click', () => setSelecting(false));
  $('selectAll').addEventListener('click', () => { state.items.forEach((i) => selection.ids.add(i.id)); refreshSelection(); });
  $('selectMove').addEventListener('click', () => { if (selection.ids.size) openMover([...selection.ids]); });
  $('moveDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-move]')) closeMover();
    const dir = event.target.closest('[data-move-dir]');
    if (dir) loadMoveDir(dir.dataset.moveDir);
    if (event.target.closest('[data-move-toggle]')) {
      mover.all = !mover.all;
      loadMoveDir(mover.path);
    }
  });
  $('moveHere').addEventListener('click', doMove);
  $('newFolderBtn').addEventListener('click', createFolder);
  $('newFolderName').addEventListener('keydown', (event) => { if (event.key === 'Enter') { event.preventDefault(); createFolder(); } });
  $('moveLog').addEventListener('click', (event) => {
    const button = event.target.closest('[data-undo]');
    if (button) undoMove(button.dataset.undo);
  });
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('[data-move-one]') && state.detail) openMover([state.detail.id], state.detail.path);
  });
}


/* ---------- 右键菜单 ---------- */

const CTX_ICONS = {
  open: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="14" rx="2"/><path d="M4 9h16"/></svg>',
  move: MOVE_ICON,
  select: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="4" width="16" height="16" rx="4"/><path d="m8.5 12 2.5 2.5 4.5-5"/></svg>',
  booth: ICON.open,
  image: ICON.image,
  copy: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg>',
};

function nasPathOf(item) {
  const root = (lastState && lastState.roots && lastState.roots[item.root]) || '';
  return [root.replace(/[\\/]+$/, ''), item.base].filter(Boolean).join('/');
}

function cardMenu(item, index) {
  const movable = !(item.parts && item.parts.length);
  const inSelection = selection.on && selection.ids.has(item.id) && selection.ids.size > 1;
  const rows = [{ label: '打开详情', icon: 'open', run: () => openDetail(item) }];
  if (movable) {
    rows.push(inSelection
      ? { label: `移动选中的 ${selection.ids.size} 个…`, icon: 'move', run: () => openMover([...selection.ids]) }
      : { label: '移动到…', icon: 'move', run: () => openMover([item.id], item.path) });
  }
  rows.push(selection.on && selection.ids.has(item.id)
    ? { label: '取消选择', icon: 'select', run: () => toggleCard(index, false) }
    : { label: '选择这个素材', icon: 'select', run: () => { if (!selection.on) setSelecting(true); toggleCard(index, false); } });
  rows.push('-');
  if (item.booth) rows.push({ label: '在 BOOTH 打开', icon: 'booth', href: boothURL(item.booth) });
  if (item.cover) rows.push({ label: '查看原图', icon: 'image', href: rawURL(item, item.cover) });
  rows.push({ label: '复制名称', icon: 'copy', run: () => copyText(item.title, '名称') });
  rows.push({ label: '复制 NAS 路径', icon: 'copy', run: () => copyText(nasPathOf(item), ' NAS 路径') });
  return rows;
}

function stageMenu(item) {
  const name = (item.images || [])[state.imageIndex];
  const rows = [];
  if (name) rows.push({ label: '查看原图', icon: 'image', href: rawURL(item, name) });
  rows.push({ label: '复制 NAS 路径', icon: 'copy', run: () => copyText(nasPathOf(item), ' NAS 路径') });
  if (!(item.parts && item.parts.length)) rows.push({ label: '移动到…', icon: 'move', run: () => openMover([item.id], item.path) });
  return rows;
}

function showMenu(rows, x, y) {
  const menu = $('ctxMenu');
  menu.innerHTML = rows.map((row, i) => row === '-'
    ? '<li class="ctx-sep" role="separator"></li>'
    : row.href
      ? `<li role="none"><a role="menuitem" tabindex="-1" href="${esc(row.href)}" target="_blank" rel="noopener noreferrer" data-ctx="${i}">${CTX_ICONS[row.icon] || ''}<span>${esc(row.label)}</span></a></li>`
      : `<li role="none"><button role="menuitem" tabindex="-1" type="button" data-ctx="${i}">${CTX_ICONS[row.icon] || ''}<span>${esc(row.label)}</span></button></li>`).join('');
  showMenu.rows = rows;
  menu.hidden = false;
  // 靠近窗口边缘时往回翻，保证整个菜单都在窗口里
  const rect = menu.getBoundingClientRect();
  const left = Math.min(x, window.innerWidth - rect.width - 8);
  const top = y + rect.height > window.innerHeight - 8 ? Math.max(8, y - rect.height) : y;
  menu.style.left = Math.max(8, left) + 'px';
  menu.style.top = top + 'px';
  const first = menu.querySelector('[data-ctx]');
  if (first) first.focus({ preventScroll: true });
}

function hideMenu() {
  const menu = $('ctxMenu');
  if (!menu.hidden) menu.hidden = true;
}

// 输入框、NAS 路径、已选中文字时保留浏览器自带菜单（复制粘贴）
function wantsNativeMenu(target) {
  if (target.closest('input, textarea, [contenteditable="true"], code, .intro-body')) return true;
  const text = window.getSelection && String(window.getSelection());
  return Boolean(text && text.trim());
}

function bindContextMenu() {
  document.addEventListener('contextmenu', (event) => {
    // 触屏长按卡片由 bindTouchDrag 处理（拖动或松手后弹菜单），这里不再弹一次
    if (TOUCH && event.target.closest('.card')) { event.preventDefault(); return; }
    if (wantsNativeMenu(event.target)) { hideMenu(); return; }
    event.preventDefault();
    const card = event.target.closest('.card[data-index]');
    if (card && $('detail').hidden) {
      const index = Number(card.dataset.index);
      const item = state.items[index];
      if (item) showMenu(cardMenu(item, index), event.clientX, event.clientY);
      return;
    }
    if (event.target.closest('.stage') && state.detail && !$('detail').hidden) {
      showMenu(stageMenu(state.detail), event.clientX, event.clientY);
      return;
    }
    hideMenu();
  });
  $('ctxMenu').addEventListener('click', (event) => {
    const el = event.target.closest('[data-ctx]');
    if (!el) return;
    const row = showMenu.rows[Number(el.dataset.ctx)];
    hideMenu();
    if (row && row.run) row.run();
  });
  $('ctxMenu').addEventListener('keydown', (event) => {
    const items = [...$('ctxMenu').querySelectorAll('[data-ctx]')];
    const at = items.indexOf(document.activeElement);
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const next = (at + (event.key === 'ArrowDown' ? 1 : -1) + items.length) % items.length;
      items[next].focus();
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      hideMenu();
    } else if (event.key === 'Tab') {
      hideMenu();
    }
  });
  document.addEventListener('pointerdown', (event) => { if (!event.target.closest('#ctxMenu')) hideMenu(); });
  window.addEventListener('resize', hideMenu);
  window.addEventListener('blur', hideMenu);
  document.addEventListener('scroll', hideMenu, true);
}


/* ---------- 设置分页与外观 ---------- */

// 外观设置只存在这个浏览器里
const prefs = {
  theme: store.get('theme', ''),
  slide: store.get('slide', true),
  showDir: store.get('showDir', true),
  showFit: store.get('showFit', true),
  showTags: store.get('showTags', true),
  moveCategories: store.get('moveCategories', true),
  cleanTitle: store.get('cleanTitle', true),
  showSuggest: store.get('showSuggest', true),
};

function applyPrefs() {
  if (prefs.theme) document.documentElement.dataset.theme = prefs.theme;
  else delete document.documentElement.dataset.theme;
  $('app').classList.toggle('hide-dir', !prefs.showDir);
  $('app').classList.toggle('hide-fit', !prefs.showFit);
  $('app').classList.toggle('hide-tags', !prefs.showTags);
  $('app').classList.toggle('hide-suggest', !prefs.showSuggest);
}

function setPref(key, value) {
  prefs[key] = value;
  store.set(key, value);
  applyPrefs();
}

function showSettingsTab(tab) {
  document.querySelectorAll('.settings-nav [data-tab]').forEach((b) => b.setAttribute('aria-selected', String(b.dataset.tab === tab)));
  document.querySelectorAll('.set-page').forEach((p) => { p.hidden = p.dataset.page !== tab; });
  document.querySelector('.settings-body').scrollTop = 0;
  store.set('settingsTab', tab);
  if (tab === 'merge') loadMergePreview();
  if (tab === 'moves') loadMoves();
  if (tab === 'trash') loadTrash();
  if (tab === 'backup') loadBackupInfo();
  if (tab === 'plan') { loadPlan(); showPlanView(store.get('planView', 'cloth')); if (store.get('planView', 'cloth') === 'sub') loadSubPlan(); }
}

function renderSettingsExtras() {
  if (!settingsData) return;
  $('themeSelect').value = prefs.theme;
  $('slideToggle').checked = prefs.slide;
  $('showDirToggle').checked = prefs.showDir;
  $('showFitToggle').checked = prefs.showFit;
  $('showTagsToggle').checked = prefs.showTags;
  $('moveCatToggle').checked = prefs.moveCategories;
  $('cleanTitleToggle').checked = prefs.cleanTitle;
  $('showSuggestToggle').checked = prefs.showSuggest;
  $('suggestLevelSelect').value = settingsData.suggestLevel || '';
  const st = (lastState || {}).suggestStats;
  $('suggestStatsText').textContent = st && st.tested
    ? `回测：把你已经分好的 ${st.tested.toLocaleString()} 个素材当成没分过来猜，给出建议的有 ${Math.round(st.coverage * 100)}%，其中猜对 ${Math.round(st.precision * 100)}%（只在把握够大时才给建议；不设门槛时第一名猜对 ${Math.round(st.top1 * 100)}%）。分好的越多越准。`
    : '已分好的素材还不够多，暂时没法回测。';
  $('autoSyncToggle').checked = settingsData.autoSync !== false;
  $('noteWriteToggle').checked = settingsData.noteWrite !== false;
  $('coverFillToggle').checked = settingsData.coverFill !== false;
  $('galleryToggle').checked = Boolean(settingsData.boothGallery);
  $('recheckToggle').checked = settingsData.recheck !== false;
  document.querySelector('.booth-sub').classList.toggle('off', !settingsData.boothEnabled);
  const s = lastState || {};
  $('scanInfo').textContent = s.ready
    ? `共 ${(s.count || 0).toLocaleString()} 项，${new Date(s.scanTime).toLocaleString()} 扫描，用时 ${Math.max(1, Math.round(s.took || 0))} 秒。`
    : '正在建立索引…';
  const rows = [
    ['版本', settingsData.version || ''],
    ['授权目录', (settingsData.roots || []).join('\n') || '未授权'],
    ['应用数据目录', settingsData.dataDir || ''],
    ['素材', s.ready ? `${(s.count || 0).toLocaleString()} 项` : '扫描中'],
    ['模型名单', `${settingsData.avatarCount || 0} 个（取自「${settingsData.singleDir || '单模型适配 Single'}」）`],
  ];
  $('aboutInfo').innerHTML = rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join('');
}

/* ---------- 分类方案 ---------- */

// 分类名 → 一眼判断（标签、分类树悬停与移动窗口里显示，提醒这个分类该放什么）
let planRules = {};
function planRule(name) { return planRules[name] || ''; }
async function loadPlanRules() {
  try {
    const data = await api('api/plan');
    planRules = Object.fromEntries((data.plan.rows || []).filter((r) => r.rule).map((r) => [r.name, r.rule]));
  } catch { planRules = {}; }
}

const planState = { plan: null, children: [], defaults: [], preview: null, dirty: false };

async function loadPlan() {
  try {
    const data = await api('api/plan');
    planState.plan = data.plan;
    planState.children = data.children || [];
    planState.defaults = data.defaults || [];
    planState.dirty = false;
    $('planParent').innerHTML = (data.parents || []).map((p) => `<option value="${esc(p)}"${p === data.plan.parent ? ' selected' : ''}>${esc(pathLabel(p))}</option>`).join('');
    renderPlan();
    previewPlan();
  } catch (error) { $('planStatus').textContent = error.message; }
}

function renderPlanGuide() {
  const plan = planState.plan;
  if (!plan) return;
  const counts = Object.fromEntries(planState.children.map((c) => [c.name, c.count]));
  let lastTier = null;
  const rows = plan.rows.map((r) => {
    const head = r.tier !== lastTier ? `<tr><th colspan="4">${esc(r.tier || '未分组')}</th></tr>` : '';
    lastTier = r.tier;
    const n = counts[r.name];
    return head + `<tr class="${n === undefined ? 'missing' : ''}"><td class="n">${esc(r.name)}</td><td>${esc(r.rule || '')}</td><td class="k">${esc((r.keywords || []).join(' '))}</td><td class="c">${n === undefined ? '没有这个文件夹' : n}</td></tr>`;
  }).join('');
  $('planGuide').innerHTML = `<table>${rows}</table>`;
  // 空文件夹
  const empty = planState.children.filter((c) => !c.count).map((c) => c.name);
  $('planEmptyBlock').hidden = !empty.length;
  $('planEmpty').innerHTML = empty.map((n) => `<li>${esc(n)}</li>`).join('');
  planState.emptyPaths = empty.map((n) => nasPathOfTree(plan.parent + '/' + n));
  planState.emptyTree = empty.map((n) => plan.parent + '/' + n);
  $('planEmptyDelete').hidden = !deleteOn();
}

function nasPathOfTree(treePathValue) {
  const parts = treePathValue.split('/');
  const rootPath = ((lastState && lastState.roots) || [])[Number(parts[0])] || '';
  return [rootPath, ...parts.slice(1)].join('/');
}

function renderPlan() {
  renderPlanGuide();
  const plan = planState.plan;
  if (!plan) return;
  const counts = Object.fromEntries(planState.children.map((c) => [c.name, c.count]));
  const used = new Set(plan.rows.flatMap((r) => [r.name, ...(r.sources || [])]));
  const unused = planState.children.filter((c) => !used.has(c.name)).map((c) => `${c.name}（${c.count}）`);
  $('planUnused').innerHTML = unused.length ? `方案里没提到的分类：${esc(unused.join('、'))}。<button class="text-btn" type="button" id="planAddUnused">给它们补上规则</button>` : '';
  const tiers = [...new Set([...planState.defaults.map((r) => r.tier), ...plan.rows.map((r) => r.tier)])];
  let lastTier = null;
  $('planRows').innerHTML = plan.rows.map((r, i) => {
    const head = r.tier !== lastTier ? `<div class="plan-tier">${esc(r.tier || '未分组')}</div>` : '';
    lastTier = r.tier;
    const options = planState.children.filter((c) => !used.has(c.name)).map((c) => `<option value="${esc(c.name)}">${esc(c.name)}（${c.count}）</option>`).join('');
    const st = planState.preview && planState.preview[i];
    return head + `<div class="plan-row" data-row="${i}">
      <div><select data-f="tier">${tiers.map((t) => `<option${t === r.tier ? ' selected' : ''}>${esc(t)}</option>`).join('')}</select></div>
      <div class="fields">
        <input class="name" data-f="name" value="${esc(r.name)}" placeholder="分类名（文件夹名）" aria-label="分类名">
        <input data-f="rule" value="${esc(r.rule || '')}" placeholder="一眼判断" aria-label="一眼判断">
        <input data-f="keywords" value="${esc((r.keywords || []).join(' '))}" placeholder="建议关键词（空格分隔，日文 / 英文）" aria-label="建议关键词" style="grid-column: 1 / -1">
        <div class="sources"><span class="label">合并自</span>${(r.sources || []).map((s) => `<span class="plan-chip${counts[s] === undefined && s !== r.name ? ' missing' : ''}" title="${counts[s] === undefined ? '这个文件夹不存在' : ''}">${esc(s)}<small>${counts[s] ?? ''}</small><button type="button" data-remove-src="${esc(s)}" aria-label="移除 ${esc(s)}">×</button></span>`).join('')}
          <select data-add-src><option value="">＋ 添加旧分类</option>${options}</select></div>
      </div>
      <div class="side"><span class="state ${st ? (st.error ? 'bad' : st.noop ? '' : 'todo') : ''}">${st ? esc(planRowState(st)) : ''}</span>
        <button class="btn" type="button" data-merge-row="${i}"${st && (st.noop || st.error) ? ' disabled' : ''}>合并</button>
        <button class="del" type="button" data-del-row="${i}">删除这一行</button></div>
    </div>`;
  }).join('');
}

function planRowState(st) {
  if (st.error) return st.error;
  if (st.noop) return st.targetExists ? '已是这个样子' : '还没有对应的文件夹（不会新建）';
  const srcs = (st.sources || []).filter((s) => s.exists && s.entries > 0);
  const items = srcs.reduce((n, s) => n + (s.items || 0), 0);
  const rename = srcs.find((s) => s.rename);
  const others = srcs.filter((s) => !s.rename);
  const parts = [];
  if (rename) parts.push(`「${rename.name}」改名`);
  if (others.length) parts.push(`并入 ${others.length} 个分类`);
  return `${parts.join('，')}，共 ${items} 个素材`;
}

async function previewPlan() {
  try {
    const data = await api('api/plan?merge=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rows: planState.plan.rows.map((_, i) => i), dryRun: true }) });
    planState.preview = data.results;
    renderPlan();
    const todo = data.results.filter((r) => !r.noop && !r.error).length;
    const bad = data.results.filter((r) => r.error).length;
    $('planMergeBlock').hidden = !(todo || bad);
    $('planStatus').textContent = planState.dirty ? '方案有改动还没保存，预览按已保存的方案计算。' : (todo || bad ? `按方案还有 ${todo} 行要合并${bad ? `，${bad} 行有冲突不会动` : ''}。` : '分类已经和方案一致，没有需要合并的。');
  } catch (error) { $('planStatus').textContent = error.message; }
}

function readPlanForm() {
  document.querySelectorAll('#planRows .plan-row').forEach((el) => {
    const r = planState.plan.rows[Number(el.dataset.row)];
    r.tier = el.querySelector('[data-f="tier"]').value;
    r.name = el.querySelector('[data-f="name"]').value.trim();
    r.rule = el.querySelector('[data-f="rule"]').value.trim();
    r.keywords = el.querySelector('[data-f="keywords"]').value.split(/\s+/).filter(Boolean);
  });
  planState.plan.parent = $('planParent').value;
}

async function savePlan(quiet) {
  readPlanForm();
  const names = planState.plan.rows.map((r) => r.name);
  if (names.some((n) => !n)) { toast('有一行没填分类名'); return false; }
  if (new Set(names).size !== names.length) { toast('有两行的分类名相同'); return false; }
  try {
    await api('api/plan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(planState.plan) });
    planState.dirty = false;
    planRules = Object.fromEntries(planState.plan.rows.filter((r) => r.rule).map((r) => [r.name, r.rule]));
    if (!quiet) toast('分类方案已保存');
    await previewPlan();
    return true;
  } catch (error) { toast(error.message); return false; }
}

async function mergePlanRows(rows) {
  if (planState.dirty && !(await savePlan(true))) return;
  const preview = planState.preview || [];
  const todo = rows.filter((i) => preview[i] && !preview[i].noop && !preview[i].error);
  if (!todo.length) { toast('没有需要合并的'); return; }
  const lines = todo.map((i) => `· ${planState.plan.rows[i].name}：${planRowState(preview[i])}`);
  if (!confirm(`将按方案合并 ${todo.length} 个分类：\n${lines.slice(0, 20).join('\n')}${lines.length > 20 ? '\n……' : ''}\n\n只移动、不删除，可以在「移动记录」里撤销。继续吗？`)) return;
  $('planStatus').textContent = '正在合并…';
  try {
    const data = await api('api/plan?merge=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rows: todo }) });
    const ok = data.results.filter((r) => r.batchId);
    const moved = ok.reduce((n, r) => n + (r.moved || 0), 0);
    const errors = data.results.filter((r) => r.error).map((r) => `${r.target}：${r.error}`);
    const message = `已合并 ${ok.length} 个分类，移动 ${moved} 项${errors.length ? `；${errors.length} 个没有完成：${errors[0]}` : ''}`;
    if (ok.length) {
      toastAction(message, '全部撤销', async () => {
        try {
          await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: ok.map((r) => r.batchId).reverse() }) });
          toast('已撤销合并，正在重新扫描');
          lastState = { ...(lastState || {}), scanning: true };
          setTimeout(refreshState, 400);
          setTimeout(loadPlan, 4000);
        } catch (error) { toast(error.message); }
      });
    } else toast(message);
    $('planStatus').textContent = message;
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(loadPlan, 4000);
  } catch (error) { $('planStatus').textContent = error.message; toast(error.message); }
}

/* ---------- 模型子分类 ---------- */

const subState = { plan: null, defaults: [], results: null, dirty: false };

async function loadSubPlan() {
  try {
    const data = await api('api/subplan');
    subState.plan = data.plan;
    subState.defaults = data.defaults;
    subState.dirty = false;
    $('subSingle').textContent = data.single ? `作用于：${data.single} 下的每个模型` : '没有找到「单模型适配」文件夹';
    renderSubPlan();
    previewSubPlan();
  } catch (error) { $('subStatus').textContent = error.message; }
}

function renderSubPlan() {
  $('subRows').innerHTML = subState.plan.rows.map((r, i) => `<div class="sub-row" data-sub="${i}">
    <input class="name" data-s="name" value="${esc(r.name)}" placeholder="标准名" aria-label="标准名">
    <input data-s="aliases" value="${esc((r.aliases || []).join(' | '))}" placeholder="其他写法，用 | 分隔" aria-label="其他写法">
    <input data-s="rule" value="${esc(r.rule || '')}" placeholder="放什么" aria-label="放什么">
    <button class="del" type="button" data-sub-del="${i}">删除</button></div>`).join('');
}

function readSubForm() {
  document.querySelectorAll('#subRows .sub-row').forEach((el) => {
    const r = subState.plan.rows[Number(el.dataset.sub)];
    r.name = el.querySelector('[data-s="name"]').value.trim();
    r.aliases = el.querySelector('[data-s="aliases"]').value.split('|').map((s) => s.trim()).filter(Boolean);
    r.rule = el.querySelector('[data-s="rule"]').value.trim();
  });
}

async function saveSubPlan(quiet) {
  readSubForm();
  if (subState.plan.rows.some((r) => !r.name)) { toast('有一行没填标准名'); return false; }
  try {
    await api('api/subplan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(subState.plan) });
    subState.dirty = false;
    if (!quiet) toast('模型子分类已保存');
    return true;
  } catch (error) { toast(error.message); return false; }
}

function subSummary(results) {
  const acts = results.flatMap((r) => r.actions.map((a) => ({ ...a, model: r.model })));
  const ok = acts.filter((a) => !(a.conflicts || []).length);
  const bad = acts.filter((a) => (a.conflicts || []).length);
  const unknown = results.flatMap((r) => (r.unknown || []).map((u) => `${r.model}/${u}`));
  const empty = results.flatMap((r) => (r.empty || []).map((u) => `${r.model}/${u}`));
  return { acts, ok, bad, unknown, empty, models: new Set(ok.map((a) => a.model)).size };
}

async function previewSubPlan() {
  $('subStatus').textContent = '正在计算…';
  try {
    const data = await api('api/subplan?apply=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dryRun: true }) });
    subState.results = data.results;
    const s = subSummary(data.results);
    $('subStatus').textContent = s.ok.length
      ? `${s.models} 个模型里有 ${s.ok.length} 个子文件夹要统一${s.bad.length ? `；${s.bad.length} 个因为有同名文件不会动` : ''}；认不出的子文件夹 ${s.unknown.length} 个（不动）。`
      : `子文件夹名已经统一${s.bad.length ? `（${s.bad.length} 个有同名文件没动）` : ''}；认不出的子文件夹 ${s.unknown.length} 个。`;
    const byModel = data.results.filter((r) => r.actions.length);
    $('subPreviewList').innerHTML = byModel.map((r) => `<details><summary>${esc(r.model)} · ${r.actions.length} 处</summary><ul>${r.actions.map((a) => `<li class="${(a.conflicts || []).length ? 'bad' : ''}">${esc(a.from)} → ${esc(a.to)}（${a.mode === 'rename' ? '改名' : `并入 ${a.files} 项`}${(a.conflicts || []).length ? `，同名文件 ${a.conflicts.length} 个，不动` : ''}）</li>`).join('')}</ul></details>`).join('')
      + (s.empty.length ? `<details><summary>已经移空、可以删除的旧子文件夹 · ${s.empty.length} 个</summary><ul>${s.empty.map((u) => `<li>${esc(u)}</li>`).join('')}</ul><button class="text-btn" type="button" id="subEmptyCopy">复制全部位置</button>${deleteOn() ? '<button class="text-btn danger" type="button" id="subEmptyDelete">全部删除</button>' : ''}</details>` : '')
      + (s.unknown.length ? `<details><summary>认不出的子文件夹 · ${s.unknown.length} 个（多半是直接放在模型下的商品，不动）</summary><ul>${s.unknown.slice(0, 300).map((u) => `<li>${esc(u)}</li>`).join('')}</ul></details>` : '');
  } catch (error) { $('subStatus').textContent = error.message; }
}

async function applySubPlan() {
  if (subState.dirty && !(await saveSubPlan(true))) return;
  await previewSubPlan();
  const s = subSummary(subState.results || []);
  if (!s.ok.length) { toast('没有需要统一的'); return; }
  if (!confirm(`将统一 ${s.models} 个模型里的 ${s.ok.length} 个子文件夹（改名或并入标准名文件夹）。\n只移动、不删除，可以在「移动记录」里撤销。继续吗？`)) return;
  $('subStatus').textContent = '正在统一…';
  try {
    const data = await api('api/subplan?apply=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dryRun: false }) });
    const batches = data.results.filter((r) => r.batchId).map((r) => r.batchId);
    const moved = data.results.reduce((n, r) => n + (r.moved || 0), 0);
    const errors = data.results.filter((r) => r.error);
    const message = `已统一 ${batches.length} 个模型，移动 ${moved} 项${errors.length ? `；${errors.length} 个模型中途出错：${errors[0].model} ${errors[0].error}` : ''}`;
    if (batches.length) {
      toastAction(message, '全部撤销', async () => {
        try {
          await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: batches.reverse() }) });
          toast('已撤销，正在重新扫描');
          lastState = { ...(lastState || {}), scanning: true };
          setTimeout(refreshState, 400);
          setTimeout(previewSubPlan, 4000);
        } catch (error) { toast(error.message); }
      });
    } else toast(message);
    $('subStatus').textContent = message;
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(previewSubPlan, 4000);
  } catch (error) { $('subStatus').textContent = error.message; }
}

function showPlanView(view) {
  document.querySelectorAll('[data-plan-view]').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.planView === view)));
  document.querySelectorAll('[data-plan-pane]').forEach((p) => { p.hidden = p.dataset.planPane !== view; });
  store.set('planView', view);
  if (view === 'sub' && !subState.plan) loadSubPlan();
}

function bindSubPlan() {
  document.querySelector('.plan-views').addEventListener('click', (event) => {
    const b = event.target.closest('[data-plan-view]');
    if (b) showPlanView(b.dataset.planView);
  });
  $('subRows').addEventListener('input', () => { subState.dirty = true; });
  $('subRows').addEventListener('click', (event) => {
    const del = event.target.closest('[data-sub-del]');
    if (!del) return;
    readSubForm();
    subState.plan.rows.splice(Number(del.dataset.subDel), 1);
    subState.dirty = true;
    renderSubPlan();
  });
  $('subAdd').addEventListener('click', () => { readSubForm(); subState.plan.rows.push({ name: '', aliases: [], rule: '' }); subState.dirty = true; renderSubPlan(); });
  $('subReset').addEventListener('click', async () => {
    if (!confirm('恢复默认的模型子分类？表格里的改动会丢失（不会移动任何文件）。')) return;
    try { await api('api/subplan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rows: [] }) }); } catch (error) { toast(error.message); }
    loadSubPlan();
  });
  $('subSave').addEventListener('click', async () => { if (await saveSubPlan(false)) previewSubPlan(); });
  $('subPreview').addEventListener('click', async () => { if (!subState.dirty || (await saveSubPlan(true))) previewSubPlan(); });
  $('subApply').addEventListener('click', applySubPlan);
  $('subPreviewList').addEventListener('click', async (event) => {
    const copy = event.target.closest('#subEmptyCopy');
    const del = event.target.closest('#subEmptyDelete');
    if (!copy && !del) return;
    const info = await api('api/subplan');
    const s = subSummary(subState.results || []);
    const tree = s.empty.map((u) => `${info.singleRoot}/${info.single}/${u}`);
    if (copy) copyText(tree.map(nasPathOfTree).join('\n'), '空文件夹位置');
    else if (await deleteEmptyDirs(tree, s.empty)) previewSubPlan();
  });
  $('planEmptyDelete').addEventListener('click', async () => {
    const tree = planState.emptyTree || [];
    if (await deleteEmptyDirs(tree, tree.map((p) => p.split('/').pop()))) setTimeout(loadPlan, 1500);
  });
  $('planEditToggle').addEventListener('click', () => {
    const editing = $('planEditor').hidden;
    $('planEditor').hidden = !editing;
    $('planGuide').hidden = editing;
    $('planEditToggle').textContent = editing ? '完成' : '编辑方案';
    if (!editing && planState.dirty) savePlan(false);
  });
  $('planUnused').addEventListener('click', (event) => {
    if (!event.target.closest('#planAddUnused')) return;
    readPlanForm();
    const used = new Set(planState.plan.rows.flatMap((r) => [r.name, ...(r.sources || [])]));
    for (const c of planState.children) if (!used.has(c.name) && c.count) planState.plan.rows.push({ tier: '未分组', name: c.name, rule: '', keywords: [], sources: [c.name] });
    planState.dirty = true;
    $('planEditor').hidden = false;
    $('planGuide').hidden = true;
    $('planEditToggle').textContent = '完成';
    renderPlan();
  });
  $('planEmptyCopy').addEventListener('click', () => copyText((planState.emptyPaths || []).join('\n'), '空文件夹位置'));
}

function bindPlan() {
  bindSubPlan();
  $('planRows').addEventListener('input', () => { planState.dirty = true; });
  $('planRows').addEventListener('change', (event) => {
    planState.dirty = true;
    const add = event.target.closest('[data-add-src]');
    if (add && add.value) {
      readPlanForm();
      const r = planState.plan.rows[Number(add.closest('.plan-row').dataset.row)];
      r.sources = [...(r.sources || []), add.value];
      renderPlan();
    }
  });
  $('planRows').addEventListener('click', (event) => {
    const rm = event.target.closest('[data-remove-src]');
    const del = event.target.closest('[data-del-row]');
    const merge = event.target.closest('[data-merge-row]');
    if (rm) {
      readPlanForm();
      const r = planState.plan.rows[Number(rm.closest('.plan-row').dataset.row)];
      r.sources = r.sources.filter((s) => s !== rm.dataset.removeSrc);
      planState.dirty = true;
      renderPlan();
    } else if (del) {
      readPlanForm();
      planState.plan.rows.splice(Number(del.dataset.delRow), 1);
      planState.preview = null;
      planState.dirty = true;
      renderPlan();
    } else if (merge) {
      mergePlanRows([Number(merge.dataset.mergeRow)]);
    }
  });
  $('planAdd').addEventListener('click', () => {
    readPlanForm();
    const tier = planState.plan.rows.length ? planState.plan.rows[planState.plan.rows.length - 1].tier : '5 日常';
    planState.plan.rows.push({ tier, name: '', rule: '', keywords: [], sources: [] });
    planState.preview = null;
    planState.dirty = true;
    renderPlan();
  });
  $('planReset').addEventListener('click', async () => {
    if (!confirm('恢复成默认方案？你对表格的改动会丢失（不会移动任何文件）。')) return;
    planState.plan.rows = [];
    try { await api('api/plan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: $('planParent').value, rows: [] }) }); } catch (error) { toast(error.message); }
    loadPlan();
  });
  $('planSave').addEventListener('click', () => savePlan(false));
  $('planPreview').addEventListener('click', () => (planState.dirty ? savePlan(true) : previewPlan()));
  $('planMergeAll').addEventListener('click', () => mergePlanRows(planState.plan.rows.map((_, i) => i)));
  $('planParent').addEventListener('change', () => { planState.dirty = true; savePlan(true).then(loadPlan); });
}

/* ---------- 备份 ---------- */

let backupInfo = null;

async function loadBackupInfo() {
  try { backupInfo = await api('api/backup?info=1'); } catch { return; }
  $('autoBackupToggle').checked = backupInfo.auto;
  $('backupWhere').textContent = `写进 ${backupInfo.dir}（隐藏文件夹，扫描时不显示）。保留最新一份，另有 4 份按周轮换。需要授权目录为「读写」。`;
  $('backupStatus').textContent = backupInfo.error || (backupInfo.last ? `上次备份：${new Date(backupInfo.last).toLocaleString()}` : '还没有备份过。');
  const lib = backupInfo.library;
  $('libraryBackupBlock').hidden = !lib;
  if (lib) $('libraryBackupInfo').textContent = `${new Date(lib.created).toLocaleString()} 备份，记录了 ${lib.items.toLocaleString()} 个素材（应用版本 ${lib.version}）。恢复会把设置换成备份里的，入库时间和 BOOTH 资料只补回、不覆盖较新的。`;
}

async function restoreFrom(body, query) {
  if (!confirm('恢复会把当前设置换成备份里的，入库时间和 BOOTH 资料只补回、不覆盖较新的。素材文件不受影响。继续吗？')) return;
  try {
    const data = await api('api/backup' + query, { method: 'POST', body });
    const r = data.result;
    toast(`已恢复 ${new Date(data.created).toLocaleDateString()} 的备份：入库时间 ${r.added} 个、BOOTH 资料 ${r.booth} 个${r.moves ? `、移动记录 ${r.moves} 批` : ''}`);
    $('restoreNotice').hidden = true;
    settingsData = await api('api/settings');
    applyPrefs();
    await loadAvatars();
    softReload();
    if (!$('settings').hidden) { renderSettingsExtras(); loadBackupInfo(); }
  } catch (error) { toast(error.message); }
}

// 新装或应用数据丢失、但资源库里有之前的备份：提示一键恢复
async function checkRestoreOffer() {
  try { backupInfo = await api('api/backup?info=1'); } catch { return; }
  const lib = backupInfo.library;
  const box = $('restoreNotice');
  box.hidden = !(backupInfo.fresh && lib);
  if (box.hidden) return;
  box.innerHTML = `<span>资源库里有之前的应用数据备份（${esc(new Date(lib.created).toLocaleString())}，${lib.items.toLocaleString()} 个素材的入库时间、设置和 BOOTH 资料）。看起来应用是新装的，要恢复吗？</span><button class="btn primary" type="button" id="restoreOffer">恢复</button><button class="text-btn" type="button" id="restoreDismiss">不用了</button>`;
  $('restoreOffer').addEventListener('click', () => restoreFrom(null, '?source=library'));
  $('restoreDismiss').addEventListener('click', () => { box.hidden = true; });
}

function bindSettingsPages() {
  $('autoBackupToggle').addEventListener('change', (e) => saveSettings({ autoBackup: e.target.checked }, e.target.checked ? '已开启每天自动备份' : '已关闭自动备份'));
  $('backupNow').addEventListener('click', async () => {
    try { await api('api/backup?now=1', { method: 'POST' }); toast('已备份到资源库'); loadBackupInfo(); } catch (error) { toast(error.message); }
  });
  $('backupImport').addEventListener('change', async (event) => {
    const file = event.target.files[0];
    event.target.value = '';
    if (file) await restoreFrom(file, '');
  });
  $('restoreLibrary').addEventListener('click', () => restoreFrom(null, '?source=library'));
  document.querySelector('.settings-nav').addEventListener('click', (event) => {
    const tab = event.target.closest('[data-tab]');
    if (tab) showSettingsTab(tab.dataset.tab);
  });
  document.querySelector('.settings-nav').addEventListener('keydown', (event) => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp' && event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    const tabs = [...document.querySelectorAll('.settings-nav [data-tab]')];
    const at = tabs.indexOf(document.activeElement);
    if (at < 0) return;
    event.preventDefault();
    const next = tabs[(at + (event.key === 'ArrowDown' || event.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length];
    next.focus();
    showSettingsTab(next.dataset.tab);
  });
  $('themeSelect').addEventListener('change', (e) => setPref('theme', e.target.value));
  $('slideToggle').addEventListener('change', (e) => setPref('slide', e.target.checked));
  $('showDirToggle').addEventListener('change', (e) => setPref('showDir', e.target.checked));
  $('showFitToggle').addEventListener('change', (e) => setPref('showFit', e.target.checked));
  $('showTagsToggle').addEventListener('change', (e) => setPref('showTags', e.target.checked));
  $('moveCatToggle').addEventListener('change', (e) => setPref('moveCategories', e.target.checked));
  $('showSuggestToggle').addEventListener('change', (e) => setPref('showSuggest', e.target.checked));
  $('suggestLevelSelect').addEventListener('change', async (e) => {
    const label = e.target.selectedOptions[0].textContent;
    await saveSettings({ suggestLevel: e.target.value }, `推荐力度改为「${label}」，正在重新计算建议，稍后刷新列表`);
    // 重新计算要几秒到几十秒：之后刷新一次列表和回测结果
    setTimeout(async () => { await refreshState(); renderSettingsExtras(); reload(); }, 15000);
  });
  $('cleanTitleToggle').addEventListener('change', (e) => { setPref('cleanTitle', e.target.checked); softReload(); });
  $('autoSyncToggle').addEventListener('change', (e) => saveSettings({ autoSync: e.target.checked }, e.target.checked ? '已开启自动同步' : '已关闭自动同步，改动后请手动重新扫描'));
  $('noteWriteToggle').addEventListener('change', (e) => saveSettings({ noteWrite: e.target.checked }, e.target.checked ? '已开启写回下载说明' : '已关闭写回下载说明，BOOTH 资料只存在应用里'));
  $('coverFillToggle').addEventListener('change', (e) => saveSettings({ coverFill: e.target.checked }, e.target.checked ? '已开启补预览图' : '已关闭补预览图'));
  $('recheckToggle').addEventListener('change', (e) => saveSettings({ recheck: e.target.checked }, e.target.checked ? '已开启定期检查商品更新与下架' : '已关闭定期检查'));
  $('galleryToggle').addEventListener('change', (e) => saveSettings({ boothGallery: e.target.checked }, e.target.checked ? '已开启下载全部商品图，后台开始下载' : '已关闭下载全部商品图'));
  $('rescanNow').addEventListener('click', () => $('rescanBtn').click());
}

/* ---------- 交互绑定 ---------- */

function closeSidebar() {
  $('sidebar').classList.remove('open');
  $('scrim').hidden = true;
}

function bind() {
  $('tree').addEventListener('click', (event) => {
    const toggle = event.target.closest('[data-toggle]');
    if (toggle) {
      const path = toggle.dataset.toggle;
      if (state.expanded.has(path)) state.expanded.delete(path); else state.expanded.add(path);
      store.set('expanded', [...state.expanded]);
      renderTree();
      return;
    }
    const link = event.target.closest('[data-dir]');
    if (link) {
      const path = link.dataset.dir;
      if (path) state.expanded.add(path);
      go(path);
    }
  });
  for (const id of ['crumbs', 'subdirs']) {
    $(id).addEventListener('click', (event) => {
      if (event.target.closest('[data-direct]')) {
        state.direct = !state.direct;
        reload();
        return;
      }
      const link = event.target.closest('[data-dir]');
      if (link) go(link.dataset.dir);
    });
  }
  $('brandLink').addEventListener('click', (event) => { event.preventDefault(); $('searchInput').value = ''; state.q = ''; go(''); });

  $('grid').addEventListener('click', (event) => {
    const card = event.target.closest('.card[data-index]');
    if (selection.on) {
      if (card) { event.preventDefault(); toggleCard(Number(card.dataset.index), event.shiftKey); }
      return;
    }
    if (event.target.closest('.booth-link')) return; // 直接打开 BOOTH，不进详情
    const dupBadge = event.target.closest('[data-dup-pop]');
    if (dupBadge) { showDupPop(state.items[Number(dupBadge.dataset.dupPop)], dupBadge); return; }
    const chip = event.target.closest('[data-suggest]');
    if (chip) {
      const item = state.items[Number(chip.dataset.suggest)];
      moveItemsTo([item.id], item.suggest[0].path).catch((error) => toast(error.message));
      return;
    }
    if (card) openDetail(state.items[Number(card.dataset.index)]);
  });
  $('grid').addEventListener('keydown', (event) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    const card = event.target.closest('.card[data-index]');
    if (!card || event.target !== card) return;
    event.preventDefault();
    openDetail(state.items[Number(card.dataset.index)]);
  });

  let searchTimer = 0;
  $('searchInput').addEventListener('input', (event) => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(() => { state.q = event.target.value.trim(); reload(); }, 220);
  });

  $('kindGroup').addEventListener('click', (event) => {
    const button = event.target.closest('[data-kind]');
    if (!button) return;
    state.kind = button.dataset.kind;
    syncKindControls();
    store.set('kind', state.kind);
    reload();
  });
  // 手机上「全部 / 有压缩包 / 仅图片」和「检查…」合成一个下拉
  const filter = $('filterSelect');
  filter.innerHTML = [...$('kindGroup').children].map((b) => `<option value="${b.dataset.kind}">${b.dataset.kind ? esc(b.textContent) : '全部素材'}</option>`).join('')
    + `<optgroup label="检查">${[...$('checkSelect').options].filter((o) => o.value).map((o) => `<option value="${o.value}">${esc(o.textContent)}</option>`).join('')}</optgroup>`;
  filter.value = state.kind;
  $('checkSelect').addEventListener('change', (event) => {
    state.kind = event.target.value;
    syncKindControls();
    store.set('kind', state.kind);
    reload();
  });
  filter.addEventListener('change', (event) => {
    state.kind = event.target.value;
    syncKindControls();
    store.set('kind', state.kind);
    reload();
  });
  $('sortSelect').addEventListener('change', (event) => { state.sort = event.target.value; store.set('sort', state.sort); reload(); });
  $('densityRange').addEventListener('input', (event) => {
    document.documentElement.style.setProperty('--card', event.target.value + 'px');
    store.set('density', Number(event.target.value));
  });
  $('fitBtn').addEventListener('click', () => {
    const on = !$('app').classList.contains('fit-contain');
    $('app').classList.toggle('fit-contain', on);
    $('fitBtn').setAttribute('aria-pressed', String(on));
    store.set('fit', on);
  });
  $('scanBarAction').addEventListener('click', async (event) => {
    if (event.currentTarget.dataset.act === 'settings') {
      store.set('settingsTab', 'booth');
      $('settingsBtn').click();
      return;
    }
    try {
      await api('api/rescan', { method: 'POST' });
      setTimeout(refreshState, 400);
    } catch (error) { toast(error.message); }
  });
  $('rescanBtn').addEventListener('click', async () => {
    try {
      await api('api/rescan', { method: 'POST' });
      toast('开始重新扫描资源库');
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    } catch (error) { toast(error.message); }
  });
  $('menuBtn').addEventListener('click', () => { $('sidebar').classList.add('open'); $('scrim').hidden = false; });
  $('scrim').addEventListener('click', closeSidebar);

  $('detail').addEventListener('click', (event) => {
    if (event.target.closest('[data-close]')) closeDetail();
    const copy = event.target.closest('[data-copy]');
    if (copy) copyText(copy.dataset.copy, '密码');
    if (event.target.closest('[data-open-settings]')) { closeDetail(); openSettings(); }
    const thumb = event.target.closest('[data-image]');
    if (thumb) showImage(Number(thumb.dataset.image));
  });
  $('prevImg').addEventListener('click', () => stepImage(-1));
  let touchX = null;
  const stage = document.querySelector('.stage');
  stage.addEventListener('touchstart', (event) => { touchX = event.touches.length === 1 ? event.touches[0].clientX : null; }, { passive: true });
  stage.addEventListener('touchend', (event) => {
    if (touchX === null) return;
    const dx = event.changedTouches[0].clientX - touchX;
    touchX = null;
    if (Math.abs(dx) > 50) stepImage(dx < 0 ? 1 : -1);
  }, { passive: true });
  $('nextImg').addEventListener('click', () => stepImage(1));
  $('copyPath').addEventListener('click', copyPath);

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('moveDialog').hidden) { closeMover(); return; }
    if (event.key === 'Escape' && selection.on && $('detail').hidden && $('settings').hidden) { setSelecting(false); return; }
    if (event.key === 'Escape' && !$('avatarPop').hidden) { closeAvatarPop(); $('avatarBtn').focus(); return; }
    if (event.key === 'Escape' && !$('settings').hidden) { closeSettings(); return; }
    if (!$('moveDialog').hidden || !$('suggestDialog').hidden || !$('boothFindDialog').hidden || !$('batchDialog').hidden || !$('deleteDialog').hidden || !$('mergeDialog').hidden) return; // 对话框打开时不切换详情
    if (!$('detail').hidden) {
      const typing = /^(INPUT|TEXTAREA|SELECT)$/.test(document.activeElement?.tagName || '');
      if (event.key === 'Escape') closeDetail();
      else if (event.key === 'ArrowLeft' && event.shiftKey || event.key === 'PageUp') { event.preventDefault(); stepItem(-1); }
      else if (event.key === 'ArrowRight' && event.shiftKey || event.key === 'PageDown') { event.preventDefault(); stepItem(1); }
      else if (event.key === 'ArrowLeft') stepImage(-1);
      else if (event.key === 'ArrowRight') stepImage(1);
      else if ((event.key === 'm' || event.key === 'M') && !typing && !event.ctrlKey && !event.metaKey && state.detail && !(state.detail.parts && state.detail.parts.length)) {
        event.preventDefault();
        openMover([state.detail.id], state.detail.path);
      } else if (event.key === 'Delete' && !typing && deleteOn() && state.detail && !(state.detail.parts && state.detail.parts.length)) {
        event.preventDefault();
        deleteItems([state.detail.id]);
      }
      return;
    }
    if (event.key === '/' && document.activeElement !== $('searchInput')) {
      event.preventDefault();
      $('searchInput').focus();
    }
  });

  new IntersectionObserver((entries) => {
    if (entries.some((e) => e.isIntersecting)) loadMore();
  }, { root: $('main'), rootMargin: '600px' }).observe($('sentinel'));

  // 飞牛小窗隐藏时停止轮询，回来后再刷新状态。
  document.addEventListener('visibilitychange', () => {
    if (document.hidden) clearTimeout(pollTimer); else { refreshState(); checkDiskChanges(); }
  });
  window.addEventListener('focus', checkDiskChanges);
}

async function init() {
  state.expanded = new Set(store.get('expanded', []));
  state.kind = store.get('kind', '');
  state.sort = store.get('sort', 'new');
  state.dir = store.get('dir', '');
  const density = store.get('density', 200);
  $('densityRange').value = density;
  document.documentElement.style.setProperty('--card', density + 'px');
  if (store.get('fit', false)) { $('app').classList.add('fit-contain'); $('fitBtn').setAttribute('aria-pressed', 'true'); }
  $('sortSelect').value = state.sort;
  syncKindControls();
  bind();
  bindFit();
  bindMover();
  bindContextMenu();
  bindSettingsPages();
  bindDragMove();
  bindTouchDrag();
  bindSuggest();
  bindTrash();
  bindMerge();
  bindSubdirsBar();
  bindRelated();
  bindPlan();
  loadPlanRules().then(() => { renderTree(); if (state.tree) renderLocation((state.dir ? findNode(state.dir) : state.tree)?.children || []); });
  setTimeout(checkRestoreOffer, 1500);
  $('prevItem').addEventListener('click', () => stepItem(-1));
  $('nextItem').addEventListener('click', () => stepItem(1));
  // 列表从工具栏下面开始，留出工具栏的高度（工具栏会随窗口宽度换行）
  const topbar = document.querySelector('.topbar');
  const syncTop = () => document.documentElement.style.setProperty('--top-h', `${topbar.offsetHeight}px`);
  syncTop();
  if (window.ResizeObserver) new ResizeObserver(syncTop).observe(topbar);
  bindTopbarTuck(topbar);
  applyPrefs();
  const avatar = store.get('avatar', '');
  if (avatar) {
    state.avatar = avatar;
    $('avatarLabel').textContent = avatarLabel(avatar);
    $('avatarBtn').classList.add('active');
    $('avatarChip').hidden = false;
    $('avatarChip').innerHTML = `适配 ${esc(avatarLabel(avatar))}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>`;
  }
  loadAvatars();
  await refreshState();
  try { await loadTree(); } catch { /* 首次扫描中 */ }
  if (state.dir && !findNode(state.dir)) state.dir = '';
  renderTree();
  reload();
}

init();
