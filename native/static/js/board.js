'use strict';

// 搭配图：上传一张模型的拍照图，从库里选用到的素材，卡片摆在四周、拉线指到图上对应的位置，导出成 PNG。
// 编辑在浏览器里做：正在改的草稿（卡片位置、文字）存本机 localStorage，照片存本机 IndexedDB；
// 点「保存」才把照片、卡片和预览图存到素材库（boards.go，每个账号一份），「我的搭配」里能再打开。
// 坐标都按画面比例存（x、px 是宽度的比例，y、py 是高度的比例），预览和导出用同一个 drawBoard，只是尺寸不同。

const board = {
  photo: null,      // Image
  photoBlob: null,
  cards: [],        // { id, cover, title, caption, label, x, y, px, py }
  size: 0.2,        // 卡片边长占画面宽度的比例
  color: '#ee8fab',
  sel: -1,
  tab: 'fav',       // 添加素材：fav 只看收藏 | all 全部
  dir: '',          // 添加素材：左边分类树选中的分类（空 = 全部）
  expanded: new Set(),
  savedId: '',      // 正在编辑的是哪个已保存的搭配（空 = 还没保存过）
  name: '',
  photoDirty: true, // 照片还没传到素材库（新选的照片）
  dirty: false,     // 有没保存的修改
  saves: null,      // 我的搭配列表
  drag: null,      // { kind: 'card' | 'pin', i, dx, dy }
  covers: new Map(), // 素材 ID → Image
  seq: 0,
};
const BOARD_COLORS = ['#ee8fab', '#8fb4ee', '#b49aea', '#7cc8a8', '#f0b062', '#9aa3ad'];
const BOARD_KEY = 'vrc-board';
const BOARD_MAX_EXPORT = 2400; // 导出最长边

function openBoard() {
  $('boardDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  if (!board.loaded) {
    board.loaded = true;
    loadBoardDraft();
  }
  renderBoardSide();
  renderBoardTree();
  board.autoAll = true;
  boardSearch();
  loadBoardList();
  requestAnimationFrame(layoutBoard);
}

function closeBoard() {
  $('boardDialog').hidden = true;
  document.body.style.overflow = '';
  board.drag = null;
}

// ---------- 草稿 ----------

// saveBoardDraft：每次改动后记到本机；clean 为真表示刚从素材库打开 / 刚保存，不算修改
function saveBoardDraft(clean) {
  board.dirty = !clean;
  try {
    localStorage.setItem(BOARD_KEY, JSON.stringify({ cards: board.cards, size: board.size, color: board.color,
      savedId: board.savedId, name: board.name, photoDirty: board.photoDirty, dirty: board.dirty }));
  } catch { /* 本机存不了就算了，不影响编辑 */ }
  renderBoardState();
}

function renderBoardState() {
  const el = $('boardState');
  if (!el) return;
  el.textContent = !board.savedId ? (board.photo || board.cards.length ? '还没保存' : '') : board.dirty ? '有修改未保存' : '已保存';
  el.classList.toggle('warn', !!board.savedId && board.dirty);
}

function boardDB() {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open(BOARD_KEY, 1);
    open.onupgradeneeded = () => open.result.createObjectStore('photo');
    open.onsuccess = () => resolve(open.result);
    open.onerror = () => reject(open.error);
  });
}

async function boardPhotoStore(blob) {
  try {
    const db = await boardDB();
    const tx = db.transaction('photo', 'readwrite');
    if (blob) tx.objectStore('photo').put(blob, 'current'); else tx.objectStore('photo').delete('current');
    await new Promise((resolve) => { tx.oncomplete = tx.onerror = tx.onabort = resolve; });
    db.close();
  } catch { /* 隐私模式等存不了 */ }
}

async function loadBoardDraft() {
  try {
    const saved = JSON.parse(localStorage.getItem(BOARD_KEY) || 'null');
    if (saved && Array.isArray(saved.cards)) {
      board.cards = saved.cards.filter((c) => c && c.id);
      board.size = Number(saved.size) || board.size;
      board.color = /^#[0-9a-f]{6}$/i.test(saved.color) ? saved.color : board.color;
      board.savedId = /^[0-9a-f]{16}$/.test(saved.savedId || '') ? saved.savedId : '';
      board.name = String(saved.name || '');
      board.photoDirty = saved.photoDirty !== false;
      board.dirty = !!saved.dirty;
    }
  } catch { /* 草稿坏了就从空白开始 */ }
  $('boardName').value = board.name;
  renderBoardState();
  try {
    const db = await boardDB();
    const blob = await new Promise((resolve) => {
      const get = db.transaction('photo').objectStore('photo').get('current');
      get.onsuccess = () => resolve(get.result || null);
      get.onerror = () => resolve(null);
    });
    db.close();
    if (blob && !board.photo) await setBoardPhoto(blob, true);
  } catch { /* 没有照片 */ }
  renderBoardSide();
  drawBoardPreview();
}

// ---------- 照片和素材 ----------

async function setBoardPhoto(blob, restoring) {
  if (!blob || !/^image\//.test(blob.type || 'image/')) { toast('请选择图片文件'); return; }
  const url = URL.createObjectURL(blob);
  const img = new Image();
  try {
    await new Promise((resolve, reject) => { img.onload = resolve; img.onerror = reject; img.src = url; });
  } catch {
    URL.revokeObjectURL(url);
    if (!restoring) toast('图片读不出来，换一张试试');
    return;
  }
  if (board.photo) URL.revokeObjectURL(board.photo.src);
  board.photo = img;
  board.photoBlob = blob;
  board.view = null;
  if (!restoring) {
    boardPhotoStore(blob);
    board.photoDirty = true;
    saveBoardDraft();
  }
  $('boardEmpty').hidden = true;
  layoutBoard();
}

// 卡片图：库里的素材用封面缩略图；BOOTH 上的商品（库里没有）用经素材库转发的商品图（同源，导出不受限）
function boardCardSrc(card, width) {
  if (card.image) return card.image;
  return card.cover ? thumbURL({ id: card.id }, card.cover, width) : '';
}

function boardCover(card) {
  if (!card.cover && !card.image) return null;
  let img = board.covers.get(card.id);
  if (!img) {
    img = new Image();
    img.onload = drawBoardPreview;
    img.src = boardCardSrc(card, 480);
    board.covers.set(card.id, img);
  }
  return img.complete && img.naturalWidth ? img : null;
}

// 新卡片：左右两列轮流往下排，跳过已经有卡片的位置（拖动过的卡片可能占着）；线先指向画面中间偏同侧的位置
function addBoardCard(item) {
  if (board.cards.some((c) => c.id === item.id)) { toast('这个素材已经在图上了'); return; }
  const half = board.size / 2;
  const aspect = boardAspect();
  const step = (board.size / aspect) * 1.35;
  const rows = Math.max(1, Math.floor((1 - 0.03) / step));
  let left = true, y = half / aspect + 0.03;
  for (let slot = 0; slot < rows * 2; slot++) {
    const sl = slot % 2 === 0;
    const sy = Math.min(1 - half / aspect - 0.02, half / aspect + 0.03 + Math.floor(slot / 2) * step);
    const sx = sl ? half + 0.02 : 1 - half - 0.02;
    const taken = board.cards.some((c) => Math.abs(c.x - sx) < board.size * 0.9 && Math.abs(c.y - sy) < (board.size / aspect) * 0.9);
    if (!taken) { left = sl; y = sy; break; }
    if (slot === rows * 2 - 1) { left = board.cards.length % 2 === 0; y = 0.5; } // 两边都排满了：放中间，自己拖开
  }
  const name = boardCaption(item);
  board.cards.push({
    id: item.id, cover: item.cover || '', image: item.image || '', title: name,
    caption: name, label: '',
    x: left ? half + 0.02 : 1 - half - 0.02, y,
    px: left ? 0.38 : 0.62, py: Math.min(0.9, Math.max(0.1, y)),
  });
  board.sel = board.cards.length - 1;
  saveBoardDraft();
  renderBoardSide();
  drawBoardPreview();
}

function removeBoardCard(i) {
  board.cards.splice(i, 1);
  board.sel = -1;
  saveBoardDraft();
  renderBoardSide();
  drawBoardPreview();
}

// 卡片上的名字：精简标题，去掉开头的商品号（「8597663 【10アバター対応】Solea」→「【10アバター対応】Solea」）
function boardCaption(item) {
  return String(item.name || item.display || item.title || '').replace(/^\d{5,9}[\s_\-]+/, '');
}

// 搜索框里是 BOOTH 链接或商品号
function boardBoothRef(q) {
  if (/^\d{4,9}$/.test(q)) return q;
  const m = /booth\.pm\/(?:[a-z-]+\/)?items\/(\d{4,9})/i.exec(q);
  return m ? m[1] : '';
}

function boardPickHTML(item, i, tag) {
  const src = item.image || (item.cover ? thumbURL(item, item.cover, 120) : '');
  return `<button class="board-pick${board.cards.some((c) => c.id === item.id) ? ' added' : ''}" type="button" data-board-add="${i}" title="${esc(boardCaption(item))}">
    ${src ? `<img src="${esc(src)}" alt="" loading="lazy" decoding="async">` : '<span class="board-pick-none">无图</span>'}
    ${tag ? `<em class="board-pick-tag">${esc(tag)}</em>` : ''}
    <span>${esc(boardCaption(item))}</span>
  </button>`;
}

// 找素材左边的分类树：和主界面的分类一样（同样的样式），点分类只筛搭配图里的搜索结果，不动主界面
function boardTreeNode(node, isAll, depth = 0) {
  const children = isAll ? [] : node.children || [];
  const open = board.expanded.has(node.path);
  const active = board.dir === node.path;
  const onPath = !isAll && !active && board.dir && board.dir.startsWith(node.path + '/');
  const ava = !isAll && avatarByDir(node.path);
  const thumb = isAll ? '' : ava ? avatarFace(ava, 48, 'xs') : node.coverId
    ? `<span class="node-thumb"><img src="${thumbURL({ id: node.coverId }, node.cover, 48)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')"></span>`
    : `<span class="node-thumb none">${ICON.folder}</span>`;
  const cls = ['tree-li', `d${Math.min(depth, 3)}`, children.length && open ? 'open' : '', onPath ? 'on-path' : ''].filter(Boolean).join(' ');
  return `<li class="${cls}" style="--d:${depth}">
    <div class="node${active ? ' active' : ''}">
      <button class="twisty${children.length ? '' : ' leaf'}" type="button" data-board-toggle="${esc(node.path)}" aria-expanded="${open}" aria-label="展开 ${esc(node.name)}" tabindex="${children.length ? 0 : -1}">${ICON.chevron}</button>
      <button class="node-link" type="button" data-board-dir="${esc(node.path)}" title="${esc(node.name)}">
        ${thumb}<span class="node-name">${esc(isAll ? node.name : nodeLabel(node))}</span><span class="node-count">${node.count}</span>
      </button>
    </div>
    ${children.length && open ? '<ul>' + children.map((c) => boardTreeNode(c, false, depth + 1)).join('') + '</ul>' : ''}
  </li>`;
}

function renderBoardTree() {
  const tree = state.tree;
  if (!tree || !tree.children) { $('boardTree').innerHTML = ''; return; }
  const top = tree.children.length === 1 ? tree.children[0].children || [] : tree.children;
  $('boardTree').innerHTML = '<ul>' + boardTreeNode({ name: '全部分类', path: '', count: tree.count }, true) + top.map((n) => boardTreeNode(n)).join('') + '</ul>';
}

async function boardSearch() {
  const seq = ++board.seq;
  const q = $('boardQ').value.trim();
  const ref = boardBoothRef(q);
  for (const b of $('boardTabs').children) b.setAttribute('aria-pressed', String(b.dataset.boardTab === board.tab));
  $('boardResults').innerHTML = `<p class="set-help">${ref ? '读取 BOOTH 商品…' : '读取中…'}</p>`;
  try {
    if (ref) {
      // 库里绑着这个商品的素材在前；没有的话用 BOOTH 上的名字和商品图
      const data = await api('api/board-booth?ref=' + encodeURIComponent(ref));
      if (seq !== board.seq) return;
      const results = (data.items || []).slice();
      if (data.name) results.push({ id: 'booth:' + data.booth, name: data.name, image: data.image || '', booth: data.booth, external: true });
      board.results = results;
      $('boardResults').innerHTML = results.map((item, i) => boardPickHTML(item, i, item.external ? 'BOOTH' : '库里')).join('')
        || '<p class="set-help">没有找到这个商品</p>';
      return;
    }
    const params = new URLSearchParams({ q, offset: 0, limit: 120 });
    if (board.tab === 'fav') params.set('kind', 'fav');
    if (board.dir) params.set('dir', board.dir);
    const data = await api('api/items?' + params);
    if (seq !== board.seq) return;
    // 打开时还没有收藏：直接列全部
    const autoAll = board.autoAll;
    board.autoAll = false;
    if (autoAll && board.tab === 'fav' && !q && !board.dir && !data.items.length) { board.tab = 'all'; boardSearch(); return; }
    board.results = data.items;
    $('boardResults').innerHTML = data.items.length ? data.items.map((item, i) => boardPickHTML(item, i)).join('')
      : `<p class="set-help">${board.tab === 'fav' ? (q ? '收藏里没有找到，切到「全部」试试' : '还没有收藏的素材。在素材卡片或详情里点 ☆ 收藏，或切到「全部」搜索') : '没有找到素材'}。也可以直接贴 BOOTH 商品链接或商品号。</p>`;
  } catch (error) {
    if (seq === board.seq) $('boardResults').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
  }
}

function renderBoardSide() {
  $('boardColors').innerHTML = BOARD_COLORS.map((c) => `<button type="button" class="board-swatch${c === board.color ? ' on' : ''}" data-board-color="${c}" style="background:${c}" aria-label="颜色 ${c}"></button>`).join('')
    + `<input type="color" id="boardColorPick" value="${board.color}" aria-label="自选颜色">`;
  $('boardSize').value = Math.round(board.size * 100);
  $('boardCount').textContent = board.cards.length ? `· ${board.cards.length}` : '';
  $('boardCards').innerHTML = board.cards.length ? board.cards.map((c, i) => `
    <div class="board-row${i === board.sel ? ' on' : ''}" data-board-row="${i}">
      ${boardCardSrc(c, 120) ? `<img src="${esc(boardCardSrc(c, 120))}" alt="">` : '<span class="board-pick-none">无图</span>'}
      <div class="board-row-fields">
        <input type="text" value="${esc(c.label)}" data-board-label="${i}" placeholder="部位，如 前髪、ネコミミ" maxlength="30">
        <input type="text" value="${esc(c.caption)}" data-board-caption="${i}" placeholder="卡片上的名字" maxlength="80">
      </div>
      <button class="icon-btn" type="button" data-board-remove="${i}" aria-label="从图上去掉" title="从图上去掉"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
    </div>`).join('') : '<p class="set-help">还没有素材。在下面搜索，点一下就放到图上；再把卡片和线头拖到对应的位置。</p>';
  for (const btn of document.querySelectorAll('.board-pick')) {
    const item = board.results?.[Number(btn.dataset.boardAdd)];
    btn.classList.toggle('added', !!item && board.cards.some((c) => c.id === item.id));
  }
}

// ---------- 画 ----------

function boardAspect() {
  return board.photo ? board.photo.naturalHeight / board.photo.naturalWidth : 4 / 3;
}

function boardFont() {
  return getComputedStyle(document.body).fontFamily || 'sans-serif';
}

function roundRectPath(ctx, x, y, w, h, r) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}

// wrapLines：按字宽折行（中日文没有空格，逐字量），最多 max 行，超出的末尾加 …
function wrapLines(ctx, text, width, max) {
  const lines = [];
  let line = '';
  for (const ch of String(text || '')) {
    if (ctx.measureText(line + ch).width > width && line) {
      lines.push(line);
      line = ch.trim() ? ch : '';
      if (lines.length === max) break;
    } else line += ch;
  }
  if (lines.length < max && line) lines.push(line);
  else if (lines.length === max && (line || lines.join('').length < [...String(text)].length)) {
    let last = lines[max - 1];
    while (last && ctx.measureText(last + '…').width > width) last = last.slice(0, -1);
    lines[max - 1] = last + '…';
  }
  return lines;
}

function boardGeom(card, W, H) {
  const side = board.size * W;
  return { side, x: card.x * W - side / 2, y: card.y * H - side / 2, cx: card.x * W, cy: card.y * H, px: card.px * W, py: card.py * H };
}

// edgePoint：从卡片中心指向线头的方向，和卡片边框的交点（线从这里出发）
function edgePoint(g) {
  const dx = g.px - g.cx, dy = g.py - g.cy;
  const half = g.side / 2;
  if (Math.abs(dx) <= half && Math.abs(dy) <= half) return null; // 线头在卡片里面：不画线
  const t = half / Math.max(Math.abs(dx), Math.abs(dy));
  return [g.cx + dx * t, g.cy + dy * t];
}

function drawBoard(ctx, W, H, preview) {
  const font = boardFont();
  const color = board.color;
  ctx.clearRect(0, 0, W, H);
  if (board.photo) ctx.drawImage(board.photo, 0, 0, W, H);
  else { ctx.fillStyle = '#eef1f5'; ctx.fillRect(0, 0, W, H); }

  // 线和线头在卡片下面
  const lineW = Math.max(1.5, W * 0.0028);
  const dot = Math.max(4, W * 0.0062);
  board.cards.forEach((card) => {
    const g = boardGeom(card, W, H);
    const from = edgePoint(g);
    if (!from) return;
    ctx.save();
    ctx.strokeStyle = color;
    ctx.lineWidth = lineW;
    ctx.shadowColor = 'rgba(255,255,255,.9)';
    ctx.shadowBlur = lineW * 2;
    ctx.beginPath(); ctx.moveTo(from[0], from[1]); ctx.lineTo(g.px, g.py); ctx.stroke();
    ctx.beginPath(); ctx.arc(g.px, g.py, dot, 0, Math.PI * 2);
    ctx.fillStyle = '#fff'; ctx.fill();
    ctx.lineWidth = lineW * 1.1; ctx.stroke();
    ctx.restore();
  });

  board.cards.forEach((card, i) => {
    const g = boardGeom(card, W, H);
    const r = g.side * 0.17;
    const border = g.side * 0.035;
    // 外发光 + 底色
    ctx.save();
    ctx.shadowColor = color;
    ctx.shadowBlur = g.side * 0.14;
    roundRectPath(ctx, g.x, g.y, g.side, g.side, r);
    ctx.fillStyle = '#fff';
    ctx.fill();
    ctx.restore();
    // 封面（裁成正方形）+ 底部渐变 + 商品名
    ctx.save();
    roundRectPath(ctx, g.x, g.y, g.side, g.side, r);
    ctx.clip();
    const img = boardCover(card);
    if (img) {
      const s = Math.min(img.naturalWidth, img.naturalHeight);
      ctx.drawImage(img, (img.naturalWidth - s) / 2, (img.naturalHeight - s) / 2, s, s, g.x, g.y, g.side, g.side);
    } else {
      ctx.fillStyle = '#f3f4f7'; ctx.fillRect(g.x, g.y, g.side, g.side);
    }
    if (card.caption) {
      const fs = g.side * 0.075;
      ctx.font = `700 ${fs}px ${font}`;
      const lines = wrapLines(ctx, card.caption, g.side * 0.84, 3);
      const textH = lines.length * fs * 1.25;
      const grad = ctx.createLinearGradient(0, g.y + g.side - textH - g.side * 0.28, 0, g.y + g.side);
      grad.addColorStop(0, hexAlpha(color, 0));
      grad.addColorStop(0.45, hexAlpha(color, 0.72));
      grad.addColorStop(1, hexAlpha(color, 0.92));
      ctx.fillStyle = grad;
      ctx.fillRect(g.x, g.y + g.side - textH - g.side * 0.28, g.side, textH + g.side * 0.28);
      ctx.fillStyle = '#fff';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.shadowColor = 'rgba(0,0,0,.35)';
      ctx.shadowBlur = fs * 0.3;
      lines.forEach((line, k) => ctx.fillText(line, g.cx, g.y + g.side - g.side * 0.09 - (lines.length - 1 - k) * fs * 1.25));
    }
    ctx.restore();
    // 边框
    ctx.save();
    roundRectPath(ctx, g.x + border / 2, g.y + border / 2, g.side - border, g.side - border, r - border / 2);
    ctx.strokeStyle = hexAlpha(color, 0.9);
    ctx.lineWidth = border;
    ctx.stroke();
    if (preview && i === board.sel) {
      ctx.setLineDash([6, 5]);
      ctx.strokeStyle = '#1a83d0';
      ctx.lineWidth = 2;
      roundRectPath(ctx, g.x - 5, g.y - 5, g.side + 10, g.side + 10, r + 4);
      ctx.stroke();
    }
    ctx.restore();
    // 部位名：卡片下面，白描边
    if (card.label) {
      const fs = g.side * 0.13;
      ctx.save();
      ctx.font = `600 ${fs}px ${font}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'top';
      ctx.lineJoin = 'round';
      ctx.lineWidth = fs * 0.28;
      ctx.strokeStyle = '#fff';
      ctx.strokeText(card.label, g.cx, g.y + g.side + g.side * 0.05, W);
      ctx.fillStyle = color;
      ctx.fillText(card.label, g.cx, g.y + g.side + g.side * 0.05, W);
      ctx.restore();
    }
  });
}

function hexAlpha(hex, a) {
  const n = parseInt(hex.slice(1), 16);
  return `rgba(${n >> 16 & 255},${n >> 8 & 255},${n & 255},${a})`;
}

// 预览视图：画布铺满中间区域，照片按比例放在里面。view.x / y 是照片左上角在画布里的位置（CSS 像素），
// view.zoom 是相对「整张放得下」的倍数。滚轮 / 双指缩放，拖空白处平移；导出不受影响。
const BOARD_ZOOM_MAX = 8;

function boardFit() {
  const wrap = $('boardStage');
  const aspect = boardAspect();
  const pad = 16;
  const w = Math.max(80, Math.min(wrap.clientWidth - pad * 2, (wrap.clientHeight - pad * 2) / aspect));
  return { x: (wrap.clientWidth - w) / 2, y: (wrap.clientHeight - w * aspect) / 2, w, h: w * aspect };
}

function boardView() {
  const v = board.view;
  if (!v) return { ...boardFit(), zoom: 1 };
  const fit = boardFit();
  return { x: v.x, y: v.y, w: fit.w * v.zoom, h: fit.h * v.zoom, zoom: v.zoom };
}

function resetBoardView() {
  board.view = null;
  drawBoardPreview();
}

// clampBoardView：放大后照片至少留 60 像素在画面里，拖不丢；缩回 1 倍就回到居中
function clampBoardView() {
  const v = board.view;
  if (!v) return;
  if (v.zoom <= 1.001) { board.view = null; return; }
  const wrap = $('boardStage');
  const fit = boardFit();
  const w = fit.w * v.zoom, h = fit.h * v.zoom;
  v.x = Math.min(wrap.clientWidth - 60, Math.max(60 - w, v.x));
  v.y = Math.min(wrap.clientHeight - 60, Math.max(60 - h, v.y));
}

// zoomBoardAt：以画布里 (mx, my) 这一点为中心缩放到 zoom 倍
function zoomBoardAt(mx, my, zoom) {
  const cur = boardView();
  const z = Math.min(BOARD_ZOOM_MAX, Math.max(1, zoom));
  const fit = boardFit();
  const u = (mx - cur.x) / cur.w, t = (my - cur.y) / cur.h;
  board.view = { zoom: z, x: mx - u * fit.w * z, y: my - t * fit.h * z };
  clampBoardView();
  drawBoardPreview();
}

// layoutBoard：画布铺满中间区域（按设备像素比放大，免得发虚）
function layoutBoard() {
  const wrap = $('boardStage');
  const canvas = $('boardCanvas');
  if ($('boardDialog').hidden || !wrap.clientWidth) return;
  const dpr = window.devicePixelRatio || 1;
  canvas.width = Math.round(wrap.clientWidth * dpr);
  canvas.height = Math.round(wrap.clientHeight * dpr);
  $('boardEmpty').hidden = !!board.photo;
  clampBoardView();
  drawBoardPreview();
}

function drawBoardPreview() {
  const canvas = $('boardCanvas');
  if (!canvas.width) return;
  const dpr = window.devicePixelRatio || 1;
  const ctx = canvas.getContext('2d');
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.clearRect(0, 0, canvas.width, canvas.height);
  const v = boardView();
  ctx.setTransform(dpr, 0, 0, dpr, v.x * dpr, v.y * dpr);
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,.2)';
  ctx.shadowBlur = 24 * dpr;
  ctx.shadowOffsetY = 4 * dpr;
  ctx.fillStyle = '#fff';
  ctx.fillRect(0, 0, v.w, v.h);
  ctx.restore();
  drawBoard(ctx, v.w, v.h, true);
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  const zoomBtn = $('boardZoom');
  zoomBtn.hidden = !board.view;
  if (board.view) zoomBtn.textContent = `${Math.round(board.view.zoom * 100)}% · 复位`;
}

// boardBlob：导出用的 PNG（照片原尺寸，最长边不超过 BOARD_MAX_EXPORT）
async function boardBlob() {
  if (!board.photo) throw new Error('先选一张拍照图片');
  let W = board.photo.naturalWidth, H = board.photo.naturalHeight;
  const scale = Math.min(1, BOARD_MAX_EXPORT / Math.max(W, H));
  W = Math.round(W * scale); H = Math.round(H * scale);
  // 等封面都加载完再画
  await Promise.all(board.cards.map((c) => {
    boardCover(c);
    const img = board.covers.get(c.id);
    return img && !img.complete ? new Promise((r) => { img.addEventListener('load', r, { once: true }); img.addEventListener('error', r, { once: true }); }) : null;
  }));
  const canvas = document.createElement('canvas');
  canvas.width = W; canvas.height = H;
  drawBoard(canvas.getContext('2d'), W, H, false);
  return new Promise((resolve, reject) => canvas.toBlob((b) => (b ? resolve(b) : reject(new Error('导出失败'))), 'image/png'));
}

async function exportBoard() {
  try {
    const blob = await boardBlob();
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    const d = new Date();
    a.download = `搭配图-${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}.png`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 10000);
  } catch (error) {
    toast(error.message);
  }
}

// ---------- 保存到素材库 / 我的搭配 ----------

async function loadBoardList() {
  if (isGuestUser()) return;
  try {
    board.saves = (await api('api/boards')).boards;
  } catch (error) {
    board.saves = null;
    $('boardSaves').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
    return;
  }
  renderBoardList();
}

function renderBoardList() {
  const saves = board.saves || [];
  $('boardSaveCount').textContent = saves.length ? `· ${saves.length}` : '';
  $('boardSaves').innerHTML = saves.length ? saves.map((s) => `
    <div class="board-save${s.id === board.savedId ? ' on' : ''}" data-board-open="${s.id}" role="button" tabindex="0" title="打开「${esc(s.name || '未命名')}」">
      <img src="api/boards?id=${s.id}&f=thumb&v=${s.updated}" alt="" loading="lazy">
      <span class="board-save-name">${esc(s.name || '未命名')}</span>
      <small>${formatDate(Math.floor(s.updated / 1000))} · ${s.cards} 个素材</small>
      <button class="board-save-del" type="button" data-board-del="${s.id}" aria-label="删除这个搭配" title="删除这个搭配"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
    </div>`).join('') : '<p class="set-help">还没有保存过搭配。做好后点上面的「保存」。</p>';
}

// boardThumb：列表用的小预览图（宽 480）
function boardThumb() {
  const W = 480, H = Math.round(480 * boardAspect());
  const canvas = document.createElement('canvas');
  canvas.width = W; canvas.height = H;
  drawBoard(canvas.getContext('2d'), W, H, false);
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.85));
}

async function saveBoard(asNew) {
  if (!board.photo) { toast('先选一张拍照图片'); return; }
  const name = $('boardName').value.trim() || board.name || `搭配 ${formatDate(Math.floor(Date.now() / 1000))}`;
  const id = asNew ? '' : board.savedId;
  const form = new FormData();
  form.append('meta', JSON.stringify({ id, name, size: board.size, color: board.color, cards: board.cards }));
  if (!id || board.photoDirty) form.append('photo', board.photoBlob, 'photo');
  // 封面都加载完再画预览图
  await Promise.all(board.cards.map((c) => {
    boardCover(c);
    const img = board.covers.get(c.id);
    return img && !img.complete ? new Promise((r) => { img.addEventListener('load', r, { once: true }); img.addEventListener('error', r, { once: true }); }) : null;
  }));
  const thumb = await boardThumb();
  if (thumb) form.append('thumb', thumb, 'thumb.jpg');
  $('boardSave').disabled = true;
  try {
    const res = await api('api/boards', { method: 'POST', body: form });
    board.savedId = res.id;
    board.name = name;
    board.photoDirty = false;
    $('boardName').value = name;
    saveBoardDraft(true);
    toast(asNew || !id ? `已保存「${name}」` : '已保存');
    loadBoardList();
  } catch (error) {
    toast(error.message);
  } finally {
    $('boardSave').disabled = false;
  }
}

function boardDiscardOK() {
  return !board.dirty || !(board.photo || board.cards.length) || confirm('当前的搭配还有没保存的修改，不要这些修改了吗？');
}

async function openSavedBoard(id) {
  if (id === board.savedId && !board.dirty) return;
  if (!boardDiscardOK()) return;
  try {
    const saved = await api('api/boards?id=' + id);
    const response = await fetch('api/boards?id=' + id + '&f=photo');
    if (!response.ok) throw new Error('照片读不出来');
    const blob = await response.blob();
    board.cards = saved.cards || [];
    board.size = saved.size || 0.2;
    board.color = saved.color || BOARD_COLORS[0];
    board.savedId = saved.id;
    board.name = saved.name || '';
    board.sel = -1;
    $('boardName').value = board.name;
    await setBoardPhoto(blob, true);
    boardPhotoStore(blob);
    board.photoDirty = false;
    saveBoardDraft(true);
    renderBoardSide();
    renderBoardList();
    drawBoardPreview();
  } catch (error) {
    toast(error.message);
  }
}

function newBoard() {
  if (!boardDiscardOK()) return;
  if (board.photo) URL.revokeObjectURL(board.photo.src);
  board.photo = null; board.photoBlob = null; board.view = null; board.cards = []; board.sel = -1;
  board.savedId = ''; board.name = ''; board.photoDirty = true;
  $('boardName').value = '';
  boardPhotoStore(null);
  saveBoardDraft(true);
  renderBoardSide();
  renderBoardList();
  layoutBoard();
}

async function deleteSavedBoard(id) {
  const s = (board.saves || []).find((x) => x.id === id);
  if (!confirm(`删除搭配「${s?.name || '未命名'}」？删除后不能恢复。`)) return;
  try {
    await api('api/boards?id=' + id, { method: 'DELETE' });
    if (board.savedId === id) { board.savedId = ''; board.photoDirty = true; saveBoardDraft(); }
    loadBoardList();
  } catch (error) {
    toast(error.message);
  }
}

// ---------- 拖动 ----------

// boardPoint：指针在照片上的位置（CSS 像素，相对照片左上角）和照片当前显示的大小
function boardPoint(event) {
  const r = $('boardCanvas').getBoundingClientRect();
  const v = boardView();
  return { x: event.clientX - r.left - v.x, y: event.clientY - r.top - v.y, W: v.w, H: v.h };
}

function boardHit(event) {
  const { x, y, W, H } = boardPoint(event);
  const reach = event.pointerType === 'touch' ? 22 : 12;
  for (let i = board.cards.length - 1; i >= 0; i--) {
    const g = boardGeom(board.cards[i], W, H);
    if (Math.hypot(x - g.px, y - g.py) <= reach) return { kind: 'pin', i, dx: g.px - x, dy: g.py - y };
  }
  for (let i = board.cards.length - 1; i >= 0; i--) {
    const g = boardGeom(board.cards[i], W, H);
    if (x >= g.x && x <= g.x + g.side && y >= g.y && y <= g.y + g.side) return { kind: 'card', i, dx: g.cx - x, dy: g.cy - y };
  }
  return null;
}

function bindBoard() {
  $('boardBtn').addEventListener('click', () => { closeSidebar(); openBoard(); });
  document.querySelectorAll('[data-close-board]').forEach((el) => el.addEventListener('click', closeBoard));
  $('boardPhotoBtn').addEventListener('click', () => $('boardPhotoInput').click());
  $('boardPhotoInput').addEventListener('change', (e) => { if (e.target.files[0]) setBoardPhoto(e.target.files[0]); e.target.value = ''; });
  $('boardExport').addEventListener('click', exportBoard);
  $('boardSave').addEventListener('click', () => saveBoard(false));
  $('boardSaveAs').addEventListener('click', () => saveBoard(true));
  $('boardNew').addEventListener('click', newBoard);
  $('boardName').addEventListener('input', (e) => { board.name = e.target.value.trim(); saveBoardDraft(); });
  $('boardSaves').addEventListener('click', (e) => {
    const del = e.target.closest('[data-board-del]');
    if (del) { deleteSavedBoard(del.dataset.boardDel); return; }
    const open = e.target.closest('[data-board-open]');
    if (open) openSavedBoard(open.dataset.boardOpen);
  });
  $('boardSaves').addEventListener('keydown', (e) => {
    const open = e.key === 'Enter' && e.target.closest('[data-board-open]');
    if (open) openSavedBoard(open.dataset.boardOpen);
  });
  $('boardClear').addEventListener('click', () => {
    if (!board.cards.length) return;
    if (!confirm('去掉图上的全部素材卡片？照片保留。')) return;
    board.cards = []; board.sel = -1;
    saveBoardDraft(); renderBoardSide(); drawBoardPreview();
  });
  let timer = 0;
  $('boardQ').addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(boardSearch, 250); });
  $('boardTabs').addEventListener('click', (e) => {
    const tab = e.target.closest('[data-board-tab]')?.dataset.boardTab;
    if (tab && tab !== board.tab) { board.tab = tab; boardSearch(); }
  });
  $('boardTree').addEventListener('click', (e) => {
    const toggle = e.target.closest('[data-board-toggle]');
    if (toggle) {
      const path = toggle.dataset.boardToggle;
      if (board.expanded.has(path)) board.expanded.delete(path); else board.expanded.add(path);
      renderBoardTree();
      return;
    }
    const node = e.target.closest('[data-board-dir]');
    if (!node) return;
    board.dir = node.dataset.boardDir;
    if (board.dir) board.expanded.add(board.dir); // 点分类顺便展开下一层
    renderBoardTree();
    boardSearch();
  });
  $('boardResults').addEventListener('click', (e) => {
    const btn = e.target.closest('[data-board-add]');
    const item = btn && board.results?.[Number(btn.dataset.boardAdd)];
    if (item) addBoardCard(item);
  });
  $('boardSize').addEventListener('input', (e) => { board.size = Number(e.target.value) / 100; drawBoardPreview(); });
  $('boardSize').addEventListener('change', saveBoardDraft);
  $('boardColors').addEventListener('click', (e) => {
    const c = e.target.closest('[data-board-color]')?.dataset.boardColor;
    if (c) { board.color = c; saveBoardDraft(); renderBoardSide(); drawBoardPreview(); }
  });
  $('boardColors').addEventListener('input', (e) => {
    if (e.target.id === 'boardColorPick') { board.color = e.target.value; saveBoardDraft(); drawBoardPreview(); }
  });
  $('boardCards').addEventListener('input', (e) => {
    const t = e.target;
    if (t.dataset.boardLabel !== undefined) board.cards[Number(t.dataset.boardLabel)].label = t.value;
    else if (t.dataset.boardCaption !== undefined) board.cards[Number(t.dataset.boardCaption)].caption = t.value;
    else return;
    saveBoardDraft();
    drawBoardPreview();
  });
  $('boardCards').addEventListener('click', (e) => {
    const rm = e.target.closest('[data-board-remove]');
    if (rm) { removeBoardCard(Number(rm.dataset.boardRemove)); return; }
    const row = e.target.closest('[data-board-row]');
    if (row && Number(row.dataset.boardRow) !== board.sel) {
      board.sel = Number(row.dataset.boardRow);
      document.querySelectorAll('.board-row').forEach((r) => r.classList.toggle('on', Number(r.dataset.boardRow) === board.sel));
      drawBoardPreview();
    }
  });

  const canvas = $('boardCanvas');
  const touches = new Map(); // 正在按着的手指：两指时缩放
  canvas.addEventListener('pointerdown', (e) => {
    touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
    canvas.setPointerCapture(e.pointerId);
    if (touches.size === 2) {
      // 第二根手指按下：改成双指缩放，正在拖的卡片停下
      if (board.drag?.moved) saveBoardDraft();
      const [a, b] = [...touches.values()];
      const r = canvas.getBoundingClientRect();
      board.drag = { kind: 'pinch', dist: Math.hypot(a.x - b.x, a.y - b.y), zoom: boardView().zoom, mx: (a.x + b.x) / 2 - r.left, my: (a.y + b.y) / 2 - r.top };
      return;
    }
    if (touches.size > 2) return;
    e.preventDefault();
    const hit = boardHit(e);
    if (!hit) {
      if (board.sel !== -1) { board.sel = -1; renderBoardSide(); drawBoardPreview(); }
      if (board.view) board.drag = { kind: 'pan', sx: e.clientX, sy: e.clientY, x0: board.view.x, y0: board.view.y };
      return;
    }
    board.drag = hit;
    if (board.sel !== hit.i) {
      board.sel = hit.i;
      renderBoardSide();
      document.querySelector(`.board-row[data-board-row="${hit.i}"]`)?.scrollIntoView({ block: 'nearest' });
    }
    drawBoardPreview();
  });
  canvas.addEventListener('pointermove', (e) => {
    if (touches.has(e.pointerId)) touches.set(e.pointerId, { x: e.clientX, y: e.clientY });
    const d = board.drag;
    if (!d) {
      const hit = e.pointerType === 'mouse' && boardHit(e);
      canvas.style.cursor = hit ? (hit.kind === 'pin' ? 'crosshair' : 'move') : board.view ? 'grab' : '';
      return;
    }
    if (d.kind === 'pinch') {
      if (touches.size < 2) return;
      const [a, b] = [...touches.values()];
      zoomBoardAt(d.mx, d.my, d.zoom * Math.hypot(a.x - b.x, a.y - b.y) / Math.max(1, d.dist));
      return;
    }
    if (d.kind === 'pan') {
      if (!board.view) return;
      board.view.x = d.x0 + e.clientX - d.sx;
      board.view.y = d.y0 + e.clientY - d.sy;
      clampBoardView();
      canvas.style.cursor = 'grabbing';
      drawBoardPreview();
      return;
    }
    const p = boardPoint(e);
    const x = (p.x + d.dx) / p.W, y = (p.y + d.dy) / p.H;
    const card = board.cards[d.i];
    d.moved = true;
    if (d.kind === 'pin') {
      card.px = Math.min(1, Math.max(0, x));
      card.py = Math.min(1, Math.max(0, y));
    } else {
      const hx = board.size / 2, hy = hx * p.W / p.H;
      card.x = Math.min(1 - hx, Math.max(hx, x));
      card.y = Math.min(1 - hy, Math.max(hy, y));
    }
    drawBoardPreview();
  });
  const end = (e) => {
    touches.delete(e.pointerId);
    const d = board.drag;
    if (!d) return;
    if (d.kind === 'pinch') { if (touches.size === 0) board.drag = null; return; }
    if (d.moved) saveBoardDraft(); // 只点一下选中，不算修改
    board.drag = null;
  };
  canvas.addEventListener('pointerup', end);
  canvas.addEventListener('pointercancel', end);
  // 滚轮缩放（以指针所在位置为中心）；触控板双指捏合在浏览器里是带 Ctrl 的滚轮，步子要大些
  canvas.addEventListener('wheel', (e) => {
    if (!board.photo) return;
    e.preventDefault();
    const r = canvas.getBoundingClientRect();
    const step = e.deltaMode === 1 ? e.deltaY * 33 : e.deltaY;
    zoomBoardAt(e.clientX - r.left, e.clientY - r.top, boardView().zoom * Math.exp(-step * (e.ctrlKey ? 0.01 : 0.0015)));
  }, { passive: false });
  canvas.addEventListener('dblclick', (e) => { if (!boardHit(e)) resetBoardView(); });
  $('boardZoom').addEventListener('click', resetBoardView);

  // 把照片直接拖进画布
  const stage = $('boardStage');
  stage.addEventListener('dragover', (e) => { if ([...(e.dataTransfer?.types || [])].includes('Files')) { e.preventDefault(); e.stopPropagation(); } });
  stage.addEventListener('drop', (e) => {
    const file = e.dataTransfer?.files?.[0];
    if (!file) return;
    e.preventDefault();
    e.stopPropagation();
    setBoardPhoto(file);
  });
  new ResizeObserver(layoutBoard).observe(stage);
}
