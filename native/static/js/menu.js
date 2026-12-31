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
  folderAdd: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/><path d="M12 10.5v5M9.5 13h5"/></svg>',
  trash: ICON.trash,
  replace: REFRESH_ICON,
};

/* ---------- 分类文件夹：新建子分类、删除空分类（右键分类树 / 子分类标签，或「分类」旁的 ＋） ---------- */

// categoryPath：「全部素材」只有一个授权目录时就是它；多个授权目录时不能直接在「全部素材」下建
function categoryPath(path) {
  return path || (state.singleRoot ? '0' : '');
}

function categoryLabel(path) {
  return path === categoryPath('') ? uiText('全部素材') : (findNode(path)?.name || path.split('/').pop());
}

async function pickModelCategoryName(parent) {
  const dialog = $('modelCategoryDialog');
  if (dialog.open) return '';
  const form = $('modelCategoryForm');
  const input = $('modelCategoryName');
  const presets = $('modelCategoryPresets');
  const status = $('modelCategoryStatus');
  const request = new AbortController();
  form.reset();
  dialog.returnValue = '';
  $('modelCategoryParent').textContent = uiText`所在分类：${categoryLabel(parent)}`;
  presets.replaceChildren();
  status.textContent = uiText('正在加载预设…');
  const result = new Promise((resolve) => {
    dialog.addEventListener('close', () => {
      request.abort();
      resolve(dialog.returnValue === 'create' ? input.value : '');
    }, { once: true });
  });
  dialog.showModal();

  api('api/subplan?language=' + uiLanguage, { signal: request.signal }).then(({ plan }) => {
    if (request.signal.aborted || !dialog.open) return;
    const key = (name) => name.normalize('NFKC').toLowerCase()
      .replace(/[ぁ-ゖ]/g, (kana) => String.fromCharCode(kana.charCodeAt(0) + 0x60))
      .trim().replace(/\s+/g, ' ');
    const existing = new Map((findNode(parent)?.children || []).map((node) => [key(node.name), node.name]));
    const shown = new Set();
    let existingCount = 0;
    for (const { name, aliases = [] } of plan.rows) {
      const normalized = key(name);
      if (!normalized || shown.has(normalized)) continue;
      shown.add(normalized);
      const match = [name, ...aliases].map((label) => existing.get(key(label))).find(Boolean);
      const button = document.createElement('button');
      button.type = 'button';
      button.dataset.presetName = name;
      button.textContent = name;
      if (match) {
        existingCount++;
        button.disabled = true;
        button.title = uiText`已存在分类「${match}」`;
        const label = document.createElement('small');
        label.textContent = uiText('已存在');
        button.append(label);
      }
      button.addEventListener('click', () => {
        input.value = name;
        input.scrollIntoView({ block: 'nearest' });
      });
      presets.append(button);
    }
    status.textContent = presets.childElementCount
      ? uiText`共 ${presets.childElementCount} 个预设，${existingCount} 个已存在`
      : uiText('尚未配置预设，可以直接输入分类名称');
  }).catch(() => {
    if (!request.signal.aborted) status.textContent = uiText('预设加载失败，可以直接输入分类名称');
  });
  return result;
}

async function createCategory(parent) {
  parent = categoryPath(parent);
  if (!parent) { toast(uiText('先在左边选一个分类，再在它下面新建')); return; }
  // 与扫描规则一致：授权目录 / 单模型适配 / 模型。
  const parts = parent.split('/');
  const isModel = parts.length === 3 && (parts[1].includes('单模型') || parts[1].toLowerCase().endsWith(' single') ||
    ['Single-avatar assets', 'アバター別素材'].includes(parts[1]));
  const name = (isModel
    ? await pickModelCategoryName(parent)
    : prompt(uiText`在「${categoryLabel(parent)}」下新建分类，名字：`) || '').trim();
  if (!name) return;
  try {
    const data = await api('api/mkdir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent, name }) });
    state.expanded.add(parent);
    store.set('expanded', [...state.expanded]);
    await loadTree();
    reload();
    toast(uiText`已新建分类「${name}」`);
    return data.path;
  } catch (error) {
    toast(error.message);
  }
}

async function deleteCategory(path) {
  const name = categoryLabel(path);
  if (!confirm(uiText`删除空分类「${name}」？只有里面一个文件都没有时才能删（空的子文件夹会一起删掉）。`)) return;
  try {
    const data = await api('api/rmdir', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path }) });
    state.expanded.delete(path);
    store.set('expanded', [...state.expanded]);
    await loadTree();
    // 正在看的就是删掉的分类（或它下面）：回到上一级
    if (state.dir === path || state.dir.startsWith(path + '/')) go(data.parent === categoryPath('') && state.singleRoot ? '' : data.parent);
    else reload();
    toast(uiText`已删除空分类「${name}」`);
  } catch (error) {
    toast(error.message);
  }
}

function categoryMenu(path) {
  if (!can('organize') || isGuestUser()) return [];
  const node = path ? findNode(path) : null;
  const rows = [{ label: uiText('新建子分类…'), icon: 'folderAdd', run: () => createCategory(path) }];
  // 授权目录本身（树路径没有「/」）不能删；素材数为 0 才给删（里面还有别的文件时后端会拒绝并说明）
  if (node && path.includes('/') && !node.count) rows.push('-', { label: uiText('删除这个空分类'), icon: 'trash', run: () => deleteCategory(path) });
  return rows;
}

function nasPathOf(item) {
  const root = (lastState && lastState.roots && lastState.roots[item.root]) || '';
  return [root.replace(/[\\/]+$/, ''), item.base].filter(Boolean).join('/');
}

function cardMenu(item, index) {
  const movable = !(item.parts && item.parts.length);
  const inSelection = selection.on && selection.ids.has(item.id) && selection.ids.size > 1;
  const rows = [{ label: uiText('打开详情'), icon: 'open', run: () => openDetail(item) }];
  if (movable && can('organize')) {
    rows.push(inSelection
      ? { label: uiText`移动选中的 ${selection.ids.size} 个…`, icon: 'move', run: () => openMover([...selection.ids]) }
      : { label: uiText('移动到…'), icon: 'move', run: () => openMover([item.id], item.path) });
  }
  if (!isGuestUser()) { // 访客选中了也做不了什么
    rows.push(selection.on && selection.ids.has(item.id)
      ? { label: uiText('取消选择'), icon: 'select', run: () => toggleCard(index, false) }
      : { label: uiText('选择这个素材'), icon: 'select', run: () => { if (!selection.on) setSelecting(true); toggleCard(index, false); } });
  }
  rows.push({ label: item.fav ? uiText('取消收藏') : uiText('收藏'), icon: 'star', run: () => setFavorite(item, !item.fav) });
  if (can('booth') && !item.booth && !item.source) {
    const ids = inSelection ? [...selection.ids] : [item.id];
    rows.push(item.noSource && !inSelection
      ? { label: uiText`撤销「无公开来源（${NO_SOURCE_LABEL[item.noSource] || item.noSource}）」`, icon: 'open', run: () => setNoSource(ids, '') }
      : { label: inSelection ? uiText`把选中的 ${ids.length} 个标记为无公开来源…` : uiText('标记为无公开来源…'), icon: 'open', run: () => noSourceMenu(ids, showMenu.at.x, showMenu.at.y) });
  }
  rows.push(...adultMenuRows(item, inSelection ? [...selection.ids] : [item.id], inSelection));
  rows.push('-');
  if (item.booth) rows.push({ label: uiText('在 BOOTH 打开'), icon: 'booth', href: boothURL(item.booth) });
  if (item.cover && canDownload(item)) rows.push({ label: uiText('查看原图'), icon: 'image', href: rawURL(item, item.cover) });
  rows.push({ label: uiText('复制名称'), icon: 'copy', run: () => copyText(item.title, uiText('名称')) });
  if (!isGuestUser()) rows.push({ label: uiText('复制 NAS 路径'), icon: 'copy', run: () => copyText(nasPathOf(item), uiText(' NAS 路径')) });
  return rows;
}

function stageMenu(item, index, imageTarget) {
  const name = item.images?.[index];
  const rows = [];
  if (name && canDownload(item)) rows.push({ label: uiText('查看原图'), icon: 'image', href: rawURL(item, name) });
  if (!isGuestUser()) rows.push({ label: uiText('复制 NAS 路径'), icon: 'copy', run: () => copyText(nasPathOf(item), uiText(' NAS 路径')) });
  if (!(item.parts && item.parts.length) && can('organize')) rows.push({ label: uiText('移动到…'), icon: 'move', run: () => openMover([item.id], item.path) });
  const confirmCover = !!name && item.confirmableCover === name;
  if (imageTarget && deleteOn() && (confirmCover || item.deletableImages?.includes(name))) {
    if (rows.length) rows.push('-');
    rows.push({ label: confirmCover ? uiText('删除头图…') : uiText('删除图片'), icon: 'trash', run: () => deletePreviewImage(item, name, confirmCover) });
  }
  return rows;
}

function showMenu(rows, x, y, anchor) {
  const menu = $('ctxMenu');
  menu.innerHTML = rows.map((row, i) => row === '-'
    ? '<li class="ctx-sep" role="separator"></li>'
    : row.href
      ? `<li role="none"><a role="menuitem" tabindex="-1" href="${esc(row.href)}" target="_blank" rel="noopener noreferrer" data-ctx="${i}">${CTX_ICONS[row.icon] || ''}<span>${esc(row.label)}</span></a></li>`
      : `<li role="none"><button role="menuitem" tabindex="-1" type="button" data-ctx="${i}">${CTX_ICONS[row.icon] || ''}<span>${esc(row.label)}</span></button></li>`).join('');
  showMenu.rows = rows;
  showMenu.anchor = anchor;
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
  if (menu.hidden) return;
  const restoreFocus = menu.contains(document.activeElement);
  menu.hidden = true;
  if (restoreFocus) showMenu.anchor?.focus({ preventScroll: true });
  showMenu.anchor = null;
}

// 输入框、NAS 路径、已选中文字时保留浏览器自带菜单（复制粘贴）
function wantsNativeMenu(target) {
  if (target.closest('input, textarea, [contenteditable="true"], code, .intro-body')) return true;
  const text = window.getSelection && String(window.getSelection());
  return Boolean(text && text.trim());
}

function bindContextMenu() {
  $('newCategoryBtn').addEventListener('click', () => createCategory(state.dir));
  $('modelCategoryCancel').addEventListener('click', () => $('modelCategoryDialog').close());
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
    const folder = event.target.closest('#tree [data-dir], #subdirs [data-dir]');
    if (folder) {
      const rows = categoryMenu(folder.dataset.dir);
      if (rows.length) { showMenu(rows, event.clientX, event.clientY); return; }
    }
    if (event.target.closest('.stage') && state.detail && !$('detail').hidden) {
      const thumb = event.target.closest('#strip [data-image]');
      const index = thumb ? Number(thumb.dataset.image) : state.imageIndex;
      if (detailPreviews(state.detail)[index]?.remote) return;
      showMenu(stageMenu(state.detail, index, thumb || event.target.id === 'stageImg'), event.clientX, event.clientY);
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

