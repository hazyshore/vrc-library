'use strict';
// 访客账号与成人内容：选分类的对话框（访客看不到的分类、成人内容的分类）、成人内容标记、访客模式下的界面。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

function isGuestUser() {
  return me.role === 'guest';
}

/* ---------- 选分类 ---------- */

// Settings select independent subtrees. A selected parent covers all its descendants.
function pickDirs({title, help, selected, tree = state.tree, showCounts = false}) {
  return new Promise(resolve => {
    const trigger = document.activeElement;
    const chosen = new Set(selected || []);
    const root = tree?.children?.length === 1 && tree.children[0];
    const nodes = root && !chosen.has(root.path) ? root.children || [] : tree?.children || [];
    const count = () => {
      $('dirPickCount').textContent = chosen.size ? uiText`已选 ${chosen.size} 个分类` : uiText('未选择分类');
      $('dirPickClear').disabled = !chosen.size;
    };
    const render = mountCategoryPicker({list:$('dirPickList'), tools:$('dirPickFold'), nodes, chosen,
      multiple:true, attr:'data-dir-pick', showCounts, onChange:count});
    count();
    $('dirPickTitle').textContent = title;
    $('dirPickHelp').textContent = help;
    const dialog = $('dirPickDialog');
    dialog.hidden = false;
    const close = save => {
      dialog.hidden = true;
      dialog.removeEventListener('click', onClick);
      document.removeEventListener('keydown', onKey, true);
      if (trigger?.isConnected) trigger.focus({ preventScroll: true });
      resolve(save ? [...chosen] : null);
    };
    const onKey = event => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      event.stopImmediatePropagation();
      close(false);
    };
    const onClick = event => {
      if (event.target.closest('#dirPickClear')) { chosen.clear(); render(); count(); return; }
      const save = event.target.closest('#dirPickSave');
      if (!save && !event.target.closest('[data-close-dirpick]')) return;
      close(Boolean(save));
    };
    dialog.addEventListener('click', onClick);
    document.addEventListener('keydown', onKey, true);
    dialog.querySelector('button[data-close-dirpick]').focus({ preventScroll: true });
  });
}

function dirsText(list) {
  if (!list || !list.length) return uiText('没有');
  const names = list.map(pathLabel);
  return names.length > 4 ? uiText`${names.slice(0, 4).join('、')} 等 ${names.length} 个` : names.join('、');
}

/* ---------- 成人内容 ---------- */

function reloadStreamerPage() {
  document.documentElement.classList.add('streamer-transition');
  if (upload.running) {
    document.documentElement.dataset.streamWait = uiText('正在切换直播模式，当前上传结束后自动显示素材库');
    clearTimeout(reloadStreamerPage.timer);
    reloadStreamerPage.timer = setTimeout(reloadStreamerPage, 400);
    return;
  }
  if (state.detail) closeDetail();
  location.reload();
}

async function saveStreamer(patch) {
  const switching = 'streamer' in patch || me.streamer;
  if (switching) document.documentElement.classList.add('streamer-transition');
  try {
    const data = await api('api/me', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch) });
    if (switching) reloadStreamerPage();
    else applyAccountAccess(data);
  } catch (error) {
    document.documentElement.classList.remove('streamer-transition');
    $('streamerToggle').checked = me.streamer;
    toast(error.message);
  }
}

function bindStreamer() {
  $('streamerToggle').addEventListener('change', e => saveStreamer({ streamer: e.target.checked }));
  $('streamDirsBtn').addEventListener('click', async () => {
    try {
      const tree = await api('api/tree?streamerFolders=1');
      const dirs = await pickDirs({ tree, showCounts: false, title: uiText('直播模式屏蔽分类'),
        help: uiText('勾选后，该分类及其所有子分类会在直播模式下隐藏。'), selected: me.streamDirs });
      if (dirs) await saveStreamer({ streamDirs: dirs });
    } catch (error) { toast(error.message); }
  });
}

let adultDirs = [];

async function loadAdultDirs() {
  try { adultDirs = (await api('api/adult')).dirs || []; } catch { adultDirs = []; }
  $('adultDirsText').textContent = dirsText(adultDirs);
}

async function editAdultDirs() {
  const picked = await pickDirs({
    title: uiText('成人内容的分类'),
    help: uiText('勾选的分类（含下面的小分类）里的素材都算成人内容：卡片上标 18+，访客看不到。BOOTH 上标了 R-18 的商品不用勾也会自动算。'),
    selected: adultDirs,
  });
  if (!picked) return;
  try {
    adultDirs = (await api('api/adult', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dirs: picked }) })).dirs;
    $('adultDirsText').textContent = dirsText(adultDirs);
    toast(uiText('已保存成人内容的分类'));
    softReload();
  } catch (error) { toast(error.message); }
}

// setAdult：手动标记（adult / safe / '' 恢复自动判断）
async function setAdult(ids, mark) {
  try {
    const data = await api('api/adult', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, mark }) });
    toast({ adult: uiText`已把 ${data.count} 个素材标为成人内容`, safe: uiText`已把 ${data.count} 个素材标为非成人内容`, '': uiText`已恢复自动判断（${data.count} 个）` }[mark]);
    if (selection.on) setSelecting(false);
    softReload();
    if (state.detail && ids.includes(state.detail.id) && !$('detail').hidden) openDetail(state.detail, 1);
  } catch (error) { toast(error.message); }
}

// 右键菜单里的成人内容项
function adultMenuRows(item, ids, inSelection) {
  if (!can('organize')) return [];
  if (inSelection) {
    return [
      { label: uiText`把选中的 ${ids.length} 个标为成人内容`, icon: 'open', run: () => setAdult(ids, 'adult') },
      { label: uiText`把选中的 ${ids.length} 个标为非成人内容`, icon: 'open', run: () => setAdult(ids, 'safe') },
    ];
  }
  const rows = [item.adult
    ? { label: uiText('标为非成人内容'), icon: 'open', run: () => setAdult(ids, 'safe') }
    : { label: uiText('标为成人内容（18+）'), icon: 'open', run: () => setAdult(ids, 'adult') }];
  if (item.adultMark) rows.push({ label: uiText('成人内容恢复自动判断'), icon: 'open', run: () => setAdult(ids, '') });
  return rows;
}

function adultBadge(item) {
  if (!item.adult) return '';
  const why = item.adultMark === 'adult' ? uiText('手动标为成人内容') : uiText('BOOTH 标了 R-18，或在成人内容的分类里');
  return uiMarkup`<span class="adult-chip" title="成人内容（${why}）：访客看不到">18+</span>`;
}

/* ---------- 访客账号 ---------- */

async function editBlocked(name, current) {
  const picked = await pickDirs({
    title: uiText`${name} 看不到的分类`,
    help: uiText('勾选的分类（大分类或其中的小分类）对这个访客完全隐藏：分类树、列表、搜索里都不出现。成人内容不管勾不勾都看不到。'),
    selected: current,
  });
  if (!picked) return;
  if (await accountAction('blocked', name, { blocked: picked })) toast(uiText`已保存 ${name} 看不到的分类，立即生效`);
}

// 访客登录时：藏起用不了的入口（服务器上也会拒绝）
function applyGuestUI() {
  document.body.classList.toggle('is-guest', isGuestUser());
}
