'use strict';
// 拖动移动（鼠标拖放、触屏长按拖动）。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 拖到分类标签 / 左侧分类上移动 ---------- */

const drag = { ids: null, over: null, springTimer: 0, touching: false, inPage: false }; // touching：手指正按在卡片上；inPage：正在拖页面里的东西（不是从电脑拖文件进来）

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
  if (drag.reloadAfter) {
    drag.reloadAfter = false;
    softReload();
  }
}

function bindDragMove() {
  $('grid').addEventListener('dragstart', (event) => {
    const card = event.target.closest('.card[data-index]');
    const item = card && state.items[Number(card.dataset.index)];
    if (!item || (item.parts && item.parts.length) || !can('organize')) { event.preventDefault(); return; }
    // 手指长按引起的系统原生拖动（iPad 上卡片也可拖放时会有）交给触屏长按拖动处理，这里不接
    if (drag.touching) { event.preventDefault(); return; }
    // 选择模式下拖已选中的卡片：移动全部已选
    drag.ids = selection.on && selection.ids.has(item.id) ? [...selection.ids] : [item.id];
    event.dataTransfer.effectAllowed = 'move';
    event.dataTransfer.setData('text/plain', item.title);
    const ghost = $('dragGhost');
    const cover = card.querySelector('.cover img');
    ghost.innerHTML = `${cover ? `<img src="${esc(cover.src)}" alt="">` : ''}<span>${drag.ids.length > 1 ? uiText`移动 ${drag.ids.length} 个素材` : esc(item.title)}</span>`;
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
  if (!CAN_TOUCH) return;
  // 纯触屏设备：卡片一直禁止选中文字和系统长按菜单。能触摸的电脑 / 带触控板的 iPad 只在手指按着时禁止
  // （Chrome / Edge 里可拖放的卡片禁止选中文字后，鼠标拖动一开始就会被取消）
  if (TOUCH) document.body.classList.add('touch');
  const narrow = window.matchMedia('(max-width: 860px)');
  // 手机（600px 以内）不拖动：屏幕太小，长按直接弹出菜单（里面有「移动到…」）；iPad 等平板照常长按拖动
  const phone = window.matchMedia('(max-width: 600px)');
  let press = null;
  const EDGE_SCROLL_DELAY = 350; // 手指在上下边缘停多久才开始自动滚动（毫秒）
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
    clearTimeout(press.edgeScrollTimer);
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
    if (phone.matches || !can('organize')) { // 手机不拖动；没有「整理」权限也不能拖
      press.menuOnly = true;
      navigator.vibrate?.(15);
      showMenu(cardMenu(item, Number(card.dataset.index)), press.x, press.y);
      return;
    }
    press.lifted = true;
    drag.ids = selection.on && selection.ids.has(item.id) ? [...selection.ids] : [item.id];
    const cover = card.querySelector('.cover img');
    ghost.innerHTML = `${cover ? `<img src="${esc(cover.src)}" alt="">` : ''}<span>${drag.ids.length > 1 ? uiText`移动 ${drag.ids.length} 个素材` : esc(item.title)}</span>`;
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
    let speed = !press.moved ? 0 : y < top + edge ? -Math.ceil((top + edge - y) / 4) : y > rect.bottom - edge ? Math.ceil((y - rect.bottom + edge) / 4) : 0;
    // 在边缘停一会儿才开始滚：只是路过、或者要放的分类正好在边上时，列表不会被滚走、放错地方
    if (!speed) {
      press.edgeSince = 0;
    } else if (!scroll.speed) {
      if (!press.edgeSince) {
        press.edgeSince = performance.now();
        clearTimeout(press.edgeScrollTimer);
        press.edgeScrollTimer = setTimeout(() => { if (press && press.edgeSince) moveTo(press.cx, press.cy); }, EDGE_SCROLL_DELAY + 20);
      }
      if (performance.now() - press.edgeSince < EDGE_SCROLL_DELAY) speed = 0;
    }
    scroll.el = box;
    scroll.speed = speed;
    if (speed && !scroll.frame) scroll.frame = requestAnimationFrame(runScroll);
    // 窄屏：拖到左边的「分类」投放条上停一下，拉出分类菜单。
    // 不能要求拖到屏幕最边上：iPhone 左边缘是系统「滑动返回」手势区，手指到那里会被系统接管、拖动被取消
    const edgeBar = $('dragEdge');
    if (narrow.matches && !$('sidebar').classList.contains('open')) {
      // 手指在看得见的投放条上：一律算投放条（拖动时展开的子分类标签可能正好铺在下面）；
      // 投放条上下的左侧空白处：下面没有子分类标签等投放目标时才算
      const r = edgeBar.hidden ? null : edgeBar.getBoundingClientRect();
      const onBar = r && x < EDGE_ZONE && y >= r.top - 24 && y <= r.bottom + 24;
      if (onBar) setDropOver(null);
      const over = press.moved && (onBar || (x < EDGE_ZONE && !drag.over));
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
    clearTimeout(press.edgeScrollTimer);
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
    drag.touching = true;
    document.body.classList.add('touch-pressing');
    // 手指按着的这张卡片先关掉鼠标拖放：否则 iPad 可能抢先启动系统自带的拖动、取消这次触摸（松手后恢复）
    if (card.getAttribute('draggable') === 'true') { card.removeAttribute('draggable'); card.dataset.undrag = '1'; }
    press = { card, item, x: t.clientX, y: t.clientY, cx: t.clientX, cy: t.clientY, lifted: false, moved: false, timer: 0, edgeTimer: 0, openedSidebar: false };
    press.timer = setTimeout(lift, 450);
  }, { passive: true });
  document.addEventListener('touchmove', (event) => {
    if (!press) return;
    const t = event.touches[0];
    press.cx = t.clientX;
    press.cy = t.clientY;
    const far = Math.hypot(t.clientX - press.x, t.clientY - press.y) > 10;
    if (press.menuOnly) return; // 手机：菜单已弹出，手指移动不做什么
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
    if (press.menuOnly) { event.preventDefault(); press = null; return; } // 手机：已弹出菜单，松手不再打开详情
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
  const released = () => {
    drag.touching = false;
    document.body.classList.remove('touch-pressing');
    document.querySelectorAll('.card[data-undrag]').forEach((c) => { c.setAttribute('draggable', 'true'); delete c.dataset.undrag; });
  };
  document.addEventListener('touchcancel', () => { released(); cancel(); });
  document.addEventListener('touchend', released, true);
}

async function undoMove(id) {
  try {
    await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id }) });
    toast(uiText('已撤销，素材搬回原位置，正在重新扫描'));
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
  el.querySelector('button').addEventListener('click', () => { hideToast(); action(); });
  showToast(10000, toastKind(message));
  toast.lockedUntil = Date.now() + 10000;
}

// 移动记录里的路径（相对授权目录）：所在文件夹，和「衣服 / 女仆」这样的显示
function moveDirOf(p) {
  const i = (p || '').lastIndexOf('/');
  return i < 0 ? '' : p.slice(0, i);
}

function movePretty(dir) {
  return dir ? dir.split('/').join(' / ') : uiText('资源库');
}

async function loadMoves() {
  const list = $('moveLog');
  let batches = [];
  try { batches = await api('api/moves'); } catch { /* 忽略 */ }
  list.innerHTML = batches.length
    ? batches.map((b) => {
      const names = b.items.map((i) => i.title);
      const target = b.target.split('/').pop() || uiText('资源库');
      // 从哪儿搬到哪儿：原来所在的文件夹（几个不同的就写「N 个文件夹」），展开能看到每个文件
      const entries = b.items.flatMap((i) => i.entries || []);
      const froms = [...new Set(entries.map((e) => moveDirOf(e.from)))];
      const from = froms.length === 1 ? movePretty(froms[0]) : uiText`${froms.length} 个文件夹`;
      const where = b.kind === 'rename'
        ? uiMarkup` · <b>统一文件名</b>（在 ${esc(from)}）`
        : uiMarkup` · 从 ${esc(from)} → <b>${esc(movePretty(b.target))}</b>`;
      const files = entries.slice(0, 40).map((e) => `<li><span>${esc(e.from.split('/').pop())}</span>${moveDirOf(e.from) === moveDirOf(e.to) ? ` → ${esc(e.to.split('/').pop())}` : ''}<small>${esc(movePretty(moveDirOf(e.from)))} → ${esc(movePretty(moveDirOf(e.to)))}</small></li>`).join('');
      return uiMarkup`<li>
        <span class="path" title="${esc(names.join('、'))}">${new Date(b.time).toLocaleString(uiLanguage)}${isAdminUser() ? ` · ${b.user ? esc(b.user) : uiText('系统')}` : ''} · ${b.items.length} 个${where}<small>${esc(names.slice(0, 3).join('、'))}${names.length > 3 ? uiText(' 等') : ''}${b.partial ? uiText(' · 中途停止：') + esc(b.partial) : ''}</small></span>
        <span class="num">${b.undone ? uiText('已撤销') : uiMarkup`<button class="text-btn" type="button" data-undo="${esc(b.id)}">撤销</button>`}</span>
        ${entries.length ? uiMarkup`<details class="move-files"><summary>搬动的文件（${entries.length}）</summary><ul>${files}${entries.length > 40 ? uiMarkup`<li><small>还有 ${entries.length - 40} 个…</small></li>` : ''}</ul></details>` : ''}
      </li>`;
    }).join('')
    : uiMarkup('<li><span class="path">还没有移动过素材</span></li>');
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

