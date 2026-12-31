'use strict';

// 搭配图：上传一张模型的拍照图，从库里选用到的素材，卡片摆在四周、拉线指到图上对应的位置，导出成 PNG。
// 编辑在浏览器里做：正在改的草稿（卡片位置、文字）存本机 localStorage，照片存本机 IndexedDB；
// 点「保存」才把照片、卡片和预览图存到素材库（boards.go，每个账号一份），「我的搭配」里能再打开。
// 坐标都按画面比例存（x、px 是宽度的比例，y、py 是高度的比例），预览和导出用同一个 drawBoard，只是尺寸不同。

const board = {
  photo: null,      // Image
  photoBlob: null,
  cards: [],        // 主线头用卡片的 px、py、lineHidden，more 保存同一件素材的其他线头
  size: 0.2,        // 卡片边长占画面宽度的比例
  text: 1,          // 文字大小：卡片里的字相对默认的倍数（0.6～1.6）
  color: '#ee8fab',
  theme: 'sweet',   // 风格预设（BOARD_THEMES）
  style: 'glow',     // 跟着预设：glow 卡片摆在照片上 | list 右边带素材清单（保存时一起存，旧版本只认这个）
  qr: '',           // 二维码：'' 不印 | each 每件素材旁边一个（商品页）| one 整张图一个（自己填链接）
  qrOne: { content: 'list', link: '', x: 0.86, y: 0.9, size: 0.16 }, // 整张一个：内容（list 素材清单 | link 自填链接）、中心位置（按照片比例）、边长（照片宽度的比例）
  showId: false,    // 卡片 / 清单上显示 BOOTH 商品号（#1234567），别人能照着搜
  // 署名水印：照片角落 / 底部中间一行小字，标照片来源（比如用了群友拍的图）。text 空 = 不印
  sign: { text: '', pos: 'bc', font: 'kai', deco: 'plain', size: 1, color: '#ffffff', x: null, y: null }, // x、y：拖过之后的中心位置（按照片比例）；没拖过按 pos 放
  qrBg: 'white',    // 二维码背景：white 白底 | glass 半透明 | none 透明
  hover: -1,        // 预览时鼠标指着的素材：其他变暗、这个放大
  fold: { saves: false, themes: false, finder: false }, // 折起来的区块（本机记住）：右栏的「我的搭配」「风格」，左边整栏「添加素材」
  fx: { dim: 0, focus: [], raf: 0 }, // 高亮的过渡：dim 其他素材变暗的程度、focus[i] 第 i 件放大的程度（0–1，逐帧趋近目标）
  anim: 0,          // 正在播放动效（requestAnimationFrame 编号）
  sel: -1,
  tab: 'fav',       // 添加素材：fav 只看收藏 | all 全部
  dir: '',          // 添加素材：左边分类树选中的分类（空 = 全部）
  expanded: new Set(),
  savedId: '',      // 正在编辑的是哪个已保存的搭配（空 = 还没保存过）
  name: '',
  photoDirty: true, // 照片还没传到素材库（新选的照片）
  dirty: false,     // 有没保存的修改
  revision: 0, savePage: 0, listRequest: 0,
  saves: null,      // 我的搭配列表
  drag: null,      // { kind: 'card' | 'pin', i, j（more 里的第几个线头，主线头没有）, dx, dy }
  covers: new WeakMap(), // 卡片 → 编辑预览、链接封面和离线备份
  seq: 0,
};
const BOARD_COLORS = ['#ee8fab', '#8fb4ee', '#b49aea', '#7cc8a8', '#f0b062', '#9aa3ad'];
const BOARD_KEY = 'vrc-board';
const BOARD_FOLD_KEY = 'vrc-board-fold';
const BOARD_MAX_EXPORT = 4096; // 底图导出最长边
const BOARD_VIDEO_LONG_EDGE = 3840;
const BOARD_VIDEO_MAX_PIXELS = 3840 * 2160;
const BOARD_VIDEO_FPS = 30;
const boardExportCovers = new WeakMap();

function openBoard() {
  $('boardDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  if (!board.loaded) {
    board.loaded = true;
    board.draftReady = loadBoardDraft();
  }
  renderBoardSide();
  renderBoardTree();
  board.autoAll = true;
  boardSearch();
  loadBoardList();
  requestAnimationFrame(layoutBoard);
}

// addBoardFromLink：桌面版「改模信息 → 素材清单」选好发来的（?board=ID&board=ID）。放进正在编辑的草稿；当前账号看不到的跳过。
async function addBoardFromLink(ids) {
  history.replaceState(null, '', location.pathname); // 刷新时不再加一遍
  openBoard();
  await board.draftReady; // 等照片恢复：卡片的位置按照片比例算
  const items = await Promise.all(ids.slice(0, 100).map((id) => api('api/item?id=' + encodeURIComponent(id)).then((data) => data.item, () => null)));
  const fresh = items.filter((item) => item && !board.cards.some((c) => c.id === item.id));
  for (const item of fresh) addBoardCard(item);
  const missed = items.filter((item) => !item).length;
  toast(uiText`已放到搭配图 ${fresh.length} 件${missed ? uiText`，${missed} 件打不开` : ''}${items.length - missed > fresh.length ? uiText('，其余已经在图上了') : ''}`);
}

function closeBoard() {
  if (board.drag?.moved) saveBoardDraft();
  $('boardDialog').hidden = true;
  document.body.style.overflow = '';
  board.drag = null;
}

// renderBoardFold：「我的搭配」整块、「风格」的预设按钮按 board.fold 收起 / 展开；收起时标题旁写当前风格名
function renderBoardFold() {
  for (const btn of document.querySelectorAll('[data-board-fold]')) {
    const key = btn.dataset.boardFold;
    const folded = !!board.fold[key];
    btn.setAttribute('aria-expanded', String(!folded));
    $(btn.getAttribute('aria-controls')).hidden = folded;
    btn.closest('.board-sec').classList.toggle('folded', folded);
  }
  $('boardThemeName').textContent = board.fold.themes ? `· ${boardTheme().name}` : '';
  // 左边「添加素材」整栏收起：只留一条竖边，画布变宽（ResizeObserver 会重新排画布）
  const off = !!board.fold.finder;
  $('boardDialog').querySelector('.board-body').classList.toggle('finder-off', off);
  $('boardFinderFold').setAttribute('aria-expanded', String(!off));
  $('boardFinderFold').title = off ? uiText('展开「添加素材」') : uiText('收起「添加素材」，画布变大');
}

// ---------- 草稿 ----------

function confirmBoardLeave(event) {
  event.preventDefault();
  event.returnValue = '';
}

function setBoardDirty(dirty) {
  if (board.dirty === dirty) return;
  board.dirty = dirty;
  if (dirty) window.addEventListener('beforeunload', confirmBoardLeave);
  else window.removeEventListener('beforeunload', confirmBoardLeave);
}

// 滑动、取色和拖拽时先更新未保存状态，结束操作后再写草稿。
function markBoardEdited() {
  board.revision++;
  if (board.dirty) return;
  setBoardDirty(true);
  renderBoardState();
}

// saveBoardDraft：每次改动后记到本机；clean 为真表示刚从素材库打开 / 刚保存，不算修改
function saveBoardDraft(clean) {
  board.revision++;
  setBoardDirty(!clean);
  try {
    localStorage.setItem(board.draftKey || BOARD_KEY, JSON.stringify({ cards: board.cards, size: board.size, text: board.text, color: board.color, style: board.style, theme: board.theme, qr: board.qr, qrOne: board.qrOne, qrBg: board.qrBg, showId: board.showId, sign: board.sign,
      savedId: board.savedId, name: board.name, photoDirty: board.photoDirty, dirty: board.dirty }));
  } catch { /* 本机存不了就算了，不影响编辑 */ }
  renderBoardState();
}

function renderBoardState() {
  const el = $('boardState');
  if (!el) return;
  el.textContent = !board.savedId ? (board.photo || board.cards.length ? uiText('还没保存') : '') : board.dirty ? uiText('有修改未保存') : uiText('已保存');
  el.classList.toggle('warn', !!board.savedId && board.dirty);
  const exportButton = $('boardSaveExport');
  exportButton.textContent = board.savedId && board.dirty ? uiText('更新并导出 PNG') : uiText('保存并导出 PNG');
  exportButton.title = board.savedId ? uiText('保存到当前这套搭配。要保留另一版，可先点「另存为新的」。') : uiText('把编辑稿保存到「我的搭配」，同时下载 PNG');
}

function boardDB() {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open(board.draftKey || BOARD_KEY, 1);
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
  let saved;
  try {
    saved = JSON.parse(localStorage.getItem(BOARD_KEY) || 'null');
  } catch { /* 草稿坏了就从空白开始 */ }
  if (me.streamer && saved) {
    // A hidden draft stays in its original slot; edits in live mode start from a separate slot.
    board.draftKey = BOARD_KEY + '-live-' + me.name;
    if (await boardDraftVisible(saved)) {
      board.draftKey = BOARD_KEY;
    } else {
      try { saved = JSON.parse(localStorage.getItem(board.draftKey) || 'null'); } catch { return; }
      if (saved && !await boardDraftVisible(saved)) return;
    }
  }
  try {
    if (saved && Array.isArray(saved.cards)) {
      board.cards = saved.cards.filter((c) => c && c.id);
      board.size = Number(saved.size) || board.size;
      board.text = boardTextFrom(saved.text);
      board.color = /^#[0-9a-f]{6}$/i.test(saved.color) ? saved.color : board.color;
      board.theme = boardThemeFrom(saved);
      board.style = boardIsList() ? 'list' : 'glow';
      boardQRFrom(saved);
      boardSignFrom(saved.sign);
      board.savedId = /^[0-9a-f]{16}$/.test(saved.savedId || '') ? saved.savedId : '';
      board.name = String(saved.name || '');
      board.photoDirty = saved.photoDirty !== false;
      setBoardDirty(Boolean(saved.dirty));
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
  boardRepairLinks();
}

// boardRepairLinks：草稿 / 保存的搭配里有 0.85.4 存坏的链接（items/[object Object]）就重新补
function boardRepairLinks() {
  if (board.cards.some((c) => c.link !== undefined && boardBadLink(c.link))) boardFillLinks();
}

// ---------- 照片和素材 ----------

async function decodeBoardPhoto(blob) {
  const url = URL.createObjectURL(blob);
  const img = new Image();
  try {
    await new Promise((resolve, reject) => { img.onload = resolve; img.onerror = reject; img.src = url; });
  } catch {
    URL.revokeObjectURL(url);
    throw new Error(uiText('图片读不出来，换一张试试'));
  }
  return img;
}

async function setBoardPhoto(blob, restoring) {
  if (!blob || !/^image\//.test(blob.type || 'image/')) { toast(uiText('请选择图片文件')); return; }
  let img;
  try { img = await decodeBoardPhoto(blob); } catch (error) { if (!restoring) toast(error.message); return; }
  applyBoardPhoto(img, blob);
  if (!restoring) {
    if (!board.name) {
      board.name = (blob.name || '').replace(/\.[^.]+$/, '').trim().slice(0, 60) || suggestedBoardName();
      $('boardName').value = board.name;
    }
    boardPhotoStore(blob);
    board.photoDirty = true;
    saveBoardDraft();
  }
}

function applyBoardPhoto(img, blob) {
  if (board.photo) URL.revokeObjectURL(board.photo.src);
  board.photo = img;
  board.photoBlob = blob;
  board.view = null;
  $('boardEmpty').hidden = true;
  layoutBoard();
}

// 卡片图：库里的素材用封面缩略图；BOOTH 上的商品（库里没有）用经素材库转发的商品图（同源，导出不受限）
function boardCardSrc(card, width) {
  if (card.image) return card.image;
  return card.cover ? thumbURL({ id: card.id }, card.cover, width) : '';
}

function boardLinkedCover(card) {
  if (card.cover) return '';
  let id = '';
  if (card.link) {
    try {
      const url = new URL(card.link);
      if (!['http:', 'https:'].includes(url.protocol) || !/(^|\.)booth\.pm$/i.test(url.hostname) || url.username || url.password) return '';
      id = url.pathname.match(/^\/(?:[a-z-]+\/)?items\/(\d{4,9})\/?$/i)?.[1] || '';
    } catch { return ''; }
  } else {
    id = /^booth:(\d{4,9})$/.exec(card.id)?.[1] || '';
  }
  return id ? 'api/board-image?booth=' + id : '';
}

// 导入旧搭配时用内嵌封面立即编辑，补高清图的请求给保存等操作留出连接。
const boardLinkedCoverQueue = [];
let boardLinkedCoverLoads = 0;
function pumpBoardLinkedCovers() {
  while (boardLinkedCoverLoads < 2 && boardLinkedCoverQueue.length) {
    const load = boardLinkedCoverQueue.shift();
    boardLinkedCoverLoads++;
    load().finally(() => {
      boardLinkedCoverLoads--;
      pumpBoardLinkedCovers();
    });
  }
}

function boardCoverEntry(card) {
  let entry = board.covers.get(card);
  if (entry && entry.link === card.link && entry.image === card.image && entry.cover === card.cover) return entry;
  const linked = boardLinkedCover(card);
  const fallback = boardCardSrc(card, 720);
  entry = { link: card.link, image: card.image, cover: card.cover };
  board.covers.set(card, entry);
  function load(src) {
    if (!src) return null;
    const img = new Image();
    img.onload = () => {
      if (board.covers.get(card) !== entry) return;
      const index = board.cards.indexOf(card);
      if (index < 0) return;
      const row = $('boardCards').querySelector('[data-board-row="' + index + '"]');
      const best = boardCover(card);
      if (row && best) {
        let thumb = row.querySelector('img');
        if (!thumb) {
          thumb = new Image();
          thumb.alt = '';
          row.querySelector('.board-pick-none')?.replaceWith(thumb);
        }
        if (thumb.src !== best.src) thumb.src = best.src;
      }
      drawBoardPreview();
    };
    img.src = src;
    return img;
  }
  entry.fallback = load(fallback);
  if (linked && linked !== fallback) {
    entry.linkedReady = new Promise(resolve => {
      boardLinkedCoverQueue.push(async () => {
        try {
          if (board.covers.get(card) !== entry || !board.cards.includes(card)) return;
          entry.linked = load(linked);
          await entry.linked.decode();
        } catch { /* 远端图片不可用时继续使用已有封面。 */ }
        finally { resolve(); }
      });
      pumpBoardLinkedCovers();
    });
  }
  return entry;
}

function boardCover(card) {
  const { linked, fallback } = boardCoverEntry(card);
  if (linked?.complete && linked.naturalWidth && (!fallback?.naturalWidth ||
    Math.min(linked.naturalWidth, linked.naturalHeight) >= Math.min(fallback.naturalWidth, fallback.naturalHeight))) return linked;
  return fallback?.complete && fallback.naturalWidth ? fallback : null;
}

// 新卡片：左右两列轮流往下排，跳过已经有卡片的位置（拖动过的卡片可能占着）；线先指向画面中间偏同侧的位置
function addBoardCard(item) {
  if (board.cards.some((c) => c.id === item.id)) { toast(uiText('这个素材已经在图上了')); return; }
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
    caption: name, label: '', shop: item.shop || '', shopUrl: item.shopUrl || '', link: boardItemLink(item),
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

// boardQRFrom：从草稿 / 保存的搭配里读二维码设置（0.85.2 的草稿 qr 是 true / false）
function boardQRFrom(saved) {
  board.qr = saved.qr === true ? 'each' : ['each', 'one'].includes(saved.qr) ? saved.qr : '';
  const one = saved.qrOne || {};
  const num = (v, d, lo, hi) => (Number.isFinite(v) && v >= lo && v <= hi ? v : d);
  const link = typeof one.link === 'string' ? one.link : '';
  board.qrOne = { content: one.content === 'link' || (!one.content && link) ? 'link' : 'list', link, x: num(one.x, 0.86, 0, 1), y: num(one.y, 0.9, 0, 1), size: num(one.size, 0.16, 0.05, 0.4) };
  board.qrBg = ['white', 'glass', 'none'].includes(saved.qrBg) ? saved.qrBg : 'white';
  board.showId = !!saved.showId;
}

// 署名水印：字体只用系统自带的（Windows / macOS 都有对应的，手机上没有时退回系统字体）。
// 以前的「手写」只有英文字母是手写体，中文会退回楷体，和「楷体」看起来一样；所以中文另给宋体、仿宋、粗黑、细体，
// 英文手写 / 斜体留给英文名字。样式（deco）：普通、描边、印章、两边横线、竖排。
const BOARD_SIGN_FONTS = {
  kai: { name: uiText('楷体'), family: 'KaiTi, STKaiti, "Kaiti SC", BiauKai, serif', weight: 400 },
  song: { name: uiText('宋体'), family: '"Songti SC", SimSun, "Noto Serif SC", "Source Han Serif SC", "Yu Mincho", serif', weight: 400 },
  fang: { name: uiText('仿宋'), family: 'FangSong, STFangsong, "FangSong_GB2312", "Noto Serif SC", serif', weight: 400 },
  hei: { name: uiText('粗黑'), family: '"Microsoft YaHei", "PingFang SC", "Noto Sans SC", "Yu Gothic", sans-serif', weight: 800 },
  sans: { name: uiText('细体'), family: '"Microsoft YaHei UI Light", "Microsoft YaHei UI", "PingFang SC", "Yu Gothic UI Light", sans-serif', weight: 300, spacing: 0.18 },
  hand: { name: uiText('英文手写'), family: '"Segoe Script", "Ink Free", "Bradley Hand", KaiTi, STKaiti, "Kaiti SC", cursive', weight: 400 },
  serif: { name: uiText('英文斜体'), family: 'Georgia, "Times New Roman", "Noto Serif JP", "Yu Mincho", SimSun, serif', weight: 400, italic: true },
};
const BOARD_SIGN_POS = { bl: uiText('左下'), bc: uiText('下中'), br: uiText('右下') };
const BOARD_SIGN_DECO = { plain: uiText('普通'), outline: uiText('描边'), seal: uiText('印章'), dash: uiText('横线'), vert: uiText('竖排') };
// 署名颜色的调色板（另外可以用取色器选任意颜色）
const BOARD_SIGN_COLORS = ['#ffffff', '#16181d', '#c4262e', '#ee8fab', '#8fb4ee', '#b49aea', '#7cc8a8', '#f0c35a'];
const BOARD_SIGN_SEAL = '#c4262e';
// boardSignLight：颜色够不够亮（亮的配深色阴影 / 描边，暗的配浅色）
function boardSignLight(hex) {
  const n = parseInt(String(hex).slice(1), 16) || 0;
  return (0.299 * (n >> 16 & 255) + 0.587 * (n >> 8 & 255) + 0.114 * (n & 255)) / 255 > 0.55;
}

// boardSignFrom：从草稿 / 保存的搭配里读署名（旧的没有就是不印，样式用默认）
function boardSignFrom(s) {
  s = s && typeof s === 'object' ? s : {};
  const size = Number(s.size);
  board.sign = {
    text: typeof s.text === 'string' ? s.text.slice(0, 60) : '',
    pos: Object.hasOwn(BOARD_SIGN_POS, s.pos) ? s.pos : 'bc',
    font: Object.hasOwn(BOARD_SIGN_FONTS, s.font) ? s.font : 'kai',
    deco: Object.hasOwn(BOARD_SIGN_DECO, s.deco) ? s.deco : 'plain',
    size: size >= 0.5 && size <= 2.5 ? size : 1,
    // 旧的只有白字 / 黑字
    color: /^#[0-9a-f]{6}$/i.test(s.color) ? s.color.toLowerCase() : s.color === 'black' ? '#16181d' : '#ffffff',
    x: Number.isFinite(s.x) && s.x >= 0 && s.x <= 1 ? s.x : null,
    y: Number.isFinite(s.y) && s.y >= 0 && s.y <= 1 ? s.y : null,
  };
}

const boardSignFont = (f, px) => `${f.italic ? 'italic ' : ''}${f.weight} ${px}px ${f.family}`;

// drawBoardSign：在照片上（W×H 范围内）印署名。先按样式算出占多大一块；拖过就放在拖到的位置（不出照片），没拖过按 pos 放到底部；
// 太宽时整体缩小，白边相框时让开白边。画完把占的范围（按照片比例）记在 board.signBox，拖动时用；preview 且选中时画虚线框
function drawBoardSign(ctx, W, H, frame, preview) {
  board.signBox = null;
  const s = board.sign;
  const text = (s.text || '').trim();
  if (!text) return;
  const f = BOARD_SIGN_FONTS[s.font] || BOARD_SIGN_FONTS.kai;
  const chars = [...text];
  let px = Math.max(10, Math.min(W, H * 1.6) * 0.02 * s.size);
  const margin = Math.max(10, Math.min(W, H * 1.6) * 0.018) + frame;
  ctx.save();
  ctx.textBaseline = 'middle';
  const setFont = () => { ctx.font = boardSignFont(f, px); ctx.letterSpacing = f.spacing ? `${px * f.spacing}px` : '0px'; };
  // 各样式的版面：返回 { w, h, draw(x, y) }（x, y 是左上角）
  const layout = () => {
    setFont();
    if (s.deco === 'vert') { // 竖排：一字一行
      const lh = px * 1.12, w = Math.max(...chars.map((c) => ctx.measureText(c).width));
      return { w, h: lh * chars.length, draw: (x, y) => chars.forEach((c, i) => ink(c, x + w / 2, y + lh * (i + 0.5), 'center')) };
    }
    if (s.deco === 'seal') { // 印章：1 字一格，2 字上下，3～4 字两列（从右往左读），更长的排一行
      const cell = px * 1.15, pad = px * 0.32;
      let cols, rows, at;
      if (chars.length <= 1) { cols = 1; rows = 1; at = () => [0, 0]; }
      else if (chars.length === 2) { cols = 1; rows = 2; at = (i) => [0, i]; }
      else if (chars.length <= 4) { cols = 2; rows = 2; at = (i) => [1 - Math.floor(i / 2), i % 2]; }
      else { cols = 0; rows = 1; at = null; }
      const tw = at ? 0 : ctx.measureText(text).width;
      const w = (at ? cols * cell : tw + px * 0.3) + pad * 2, h = rows * cell + pad * 2;
      return { w, h, draw: (x, y) => {
        const light = boardSignLight(s.color), ink2 = light ? 'rgba(20,20,24,.9)' : '#fff';
        ctx.globalAlpha = 0.93;
        ctx.fillStyle = s.color;
        roundRectPath(ctx, x, y, w, h, px * 0.16); ctx.fill();
        ctx.globalAlpha = 1;
        ctx.strokeStyle = ink2; ctx.lineWidth = Math.max(1, px * 0.06);
        roundRectPath(ctx, x + pad * 0.45, y + pad * 0.45, w - pad * 0.9, h - pad * 0.9, px * 0.1); ctx.stroke();
        ctx.fillStyle = ink2;
        if (at) chars.forEach((c, i) => { const [cx, cy] = at(i); ctx.textAlign = 'center'; ctx.fillText(c, x + pad + cell * (cx + 0.5), y + pad + cell * (cy + 0.5)); });
        else { ctx.textAlign = 'center'; ctx.fillText(text, x + w / 2, y + h / 2); }
      } };
    }
    const tw = ctx.measureText(text).width;
    if (s.deco === 'dash') { // 两边横线：—— 洛洛 ——
      const line = px * 1.6, gap = px * 0.5;
      return { w: tw + (line + gap) * 2, h: px * 1.2, draw: (x, y) => {
        const mid = y + px * 0.6;
        ink(text, x + line + gap, mid, 'left');
        ctx.fillStyle = s.color;
        const lw = Math.max(1, px * 0.07);
        ctx.fillRect(x, mid - lw / 2, line, lw);
        ctx.fillRect(x + line + gap * 2 + tw, mid - lw / 2, line, lw);
      } };
    }
    return { w: tw, h: px * 1.2, draw: (x, y) => ink(text, x, y + px * 0.6, 'left') };
  };
  // ink：普通 / 描边的字
  const ink = (str, x, y, align) => {
    ctx.textAlign = align;
    const dark = !boardSignLight(s.color);
    if (s.deco === 'outline') {
      ctx.lineJoin = 'round';
      ctx.lineWidth = Math.max(1.5, px * 0.16);
      ctx.strokeStyle = dark ? 'rgba(255,255,255,.95)' : 'rgba(20,20,24,.85)';
      ctx.strokeText(str, x, y);
    } else {
      ctx.shadowColor = dark ? 'rgba(255,255,255,.75)' : 'rgba(0,0,0,.55)';
      ctx.shadowBlur = px * 0.35;
      ctx.shadowOffsetY = px * 0.04;
    }
    ctx.fillStyle = s.color;
    ctx.fillText(str, x, y);
    ctx.shadowColor = 'transparent';
  };
  let box = layout();
  const maxW = W - margin * 2, maxH = H * 0.6;
  if (box.w > maxW || box.h > maxH) { px *= Math.min(maxW / box.w, maxH / box.h); box = layout(); }
  let x, y;
  if (s.x != null && s.y != null) { // 拖过：以中心放，不出照片
    x = Math.min(W - box.w, Math.max(0, s.x * W - box.w / 2));
    y = Math.min(H - box.h, Math.max(0, s.y * H - box.h / 2));
  } else {
    x = s.pos === 'bl' ? margin : s.pos === 'br' ? W - margin - box.w : (W - box.w) / 2;
    y = H - margin - box.h;
  }
  box.draw(x, y);
  board.signBox = { x: x / W, y: y / H, w: box.w / W, h: box.h / H };
  if (preview && board.signSel) {
    ctx.setLineDash([6, 5]);
    ctx.strokeStyle = 'rgba(47,127,224,.9)';
    ctx.lineWidth = 1.5;
    ctx.strokeRect(x - 4, y - 4, box.w + 8, box.h + 8);
  }
  ctx.restore();
}

// boardSignHit：点在署名上（照片坐标）
function boardSignHit(x, y, W, H) {
  const b = board.signBox;
  if (!b || !(board.sign.text || '').trim()) return null;
  const pad = 6, bx = b.x * W, by = b.y * H, bw = b.w * W, bh = b.h * H;
  if (x < bx - pad || x > bx + bw + pad || y < by - pad || y > by + bh + pad) return null;
  return { kind: 'sign', i: -1, dx: bx + bw / 2 - x, dy: by + bh / 2 - y };
}

// renderBoardSignColors：署名的调色板，当前颜色描一圈；取色器显示当前颜色
function renderBoardSignColors() {
  const c = board.sign.color;
  $('boardSignColors').innerHTML = BOARD_SIGN_COLORS.map((hex) => uiMarkup`<button type="button" class="board-swatch${hex === c ? ' on' : ''}" data-board-sign-color="${hex}" style="background:${hex}" aria-label="署名颜色 ${hex}" aria-pressed="${hex === c}"></button>`).join('') +
    uiMarkup`<input type="color" id="boardSignColorPick" value="${c}" title="选别的颜色" aria-label="署名颜色">`;
}

// renderBoardSignFonts：字体按钮用各自的字体写出署名（没填时写字体名），一眼能比
function renderBoardSignFonts() {
  const sample = [...(board.sign.text || '').trim()].slice(0, 6).join('');
  $('boardSignFont').innerHTML = Object.entries(BOARD_SIGN_FONTS).map(([key, f]) =>
    `<button type="button" data-board-sign-font="${key}" aria-pressed="${key === board.sign.font}" title="${esc(f.name)}"><b style="font:${esc(boardSignFont(f, 17))};${f.spacing ? `letter-spacing:${f.spacing}em` : ''}">${esc(sample || f.name)}</b><small>${esc(f.name)}</small></button>`).join('');
}

// boardBoothId：卡片对应的 BOOTH 商品号（从链接或「booth:」编号里取）
function boardBoothId(card) {
  if (card.id.startsWith('booth:')) return card.id.slice(6);
  const m = /booth\.pm\/(?:[a-z-]+\/)?items\/(\d{4,9})/.exec(card.link || '');
  return m ? m[1] : '';
}

// boardListText：素材清单文字（整张一个二维码扫出来就是这段；也能复制去发帖）。
//   【搭配名】
//   01 前髪｜Lady Half twin
//   https://booth.pm/ja/items/7914719
function boardListText() {
  const lines = [`【${board.name || uiText('使用素材')}】`];
  board.cards.forEach((c, i) => {
    const name = [...String(c.caption || c.title || '')].slice(0, 40).join('');
    lines.push(`${String(i + 1).padStart(2, '0')}${c.label ? ' ' + c.label : ''}｜${name}`);
    if (/^https:\/\//.test(c.link || '')) lines.push(c.link);
  });
  return lines.join('\n');
}

// boardOneQRText：整张一个二维码里放什么（空 = 还没东西可放）
function boardOneQRText() {
  if (board.qrOne.content === 'link') return /^https?:\/\/\S+$/.test(board.qrOne.link) ? board.qrOne.link : '';
  return board.cards.length ? boardListText() : '';
}

// renderBoardQRInfo：整张一个二维码装的是清单时，提示它有多密（格子多了印小会扫不出来）
function renderBoardQRInfo() {
  const el = $('boardQRInfo');
  const text = board.qr === 'one' ? boardOneQRText() : '';
  if (!text || board.qrOne.content !== 'list') { el.hidden = true; return; }
  const ver = qrVersionFor(text);
  el.hidden = false;
  if (!ver) { el.textContent = uiText('清单太长，装不进一个二维码。去掉几件素材，或把素材名改短。'); el.classList.add('warn'); return; }
  const cells = ver * 4 + 17;
  const tight = cells > 60;
  el.classList.toggle('warn', tight);
  el.textContent = uiText`扫码后显示整份清单（${new TextEncoder().encode(text).length} 字节，二维码 ${cells}×${cells} 格）。` +
    (tight ? uiText('格子比较密，建议把二维码调大一些，导出后先用手机扫一下；发到 X 被压缩后可能扫不出。') : '');
}

// boardItemLink：二维码里放的链接：BOOTH 商品页，或确认过的其他商店链接（item.booth 是商品号字符串）
function boardItemLink(item) {
  if (typeof item.booth === 'string' && /^\d{4,9}$/.test(item.booth)) return boothURL(item.booth);
  const url = item.source?.url || '';
  return /^https:\/\//.test(url) ? url : '';
}

// boardFillLinks：以前加的卡片没记链接（0.85.2 之前），打开二维码时按素材编号补上
// （0.85.4 补链接时把详情接口的整个返回当成了素材，存进去的是「items/[object Object]」，这种也重新补）
const boardBadLink = (link) => link === undefined || /\[object|%5Bobject/i.test(link);

async function boardFillLinks() {
  let changed = false;
  for (const card of board.cards) {
    if (!boardBadLink(card.link)) continue;
    if (card.id.startsWith('booth:')) { card.link = boothURL(card.id.slice(6)); changed = true; continue; }
    try {
      const data = await api('api/item?id=' + encodeURIComponent(card.id)); // 返回 { item: 素材, booth: 商品资料, … }
      card.link = boardItemLink(data.item || {});
    } catch { card.link = ''; }
    changed = true;
  }
  if (changed) { saveBoardDraft(); renderBoardSide(); drawBoardPreview(); }
}

// 卡片上的名字：精简标题，去掉开头的商品号（「8597663 【10アバター対応】Solea」→「【10アバター対応】Solea」）
function boardCaption(item) {
  return String(item.name || item.boothName || item.display || item.title || '').replace(/^\d{5,9}[\s_\-]+/, '');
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
    ${src ? `<img src="${esc(src)}" alt="" loading="lazy" decoding="async">` : uiMarkup('<span class="board-pick-none">无图</span>')}
    ${tag ? `<em class="board-pick-tag">${esc(tag)}</em>` : ''}
    <span>${esc(boardCaption(item))}</span>
  </button>`;
}

// 找素材左边的分类树：和主界面的分类一样（同样的样式），点分类只筛搭配图里的搜索结果，不动主界面
function renderBoardTree() {
  const tree = state.tree;
  const roots = tree?.children || [];
  const nodes = [{name:uiText('全部分类'), path:'', count:tree?.count || 0}, ...(roots.length === 1 ? roots[0].children || [] : roots)];
  const iconFor = n => {
    if (!n.path) return '';
    const avatar = avatarByDir(n.path);
    if (avatar) return avatarFace(avatar, 48, 'xs');
    return n.coverId ? `<span class="node-thumb"><img src="${thumbURL({id:n.coverId}, n.cover, 48)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')"></span>` : ICON.folder;
  };
  mountCategoryPicker({list:$('boardDirList'), tools:$('boardDirFold'), nodes,
    chosen:new Set([board.dir || '']), expanded:board.expanded, multiple:false, attr:'data-board-dir', showCounts:true, iconFor,
    onChange:path => { board.dir = path; boardSearch(); }});
}

async function boardSearch() {
  const seq = ++board.seq;
  const q = $('boardQ').value.trim();
  const ref = boardBoothRef(q);
  for (const b of $('boardTabs').children) b.setAttribute('aria-pressed', String(b.dataset.boardTab === board.tab));
  $('boardResults').innerHTML = `<p class="set-help">${ref ? uiText('读取 BOOTH 商品…') : uiText('读取中…')}</p>`;
  try {
    if (ref) {
      // 库里绑着这个商品的素材在前；没有的话用 BOOTH 上的名字和商品图
      const data = await api('api/board-booth?ref=' + encodeURIComponent(ref));
      if (seq !== board.seq) return;
      const results = (data.items || []).map(item => ({ ...item, shop: data.shop || item.shop, shopUrl: data.shopUrl || item.shopUrl }));
      if (data.name) results.push({ id: 'booth:' + data.booth, name: data.name, shop: data.shop || '', shopUrl: data.shopUrl || '', image: data.image || '', booth: data.booth, external: true });
      board.results = results;
      $('boardResults').innerHTML = results.map((item, i) => boardPickHTML(item, i, item.external ? 'BOOTH' : uiText('库里'))).join('')
        || uiMarkup('<p class="set-help">没有找到这个商品</p>');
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
      : uiMarkup`<p class="set-help">${board.tab === 'fav' ? (q ? uiText('收藏里没有找到，切到「全部」试试') : uiText('还没有收藏的素材。在素材卡片或详情里点 ☆ 收藏，或切到「全部」搜索')) : uiText('没有找到素材')}。也可以直接贴 BOOTH 商品链接或商品号。</p>`;
  } catch (error) {
    if (seq === board.seq) $('boardResults').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
  }
}

function renderBoardLineActions() {
  const pins = board.cards.flatMap(boardPins);
  const hidden = pins.filter(pin => pin.lineHidden === true).length;
  $('boardLineActions').hidden = !pins.length;
  $('boardShowAllLines').disabled = !hidden;
  $('boardHideAllLines').disabled = hidden === pins.length;
}

function setBoardLinesVisible(pins, visible) {
  for (const pin of pins) {
    if (visible) delete pin.lineHidden;
    else pin.lineHidden = true;
  }
  saveBoardDraft();
  renderBoardLineActions();
  drawBoardPreview();
}

function setAllBoardLinesVisible(visible) {
  for (const input of $('boardCards').querySelectorAll('[data-board-line]')) input.checked = visible;
  setBoardLinesVisible(board.cards.flatMap(boardPins), visible);
}

function renderBoardSide() {
  $('boardColors').innerHTML = BOARD_COLORS.map((c) => uiMarkup`<button type="button" class="board-swatch${c === board.color ? ' on' : ''}" data-board-color="${c}" style="background:${c}" aria-label="颜色 ${c}"></button>`).join('')
    + uiMarkup`<input type="color" id="boardColorPick" value="${board.color}" aria-label="自选颜色">`;
  $('boardSize').value = Math.round(board.size * 100);
  $('boardText').value = Math.round(board.text * 100);
  renderBoardFold();
  $('boardThemes').innerHTML = Object.entries(BOARD_THEMES).map(([key, t]) => `<button type="button" class="board-theme" data-board-theme="${key}" aria-pressed="${key === board.theme}"><span class="board-theme-chip ${t.card}${t.panel === 'dark' ? ' dark' : ''}${t.layout === 'list' ? ' list' : ''}" style="--c:${t.color}"></span>${t.name}</button>`).join('');
  for (const b of $('boardQRMode').children) b.setAttribute('aria-pressed', String(b.dataset.boardQr === board.qr));
  for (const b of $('boardQRBg').children) b.setAttribute('aria-pressed', String(b.dataset.boardQrbg === board.qrBg));
  $('boardQROne').hidden = board.qr !== 'one';
  $('boardQRBgRow').hidden = !board.qr;
  if (document.activeElement !== $('boardQRLink')) $('boardQRLink').value = board.qrOne.link;
  for (const b of $('boardQRContent').children) b.setAttribute('aria-pressed', String(b.dataset.boardQrc === board.qrOne.content));
  $('boardQRLink').hidden = board.qrOne.content !== 'link';
  $('boardShowId').checked = board.showId;
  if (document.activeElement !== $('boardSignText')) $('boardSignText').value = board.sign.text;
  $('boardSignSize').value = Math.round(board.sign.size * 100);
  renderBoardSignFonts();
  for (const b of $('boardSignDeco').children) b.setAttribute('aria-pressed', String(b.dataset.boardSignDeco === board.sign.deco));
  for (const b of $('boardSignPos').children) b.setAttribute('aria-pressed', String(board.sign.x == null && b.dataset.boardSignPos === board.sign.pos));
  renderBoardSignColors();
  $('boardSignOpts').hidden = !board.sign.text.trim();
  renderBoardQRInfo();
  $('boardQRSize').value = Math.round(board.qrOne.size * 100);
  $('boardQRHint').hidden = board.qrBg !== 'none' || !board.qr;
  $('boardCount').textContent = board.cards.length ? `· ${board.cards.length}` : '';
  renderBoardLineActions();
  $('boardCards').innerHTML = board.cards.length ? board.cards.map((c, i) => {
    const src = boardCover(c)?.src || boardCardSrc(c, 360);
    return uiMarkup`
    <div class="board-row${i === board.sel ? ' on' : ''}" data-board-row="${i}">
      ${src ? `<img src="${esc(src)}" alt="">` : uiMarkup('<span class="board-pick-none">无图</span>')}
      <div class="board-row-fields">
        <input type="text" value="${esc(c.label)}" data-board-label="${i}" placeholder="部位，如 前髪" maxlength="30">
        <input type="text" value="${esc(c.shop || '')}" data-board-shop="${i}" placeholder="店铺" maxlength="60">
        <input class="wide" type="text" value="${esc(c.caption)}" data-board-caption="${i}" placeholder="素材名" maxlength="80">
        <input class="wide" type="url" value="${esc(c.link || '')}" data-board-link="${i}" placeholder="链接（二维码、极简署名用，https://…）" maxlength="300">
        <a class="text-btn" data-board-product ${/^https?:\/\//i.test(c.link || '') ? `href="${esc(c.link)}"` : 'hidden'} target="_blank" rel="noopener noreferrer">打开商品页 ↗</a>
        ${/^https:\/\//i.test(c.shopUrl || '') ? uiMarkup`<a class="text-btn" href="${esc(c.shopUrl)}" target="_blank" rel="noopener noreferrer">打开店铺 ↗</a>` : ''}
        <span class="board-row-pins"><button class="text-btn" type="button" data-board-addpin="${i}" title="同一件素材指向图上好几处（比如左右两只袜子）：多拉一条线">＋ 线头</button>${(c.more || []).length ? uiMarkup` <button class="text-btn" type="button" data-board-delpin="${i}" title="去掉最后加的那条线">－ 线头（${c.more.length + 1} 条）</button>` : ''}</span>
        <div class="board-row-lines wide" role="group" aria-label="连线">
          ${boardPins(c).map((pin, k, pins) => `<label class="board-line-option"><input type="checkbox" data-board-line="${k}"${pin.lineHidden === true ? '' : ' checked'}>${pins.length === 1 ? uiText('显示连线') : uiText`连线 ${k + 1}`}</label>`).join('')}
        </div>
      </div>
      <button class="icon-btn" type="button" data-board-remove="${i}" aria-label="从图上去掉" title="从图上去掉"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
    </div>`;
  }).join('') : uiMarkup('<p class="set-help">还没有素材。在下面搜索，点一下就放到图上；再把卡片和线头拖到对应的位置。</p>');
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

// 编号清单样式：照片右边接一块素材清单，宽度 = 照片高度 × BOARD_PANEL；卡片是小方块，带编号，弧线连到圆圈线头
const BOARD_PANEL = 0.36;

// 风格预设：选一个就整套换掉卡片形状、连线、线头、字体、边框和清单栏，主题色换成它的默认色（之后还能自己改）。
//   layout：free 卡片摆在照片上 | list 照片右边接素材清单
//   card：glow 发光圆角卡 | square 编号小方块 | circle 圆形 | polaroid 拍立得 | tag 标签
//   line：straight 直线 | curve 弧线 | dashed 虚线；lineColor：accent 主题色 | white 白色
//   pin：dot 实心圆点 | ring 空心圆环 | arrow 箭头；font：sans | serif | round；frame：'' | white 照片加白边；panel：light | dark
//   lineColor ink：线和字都用主题色（极简署名：黑字黑线，没有阴影）
const BOARD_THEMES = {
  sweet: { name: uiText('甜美发光'), layout: 'free', card: 'glow', line: 'straight', lineColor: 'accent', pin: 'dot', font: 'sans', frame: '', color: '#ee8fab' },
  magazine: { name: uiText('杂志清单'), layout: 'list', card: 'square', line: 'curve', lineColor: 'white', pin: 'ring', font: 'serif', frame: '', panel: 'light', color: '#b49aea' },
  night: { name: uiText('暗夜清单'), layout: 'list', card: 'square', line: 'curve', lineColor: 'white', pin: 'ring', font: 'serif', frame: '', panel: 'dark', color: '#8fb4ee' },
  journal: { name: uiText('手账拍立得'), layout: 'free', card: 'polaroid', line: 'dashed', lineColor: 'accent', pin: 'dot', font: 'round', frame: 'white', color: '#f0b062' },
  bubble: { name: uiText('圆圆泡泡'), layout: 'free', card: 'circle', line: 'curve', lineColor: 'white', pin: 'dot', font: 'round', frame: '', color: '#8fb4ee' },
  minimal: { name: uiText('极简标签'), layout: 'free', card: 'tag', line: 'straight', lineColor: 'white', pin: 'dot', font: 'sans', frame: '', color: '#1d2129' },
  ticket: { name: uiText('复古票根'), layout: 'free', card: 'ticket', line: 'straight', lineColor: 'accent', pin: 'dot', font: 'serif', frame: '', color: '#c8553d' },
  game: { name: uiText('游戏道具栏'), layout: 'free', card: 'game', line: 'straight', lineColor: 'accent', pin: 'ring', font: 'sans', frame: '', color: '#f0b062', glow: true },
  notify: { name: uiText('手机通知'), layout: 'free', card: 'notify', line: 'curve', lineColor: 'white', pin: 'dot', font: 'sans', frame: '', color: '#7cc8a8' },
  sticky: { name: uiText('便利贴'), layout: 'free', card: 'sticky', line: 'dashed', lineColor: 'accent', pin: 'dot', font: 'round', frame: '', color: '#f5d76e' },
  film: { name: uiText('底部胶片条'), layout: 'film', card: 'none', line: 'straight', lineColor: 'accent', pin: 'num', font: 'sans', frame: '', color: '#ee8fab' },
  neon: { name: uiText('霓虹赛博'), layout: 'free', card: 'neon', line: 'straight', lineColor: 'accent', pin: 'cross', font: 'mono', frame: '', color: '#3ee8ff', glow: true },
  credit: { name: uiText('极简署名'), layout: 'free', card: 'credit', line: 'straight', lineColor: 'ink', pin: 'arrow', font: 'sans', frame: '', color: '#16181d' },
};
// 卡片宽度相对「卡片大小」；底部胶片条不在照片上放卡片
const BOARD_CARD_SCALE = { glow: 1, square: 0.5, circle: 0.62, polaroid: 0.72, tag: 1.15, ticket: 1.3, game: 0.62, notify: 1.35, sticky: 0.7, neon: 0.62, none: 0.5, credit: 1.7 };
const BOARD_STRIP = 0.34; // 底部胶片条高度 = 照片宽度 × 0.34

function boardTheme() {
  return BOARD_THEMES[board.theme] || BOARD_THEMES.sweet;
}

function boardIsList() {
  return boardTheme().layout === 'list';
}

function boardThemeFont(kind) {
  const base = boardFont();
  if (kind === 'serif') return `Georgia, "Times New Roman", "Noto Serif JP", "Yu Mincho", serif`;
  if (kind === 'round') return `"Zen Maru Gothic", "M PLUS Rounded 1c", "Yu Gothic UI", ${base}`;
  if (kind === 'mono') return `"JetBrains Mono", "Cascadia Mono", Consolas, "Noto Sans Mono CJK JP", ${base}`;
  return base;
}

// boardTextFrom：存下来的文字大小（旧的没有，按 1）
function boardTextFrom(v) {
  v = Number(v);
  return v >= 0.6 && v <= 1.6 ? v : 1;
}

// boardScaleFonts：之后在 ctx 上设的字号都乘以 k（各风格的卡片按卡片尺寸算字号，统一在这里放大缩小），返回还原用的函数
function boardScaleFonts(ctx, k) {
  if (k === 1) return () => {};
  const proto = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(ctx), 'font');
  if (!proto) return () => {};
  Object.defineProperty(ctx, 'font', {
    configurable: true,
    get() { return proto.get.call(ctx); },
    set(v) { proto.set.call(ctx, String(v).replace(/(\d+(?:\.\d+)?)px/, (m, n) => `${Number(n) * k}px`)); },
  });
  return () => { delete ctx.font; };
}

// boardThemeFrom：旧草稿 / 保存的搭配只有 style（glow / list），对应到预设
function boardThemeFrom(saved) {
  return Object.hasOwn(BOARD_THEMES, saved.theme) ? saved.theme : saved.style === 'list' ? 'magazine' : 'sweet';
}

function boardPanelW(W, H) {
  return boardIsList() ? Math.round(H * BOARD_PANEL) : 0;
}

// boardStripH：底部胶片条的高度（只有胶片条风格有）
function boardStripH(W) {
  return boardTheme().layout === 'film' ? Math.round(W * BOARD_STRIP) : 0;
}

// boardCanvasSize：照片 W×H 时整张图的大小（加上右边清单 / 下面胶片条）
function boardCanvasSize(W, H) {
  return { w: W + boardPanelW(W, H), h: H + boardStripH(W) };
}

// boardCardSize：卡片在照片上占的宽高（拍立得下面多一截写字，标签是扁的）
function boardCardSize(W) {
  const kind = boardTheme().card;
  const w = board.size * W * BOARD_CARD_SCALE[kind];
  if (kind === 'credit') return { w, h: W * 0.102 * board.text }; // 极简署名：卡片大小只管字能写多宽，高度跟着字号
  const ratio = { polaroid: 1.2, tag: 0.34, ticket: 0.38, game: 1.25, notify: 0.26, sticky: 1.05, credit: 0.3 }[kind] || 1;
  return { w, h: w * ratio };
}

function boardGeom(card, W, H) {
  const { w, h } = boardCardSize(W);
  // 卡片整个留在照片里：换成更宽的风格（票根、通知）时，原来贴边的卡片不会被切掉一半
  const cx = Math.min(W - w / 2, Math.max(w / 2, card.x * W)), cy = Math.min(H - h / 2, Math.max(h / 2, card.y * H));
  return { side: w, w, h, x: cx - w / 2, y: cy - h / 2, cx, cy, px: card.px * W, py: card.py * H };
}

// 一张卡片的全部线头，主线头保存在卡片本身。
function boardPins(card) {
  return [card, ...(card.more || [])];
}

// edgePoint：从卡片中心指向线头的方向，和卡片边框（圆形卡片是圆周）的交点，线从这里出发
function edgePoint(g) {
  const dx = g.px - g.cx, dy = g.py - g.cy;
  if (boardTheme().card === 'circle') {
    const len = Math.hypot(dx, dy), r = g.w / 2;
    return len <= r ? null : [g.cx + dx / len * r, g.cy + dy / len * r];
  }
  const hw = g.w / 2, hh = g.h / 2;
  if (Math.abs(dx) <= hw && Math.abs(dy) <= hh) return null; // 线头在卡片里面：不画线
  const t = Math.min(dx ? hw / Math.abs(dx) : Infinity, dy ? hh / Math.abs(dy) : Infinity);
  return [g.cx + dx * t, g.cy + dy * t];
}

const boardClamp = (v) => Math.min(1, Math.max(0, v));
const easeOut = (p) => 1 - Math.pow(1 - p, 3);
const easeBack = (p) => 1 + 2.7 * Math.pow(p - 1, 3) + 1.7 * Math.pow(p - 1, 2);

// 动效：卡片一张接一张弹出，随后连线从卡片画到线头，线头最后亮起。t 是秒；null = 画完的静态图。
const BOARD_ANIM_STEP = 0.32;
function boardAnimAt(t, i) {
  if (t == null) return { card: 1, line: 1, pin: 1 };
  const s0 = 0.3 + i * BOARD_ANIM_STEP;
  return { card: boardClamp((t - s0) / 0.45), line: boardClamp((t - s0 - 0.3) / 0.5), pin: boardClamp((t - s0 - 0.75) / 0.3) };
}
function boardAnimLength() {
  return 0.3 + board.cards.length * BOARD_ANIM_STEP + 1.1;
}

// 连线的点：编号清单样式是向外弯的弧线（二次贝塞尔），发光卡片样式是直线
function boardLinePoints(from, g, curved) {
  if (!curved) return [from, [g.px, g.py]];
  const dx = g.px - from[0], dy = g.py - from[1];
  const len = Math.hypot(dx, dy) || 1;
  const bend = (g.cx < g.px ? 1 : -1) * 0.22 * len; // 卡片在左边往下弯，在右边往上弯，看起来像从外侧绕进来
  const cx = (from[0] + g.px) / 2 - dy / len * bend, cy = (from[1] + g.py) / 2 + dx / len * bend;
  const pts = [];
  for (let k = 0; k <= 32; k++) {
    const t = k / 32, u = 1 - t;
    pts.push([u * u * from[0] + 2 * u * t * cx + t * t * g.px, u * u * from[1] + 2 * u * t * cy + t * t * g.py]);
  }
  return pts;
}

// strokePartial：只画前 p（0–1）那一段，动效里线是「长」出来的
function strokePartial(ctx, pts, p) {
  if (p <= 0) return;
  const segs = pts.length - 1, upto = p * segs, whole = Math.floor(upto);
  ctx.beginPath();
  ctx.moveTo(pts[0][0], pts[0][1]);
  for (let k = 1; k <= whole && k <= segs; k++) ctx.lineTo(pts[k][0], pts[k][1]);
  if (whole < segs) {
    const f = upto - whole, a = pts[whole], b = pts[whole + 1];
    ctx.lineTo(a[0] + (b[0] - a[0]) * f, a[1] + (b[1] - a[1]) * f);
  }
  ctx.stroke();
}

function drawCover(ctx, card, x, y, side) {
  const img = boardExportCovers.get(ctx)?.get(card) || boardCover(card);
  if (img) {
    const s = Math.min(img.naturalWidth, img.naturalHeight);
    ctx.drawImage(img, (img.naturalWidth - s) / 2, (img.naturalHeight - s) / 2, s, s, x, y, side, side);
  } else {
    ctx.fillStyle = '#f3f4f7'; ctx.fillRect(x, y, side, side);
  }
}

// darken：主题色压暗一些，清单里的小字用（浅粉色直接当字色看不清）
function darken(hex, f) {
  const n = parseInt(hex.slice(1), 16);
  const c = (v) => Math.round(v * (1 - f));
  return `rgb(${c(n >> 16 & 255)},${c(n >> 8 & 255)},${c(n & 255)})`;
}

// drawBoard：W×H 是照片的大小；编号清单样式在 x = W 处接着画清单。preview 时画选中框和鼠标高亮；t 是动效进度（秒）
function drawBoard(ctx, W, H, preview, t = null) {
  const theme = boardTheme();
  const font = boardThemeFont(theme.font);
  const color = board.color;
  const list = theme.layout === 'list', film = theme.layout === 'film';
  // 高亮按过渡中的值画（不是一下子切换）；导出和动效里不高亮
  const fx = preview && t == null ? board.fx : null;
  const dim = fx ? fx.dim : 0;
  const focus = (i) => (fx ? fx.focus[i] || 0 : 0);
  const alphaOf = (i) => 1 - 0.75 * dim * (1 - focus(i));
  const total = boardCanvasSize(W, H);
  ctx.clearRect(0, 0, total.w, total.h);
  if (board.photo) ctx.drawImage(board.photo, 0, 0, W, H);
  else { ctx.fillStyle = '#eef1f5'; ctx.fillRect(0, 0, W, H); }
  if (dim > 0.005) { ctx.fillStyle = `rgba(0,0,0,${0.18 * dim})`; ctx.fillRect(0, 0, W, H); } // 指着某件素材时照片也压暗一点，突出它

  // 线和线头在卡片下面
  const white = theme.lineColor === 'white';
  const lineW = white ? Math.max(1.2, W * 0.002) : Math.max(1.5, W * 0.0028);
  board.cards.forEach((card, i) => {
    const g = boardGeom(card, W, H);
    const a = boardAnimAt(t, i);
    if (film) { // 胶片条：照片上只有编号圆点，没有线和卡片
      if (a.pin > 0 && card.lineHidden !== true) {
        ctx.save();
        ctx.globalAlpha = alphaOf(i);
        drawNumPin(ctx, g.px, g.py, i, Math.max(9, W * 0.02) * easeBack(a.pin) * (1 + 0.25 * focus(i)), color, font, lineW);
        ctx.restore();
      }
      return;
    }
    if (a.line <= 0) return;
    for (const pin of boardPins(card)) {
      if (pin.lineHidden === true) continue;
      const tx = pin.px * W, ty = pin.py * H;
      const gg = { ...g, px: tx, py: ty };
      const from = edgePoint(gg);
      if (!from) continue;
      ctx.save();
      ctx.globalAlpha = alphaOf(i);
      ctx.lineCap = 'round';
      const pts = boardLinePoints(from, gg, theme.line === 'curve');
      if (white) {
        ctx.strokeStyle = 'rgba(255,255,255,.95)';
        ctx.shadowColor = 'rgba(0,0,0,.35)';
      } else {
        ctx.strokeStyle = color;
        ctx.shadowColor = 'rgba(255,255,255,.9)';
      }
      ctx.shadowBlur = theme.lineColor === 'ink' ? 0 : lineW * 2; // 极简署名：干净的细线，不要光晕
      if (theme.glow) { ctx.shadowColor = color; ctx.shadowBlur = lineW * 6; } // 霓虹 / 道具栏：线也发光
      ctx.lineWidth = lineW * (theme.lineColor === 'ink' ? 0.75 : 1) * (1 + 0.8 * focus(i));
      if (theme.line === 'dashed') ctx.setLineDash([lineW * 3.5, lineW * 2.5]);
      strokePartial(ctx, pts, easeOut(a.line));
      ctx.setLineDash([]);
      if (a.pin > 0) {
        const p = easeBack(a.pin) * (1 + 0.25 * focus(i));
        ctx.beginPath();
        if (theme.pin === 'arrow') { // 箭头：沿最后一段线的方向画一个实心三角
          const [ax, ay] = pts[pts.length - 2] || from;
          const ang = Math.atan2(ty - ay, tx - ax), len = Math.max(7, W * 0.014) * p, wid = len * 0.42;
          ctx.moveTo(tx, ty);
          ctx.lineTo(tx - Math.cos(ang) * len - Math.sin(ang) * wid, ty - Math.sin(ang) * len + Math.cos(ang) * wid);
          ctx.lineTo(tx - Math.cos(ang) * len + Math.sin(ang) * wid, ty - Math.sin(ang) * len - Math.cos(ang) * wid);
          ctx.closePath();
          ctx.fillStyle = color; ctx.fill();
        } else if (theme.pin === 'cross') {
          drawCrossPin(ctx, tx, ty, Math.max(7, W * 0.016) * p, lineW);
        } else if (theme.pin === 'ring') {
          ctx.arc(tx, ty, Math.max(5, W * 0.013) * p, 0, Math.PI * 2);
          ctx.fillStyle = 'rgba(255,255,255,.22)'; ctx.fill();
          ctx.lineWidth = lineW * 1.3; ctx.stroke();
        } else {
          ctx.arc(tx, ty, Math.max(4, W * 0.0062) * p, 0, Math.PI * 2);
          ctx.fillStyle = '#fff'; ctx.fill();
          ctx.lineWidth = lineW * 1.1; ctx.stroke();
        }
      }
      ctx.restore();
    }
  });

  // 文字大小：极简署名自己按 board.text 算字号（卡片高度也跟着变），别的风格在这里统一放大缩小
  const unscaleFonts = boardScaleFonts(ctx, theme.card === 'credit' ? 1 : board.text || 1);
  board.cards.forEach((card, i) => {
    const g = boardGeom(card, W, H);
    const a = boardAnimAt(t, i);
    if (film || a.card <= 0) return;
    ctx.save();
    ctx.globalAlpha = alphaOf(i) * boardClamp(a.card * 1.6);
    // 弹出（动效）/ 放大（鼠标指着）：以卡片中心缩放
    const scale = easeBack(a.card) * (1 + focus(i) * (theme.card === 'square' ? 0.15 : 0.06));
    ctx.translate(g.cx, g.cy); ctx.scale(scale, scale); ctx.translate(-g.cx, -g.cy);
    const selected = preview && i === board.sel;
    if (theme.card === 'square') drawListCard(ctx, card, g, i, boardThemeFont('sans'), selected);
    else if (theme.card === 'circle') drawCircleCard(ctx, card, g, font, color, W, selected);
    else if (theme.card === 'polaroid') drawPolaroidCard(ctx, card, g, i, font, color, selected);
    else if (theme.card === 'tag') drawTagCard(ctx, card, g, font, color, selected);
    else if (theme.card === 'ticket') drawTicketCard(ctx, card, g, font, color, selected);
    else if (theme.card === 'game') drawGameCard(ctx, card, g, font, color, selected);
    else if (theme.card === 'notify') drawNotifyCard(ctx, card, g, font, color, selected);
    else if (theme.card === 'sticky') drawStickyCard(ctx, card, g, i, font, color, selected);
    else if (theme.card === 'neon') drawNeonCard(ctx, card, g, font, color, W, selected);
    else if (theme.card === 'credit') drawCreditCard(ctx, card, g, font, color, selected);
    else drawGlowCard(ctx, card, g, font, color, W, selected);
    if (!list && board.qr === 'each' && /^https:\/\//.test(card.link || '')) drawCardQR(ctx, card, g, W);
    ctx.restore();
  });

  if (theme.frame === 'white') { // 照片四周一圈白边（像相纸）
    const fw = Math.max(4, W * 0.022);
    ctx.save();
    ctx.strokeStyle = '#fff';
    ctx.lineWidth = fw;
    ctx.strokeRect(fw / 2, fw / 2, W - fw, H - fw);
    ctx.restore();
  }
  drawBoardSign(ctx, W, H, theme.frame === 'white' ? Math.max(4, W * 0.022) : 0, preview && t == null);
  if (board.qr === 'one') drawOneQR(ctx, W, H, preview, t);
  if (list) drawAssetPanel(ctx, W, H, t, dim, focus);
  if (film) drawFilmStrip(ctx, W, H, t, dim, focus);
  unscaleFonts();
}

function drawGlowCard(ctx, card, g, font, color, W, selected) {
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
  drawCover(ctx, card, g.x, g.y, g.side);
  const boothId = board.showId ? boardBoothId(card) : '';
  if (card.caption || boothId) {
    const fs = g.side * 0.075;
    ctx.font = `700 ${fs}px ${font}`;
    const lines = cardName(card) ? wrapLines(ctx, cardName(card), g.side * 0.84, boothId ? 2 : 3) : [];
    if (boothId) lines.unshift('#' + boothId);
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
  if (selected) {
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
}

// selectBox：预览里选中卡片的虚线框
function selectBox(ctx, x, y, w, h, r) {
  ctx.save();
  ctx.setLineDash([6, 5]);
  ctx.strokeStyle = '#1a83d0';
  ctx.lineWidth = 2;
  roundRectPath(ctx, x - 5, y - 5, w + 10, h + 10, r + 4);
  ctx.stroke();
  ctx.restore();
}

// cardName：卡片上的素材名；打开「显示 BOOTH 号」时，名字开头本来就带着这个号（「8597663 【10アバター…」）的去掉，免得写两遍
function cardName(card) {
  const name = card.caption || card.title || '';
  const id = board.showId ? boardBoothId(card) : '';
  return id && name.startsWith(id) ? name.slice(id.length).replace(/^[\s_\-]+/, '') : name;
}

// cardTitle：卡片上写的名字，打开「显示 BOOTH 号」时前面加 #商品号
function cardTitle(card) {
  const id = board.showId ? boardBoothId(card) : '';
  return [id && '#' + id, cardName(card)].filter(Boolean).join(' ');
}

// 编号圆点（胶片条风格的线头）：主题色实心圆，白边，中间写编号
function drawNumPin(ctx, x, y, i, r, color, font, lineW) {
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,.35)';
  ctx.shadowBlur = r * 0.5;
  ctx.beginPath(); ctx.arc(x, y, r, 0, Math.PI * 2);
  ctx.fillStyle = color; ctx.fill();
  ctx.shadowColor = 'transparent';
  ctx.lineWidth = Math.max(1.5, lineW * 1.2); ctx.strokeStyle = '#fff'; ctx.stroke();
  ctx.fillStyle = '#fff';
  ctx.font = `800 ${r * 1.05}px ${font}`;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  ctx.fillText(String(i + 1), x, y + r * 0.05);
  ctx.restore();
}

// 十字准星（霓虹风格的线头）：圆环 + 四条短线，颜色和发光沿用当前的线
function drawCrossPin(ctx, x, y, r, lineW) {
  ctx.beginPath(); ctx.arc(x, y, r * 0.55, 0, Math.PI * 2);
  ctx.lineWidth = lineW * 1.2; ctx.stroke();
  ctx.beginPath();
  for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1]]) { ctx.moveTo(x + dx * r * 0.75, y + dy * r * 0.75); ctx.lineTo(x + dx * r * 1.3, y + dy * r * 1.3); }
  ctx.stroke();
  ctx.beginPath(); ctx.arc(x, y, Math.max(1.5, r * 0.12), 0, Math.PI * 2);
  ctx.fillStyle = ctx.strokeStyle; ctx.fill();
}

// 复古票根：米色票面，左边封面，中间一条打孔虚线、上下两个半圆缺口，右边写部位（没有部位写「ADMIT ONE」）和名字
function drawTicketCard(ctx, card, g, font, color, selected) {
  const r = g.h * 0.12, stub = g.h, notch = g.h * 0.12;
  ctx.save();
  roundRectPath(ctx, g.x, g.y, g.w, g.h, r);
  ctx.clip();
  // 票面（缺口用奇偶填充挖掉；先裁到票的范围，半圆露在外面的部分不会被画出来）
  ctx.beginPath();
  ctx.rect(g.x, g.y, g.w, g.h);
  ctx.moveTo(g.x + stub + notch, g.y); ctx.arc(g.x + stub, g.y, notch, 0, Math.PI * 2);
  ctx.moveTo(g.x + stub + notch, g.y + g.h); ctx.arc(g.x + stub, g.y + g.h, notch, 0, Math.PI * 2);
  ctx.fillStyle = '#fbf3e4';
  ctx.fill('evenodd');
  const pad = g.h * 0.12;
  drawCover(ctx, card, g.x + pad, g.y + pad, stub - pad * 2);
  ctx.restore();
  // 打孔虚线
  ctx.save();
  ctx.setLineDash([g.h * 0.06, g.h * 0.06]);
  ctx.strokeStyle = hexAlpha(color, 0.7);
  ctx.lineWidth = Math.max(1, g.h * 0.025);
  ctx.beginPath(); ctx.moveTo(g.x + stub, g.y + notch * 1.4); ctx.lineTo(g.x + stub, g.y + g.h - notch * 1.4); ctx.stroke();
  ctx.restore();
  // 右边的字
  const tx = g.x + stub + g.h * 0.16, tw = g.x + g.w - g.h * 0.12 - tx;
  ctx.save();
  ctx.textBaseline = 'top';
  ctx.font = `700 ${g.h * 0.15}px ${font}`;
  if ('letterSpacing' in ctx) ctx.letterSpacing = `${g.h * 0.02}px`;
  ctx.fillStyle = color;
  ctx.fillText(wrapLines(ctx, card.label || 'ADMIT ONE', tw, 1)[0] || '', tx, g.y + g.h * 0.13); // 有部位写部位，没有就写票面字样
  if ('letterSpacing' in ctx) ctx.letterSpacing = '0px';
  ctx.font = `700 ${g.h * 0.19}px ${font}`;
  ctx.fillStyle = '#3a2a22';
  wrapLines(ctx, cardTitle(card), tw, 2).forEach((l, k) => ctx.fillText(l, tx, g.y + g.h * 0.38 + k * g.h * 0.24));
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// 游戏道具栏：深色装备格，边框按主题色发光（像稀有度），左上角部位标签，封面下面写名字
function drawGameCard(ctx, card, g, font, color, selected) {
  const r = g.w * 0.07, pad = g.w * 0.07, img = g.w - pad * 2;
  ctx.save();
  ctx.shadowColor = color;
  ctx.shadowBlur = g.w * 0.16;
  roundRectPath(ctx, g.x, g.y, g.w, g.h, r);
  ctx.fillStyle = '#171922'; ctx.fill();
  ctx.restore();
  ctx.save();
  roundRectPath(ctx, g.x + pad, g.y + pad, img, img, r * 0.6);
  ctx.clip();
  drawCover(ctx, card, g.x + pad, g.y + pad, img);
  const grad = ctx.createLinearGradient(0, g.y + pad + img * 0.55, 0, g.y + pad + img);
  grad.addColorStop(0, hexAlpha(color, 0)); grad.addColorStop(1, hexAlpha(color, 0.55));
  ctx.fillStyle = grad; ctx.fillRect(g.x + pad, g.y + pad, img, img);
  ctx.restore();
  ctx.save();
  roundRectPath(ctx, g.x + 1, g.y + 1, g.w - 2, g.h - 2, r);
  ctx.strokeStyle = color; ctx.lineWidth = Math.max(1.5, g.w * 0.025); ctx.stroke();
  if (card.label) { // 部位标签
    ctx.font = `800 ${g.w * 0.1}px ${font}`;
    const lw = Math.min(img * 0.9, ctx.measureText(card.label).width + g.w * 0.08);
    roundRectPath(ctx, g.x + pad * 0.6, g.y + pad * 0.6, lw, g.w * 0.15, g.w * 0.03);
    ctx.fillStyle = color; ctx.fill();
    ctx.fillStyle = '#171922'; ctx.textBaseline = 'middle';
    ctx.fillText(card.label, g.x + pad * 0.6 + g.w * 0.04, g.y + pad * 0.6 + g.w * 0.075, lw - g.w * 0.06);
  }
  ctx.textBaseline = 'top';
  ctx.font = `700 ${g.w * 0.085}px ${font}`;
  ctx.fillStyle = '#f2f3f7';
  wrapLines(ctx, cardTitle(card), g.w - pad * 2, 2).forEach((l, k) => ctx.fillText(l, g.x + pad, g.y + pad * 1.4 + img + k * g.w * 0.105));
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// 手机通知：圆角半透明通知条，左边封面当 App 图标，第一行「部位 · 现在」，第二行素材名
function drawNotifyCard(ctx, card, g, font, color, selected) {
  const r = g.h * 0.28, pad = g.h * 0.17, icon = g.h - pad * 2;
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,.28)';
  ctx.shadowBlur = g.h * 0.35;
  ctx.shadowOffsetY = g.h * 0.06;
  roundRectPath(ctx, g.x, g.y, g.w, g.h, r);
  ctx.fillStyle = 'rgba(248,248,250,.86)'; ctx.fill();
  ctx.restore();
  ctx.save();
  roundRectPath(ctx, g.x + pad, g.y + pad, icon, icon, icon * 0.24);
  ctx.clip();
  drawCover(ctx, card, g.x + pad, g.y + pad, icon);
  ctx.restore();
  const tx = g.x + pad * 2 + icon, tw = g.x + g.w - pad - tx;
  ctx.save();
  ctx.textBaseline = 'middle';
  ctx.font = `500 ${g.h * 0.17}px ${font}`;
  ctx.fillStyle = '#8a8f98';
  const now = uiText('现在');
  const nowW = ctx.measureText(now).width;
  ctx.fillText(now, g.x + g.w - pad - nowW, g.y + g.h * 0.33);
  ctx.font = `700 ${g.h * 0.19}px ${font}`;
  ctx.fillStyle = darken(color, 0.35);
  ctx.fillText(wrapLines(ctx, card.label || uiText('使用素材'), tw - nowW - pad * 0.5, 1)[0] || '', tx, g.y + g.h * 0.33);
  ctx.font = `500 ${g.h * 0.19}px ${font}`;
  ctx.fillStyle = '#1d2129';
  ctx.fillText(wrapLines(ctx, cardTitle(card), tw, 1)[0] || '', tx, g.y + g.h * 0.67);
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// 便利贴：主题色便利贴，微微歪，顶上图钉，右下角折起，上面贴着小封面，下面写部位和名字
function drawStickyCard(ctx, card, g, i, font, color, selected) {
  const tilt = (i % 2 ? 1 : -1) * 0.04, fold = g.w * 0.14;
  ctx.save();
  ctx.translate(g.cx, g.cy); ctx.rotate(tilt); ctx.translate(-g.cx, -g.cy);
  ctx.shadowColor = 'rgba(0,0,0,.28)';
  ctx.shadowBlur = g.w * 0.08;
  ctx.shadowOffsetY = g.w * 0.03;
  ctx.beginPath();
  ctx.moveTo(g.x, g.y); ctx.lineTo(g.x + g.w, g.y); ctx.lineTo(g.x + g.w, g.y + g.h - fold);
  ctx.lineTo(g.x + g.w - fold, g.y + g.h); ctx.lineTo(g.x, g.y + g.h); ctx.closePath();
  ctx.fillStyle = color; ctx.fill();
  ctx.shadowColor = 'transparent';
  ctx.beginPath(); // 折角
  ctx.moveTo(g.x + g.w, g.y + g.h - fold); ctx.lineTo(g.x + g.w - fold, g.y + g.h - fold); ctx.lineTo(g.x + g.w - fold, g.y + g.h); ctx.closePath();
  ctx.fillStyle = darken(color, 0.18); ctx.fill();
  const img = g.w * 0.56;
  ctx.fillStyle = '#fff';
  ctx.fillRect(g.cx - img / 2 - g.w * 0.025, g.y + g.w * 0.13 - g.w * 0.025, img + g.w * 0.05, img + g.w * 0.05);
  drawCover(ctx, card, g.cx - img / 2, g.y + g.w * 0.13, img);
  // 图钉
  ctx.beginPath(); ctx.arc(g.cx, g.y + g.w * 0.07, g.w * 0.045, 0, Math.PI * 2);
  ctx.fillStyle = darken(color, 0.5); ctx.fill();
  ctx.beginPath(); ctx.arc(g.cx - g.w * 0.013, g.y + g.w * 0.06, g.w * 0.014, 0, Math.PI * 2);
  ctx.fillStyle = 'rgba(255,255,255,.7)'; ctx.fill();
  const ty = g.y + g.w * 0.13 + img + g.w * 0.07, tw = g.w * 0.84;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'top';
  let y = ty;
  if (card.label) {
    ctx.font = `700 ${g.w * 0.095}px ${font}`;
    ctx.fillStyle = darken(color, 0.6);
    ctx.fillText(card.label, g.cx, y, tw);
    y += g.w * 0.12;
  }
  ctx.font = `500 ${g.w * 0.075}px ${font}`;
  ctx.fillStyle = '#3b3326';
  wrapLines(ctx, cardTitle(card), tw, card.label ? 1 : 2).forEach((l, k) => ctx.fillText(l, g.cx, y + k * g.w * 0.095));
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, 2);
}

// 霓虹赛博：深色半透明框，霓虹发光边和四角的折角线，封面在里面；下面用等宽字写 [部位] 和名字
function drawNeonCard(ctx, card, g, font, color, W, selected) {
  const r = g.w * 0.06, pad = g.w * 0.06;
  ctx.save();
  roundRectPath(ctx, g.x, g.y, g.w, g.h, r);
  ctx.fillStyle = 'rgba(8,10,22,.72)'; ctx.fill();
  ctx.restore();
  ctx.save();
  roundRectPath(ctx, g.x + pad, g.y + pad, g.w - pad * 2, g.h - pad * 2, r * 0.5);
  ctx.clip();
  drawCover(ctx, card, g.x + pad, g.y + pad, g.w - pad * 2);
  ctx.restore();
  ctx.save();
  ctx.strokeStyle = color;
  ctx.shadowColor = color;
  ctx.shadowBlur = g.w * 0.12;
  ctx.lineWidth = Math.max(1.5, g.w * 0.02);
  for (let k = 0; k < 2; k++) { roundRectPath(ctx, g.x, g.y, g.w, g.h, r); ctx.stroke(); } // 描两遍，光更亮
  const c = g.w * 0.16, o = g.w * 0.06; // 四角折角线
  ctx.beginPath();
  for (const [x, y, sx, sy] of [[g.x, g.y, 1, 1], [g.x + g.w, g.y, -1, 1], [g.x, g.y + g.h, 1, -1], [g.x + g.w, g.y + g.h, -1, -1]]) {
    ctx.moveTo(x - sx * o, y - sy * o + sy * c); ctx.lineTo(x - sx * o, y - sy * o); ctx.lineTo(x - sx * o + sx * c, y - sy * o);
  }
  ctx.stroke();
  ctx.shadowBlur = g.w * 0.06;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'top';
  let y = g.y + g.h + g.w * 0.12;
  if (card.label) {
    ctx.font = `700 ${g.w * 0.11}px ${font}`;
    ctx.fillStyle = color;
    ctx.fillText(`[ ${card.label.toUpperCase()} ]`, g.cx, y, W);
    y += g.w * 0.14;
  }
  ctx.font = `500 ${g.w * 0.08}px ${font}`;
  ctx.fillStyle = '#e8fbff';
  wrapLines(ctx, cardTitle(card), g.w * 1.6, 2).forEach((l, k) => ctx.fillText(l, g.cx, y + k * g.w * 0.1));
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// boardFilmCells：胶片条里每格的位置（整张图坐标）
function boardFilmCells(W, H) {
  const S = boardStripH(W), n = board.cards.length;
  const pad = W * 0.04, cols = Math.max(n, 4);
  const cw = (W - pad * 2) / cols;
  const thumb = Math.min(cw * 0.84, S * 0.5);
  const x0 = pad + (W - pad * 2 - cw * n) / 2; // 不满 4 格时居中
  return board.cards.map((_, i) => ({ x: x0 + i * cw, y: H, w: cw, h: S, thumb, tx: x0 + i * cw + (cw - thumb) / 2, ty: H + S * 0.14 }));
}

// 底部胶片条：深色胶片，上下两排齿孔，一格一件素材：带编号的封面，下面部位和名字
function drawFilmStrip(ctx, W, H, t, dim, focus) {
  const S = boardStripH(W);
  const font = boardThemeFont(boardTheme().font);
  ctx.save();
  ctx.fillStyle = '#121318';
  ctx.fillRect(0, H, W, S);
  ctx.fillStyle = 'rgba(255,255,255,.75)';
  const hole = S * 0.045;
  for (let x = hole; x < W; x += hole * 3) {
    roundRectPath(ctx, x, H + hole * 0.8, hole * 1.4, hole, hole * 0.25); ctx.fill();
    roundRectPath(ctx, x, H + S - hole * 1.8, hole * 1.4, hole, hole * 0.25); ctx.fill();
  }
  boardFilmCells(W, H).forEach((c, i) => {
    const a = boardAnimAt(t, i);
    if (a.card <= 0) return;
    const card = board.cards[i];
    const f = focus(i);
    ctx.save();
    ctx.globalAlpha = boardClamp(a.card * 1.5) * (1 - 0.7 * dim * (1 - f));
    const s = easeBack(a.card) * (1 + 0.08 * f);
    const cx = c.tx + c.thumb / 2, cy = c.ty + c.thumb / 2;
    ctx.translate(cx, cy); ctx.scale(s, s); ctx.translate(-cx, -cy);
    ctx.save();
    roundRectPath(ctx, c.tx, c.ty, c.thumb, c.thumb, c.thumb * 0.06);
    ctx.clip();
    drawCover(ctx, card, c.tx, c.ty, c.thumb);
    ctx.restore();
    if (f > 0.01) {
      ctx.save(); ctx.globalAlpha *= f;
      roundRectPath(ctx, c.tx - 2, c.ty - 2, c.thumb + 4, c.thumb + 4, c.thumb * 0.07);
      ctx.strokeStyle = board.color; ctx.lineWidth = 3; ctx.stroke(); ctx.restore();
    }
    drawNumPin(ctx, c.tx + c.thumb * 0.08, c.ty + c.thumb * 0.08, i, c.thumb * 0.13, board.color, font, 1.5);
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    let y = c.ty + c.thumb + S * 0.04;
    if (card.label) {
      ctx.font = `700 ${S * 0.065}px ${font}`;
      ctx.fillStyle = board.color;
      ctx.fillText(card.label, c.x + c.w / 2, y, c.w * 0.92);
      y += S * 0.08;
    }
    ctx.font = `500 ${S * 0.055}px ${font}`;
    ctx.fillStyle = '#e9eaee';
    wrapLines(ctx, cardTitle(card), c.w * 0.92, card.label ? 1 : 2).forEach((l, k) => ctx.fillText(l, c.x + c.w / 2, y + k * S * 0.07));
    ctx.restore();
  });
  ctx.restore();
}

// 圆圆泡泡：圆形封面，外面一圈主题色环 + 白环，下面写部位和名字
function drawCircleCard(ctx, card, g, font, color, W, selected) {
  const r = g.w / 2;
  ctx.save();
  ctx.shadowColor = hexAlpha(color, 0.8);
  ctx.shadowBlur = r * 0.35;
  ctx.beginPath(); ctx.arc(g.cx, g.cy, r, 0, Math.PI * 2);
  ctx.fillStyle = color; ctx.fill();
  ctx.restore();
  ctx.beginPath(); ctx.arc(g.cx, g.cy, r * 0.93, 0, Math.PI * 2);
  ctx.fillStyle = '#fff'; ctx.fill();
  ctx.save();
  ctx.beginPath(); ctx.arc(g.cx, g.cy, r * 0.86, 0, Math.PI * 2);
  ctx.clip();
  drawCover(ctx, card, g.cx - r * 0.86, g.cy - r * 0.86, r * 1.72);
  ctx.restore();
  ctx.save();
  ctx.textAlign = 'center';
  ctx.textBaseline = 'top';
  ctx.lineJoin = 'round';
  let y = g.y + g.h + r * 0.12;
  if (card.label) {
    const fs = r * 0.3;
    ctx.font = `700 ${fs}px ${font}`;
    ctx.lineWidth = fs * 0.3; ctx.strokeStyle = '#fff';
    ctx.strokeText(card.label, g.cx, y, W); ctx.fillStyle = darken(color, 0.25); ctx.fillText(card.label, g.cx, y, W);
    y += fs * 1.25;
  }
  const fs = r * 0.19;
  ctx.font = `600 ${fs}px ${font}`;
  ctx.lineWidth = fs * 0.35; ctx.strokeStyle = 'rgba(255,255,255,.95)'; ctx.fillStyle = '#2b2f36';
  wrapLines(ctx, cardTitle(card), r * 2.6, 2).forEach((line, k) => { ctx.strokeText(line, g.cx, y + k * fs * 1.25); ctx.fillText(line, g.cx, y + k * fs * 1.25); });
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// 手账拍立得：白边相纸，微微歪一点，顶上贴一截半透明胶带，下面白边写部位和名字
function drawPolaroidCard(ctx, card, g, i, font, color, selected) {
  const tilt = (i % 2 ? 1 : -1) * 0.05;
  const pad = g.w * 0.07, img = g.w - pad * 2;
  ctx.save();
  ctx.translate(g.cx, g.cy); ctx.rotate(tilt); ctx.translate(-g.cx, -g.cy);
  ctx.shadowColor = 'rgba(0,0,0,.3)';
  ctx.shadowBlur = g.w * 0.08;
  ctx.shadowOffsetY = g.w * 0.025;
  ctx.fillStyle = '#fffdf8';
  ctx.fillRect(g.x, g.y, g.w, g.h);
  ctx.shadowColor = 'transparent';
  drawCover(ctx, card, g.x + pad, g.y + pad, img);
  // 胶带
  ctx.save();
  ctx.translate(g.cx, g.y + pad * 0.2); ctx.rotate(-tilt * 2);
  ctx.fillStyle = hexAlpha(color, 0.55);
  ctx.fillRect(-g.w * 0.18, -g.w * 0.05, g.w * 0.36, g.w * 0.1);
  ctx.restore();
  // 下面的白边写字
  const areaY = g.y + pad + img, areaH = g.h - pad - img;
  ctx.textAlign = 'center';
  ctx.textBaseline = 'middle';
  const lines = [];
  const fs = Math.min(areaH * 0.3, g.w * 0.085);
  ctx.font = `600 ${fs}px ${font}`;
  if (card.label) lines.push({ text: card.label, color: darken(color, 0.3), bold: true });
  wrapLines(ctx, cardTitle(card), g.w - pad * 2, card.label ? 1 : 2).forEach((l) => lines.push({ text: l, color: '#3b3f46' }));
  lines.forEach((l, k) => {
    ctx.font = `${l.bold ? 700 : 500} ${fs}px ${font}`;
    ctx.fillStyle = l.color;
    ctx.fillText(l.text, g.cx, areaY + areaH / 2 + (k - (lines.length - 1) / 2) * fs * 1.3, g.w - pad * 2);
  });
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, 2);
}

// 极简标签：白色半透明小标签，左边一个小圆缩略图，右边两行：部位（粗）、名字（细）
function drawTagCard(ctx, card, g, font, color, selected) {
  const r = g.h * 0.32;
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,.25)';
  ctx.shadowBlur = g.h * 0.3;
  roundRectPath(ctx, g.x, g.y, g.w, g.h, r);
  ctx.fillStyle = 'rgba(255,255,255,.93)';
  ctx.fill();
  ctx.restore();
  const pad = g.h * 0.14, th = g.h - pad * 2;
  ctx.save();
  ctx.beginPath(); ctx.arc(g.x + pad + th / 2, g.cy, th / 2, 0, Math.PI * 2); ctx.clip();
  drawCover(ctx, card, g.x + pad, g.y + pad, th);
  ctx.restore();
  const tx = g.x + pad * 2 + th, tw = g.x + g.w - pad * 1.5 - tx;
  ctx.save();
  ctx.textBaseline = 'middle';
  const title = cardTitle(card);
  if (card.label) {
    ctx.font = `700 ${g.h * 0.27}px ${font}`;
    ctx.fillStyle = color === '#1d2129' ? '#1d2129' : darken(color, 0.3);
    ctx.fillText(wrapLines(ctx, card.label, tw, 1)[0] || '', tx, g.y + g.h * 0.34);
    ctx.font = `500 ${g.h * 0.2}px ${font}`;
    ctx.fillStyle = '#5b6370';
    ctx.fillText(wrapLines(ctx, title, tw, 1)[0] || '', tx, g.y + g.h * 0.68);
  } else {
    ctx.font = `600 ${g.h * 0.22}px ${font}`;
    ctx.fillStyle = '#1d2129';
    wrapLines(ctx, title, tw, 2).forEach((l, k, all) => ctx.fillText(l, tx, g.cy + (k - (all.length - 1) / 2) * g.h * 0.28));
  }
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, r);
}

// 极简署名：没有底框，只有字。部位（粗，如「Body:」）、店铺（小）、素材名（大）、链接（小），左对齐；
// 字外面描一圈和字反色的细边，放在深色照片上也看得清
function drawCreditCard(ctx, card, g, font, color, selected) {
  const n = parseInt(color.slice(1), 16), lum = (0.299 * (n >> 16 & 255) + 0.587 * (n >> 8 & 255) + 0.114 * (n & 255)) / 255;
  const halo = lum < 0.55 ? 'rgba(255,255,255,.85)' : 'rgba(0,0,0,.6)';
  const unit = g.h / 4.6;
  const link = /^https:\/\//.test(card.link || '') ? card.link.replace(/\/(ja|en|ko|zh-cn|zh-tw)\/items\//, '/items/') : '';
  const rows = [];
  if (card.label) rows.push({ text: card.label, size: unit * 1.15, weight: 800 });
  if (card.shop) rows.push({ text: card.shop, size: unit * 0.82, weight: 500 });
  rows.push({ text: cardTitle(card), size: unit * (card.label ? 1.25 : 1.4), weight: 500 });
  if (link) rows.push({ text: link, size: unit * 0.7, weight: 500 });
  const total = rows.reduce((s, r) => s + r.size * 1.28, 0);
  let y = g.cy - total / 2;
  ctx.save();
  ctx.textBaseline = 'top';
  ctx.lineJoin = 'round';
  for (const r of rows) {
    ctx.font = `${r.weight} ${r.size}px ${font}`;
    const line = wrapLines(ctx, r.text, g.w, 1)[0] || '';
    ctx.lineWidth = Math.max(2, r.size * 0.22);
    ctx.strokeStyle = halo;
    ctx.strokeText(line, g.x, y);
    ctx.fillStyle = color;
    ctx.fillText(line, g.x, y);
    y += r.size * 1.28;
  }
  ctx.restore();
  if (selected) selectBox(ctx, g.x, g.y, g.w, g.h, 4);
}

function boardOneQRRect(W, H) {
  const side = board.qrOne.size * W;
  return { side, x: board.qrOne.x * W - side / 2, y: board.qrOne.y * H - side / 2 };
}

function drawOneQR(ctx, W, H, preview, t) {
  const r = boardOneQRRect(W, H);
  const text = boardOneQRText();
  ctx.save();
  if (t != null) ctx.globalAlpha = boardClamp((t - (boardAnimLength() - 1.1)) / 0.4);
  const ok = !!text && drawQR(ctx, text, r.x, r.y, r.side, board.qrBg);
  if (preview && (!ok || board.qrSel)) {
    ctx.setLineDash([6, 5]);
    ctx.strokeStyle = '#1a83d0';
    ctx.lineWidth = 2;
    ctx.strokeRect(r.x - 4, r.y - 4, r.side + 8, r.side + 8);
    if (!ok) {
      ctx.fillStyle = 'rgba(255,255,255,.85)';
      ctx.fillRect(r.x, r.y, r.side, r.side);
      ctx.fillStyle = '#1a83d0';
      ctx.font = `600 ${Math.max(11, r.side * 0.1)}px ${boardFont()}`;
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText(board.qrOne.content === 'link' ? uiText('填二维码链接') : !board.cards.length ? uiText('还没有素材') : uiText('清单太长'), r.x + r.side / 2, r.y + r.side / 2, r.side * 0.9);
    }
  }
  ctx.restore();
}

function drawCardQR(ctx, card, g, W) {
  const q = boardTheme().card === 'tag' ? g.h * 1.3 : g.w * 0.42, gap = g.w * 0.06;
  // 先放在朝画面中间那一侧（卡片一般贴着边，外侧没地方），放不下再放另一侧
  const inward = g.cx < W / 2 ? g.x + g.w + gap : g.x - gap - q;
  const outward = g.cx < W / 2 ? g.x - gap - q : g.x + g.w + gap;
  const x = inward >= 0 && inward + q <= W ? inward : outward;
  if (board.qrBg === 'white') {
    ctx.save();
    ctx.shadowColor = 'rgba(0,0,0,.25)';
    ctx.shadowBlur = q * 0.12;
    ctx.fillStyle = '#fff';
    ctx.fillRect(x, g.y + g.h - q, q, q);
    ctx.restore();
  }
  drawQR(ctx, card.link, x, g.y + g.h - q, q, board.qrBg);
}

function drawListCard(ctx, card, g, i, font, selected) {
  const r = g.side * 0.06;
  const border = Math.max(1.5, g.side * 0.035);
  ctx.save();
  ctx.shadowColor = 'rgba(0,0,0,.35)';
  ctx.shadowBlur = g.side * 0.12;
  ctx.shadowOffsetY = g.side * 0.03;
  roundRectPath(ctx, g.x, g.y, g.side, g.side, r);
  ctx.fillStyle = '#fff';
  ctx.fill();
  ctx.restore();
  ctx.save();
  roundRectPath(ctx, g.x + border, g.y + border, g.side - border * 2, g.side - border * 2, Math.max(1, r - border));
  ctx.clip();
  drawCover(ctx, card, g.x + border, g.y + border, g.side - border * 2);
  ctx.restore();
  // 编号：卡片左上角外面
  ctx.save();
  const fs = g.side * 0.2;
  ctx.font = `700 ${fs}px ${font}`;
  ctx.textBaseline = 'bottom';
  ctx.fillStyle = '#fff';
  ctx.shadowColor = 'rgba(0,0,0,.55)';
  ctx.shadowBlur = fs * 0.35;
  ctx.fillText(String(i + 1).padStart(2, '0'), g.x, g.y - fs * 0.15);
  ctx.restore();
  if (selected) {
    ctx.save();
    ctx.setLineDash([6, 5]);
    ctx.strokeStyle = '#1a83d0';
    ctx.lineWidth = 2;
    roundRectPath(ctx, g.x - 5, g.y - 5, g.side + 10, g.side + 10, r + 4);
    ctx.stroke();
    ctx.restore();
  }
}

// boardPanelRows：清单里每行的位置（相对清单左上角）
function boardPanelRows(P, H) {
  const pad = P * 0.09;
  const top = pad + P * 0.25;
  const bottom = H - pad - P * 0.1;
  const n = Math.max(1, board.cards.length);
  return { pad, top, bottom, rowH: Math.min((bottom - top) / n, P * 0.4) };
}

function drawAssetPanel(ctx, W, H, t, dim, focus) {
  const P = boardPanelW(W, H);
  const theme = boardTheme();
  const font = boardFont();
  const serif = boardThemeFont(theme.font === 'sans' ? 'serif' : theme.font);
  const dark = theme.panel === 'dark';
  const ink = dark ? '#eef0f4' : '#1d2129', muted = dark ? '#9aa1ad' : '#6b7380';
  const accent = dark ? board.color : darken(board.color, 0.35);
  const numColor = dark ? '#4b505b' : '#c3c8d0', rule = dark ? '#2b2e36' : '#e6e9ee';
  const { pad, top, rowH } = boardPanelRows(P, H);
  const spaced = (v) => { if ('letterSpacing' in ctx) ctx.letterSpacing = v; };
  ctx.save();
  ctx.translate(W, 0);
  ctx.fillStyle = dark ? '#16171c' : '#fff';
  ctx.fillRect(0, 0, P, H);
  // 标题
  const headA = t == null ? 1 : easeOut(boardClamp(t / 0.5));
  ctx.globalAlpha = headA;
  ctx.fillStyle = ink;
  ctx.textBaseline = 'alphabetic';
  ctx.font = `700 ${P * 0.085}px ${serif}`;
  ctx.fillText('Asset List', pad, pad + P * 0.09);
  ctx.font = `600 ${P * 0.03}px ${font}`;
  ctx.fillStyle = accent;
  spaced(`${P * 0.008}px`);
  ctx.fillText((board.name || uiText('使用素材')).toUpperCase(), pad, pad + P * 0.15, P - pad * 2);
  spaced('0px');
  ctx.fillStyle = ink;
  ctx.fillRect(pad, pad + P * 0.18, (P - pad * 2) * headA, Math.max(1, P * 0.004));
  // 每行：编号、店铺 · 部位、素材名
  board.cards.forEach((card, i) => {
    const a = boardAnimAt(t, i);
    if (a.card <= 0) return;
    const y = top + i * rowH;
    const f = focus(i);
    const rowA = boardClamp(a.card * 1.5) * (1 - 0.65 * dim * (1 - f));
    const shift = (1 - easeOut(a.card)) * P * 0.05;
    if (f > 0.01) { // 高亮框跟着过渡淡入淡出
      ctx.globalAlpha = rowA * f;
      ctx.fillStyle = hexAlpha(board.color, dark ? 0.18 : 0.12);
      ctx.fillRect(pad * 0.5, y + 2, P - pad, rowH - 4);
      ctx.strokeStyle = accent;
      ctx.lineWidth = 2;
      ctx.strokeRect(pad * 0.5, y + 2, P - pad, rowH - 4);
    }
    ctx.globalAlpha = rowA;
    const numFs = Math.min(rowH * 0.36, P * 0.085);
    ctx.font = `400 ${numFs}px ${serif}`;
    ctx.fillStyle = f > 0.5 ? accent : numColor;
    ctx.textBaseline = 'top';
    ctx.fillText(String(i + 1).padStart(2, '0'), pad + shift, y + rowH * 0.12);
    const hasQR = board.qr === 'each' && /^https:\/\//.test(card.link || '');
    const q = Math.min(rowH * 0.8, P * 0.2);
    if (hasQR) drawQR(ctx, card.link, P - pad - q + shift, y + (rowH - q) / 2, q);
    const tx = pad + P * 0.17 + shift, tw = P - pad - tx - (hasQR ? q + P * 0.03 : 0);
    const smallFs = Math.min(P * 0.03, rowH * 0.16);
    ctx.font = `600 ${smallFs}px ${font}`;
    spaced(`${smallFs * 0.12}px`);
    ctx.fillStyle = muted;
    const shop = (card.shop || '').toUpperCase();
    const boothId = board.showId ? boardBoothId(card) : '';
    const line1 = [boothId && '#' + boothId, shop, card.label].filter(Boolean).join(' · ');
    ctx.fillText(wrapLines(ctx, line1, tw, 1)[0] || '', tx, y + rowH * 0.14);
    spaced('0px');
    const nameFs = Math.min(P * 0.045, rowH * 0.22);
    ctx.font = `700 ${nameFs}px ${font}`;
    ctx.fillStyle = ink;
    wrapLines(ctx, cardName(card), tw, 2).forEach((l, k) => ctx.fillText(l, tx, y + rowH * 0.14 + smallFs * 1.5 + k * nameFs * 1.25));
    if (i < board.cards.length - 1) {
      ctx.fillStyle = rule;
      ctx.fillRect(pad, y + rowH - 1, P - pad * 2, 1);
    }
  });
  // 底部：搭配名当话题标签
  if (board.name) {
    ctx.globalAlpha = headA;
    ctx.font = `700 ${P * 0.034}px ${font}`;
    ctx.fillStyle = accent;
    ctx.textBaseline = 'bottom';
    ctx.fillText('#' + board.name.replace(/\s+/g, ''), pad, H - pad * 0.8, P - pad * 2);
  }
  ctx.restore();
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
  const extra = boardIsList() ? BOARD_PANEL * aspect : 0; // 清单宽度相对照片宽度
  const below = boardTheme().layout === 'film' ? BOARD_STRIP : 0; // 胶片条高度相对照片宽度
  const w = Math.max(80, Math.min((wrap.clientWidth - pad * 2) / (1 + extra), (wrap.clientHeight - pad * 2) / (aspect + below)));
  return { x: (wrap.clientWidth - w * (1 + extra)) / 2, y: (wrap.clientHeight - w * (aspect + below)) / 2, w, h: w * aspect };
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
  const size = boardCanvasSize(fit.w * v.zoom, fit.h * v.zoom), w = size.w, h = size.h;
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

function drawBoardPreview(t = null) {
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
  const size = boardCanvasSize(v.w, v.h);
  ctx.fillRect(0, 0, size.w, size.h);
  ctx.restore();
  drawBoard(ctx, v.w, v.h, true, t);
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  const zoomBtn = $('boardZoom');
  zoomBtn.hidden = !board.view;
  if (board.view) zoomBtn.textContent = uiText`${Math.round(board.view.zoom * 100)}% · 复位`;
}

// boardCoversReady：等所有卡片封面加载完（导出、录视频前）
function boardCoversReady() {
  return Promise.all(board.cards.map((c) => {
    const img = boardCoverEntry(c).fallback;
    return img && !img.complete ? img.decode().catch(() => {}) : null;
  }));
}

// playBoardAnim：在预览里播放一遍动效
function playBoardAnim() {
  if (!board.photo) { toast(uiText('先选一张拍照图片')); return; }
  if (!board.cards.length) { toast(uiText('图上还没有素材')); return; }
  cancelAnimationFrame(board.anim);
  const start = performance.now(), total = boardAnimLength();
  const frame = (now) => {
    const t = (now - start) / 1000;
    if (t >= total) { board.anim = 0; drawBoardPreview(); return; }
    drawBoardPreview(t);
    board.anim = requestAnimationFrame(frame);
  };
  board.anim = requestAnimationFrame(frame);
}

function boardVideoSize(longEdge) {
  const { naturalWidth: W, naturalHeight: H } = board.photo;
  const full = boardCanvasSize(W, H);
  const scale = Math.min(1, longEdge / Math.max(full.w, full.h), Math.sqrt(BOARD_VIDEO_MAX_PIXELS / (full.w * full.h)));
  return { w: Math.max(1, Math.floor(W * scale)), h: Math.max(1, Math.floor(H * scale)) };
}

async function prepareBoardExportCovers(W, embed = false) {
  const covers = new Map();
  const highResolution = (embed || boardCardSize(W).w > 520) && board.cards.length * 1600 ** 2 <= 32e6;
  const width = highResolution ? 1600 : 720;
  let timeout;
  try {
    await Promise.race([
      Promise.all(board.cards.map(async (card) => {
        const entry = boardCoverEntry(card);
        if (card.cover && !card.image && width > 720) {
          const image = new Image();
          image.src = boardCardSrc(card, width);
          try { await image.decode(); covers.set(card, image); } catch { /* Use the preview. */ }
        } else {
          if (!boardCover(card)) {
            if (entry.linkedReady) await entry.linkedReady;
            else if (entry.fallback) await entry.fallback.decode().catch(() => {});
          }
          const best = boardCover(card);
          if (best) covers.set(card, best);
        }
      })),
      new Promise((resolve) => { timeout = setTimeout(resolve, 8000); }),
    ]);
  } finally {
    clearTimeout(timeout);
  }
  return new Map(covers);
}

async function captureBoardVideo(W, H, mime, covers, duration) {
  const canvas = document.createElement('canvas');
  const size = boardCanvasSize(W, H);
  canvas.width = size.w + size.w % 2; canvas.height = size.h + size.h % 2; // 视频编码要求宽高是偶数
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error(uiText('无法创建视频画布'));
  ctx.imageSmoothingQuality = 'high';
  boardExportCovers.set(ctx, covers);
  const paint = (t) => {
    drawBoard(ctx, W, H, false, Math.min(t, duration));
    ctx.save();
    ctx.globalCompositeOperation = 'destination-over';
    ctx.fillStyle = '#fff';
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.restore();
  };
  paint(0);
  const stream = canvas.captureStream(BOARD_VIDEO_FPS);
  const bitrate = Math.min(64e6, Math.max(8e6, Math.round(canvas.width * canvas.height * BOARD_VIDEO_FPS * 0.4)));
  let timer;
  try {
    const track = stream.getVideoTracks()[0];
    if (track && 'contentHint' in track) track.contentHint = 'detail';
    const recorder = new MediaRecorder(stream, { mimeType: mime, videoBitsPerSecond: bitrate });
    const chunks = [];
    const blob = await new Promise((resolve, reject) => {
      recorder.ondataavailable = (event) => { if (event.data.size) chunks.push(event.data); };
      recorder.onerror = (event) => reject(event.error || new Error(uiText('视频编码失败')));
      recorder.onstop = () => {
        if (chunks.length) resolve(new Blob(chunks, { type: recorder.mimeType.split(';')[0] || mime.split(';')[0] }));
        else reject(new Error(uiText('视频编码没有生成文件')));
      };
      recorder.start();
      const start = performance.now();
      // 定时器在页面进后台时仍可结束录制。
      const frame = () => {
        try {
          const t = (performance.now() - start) / 1000;
          paint(t);
          if (t >= duration + 1.5) recorder.stop();
          else timer = setTimeout(frame, 1000 / BOARD_VIDEO_FPS);
        } catch (error) { reject(error); }
      };
      frame();
    });
    return blob;
  } finally {
    clearTimeout(timer);
    stream.getTracks().forEach((videoTrack) => videoTrack.stop());
  }
}

// 优先按照片原尺寸录制。浏览器无法编码当前尺寸时，依次试其他格式和较小的尺寸。
async function recordBoardVideo() {
  if (!board.photo) { toast(uiText('先选一张拍照图片')); return; }
  if (!board.cards.length) { toast(uiText('图上还没有素材')); return; }
  const button = $('boardVideo');
  if (button.disabled) return;
  const types = ['video/mp4;codecs=avc1.640033', 'video/mp4', 'video/webm;codecs=vp9', 'video/webm'];
  const formats = window.MediaRecorder && types.filter((mime) => MediaRecorder.isTypeSupported(mime));
  if (!formats?.length) { toast(uiText('这个浏览器不支持录视频，换 Chrome / Edge 试试')); return; }
  button.disabled = true;
  try {
    toast(uiText('正在加载高清封面…'));
    const covers = await prepareBoardExportCovers(boardVideoSize(BOARD_VIDEO_LONG_EDGE).w);
    const duration = boardAnimLength();
    const sizes = new Set();
    let blob;
    for (const cap of [BOARD_VIDEO_LONG_EDGE, 2560, 1920]) {
      const { w, h } = boardVideoSize(cap);
      const key = `${w}×${h}`;
      if (sizes.has(key)) continue;
      sizes.add(key);
      const full = boardCanvasSize(w, h);
      toast(uiText`正在导出 ${full.w + full.w % 2}×${full.h + full.h % 2} 视频（约 ${Math.ceil(duration + 1.5)} 秒）`);
      for (const mime of formats) {
        try {
          blob = await captureBoardVideo(w, h, mime, covers, duration);
          break;
        } catch { /* 当前编码格式或尺寸不可用 */ }
      }
      if (blob) break;
    }
    if (!blob) throw new Error(uiText('视频导出失败，请换 Chrome / Edge 试试'));
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    const d = new Date();
    a.download = uiText`搭配图-${d.getFullYear()}${String(d.getMonth() + 1).padStart(2, '0')}${String(d.getDate()).padStart(2, '0')}.${blob.type === 'video/mp4' ? 'mp4' : 'webm'}`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 10000);
  } catch (error) {
    toast(error.message);
  } finally {
    button.disabled = false;
  }
}

// boardBlob：导出用的 PNG（照片原尺寸，最长边不超过 BOARD_MAX_EXPORT）
async function boardBlob(embed = false, name = board.name) {
  if (!board.photo) throw new Error(uiText('先选一张拍照图片'));
  if (embed && board.cards.some(card => boardBadLink(card.link))) await boardFillLinks();
  await boardCoversReady();
  let W = board.photo.naturalWidth, H = board.photo.naturalHeight;
  const scale = Math.min(1, BOARD_MAX_EXPORT / Math.max(W, H));
  W = Math.max(1, Math.round(W * scale)); H = Math.max(1, Math.round(H * scale));
  const canvas = document.createElement('canvas');
  const size = boardCanvasSize(W, H);
  canvas.width = size.w; canvas.height = size.h;
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingQuality = 'high';
  const covers = await prepareBoardExportCovers(W, embed);
  boardExportCovers.set(ctx, covers);
  drawBoard(ctx, W, H, false);
  const rendered = boardCanvasPNG(canvas);
  return embed ? encodePortableBoard(rendered, W, H, name, covers) : rendered;
}

function suggestedBoardName() {
  const now = new Date();
  return uiText('搭配 ') + formatDate(Math.floor(now.getTime() / 1000)) + ' ' + now.toTimeString().slice(0, 8).replaceAll(':', '-');
}

async function exportBoard(withSave = false) {
  if ($('boardExport').disabled || $('boardSave').disabled) return;
  $('boardExport').disabled = true;
  $('boardSaveExport').disabled = true;
  try {
    const embed = $('boardEmbed').checked;
    if (embed && board.cards.some(card => boardBadLink(card.link))) await boardFillLinks();
    const revision = board.revision;
    const name = board.name || suggestedBoardName();
    const blob = await boardBlob(embed, name);
    if (board.revision !== revision) throw new Error(uiText('搭配刚刚有修改，请再点一次导出'));
    if (withSave && (!board.savedId || board.dirty) && !await saveBoard(false, name)) return;
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = (name.replace(/[<>:"/\\|?*\x00-\x1f]/g, '_').replace(/[ .]+$/, '') || uiText('搭配图')) + '.png';
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 10000);
    if (embed && board.cards.some(c => (c.cover || c.image) && !boardCover(c))) toast(uiText('搭配图已导出，未能读取的封面保留为空'));
    else if (withSave) toast(uiText('已导出 PNG，编辑稿在「我的搭配」里'));
    else if (!embed && (!board.savedId || board.dirty) && !isGuestUser()) toast(uiText('已导出普通 PNG。点「保存」可保留这次的编辑稿。'));
    companionReact('boardDone');
  } catch (error) {
    toast(error.message);
  } finally {
    $('boardExport').disabled = false;
    $('boardSaveExport').disabled = false;
  }
}

// ---------- 保存到素材库 / 我的搭配 ----------

async function loadBoardList() {
  if (isGuestUser()) return;
  const request = ++board.listRequest;
  try {
    const data = await api('api/boards');
    if (request !== board.listRequest) return;
    board.saves = data.boards;
    board.saveLimit = data.limit;
  } catch (error) {
    if (request !== board.listRequest) return;
    board.saves = null;
    $('boardSaveGrid').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
    $('boardPages').hidden = true;
    $('boardSaveCount').textContent = '';
    return;
  }
  renderBoardList();
}

function renderBoardList() {
  const saves = board.saves || [];
  const q = $('boardSaveQuery').value.trim().toLowerCase();
  const hits = saves.filter(s => (s.name || uiText('未命名')).toLowerCase().includes(q));
  const pageSize = 12, pages = Math.max(1, Math.ceil(hits.length / pageSize));
  board.savePage = Math.max(0, Math.min(board.savePage, pages - 1));
  $('boardSaveCount').textContent = board.saveLimit ? `· ${saves.length} / ${board.saveLimit}` : `· ${saves.length}`;
  $('boardPages').hidden = pages < 2;
  $('boardPageNo').textContent = `${board.savePage + 1} / ${pages}`;
  $('boardPrev').disabled = board.savePage === 0;
  $('boardNext').disabled = board.savePage === pages - 1;
  $('boardSaveGrid').innerHTML = hits.length ? hits.slice(board.savePage * pageSize, (board.savePage + 1) * pageSize).map((s) => uiMarkup`
    <div class="board-save${s.id === board.savedId ? ' on' : ''}">
      <button class="board-save-open" type="button" data-board-open="${s.id}" title="打开「${esc(s.name || uiText('未命名'))}」">
      <img src="api/boards?id=${s.id}&f=thumb&v=${s.updated}" alt="" loading="lazy">
      <span class="board-save-name">${esc(s.name || uiText('未命名'))}</span>
      <small>${formatDate(Math.floor(s.updated / 1000))} · ${s.cards} 个素材</small></button>
      <button class="text-btn" type="button" data-board-rename="${s.id}" aria-label="改名：${esc(s.name || uiText('未命名'))}">改名</button>
      <button class="board-save-del" type="button" data-board-del="${s.id}" aria-label="删除这个搭配" title="删除这个搭配"><svg viewBox="0 0 24 24" aria-hidden="true"><path d="M6 6l12 12M18 6 6 18"/></svg></button>
    </div>`).join('') : `<p class="set-help">${saves.length ? uiText('没有找到这个名称的搭配。') : uiText('还没有保存过搭配。做好后点「保存」或「保存并导出 PNG」。')}</p>`;
}

// boardThumb：列表用的小预览图（宽 480）
function boardThumb() {
  const W = 480, H = Math.round(480 * boardAspect());
  const canvas = document.createElement('canvas');
  const size = boardCanvasSize(W, H);
  canvas.width = size.w; canvas.height = size.h;
  drawBoard(canvas.getContext('2d'), W, H, false);
  return new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', 0.85));
}

function boardMetadata() {
  return { name: board.name, size: board.size, textSize: board.text, color: board.color, style: board.style, theme: board.theme,
    qrMode: board.qr, qrContent: board.qrOne.content, showId: board.showId, qrLink: board.qrOne.link, qrX: board.qrOne.x,
    qrY: board.qrOne.y, qrSize: board.qrOne.size, qrBg: board.qrBg, sign: board.sign, cards: board.cards };
}

function boardDraftVisible(draft) {
  const cards = (draft.cards || []).map(({ id, title, caption, label, link }) => ({ id, title, caption, label, link }));
  return api('api/boards?checkDraft=1', { method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: draft.name, cards }) }).then(data => data.visible, () => false);
}

async function saveBoard(asNew, suggestedName) {
  if ($('boardSave').disabled) return false;
  if (!board.photo) { toast(uiText('先选一张拍照图片')); return false; }
  const photo = board.photo, revision = board.revision;
  const name = $('boardName').value.trim() || board.name || suggestedName || suggestedBoardName();
  const id = asNew ? '' : board.savedId;
  $('boardSave').disabled = $('boardSaveAs').disabled = true;
  try {
    const form = new FormData();
    if (!id || board.photoDirty) form.append('photo', board.photoBlob, 'photo');
    await boardCoversReady();
    if (revision !== board.revision) throw new Error(uiText('搭配刚刚有修改，请再保存一次'));
    const budget = portableCoverBudget(board.cards.length);
    const cards = board.cards.map(card => {
      const entry = boardCoverEntry(card);
      if (entry.linked && boardCover(card) === entry.linked) {
        return { ...card, image: portableThumbnail(entry.linked, budget) };
      }
      return card;
    });
    form.append('meta', JSON.stringify({ ...boardMetadata(), cards, id, name }));
    const thumb = await boardThumb();
    if (thumb) form.append('thumb', thumb, 'thumb.jpg');
    const res = await api('api/boards', { method: 'POST', body: form });
    if (board.photo === photo) {
      board.savedId = res.id;
      board.photoDirty = false;
      if (revision === board.revision) {
        board.name = $('boardName').value = name;
        saveBoardDraft(true);
      } else saveBoardDraft();
    }
    toast(asNew || !id ? uiText`已保存「${name}」` : uiText('已保存'));
    await loadBoardList();
    return true;
  } catch (error) {
    toast(error.message);
    return false;
  } finally {
    $('boardSave').disabled = $('boardSaveAs').disabled = false;
  }
}

function boardDiscardOK() {
  return !board.dirty || !(board.photo || board.cards.length) || confirm(uiText('当前的搭配还有没保存的修改，不要这些修改了吗？'));
}

async function openSavedBoard(id) {
  if (id === board.savedId && !board.dirty) return;
  if (!boardDiscardOK()) return;
  try {
    const saved = await api('api/boards?id=' + id);
    const response = await fetch('api/boards?id=' + id + '&f=photo');
    if (!response.ok) throw new Error(uiText('照片读不出来'));
    const blob = await response.blob();
    const img = await decodeBoardPhoto(blob);
    applyBoardDocument(saved, img, blob, saved.id);
    boardRepairLinks();
  } catch (error) {
    toast(error.message);
  }
}

function applyBoardDocument(saved, img, blob, savedId) {
  cancelAnimationFrame(board.anim);
  board.anim = 0;
  board.covers = new WeakMap();
  board.hover = -1;
  board.drag = null;
  board.cards = saved.cards || [];
  board.size = saved.size || 0.2;
  board.text = boardTextFrom(saved.textSize);
  board.color = saved.color || BOARD_COLORS[0];
  board.theme = boardThemeFrom(saved);
  board.style = boardIsList() ? 'list' : 'glow';
  boardQRFrom({ qr: saved.qrMode || (saved.qr ? 'each' : ''), qrOne: { content: saved.qrContent, link: saved.qrLink, x: saved.qrX, y: saved.qrY, size: saved.qrSize }, qrBg: saved.qrBg, showId: saved.showId });
  boardSignFrom(saved.sign);
  board.view = null;
  board.savedId = savedId;
  board.name = saved.name || '';
  board.sel = -1;
  $('boardName').value = board.name;
  applyBoardPhoto(img, blob);
  boardPhotoStore(blob);
  board.photoDirty = !savedId;
  saveBoardDraft(Boolean(savedId));
  renderBoardSide();
  renderBoardList();
  drawBoardPreview();
}

function newBoard() {
  if (!boardDiscardOK()) return;
  if (board.photo) URL.revokeObjectURL(board.photo.src);
  board.photo = null; board.photoBlob = null; board.view = null; board.cards = []; board.sel = -1;
  board.savedId = ''; board.name = ''; board.photoDirty = true;
  board.sign.text = ''; // 新照片多半是别人拍的，署名清空；字体、位置留着
  $('boardName').value = '';
  boardPhotoStore(null);
  saveBoardDraft(true);
  renderBoardSide();
  renderBoardList();
  layoutBoard();
}

async function deleteSavedBoard(id) {
  const s = (board.saves || []).find((x) => x.id === id);
  if (!confirm(uiText`删除搭配「${s?.name || uiText('未命名')}」？删除后不能恢复。`)) return;
  try {
    await api('api/boards?id=' + id, { method: 'DELETE' });
    if (board.savedId === id) { board.savedId = ''; board.photoDirty = true; saveBoardDraft(); }
    loadBoardList();
  } catch (error) {
    toast(error.message);
  }
}

// ---------- 拖动 ----------

// setBoardHover：鼠标指着第 i 件素材（-1 = 没有）：预览里其他素材变暗、这件放大；播放动效时不管
function setBoardHover(i) {
  if (board.hover === i || board.anim) return;
  board.hover = i;
  if (board.fx.raf) return;
  // 逐帧把 dim / focus 往目标靠（约 0.2 秒到位），都到位了就停
  let last = performance.now();
  const step = (now) => {
    const k = 1 - Math.exp(-Math.min(0.05, (now - last) / 1000) / 0.06);
    last = now;
    const fx = board.fx;
    let moving = false;
    const approach = (v, target) => {
      const next = v + (target - v) * k;
      if (Math.abs(target - next) < 0.004) return target;
      moving = true;
      return next;
    };
    fx.dim = approach(fx.dim, board.hover >= 0 ? 1 : 0);
    fx.focus.length = board.cards.length;
    for (let j = 0; j < board.cards.length; j++) fx.focus[j] = approach(fx.focus[j] || 0, j === board.hover ? 1 : 0);
    drawBoardPreview();
    fx.raf = moving ? requestAnimationFrame(step) : 0;
  };
  board.fx.raf = requestAnimationFrame(step);
}

// boardPoint：指针在照片上的位置（CSS 像素，相对照片左上角）和照片当前显示的大小
function boardPoint(event) {
  const r = $('boardCanvas').getBoundingClientRect();
  const v = boardView();
  return { x: event.clientX - r.left - v.x, y: event.clientY - r.top - v.y, W: v.w, H: v.h };
}

function boardHit(event) {
  const { x, y, W, H } = boardPoint(event);
  if (boardIsList() && x > W) {
    const { top, rowH } = boardPanelRows(boardPanelW(W, H), H);
    const i = Math.floor((y - top) / rowH);
    return i >= 0 && i < board.cards.length ? { kind: 'row', i } : null;
  }
  if (boardTheme().layout === 'film') {
    if (y > H) {
      const i = boardFilmCells(W, H).findIndex((c) => x >= c.x && x <= c.x + c.w);
      return i >= 0 ? { kind: 'row', i } : null;
    }
    const signHit = boardSignHit(x, y, W, H);
    if (signHit) return signHit;
    const reach = Math.max(event.pointerType === 'touch' ? 22 : 12, W * 0.022);
    for (let i = board.cards.length - 1; i >= 0; i--) {
      const card = board.cards[i];
      if (card.lineHidden === true) continue;
      const g = boardGeom(card, W, H);
      if (Math.hypot(x - g.px, y - g.py) <= reach) return { kind: 'pin', i, dx: g.px - x, dy: g.py - y };
    }
    if (board.qr === 'one') {
      const r = boardOneQRRect(W, H);
      if (x >= r.x && x <= r.x + r.side && y >= r.y && y <= r.y + r.side) return { kind: 'qr', i: -1, dx: r.x + r.side / 2 - x, dy: r.y + r.side / 2 - y };
    }
    return null;
  }
  const signHit = boardSignHit(x, y, W, H);
  if (signHit) return signHit;
  const reach = event.pointerType === 'touch' ? 22 : 12;
  for (let i = board.cards.length - 1; i >= 0; i--) {
    const pins = boardPins(board.cards[i]);
    for (let k = pins.length - 1; k >= 0; k--) {
      const pin = pins[k];
      if (pin.lineHidden === true) continue;
      const px = pin.px * W, py = pin.py * H;
      if (Math.hypot(x - px, y - py) <= reach) return k === 0 ? { kind: 'pin', i, dx: px - x, dy: py - y } : { kind: 'pin', i, j: k - 1, dx: px - x, dy: py - y };
    }
  }
  if (board.qr === 'one') {
    const r = boardOneQRRect(W, H);
    if (x >= r.x && x <= r.x + r.side && y >= r.y && y <= r.y + r.side) return { kind: 'qr', i: -1, dx: r.x + r.side / 2 - x, dy: r.y + r.side / 2 - y };
  }
  for (let i = board.cards.length - 1; i >= 0; i--) {
    const g = boardGeom(board.cards[i], W, H);
    if (x >= g.x && x <= g.x + g.w && y >= g.y && y <= g.y + g.h) return { kind: 'card', i, dx: g.cx - x, dy: g.cy - y };
  }
  return null;
}

function bindBoard() {
  $('boardBtn').addEventListener('click', () => { closeSidebar(); openBoard(); });
  document.querySelectorAll('[data-close-board]').forEach((el) => el.addEventListener('click', closeBoard));
  $('boardPhotoBtn').addEventListener('click', () => $('boardPhotoInput').click());
  $('boardPhotoInput').addEventListener('change', (e) => { if (e.target.files[0]) setBoardPhoto(e.target.files[0]); e.target.value = ''; });
  $('boardExport').addEventListener('click', () => exportBoard(false));
  $('boardSaveExport').addEventListener('click', () => exportBoard(true));
  $('boardImport').addEventListener('click', () => $('boardImportInput').click());
  $('boardImportInput').addEventListener('change', async (event) => {
    const file = event.target.files[0];
    event.target.value = '';
    if (!file) return;
    $('boardImport').disabled = true;
    try { await importPortableBoard(file); } catch (error) { toast(error.message); }
    finally { $('boardImport').disabled = false; }
  });
  $('boardSave').addEventListener('click', () => saveBoard(false));
  $('boardSaveAs').addEventListener('click', () => saveBoard(true));
  $('boardNew').addEventListener('click', newBoard);
  $('boardName').addEventListener('input', (e) => { board.name = e.target.value.trim(); saveBoardDraft(); });
  $('boardSaveQuery').addEventListener('input', () => {
    board.savePage = 0; renderBoardList(); $('boardSaveGrid').scrollTop = 0;
  });
  for (const [id, delta] of [['boardPrev', -1], ['boardNext', 1]]) {
    $(id).addEventListener('click', () => { board.savePage += delta; renderBoardList(); $('boardSaveGrid').scrollTop = 0; });
  }
  $('boardSaves').addEventListener('click', (e) => {
    const rename = e.target.closest('[data-board-rename]');
    if (rename) {
      const item = board.saves?.find(s => s.id === rename.dataset.boardRename);
      if (!item) return;
      $('boardRename').dataset.id = item.id;
      $('boardRenameName').value = item.name;
      $('boardRename').showModal();
      $('boardRenameName').select();
      return;
    }
    const del = e.target.closest('[data-board-del]');
    if (del) { deleteSavedBoard(del.dataset.boardDel); return; }
    const open = e.target.closest('[data-board-open]');
    if (open) openSavedBoard(open.dataset.boardOpen);
  });
  $('boardRename').addEventListener('keydown', e => e.stopPropagation());
  $('boardRenameCancel').addEventListener('click', () => $('boardRename').close());
  $('boardRenameForm').addEventListener('submit', async e => {
    e.preventDefault();
    const dialog = $('boardRename'), name = $('boardRenameName').value.trim(), id = dialog.dataset.id;
    if (!name) { $('boardRenameName').focus(); return; }
    const submit = $('boardRenameForm').querySelector('[type="submit"]');
    if (submit.disabled) return;
    submit.disabled = true;
    try {
      const result = await api('api/boards?id=' + encodeURIComponent(id), { method: 'PATCH',
        headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name }) });
      if (board.savedId === id) {
        board.name = $('boardName').value = result.name;
        saveBoardDraft(!board.dirty);
      }
      if (dialog.open && dialog.dataset.id === id) dialog.close();
      await loadBoardList();
      toast(uiText('已改名为「') + result.name + '」');
    } catch (error) { toast(error.message); }
    finally { submit.disabled = false; }
  });
  $('boardClear').addEventListener('click', () => {
    if (!board.cards.length) return;
    if (!confirm(uiText('去掉图上的全部素材卡片？照片保留。'))) return;
    board.cards = []; board.sel = -1;
    saveBoardDraft(); renderBoardSide(); drawBoardPreview();
  });
  let timer = 0;
  $('boardQ').addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(boardSearch, 250); });
  $('boardTabs').addEventListener('click', (e) => {
    const tab = e.target.closest('[data-board-tab]')?.dataset.boardTab;
    if (tab && tab !== board.tab) { board.tab = tab; boardSearch(); }
  });
  $('boardResults').addEventListener('click', (e) => {
    const btn = e.target.closest('[data-board-add]');
    const item = btn && board.results?.[Number(btn.dataset.boardAdd)];
    if (item) addBoardCard(item);
  });
  try { Object.assign(board.fold, JSON.parse(localStorage.getItem(BOARD_FOLD_KEY) || '{}')); } catch { /* 读不到就都展开 */ }
  $('boardFinderFold').addEventListener('click', () => {
    board.fold.finder = !board.fold.finder;
    try { localStorage.setItem(BOARD_FOLD_KEY, JSON.stringify(board.fold)); } catch { /* 记不住也能用 */ }
    renderBoardFold();
    if (!board.fold.finder) $('boardQ').focus();
  });
  // 署名水印
  $('boardSignText').addEventListener('input', (e) => { board.sign.text = e.target.value.slice(0, 60); saveBoardDraft(); $('boardSignOpts').hidden = !board.sign.text.trim(); renderBoardSignFonts(); drawBoardPreview(); });
  $('boardSignSize').addEventListener('input', (e) => { board.sign.size = Number(e.target.value) / 100; markBoardEdited(); drawBoardPreview(); });
  $('boardSignSize').addEventListener('change', () => saveBoardDraft());
  for (const [id, key, attr] of [['boardSignFont', 'font', 'boardSignFont'], ['boardSignDeco', 'deco', 'boardSignDeco'], ['boardSignPos', 'pos', 'boardSignPos'], ['boardSignColors', 'color', 'boardSignColor']]) {
    $(id).addEventListener('click', (e) => {
      const v = e.target.closest('button')?.dataset[attr];
      if (!v) return;
      if (key === 'pos') { board.sign.x = null; board.sign.y = null; } // 点「左下 / 下中 / 右下」：放回底部，不再用拖到的位置
      else if (v === board.sign[key]) return;
      // 换成印章时还是白 / 黑字：改成红色印泥
      if (key === 'deco' && v === 'seal' && ['#ffffff', '#16181d'].includes(board.sign.color)) board.sign.color = BOARD_SIGN_SEAL;
      board.sign[key] = v;
      saveBoardDraft();
      renderBoardSide();
      drawBoardPreview();
    });
  }
  $('boardSignColors').addEventListener('input', (e) => {
    if (e.target.id !== 'boardSignColorPick') return;
    board.sign.color = e.target.value.toLowerCase();
    markBoardEdited();
    drawBoardPreview();
  });
  $('boardSignColors').addEventListener('change', (e) => {
    if (e.target.id !== 'boardSignColorPick') return;
    saveBoardDraft();
    renderBoardSignColors();
  });
  document.querySelectorAll('[data-board-fold]').forEach((btn) => btn.addEventListener('click', () => {
    const key = btn.dataset.boardFold;
    board.fold[key] = !board.fold[key];
    try { localStorage.setItem(BOARD_FOLD_KEY, JSON.stringify(board.fold)); } catch { /* 记不住也能用 */ }
    renderBoardFold();
  }));
  $('boardThemes').addEventListener('click', (e) => {
    const key = e.target.closest('[data-board-theme]')?.dataset.boardTheme;
    if (!key || key === board.theme) return;
    board.theme = key;
    board.color = BOARD_THEMES[key].color; // 换风格时颜色也换成它的默认色，之后还能自己改
    board.style = boardIsList() ? 'list' : 'glow';
    board.view = null;
    saveBoardDraft();
    renderBoardSide();
    drawBoardPreview();
  });
  $('boardQRMode').addEventListener('click', (e) => {
    const mode = e.target.closest('[data-board-qr]')?.dataset.boardQr;
    if (mode === undefined || mode === board.qr) return;
    board.qr = mode;
    board.qrSel = mode === 'one';
    saveBoardDraft();
    renderBoardSide();
    drawBoardPreview();
    if (mode === 'each') boardFillLinks();
    if (mode === 'one' && !board.qrOne.link) $('boardQRLink').focus();
  });
  $('boardQRBg').addEventListener('click', (e) => {
    const bg = e.target.closest('[data-board-qrbg]')?.dataset.boardQrbg;
    if (!bg || bg === board.qrBg) return;
    board.qrBg = bg;
    saveBoardDraft();
    renderBoardSide();
    drawBoardPreview();
  });
  $('boardQRLink').addEventListener('input', (e) => { board.qrOne.link = e.target.value.trim(); saveBoardDraft(); drawBoardPreview(); });
  $('boardQRContent').addEventListener('click', (e) => {
    const c = e.target.closest('[data-board-qrc]')?.dataset.boardQrc;
    if (!c || c === board.qrOne.content) return;
    board.qrOne.content = c;
    saveBoardDraft();
    renderBoardSide();
    drawBoardPreview();
    if (c === 'link' && !board.qrOne.link) $('boardQRLink').focus();
  });
  $('boardShowId').addEventListener('change', (e) => {
    board.showId = e.target.checked;
    saveBoardDraft();
    drawBoardPreview();
    if (board.showId) boardFillLinks(); // 商品号从链接里取，以前加的卡片先补链接
  });
  $('boardCopyList').addEventListener('click', async () => {
    if (!board.cards.length) { toast(uiText('图上还没有素材')); return; }
    await boardFillLinks();
    copyText(boardListText(), uiText('素材清单'));
  });
  $('boardQRSize').addEventListener('input', (e) => {
    board.qrOne.size = Number(e.target.value) / 100;
    const hx = board.qrOne.size / 2;
    board.qrOne.x = Math.min(1 - hx, Math.max(hx, board.qrOne.x));
    markBoardEdited();
    drawBoardPreview();
  });
  $('boardQRSize').addEventListener('change', () => saveBoardDraft());
  $('boardPlay').addEventListener('click', playBoardAnim);
  $('boardVideo').addEventListener('click', recordBoardVideo);
  $('boardCards').addEventListener('mouseover', (e) => {
    const row = e.target.closest('[data-board-row]');
    setBoardHover(row ? Number(row.dataset.boardRow) : -1);
  });
  $('boardCards').addEventListener('mouseleave', () => setBoardHover(-1));
  $('boardSize').addEventListener('input', (e) => { board.size = Number(e.target.value) / 100; markBoardEdited(); drawBoardPreview(); });
  $('boardSize').addEventListener('change', () => saveBoardDraft());
  $('boardText').addEventListener('input', (e) => { board.text = Number(e.target.value) / 100; markBoardEdited(); drawBoardPreview(); });
  $('boardText').addEventListener('change', () => saveBoardDraft());
  $('boardColors').addEventListener('click', (e) => {
    const c = e.target.closest('[data-board-color]')?.dataset.boardColor;
    if (c) { board.color = c; saveBoardDraft(); renderBoardSide(); drawBoardPreview(); }
  });
  $('boardColors').addEventListener('input', (e) => {
    if (e.target.id === 'boardColorPick') { board.color = e.target.value; saveBoardDraft(); drawBoardPreview(); }
  });
  $('boardShowAllLines').addEventListener('click', () => setAllBoardLinesVisible(true));
  $('boardHideAllLines').addEventListener('click', () => setAllBoardLinesVisible(false));
  $('boardCards').addEventListener('change', (e) => {
    const input = e.target;
    if (input.dataset.boardLine === undefined) return;
    const card = board.cards[Number(input.closest('[data-board-row]').dataset.boardRow)];
    const pin = card && boardPins(card)[Number(input.dataset.boardLine)];
    if (pin) setBoardLinesVisible([pin], input.checked);
  });
  $('boardCards').addEventListener('input', (e) => {
    const t = e.target;
    if (t.dataset.boardLabel !== undefined) board.cards[Number(t.dataset.boardLabel)].label = t.value;
    else if (t.dataset.boardCaption !== undefined) board.cards[Number(t.dataset.boardCaption)].caption = t.value;
    else if (t.dataset.boardShop !== undefined) board.cards[Number(t.dataset.boardShop)].shop = t.value;
    else if (t.dataset.boardLink !== undefined) {
      const link = t.value.trim(), anchor = t.parentElement.querySelector('[data-board-product]');
      board.cards[Number(t.dataset.boardLink)].link = link;
      anchor.hidden = !/^https?:\/\//i.test(link);
      if (anchor.hidden) anchor.removeAttribute('href'); else anchor.href = link;
    }
    else return;
    saveBoardDraft();
    renderBoardQRInfo();
    drawBoardPreview();
  });
  $('boardCards').addEventListener('click', (e) => {
    const rm = e.target.closest('[data-board-remove]');
    if (rm) { removeBoardCard(Number(rm.dataset.boardRemove)); return; }
    const add = e.target.closest('[data-board-addpin]'), del = e.target.closest('[data-board-delpin]');
    if (add || del) {
      const i = Number((add || del).dataset.boardAddpin ?? (add || del).dataset.boardDelpin), card = board.cards[i];
      if (!card) return;
      card.more = card.more || [];
      if (add && card.more.length < 8) {
        const last = card.more[card.more.length - 1] || card; // 新线头放在上一个旁边，自己拖到位置
        card.more.push({ px: Math.min(0.97, Math.max(0.03, last.px + 0.06)), py: Math.min(0.97, Math.max(0.03, last.py + 0.05)) });
      } else if (del) card.more.pop();
      if (!card.more.length) delete card.more;
      board.sel = i;
      saveBoardDraft(); renderBoardSide(); drawBoardPreview();
      return;
    }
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
      if (board.sel !== -1 || board.qrSel || board.signSel) { board.sel = -1; board.qrSel = false; board.signSel = false; renderBoardSide(); drawBoardPreview(); }
      if (board.view) board.drag = { kind: 'pan', sx: e.clientX, sy: e.clientY, x0: board.view.x, y0: board.view.y };
      return;
    }
    if (hit.kind === 'row') { // 点清单里的一行：选中那件素材，不拖
      board.sel = hit.i;
      renderBoardSide();
      document.querySelector(`.board-row[data-board-row="${hit.i}"]`)?.scrollIntoView({ block: 'nearest' });
      drawBoardPreview();
      return;
    }
    board.drag = hit;
    board.qrSel = hit.kind === 'qr';
    board.signSel = hit.kind === 'sign';
    if (hit.kind === 'qr' || hit.kind === 'sign') { if (board.sel !== -1) { board.sel = -1; renderBoardSide(); } drawBoardPreview(); return; }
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
      canvas.style.cursor = hit ? (hit.kind === 'pin' ? 'crosshair' : hit.kind === 'row' ? 'pointer' : 'move') : board.view ? 'grab' : '';
      if (hit && hit.kind === 'sign') canvas.title = uiText('拖动署名换位置'); else canvas.removeAttribute('title');
      setBoardHover(hit ? hit.i : -1);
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
    d.moved = true;
    markBoardEdited();
    if (d.kind === 'sign') { // 署名：拖到哪就放哪（绘制时会夹在照片里）
      board.sign.x = Math.min(1, Math.max(0, x));
      board.sign.y = Math.min(1, Math.max(0, y));
      drawBoardPreview();
      return;
    }
    if (d.kind === 'qr') {
      const hx = board.qrOne.size / 2, hy = hx * p.W / p.H;
      board.qrOne.x = Math.min(1 - hx, Math.max(hx, x));
      board.qrOne.y = Math.min(1 - hy, Math.max(hy, y));
      drawBoardPreview();
      return;
    }
    const card = board.cards[d.i];
    if (d.kind === 'pin') {
      const pin = d.j != null && card.more?.[d.j] ? card.more[d.j] : card;
      pin.px = Math.min(1, Math.max(0, x));
      pin.py = Math.min(1, Math.max(0, y));
    } else {
      const size = boardCardSize(p.W), hx = size.w / 2 / p.W, hy = size.h / 2 / p.H;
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
  canvas.addEventListener('pointerleave', () => setBoardHover(-1));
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
