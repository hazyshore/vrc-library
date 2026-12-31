'use strict';
// 多选与「移动到…」。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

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
  $('selectBtn').querySelector('span').textContent = on ? uiText('完成') : uiText('选择');
  refreshSelection();
}

function refreshSelection() {
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    card.classList.toggle('selected', Boolean(item && selection.ids.has(item.id)));
  });
  const n = selection.ids.size;
  $('selectBar').hidden = !selection.on;
  $('selectCount').textContent = n ? uiText`已选 ${n} 个素材` : uiText('点卡片选择要移动的素材，按住 Shift 可连选');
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
  $('moveTitle').textContent = uiText`移动 ${ids.length} 个素材`;
  $('moveError').hidden = true;
  $('newFolderName').value = '';
  const start = startPath || state.dir || '';
  mover.single = state.singleRoot;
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
    if (me.streamer && !findNode(target)) continue;
    seen.add(target);
    targets.push(target);
    if (targets.length >= 6) break;
  }
  if (!targets.length) return;
  box.innerHTML = uiMarkup('<span>最近移到</span>') + targets.map((t) => {
    const parts = t.split('/');
    const label = parts.length > 1 ? parts.at(-1) : (findNode(t)?.name || uiText('资源库'));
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
  const hiddenNote = $('moveHidden');
  hiddenNote.hidden = false;
  hiddenNote.innerHTML = mover.all
    ? uiMarkup('正在显示全部文件夹。<button type="button" data-move-toggle>只看分类文件夹</button>')
    : uiMarkup('只显示分类文件夹。<button type="button" data-move-toggle>显示全部文件夹</button>');
  if (!mover.all) {
    return loadCategoryDestination({list, crumbs:$('moveCrumbs'), confirm:$('moveHere'), attr:'data-move-dir',
      action:uiText('移动到这里'), rules:true, select:p => { mover.path = p; $('newFolderRow').hidden = !p; }}, path);
  }
  const request = list.pickerRequest = (list.pickerRequest || 0) + 1;
  list.onclick = list.onchange = null;
  list.classList.remove('dirpick-list', 'foldable');
  list.previousElementSibling.hidden = true;
  $('moveHere').disabled = true;
  $('newFolderRow').hidden = true;
  mover.path = '';
  list.innerHTML = uiMarkup('<li class="move-empty">读取中…</li>');
  let data;
  try {
    data = await api('api/dirs?path=' + encodeURIComponent(path));
  } catch (error) {
    if (request !== list.pickerRequest) return;
    list.innerHTML = `<li class="move-empty">${esc(error.message)}</li>`;
    return;
  }
  if (request !== list.pickerRequest) return;
  if (!data.path && data.single && data.dirs.length === 1) return loadMoveDir(data.dirs[0].path);
  mover.path = data.path;
  // 面包屑：根 / 一级 / 二级 …
  const parts = data.path ? data.path.split('/') : [];
  const crumbs = [{ name: uiText('授权目录'), path: '' }];
  for (let i = 0; i < parts.length; i++) {
    const p = parts.slice(0, i + 1).join('/');
    const node = findNode(p);
    crumbs.push({ name: i === 0 ? (node ? node.name : uiText('资源库')) : parts[i], path: p });
  }
  const shown = mover.single ? crumbs.slice(1) : crumbs;
  $('moveCrumbs').innerHTML = shown.map((c, i) => i < shown.length - 1
    ? `<button type="button" data-move-dir="${esc(c.path)}">${esc(c.name)}</button><span class="sep">/</span>`
    : `<span class="here">${esc(c.name)}</span>`).join('');
  data.dirs.sort((a, b) => nameCompare(a.name, b.name));
  list.innerHTML = data.dirs.length
    ? data.dirs.map((d) => `<li><button type="button" data-move-dir="${esc(d.path)}">${ICON.folder}<span class="name">${esc(d.name)}${planRule(d.name) ? uiMarkup`<small class="rule">放：${esc(planRule(d.name))}</small>` : ''}</span>${d.count ? `<span class="num">${d.count}</span>` : ''}${ICON.chevron}</button></li>`).join('')
    : uiMarkup('<li class="move-empty">这里没有子文件夹。可以直接移到这里，或在下面新建一个。</li>');
  const canMove = Boolean(data.path);
  $('moveHere').disabled = !canMove;
  $('moveHere').textContent = canMove ? uiText('移动到这里') : uiText('请选择文件夹');
  $('newFolderRow').hidden = !canMove;
}

function showMoveError(message) {
  const box = $('moveError');
  box.textContent = message;
  box.hidden = false;
}

async function createFolder() {
  const name = $('newFolderName').value.trim();
  if (!name) { showMoveError(uiText('先输入新文件夹的名字')); $('newFolderName').focus(); return; }
  try {
    const data = await api('api/mkdir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: mover.path, name }) });
    $('newFolderName').value = '';
    $('moveError').hidden = true;
    toast(uiText`已新建文件夹「${name}」`);
    loadMoveDir(data.path);
  } catch (error) {
    showMoveError(error.message);
  }
}

// 不等服务器回应：窗口立刻关掉，卡片立刻飞走；失败时会提示并把卡片放回
function doMove() {
  moveItemsTo(mover.ids, mover.path);
  closeMover();
}

const HEALTH_LABEL = { broken: uiText('可能损坏'), volumes: uiText('分卷不全'), empty: uiText('空文件'), encrypted: uiText('加密') };

const REFRESH_ICON = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M20 11a8 8 0 0 0-14.3-4.9L4 8m0-4v4h4M4 13a8 8 0 0 0 14.3 4.9L20 16m0 4v-4h-4"/></svg>';
