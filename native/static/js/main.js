'use strict';
// 交互绑定与启动（必须最后加载）。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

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
      moveItemsTo([item.id], item.suggest[0].path, true);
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
    searchTimer = setTimeout(() => {
      state.q = event.target.value.trim();
      if (state.q) companionNote(uiText`搜索「${state.q}」`, 'search');
      reload();
    }, 220);
  });

  $('kindGroup').addEventListener('click', (event) => {
    const button = event.target.closest('[data-kind]');
    if (!button) return;
    state.kind = button.dataset.kind;
    syncKindControls();
    store.set('kind', state.kind);
    reload();
  });
  // 手机上「全部 / 仅图片 / 收藏」和「检查…」合成一个下拉
  const filter = $('filterSelect');
  filter.innerHTML = [...$('kindGroup').children].map((b) => `<option value="${b.dataset.kind}">${b.dataset.kind || uiLanguage !== 'zh-CN' ? esc(b.textContent) : '全部素材'}</option>`).join('')
    + uiMarkup`<optgroup label="质量检查">${[...$('checkSelect').options].filter((o) => o.value).map((o) => `<option value="${o.value}">${esc(o.textContent)}</option>`).join('')}</optgroup>`;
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
  $('sortSelect').addEventListener('change', (event) => {
    if (event.target.value === 'random') setRandomSort();
    else { state.sort = event.target.value; store.set('sort', state.sort); }
    reload();
  });
  $('densityRange').addEventListener('input', (event) => {
    document.documentElement.style.setProperty('--card', event.target.value + 'px');
    store.set('density', Number(event.target.value));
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
  $('refreshLibraryBtn').addEventListener('click', async (event) => {
    const button = event.currentTarget;
    button.disabled = true;
    button.classList.add('spinning');
    try {
      const ok = await refreshState('manual');
      toast(ok ? uiText('已刷新当前页面') : uiText('刷新未完成，请稍后重试'));
    } finally {
      button.disabled = false;
      button.classList.remove('spinning');
    }
  });
  $('menuBtn').addEventListener('click', () => { $('sidebar').classList.add('open'); $('scrim').hidden = false; });
  $('scrim').addEventListener('click', closeSidebar);

  $('detail').addEventListener('click', (event) => {
    if (event.target.closest('[data-close]')) closeDetail();
    const copy = event.target.closest('[data-copy]');
    if (copy) copyText(copy.dataset.copy, uiText('密码'));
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
  bindDocumentViewer();
  bindItemName();
  bindViewer();

  bindSpotlight();
  if (/Mac|iPhone|iPad/.test(navigator.platform)) $('spotKey').textContent = '⌘K';
  document.addEventListener('keydown', (event) => {
    // 可定制的原生下拉会把按键发给 option。Esc 只收起菜单，方向键留给选项。
    if (event.target instanceof HTMLOptionElement) return;
    if ($('appendUploadDialog').open || $('modelCategoryDialog').open || $('shopBuyDialog').open || $('itemNameDialog').open || $('documentViewer').open || $('appUpdateDialog').open || $('startGuide').open || $('feedbackDialog').open) return;
    if (!$('uploadDialog').hidden && !$('netdiskPanel').hidden) {
      netdiskKey(event);
      return;
    }
    // Ctrl+K / ⌘K：任何时候呼出（再按一次关闭）聚光灯搜索；它打开时键盘交给它自己
    if ((event.ctrlKey || event.metaKey) && !event.altKey && (event.key === 'k' || event.key === 'K')) {
      event.preventDefault();
      if ($('spotlight').hidden) openSpotlight(); else closeSpotlight();
      return;
    }
    if (!$('spotlight').hidden) return;
    if (!$('dupReviewDialog').hidden) {
      if (event.key === 'Escape') closeDupReview();
      return;
    }
    if (!$('viewer').hidden) { // 全屏看图：Esc 只关大图，← → 换图
      if (event.key === 'Escape') { event.preventDefault(); closeViewer(); }
      else if (event.key === 'ArrowLeft') stepImage(-1);
      else if (event.key === 'ArrowRight') stepImage(1);
      return;
    }
    if (!$('storeBrowserDialog').hidden) { if (event.key === 'Escape' && event.target !== $('shopImage')) closeStoreBrowser(); return; }
    if (!$('storeCatalogDialog').hidden) { catalogKey(event); return; }
    if (!$('sourceDialog').hidden) { if (event.key === 'Escape') closeSources(); return; }
    if (!$('ownedDialog').hidden) { if (event.key === 'Escape' && $('detail').hidden) closeOwned(); return; }
    if (!$('boardDialog').hidden) { if (event.key === 'Escape') closeBoard(); return; }
    if (!$('partFindDialog').hidden && $('detail').hidden) { if (event.key === 'Escape') closePartFind(); return; }
    if (!$('noticeDialog').hidden) { if (event.key === 'Escape') closeNotices(); return; }
    if (event.key === 'Escape' && !$('moveDialog').hidden) { closeMover(); return; }
    if (event.key === 'Escape' && selection.on && $('detail').hidden && $('settings').hidden) { setSelecting(false); return; }
    if (event.key === 'Escape' && !$('avatarPop').hidden) { closeAvatarPop(); $('avatarBtn').focus(); return; }
    if (event.key === 'Escape' && !$('settings').hidden) { closeSettings(); return; }
    if (!$('moveDialog').hidden || !$('suggestDialog').hidden || !$('boothFindDialog').hidden || !$('batchDialog').hidden || !$('deleteDialog').hidden || !$('mergeDialog').hidden) return; // 对话框打开时不切换详情
    if (!$('detail').hidden) {
      if (!$('detailPending').hidden) {
        if (event.key === 'Escape') closeDetail();
        return;
      }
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

// ---------- 离开再回来时保留页面的样子 ----------
// 桌面版从素材库切到 AI 改模、Unity 工程等页面再回来，整页是重新打开的。分类、排序、模型筛选本来就记在 localStorage，
// 这里再把搜索词、标签 / 店铺筛选、列表滚到哪、开着的详情记进这个窗口的 sessionStorage，回来时恢复。
// 按 F5 刷新时不恢复（刷新就是想回到干净的样子）；超过 12 小时的不用。
const VIEW_KEY = 'vrc-view';
const viewKey = () => me.streamer ? VIEW_KEY + '-live' : VIEW_KEY;
function saveView() {
  try {
    const main = $('main'), top = main.getBoundingClientRect().top;
    let anchor = '', offset = 0;
    for (const card of document.querySelectorAll('.card[data-index]')) {
      const r = card.getBoundingClientRect();
      if (r.bottom > top + 1) { anchor = state.items[Number(card.dataset.index)]?.id || ''; offset = r.top - top; break; }
    }
    sessionStorage.setItem(viewKey(), JSON.stringify({ t: Date.now(), streamDirs: me.streamDirs, dir: state.dir, q: state.q, ctags: state.ctags, cat: state.cat,
      tag: state.tag || '', shop: state.shop || '', direct: !!state.direct, count: state.items.length, anchor, offset,
      detail: !$('detail').hidden && state.detail ? state.detail.id : '' }));
  } catch { /* 存不了就算了，回来时是新的 */ }
}
function takeView() {
  try {
    const nav = performance.getEntriesByType('navigation')[0];
    if (nav && nav.type === 'reload') return null;
    const v = JSON.parse(sessionStorage.getItem(viewKey()) || 'null');
    if (me.streamer && JSON.stringify(v?.streamDirs) !== JSON.stringify(me.streamDirs)) return null;
    return v && Date.now() - v.t < 12 * 3600e3 ? v : null;
  } catch { return null; }
}
// restoreView：列表先照常读第一页，再接着读到离开时那么多，滚回离开时最上面那张卡片；用户中途点了别的就停
async function restoreView(view) {
  await reload();
  const token = state.token, want = Math.min(Number(view.count) || 0, 1500), until = Date.now() + 15000;
  while (token === state.token && !state.done && state.items.length < want && Date.now() < until) {
    if (state.loading) await new Promise((resolve) => setTimeout(resolve, 60)); else await loadMore();
  }
  if (token !== state.token || !view.anchor) return;
  const at = state.items.findIndex((i) => i.id === view.anchor);
  const card = at >= 0 && document.querySelector(`.card[data-index="${at}"]`);
  const main = $('main');
  if (card) main.scrollTop += card.getBoundingClientRect().top - main.getBoundingClientRect().top - (Number(view.offset) || 0);
}

async function init() {
  window.addEventListener('pageshow', async event => {
    if (!event.persisted) return;
    document.documentElement.classList.add('streamer-transition');
    try {
      const data = await api('api/me');
      if (Boolean(data.streamer) !== me.streamer ||
          (me.streamer && JSON.stringify(data.streamDirs || []) !== JSON.stringify(me.streamDirs))) {
        reloadStreamerPage();
      } else {
        document.documentElement.classList.remove('streamer-transition');
      }
    } catch { location.reload(); }
  });
  addEventListener('pagehide', saveView);
  // 先取当前账号：服务器上存的显示偏好写进本地后，下面读到的就是这个账号的设置
  try { await loadMe(); } catch { return; } // 没登录时已跳到登录页
  state.expanded = new Set(store.get('expanded', []));
  state.kind = store.get('kind', '');
  state.sort = store.get('sort', 'new');
  state.dir = store.get('dir', '');
  const view = takeView();
  if (view) {
    if (typeof view.dir === 'string') state.dir = view.dir;
    state.q = String(view.q || '');
    state.ctags = Array.isArray(view.ctags) ? view.ctags.filter((c) => c && c.key) : [];
    state.cat = String(view.cat || '');
    state.tag = String(view.tag || '');
    state.shop = String(view.shop || '');
    state.direct = !!view.direct;
  }
  const density = store.get('density', 200);
  $('densityRange').value = density;
  document.documentElement.style.setProperty('--card', density + 'px');
  $('sortSelect').value = state.sort;
  syncKindControls();
  bind();
  bindFit();
  bindMover();
  bindContextMenu();
  bindSettingsPages();
  bindStartGuide();
  bindDragMove();
  bindTouchDrag();
  bindAccount();
  bindStreamer();
  bindUpload();
  bindNetdisk();
  bindSuggest();
  bindTrash();
  bindDupReview();
  bindMerge();
  bindSubdirsBar();
  bindRelated();
  bindSources();
  bindTagPage();
  bindFx();
  bindSelects();
  bindContrib();
  bindPointShop();
  bindHTTPS();
  bindNetwork();
  bindExtensionSettings();
  bindBotAdmin();
  bindOwned();
  bindStoreBrowser();
  bindSpell();
  bindBoard();
  bindPartFind();
  bindNotices();
  bindAssistantAdmin();
  $('sameBodyChip').addEventListener('click', () => { store.set('sameBody', !store.get('sameBody', true), true); reload(); });
  bindCompanion();
  $('adultDirsBtn').addEventListener('click', editAdultDirs);
  bindPlan();
  loadPlanRules().then(() => { renderTree(); if (state.tree) renderLocation((state.dir ? findNode(state.dir) : state.tree)?.children || []); });
  if (isAdminUser()) setTimeout(checkRestoreOffer, 1500);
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
    renderAvatarChip();
  }
  loadAvatars();
  await refreshState();
  // refreshState 已经取过分类树时不再取第二遍
  if (!state.tree) try { await loadTree(); } catch { /* 首次扫描中 */ }
  if (state.dir && !findNode(state.dir)) state.dir = '';
  renderTree();
  state.started = true;
  if (view) {
    $('searchInput').value = state.q;
    renderRelChip();
    restoreView(view);
  } else reload();
  // 扩展返回的素材链接。详情接口仍会检查当前账号可见范围，不依赖当前列表筛选。
  const importItem = inDesktop && deskImportLink?.get('importItem');
  const linkedItem = importItem || new URLSearchParams(location.search).get('item');
  if (!linkedItem && view && view.detail) { // 离开时开着的详情
    try {
      const data = await api('api/item?id=' + encodeURIComponent(view.detail));
      await openDetail(data.item);
    } catch { /* 素材不在了就不开 */ }
  }
  if (linkedItem) {
    try {
      const data = await api('api/item?id=' + encodeURIComponent(linkedItem));
      await openDetail(data.item);
      if (importItem) {
        if (!isGuestUser() && canDownload(data.item)) await deskOpenFlow('import', data.item, deskImportLink.get('project') || '');
        else toast(uiText('当前账号没有这个插件的导入权限'));
      }
    } catch (error) { toast(error.message); }
  }
  // 桌面版素材清单选好发来的素材
  const boardIds = new URLSearchParams(location.search).getAll('board');
  if (boardIds.length) await addBoardFromLink(boardIds);
  // 桌面版 AI 改模页的「照图找件」
  const linkedPartFind = new URLSearchParams(location.search).get('partfind') === '1';
  if (linkedPartFind) openPartFind();
  bindNetdiskClipboard();
  const openingInbox = inDesktop && (deskInboxShortcut || sessionStorage.getItem('vrc-inbox-settings'));
  if (inDesktop) void initDownloadInbox();
  if (!openingInbox && !deskInboxToken && !linkedItem && !view?.detail && !boardIds.length && !linkedPartFind) void maybeOpenStartGuide();
  startAppUpdateChecks();
}

window.hasPendingLibraryWork = () => upload.running || board.dirty;
init();
