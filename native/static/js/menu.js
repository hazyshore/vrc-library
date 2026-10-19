'use strict';
// 右键菜单 / 长按菜单。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 右键菜单 ---------- */

const CTX_ICONS = {
  open: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="14" rx="2"/><path d="M4 9h16"/></svg>',
  move: MOVE_ICON,
  star: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3.8 2.5 5.1 5.6.8-4 3.9 1 5.6-5.1-2.7-5 2.7.9-5.6-4-3.9 5.6-.8z"/></svg>',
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
  if (movable && can('organize')) {
    rows.push(inSelection
      ? { label: `移动选中的 ${selection.ids.size} 个…`, icon: 'move', run: () => openMover([...selection.ids]) }
      : { label: '移动到…', icon: 'move', run: () => openMover([item.id], item.path) });
  }
  if (!isGuestUser()) { // 访客选中了也做不了什么
    rows.push(selection.on && selection.ids.has(item.id)
      ? { label: '取消选择', icon: 'select', run: () => toggleCard(index, false) }
      : { label: '选择这个素材', icon: 'select', run: () => { if (!selection.on) setSelecting(true); toggleCard(index, false); } });
  }
  rows.push({ label: item.fav ? '取消收藏' : '收藏', icon: 'star', run: () => setFavorite(item, !item.fav) });
  if (can('booth') && !item.booth && !item.source) {
    const ids = inSelection ? [...selection.ids] : [item.id];
    rows.push(item.noSource && !inSelection
      ? { label: `撤销「无公开来源（${NO_SOURCE_LABEL[item.noSource] || item.noSource}）」`, icon: 'open', run: () => setNoSource(ids, '') }
      : { label: inSelection ? `把选中的 ${ids.length} 个标记为无公开来源…` : '标记为无公开来源…', icon: 'open', run: () => noSourceMenu(ids, showMenu.at.x, showMenu.at.y) });
  }
  rows.push(...adultMenuRows(item, inSelection ? [...selection.ids] : [item.id], inSelection));
  rows.push('-');
  if (item.booth) rows.push({ label: '在 BOOTH 打开', icon: 'booth', href: boothURL(item.booth) });
  if (item.cover && canDownload(item)) rows.push({ label: '查看原图', icon: 'image', href: rawURL(item, item.cover) });
  rows.push({ label: '复制名称', icon: 'copy', run: () => copyText(item.title, '名称') });
  if (!isGuestUser()) rows.push({ label: '复制 NAS 路径', icon: 'copy', run: () => copyText(nasPathOf(item), ' NAS 路径') });
  return rows;
}

function stageMenu(item) {
  const name = (item.images || [])[state.imageIndex];
  const rows = [];
  if (name && canDownload(item)) rows.push({ label: '查看原图', icon: 'image', href: rawURL(item, name) });
  if (!isGuestUser()) rows.push({ label: '复制 NAS 路径', icon: 'copy', run: () => copyText(nasPathOf(item), ' NAS 路径') });
  if (!(item.parts && item.parts.length) && can('organize')) rows.push({ label: '移动到…', icon: 'move', run: () => openMover([item.id], item.path) });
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
  showMenu.at = { x, y }; // 子菜单（如「标记为无公开来源…」）在同一位置再弹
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
    if (drag.touching && event.target.closest('.card')) { event.preventDefault(); return; }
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
  // 列表滚动时关掉菜单；拖动结束补位置的那次滚动（main.dataset.keepTop）不算，否则长按松手弹出的菜单会马上消失
  document.addEventListener('scroll', (event) => { if (!event.target?.dataset?.keepTop) hideMenu(); }, true);
}

