'use strict';
// 访客账号与成人内容：选分类的对话框（访客看不到的分类、成人内容的分类）、成人内容标记、访客模式下的界面。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

function isGuestUser() {
  return me.role === 'guest';
}

/* ---------- 选分类 ---------- */

// pickDirs：列出分类树（大分类和下面两层小分类）让人勾选，返回选中的树路径；取消返回 null。
// 勾了上层，下层自动算进去（显示成勾上、灰掉）。
function pickDirs({ title, help, selected, tree = state.tree, allLevels = false }) {
  return new Promise((resolve) => {
    const chosen = new Set(selected || []);
    // 只有一个授权目录时直接从资源库里面开始
    const start = tree?.children?.length === 1 ? tree.children[0] : tree;
    const list = $('dirPickList');
    const expanded = new Set();
    for (const p of chosen) {
      for (let i = p.indexOf('/'); i !== -1; i = p.indexOf('/', i + 1)) expanded.add(p.slice(0, i));
    }
    const showFold = allLevels && start?.children?.some(node => node.children?.length);
    $('dirPickFold').hidden = !showFold;
    list.classList.toggle('foldable', allLevels);
    const render = (focusKey, focusPath) => {
      const rows = [];
      let anyOpen = false, anyClosed = false;
      const walk = (node, depth, inherit) => {
        for (const r of node.children || []) {
          const checked = inherit || chosen.has(r.path);
          let toggle = '';
          if (allLevels && r.children?.length) {
            const open = expanded.has(r.path);
            if (open) anyOpen = true; else anyClosed = true;
            toggle = `<button type="button" class="twisty" data-dir-toggle="${esc(r.path)}" aria-expanded="${open}" aria-label="${open ? '收起' : '展开'} ${esc(r.name)}">${ICON.chevron}</button>`;
          } else if (allLevels) toggle = '<span class="twisty leaf" aria-hidden="true"></span>';
          rows.push(`<li style="--depth:${depth}">${toggle}<label class="${inherit ? 'inherit' : ''}">
            <input type="checkbox" data-dir-pick="${esc(r.path)}"${checked ? ' checked' : ''}${inherit ? ' disabled' : ''}>
            <span class="name">${esc(r.name)}</span>${allLevels ? '' : `<span class="num">${(r.count || 0).toLocaleString()}</span>`}</label></li>`);
          if (allLevels ? expanded.has(r.path) : depth < 2) walk(r, depth + 1, checked);
        }
      };
      if (start) walk(start, 0, chosen.has(start.path));
      list.innerHTML = rows.join('') || '<li class="move-empty">还没有分类</li>';
      $('dirPickExpandAll').disabled = !anyClosed;
      $('dirPickCollapseAll').disabled = !anyOpen;
      if (focusKey) list.querySelector(`[${focusKey}="${CSS.escape(focusPath)}"]`)?.focus({preventScroll:true});
      $('dirPickCount').textContent = chosen.size ? `已选 ${chosen.size} 个分类` : '没有选';
    };
    $('dirPickTitle').textContent = title;
    $('dirPickHelp').textContent = help;
    render();
    const dialog = $('dirPickDialog');
    dialog.hidden = false;
    list.scrollTop = 0;
    const done = (value) => {
      dialog.hidden = true;
      dialog.removeEventListener('click', onClick);
      dialog.removeEventListener('change', onChange);
      resolve(value);
    };
    const onChange = (event) => {
      const box = event.target.closest('[data-dir-pick]');
      if (!box) return;
      const p = box.dataset.dirPick;
      if (box.checked) {
        chosen.add(p);
        for (const c of [...chosen]) if (c.startsWith(p + '/')) chosen.delete(c); // 上层勾了，下层不用单独记
      } else {
        chosen.delete(p);
      }
      render('data-dir-pick', p);
    };
    const onClick = (event) => {
      const toggle = event.target.closest('[data-dir-toggle]');
      if (toggle) {
        const p = toggle.dataset.dirToggle;
        if (expanded.has(p)) expanded.delete(p); else expanded.add(p);
        render('data-dir-toggle', p);
        return;
      }
      if (event.target.closest('#dirPickExpandAll')) {
        const expand = node => {
          for (const child of node.children || []) {
            if (child.children?.length) { expanded.add(child.path); expand(child); }
          }
        };
        expand(start);
        render();
      }
      if (event.target.closest('#dirPickCollapseAll')) { expanded.clear(); render(); list.scrollTop = 0; }
      if (event.target.closest('[data-close-dirpick]')) done(null);
      if (event.target.closest('#dirPickSave')) done([...chosen]);
      if (event.target.closest('#dirPickClear')) { chosen.clear(); render(); }
    };
    dialog.addEventListener('click', onClick);
    dialog.addEventListener('change', onChange);
  });
}

function dirsText(list) {
  if (!list || !list.length) return '没有';
  const names = list.map(pathLabel);
  return names.length > 4 ? `${names.slice(0, 4).join('、')} 等 ${names.length} 个` : names.join('、');
}

/* ---------- 成人内容 ---------- */

function reloadStreamerPage() {
  document.documentElement.classList.add('streamer-transition');
  if (upload.running) {
    document.documentElement.dataset.streamWait = '正在切换主播模式，当前上传结束后自动显示素材库';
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
      const dirs = await pickDirs({ tree, allLevels: true, title: '主播模式屏蔽分类',
        help: '勾选后，该分类及其所有子分类会在主播模式下隐藏。', selected: me.streamDirs });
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
    title: '成人内容的分类',
    help: '勾选的分类（含下面的小分类）里的素材都算成人内容：卡片上标 18+，访客看不到。BOOTH 上标了 R-18 的商品不用勾也会自动算。',
    selected: adultDirs,
  });
  if (!picked) return;
  try {
    adultDirs = (await api('api/adult', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dirs: picked }) })).dirs;
    $('adultDirsText').textContent = dirsText(adultDirs);
    toast('已保存成人内容的分类');
    softReload();
  } catch (error) { toast(error.message); }
}

// setAdult：手动标记（adult / safe / '' 恢复自动判断）
async function setAdult(ids, mark) {
  try {
    const data = await api('api/adult', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, mark }) });
    toast({ adult: `已把 ${data.count} 个素材标为成人内容`, safe: `已把 ${data.count} 个素材标为非成人内容`, '': `已恢复自动判断（${data.count} 个）` }[mark]);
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
      { label: `把选中的 ${ids.length} 个标为成人内容`, icon: 'open', run: () => setAdult(ids, 'adult') },
      { label: `把选中的 ${ids.length} 个标为非成人内容`, icon: 'open', run: () => setAdult(ids, 'safe') },
    ];
  }
  const rows = [item.adult
    ? { label: '标为非成人内容', icon: 'open', run: () => setAdult(ids, 'safe') }
    : { label: '标为成人内容（18+）', icon: 'open', run: () => setAdult(ids, 'adult') }];
  if (item.adultMark) rows.push({ label: '成人内容恢复自动判断', icon: 'open', run: () => setAdult(ids, '') });
  return rows;
}

function adultBadge(item) {
  if (!item.adult) return '';
  const why = item.adultMark === 'adult' ? '手动标为成人内容' : 'BOOTH 标了 R-18，或在成人内容的分类里';
  return `<span class="adult-chip" title="成人内容（${why}）：访客看不到">18+</span>`;
}

/* ---------- 访客账号 ---------- */

async function editBlocked(name, current) {
  const picked = await pickDirs({
    title: `${name} 看不到的分类`,
    help: '勾选的分类（大分类或其中的小分类）对这个访客完全隐藏：分类树、列表、搜索里都不出现。成人内容不管勾不勾都看不到。',
    selected: current,
  });
  if (!picked) return;
  if (await accountAction('blocked', name, { blocked: picked })) toast(`已保存 ${name} 看不到的分类，立即生效`);
}

// 访客登录时：藏起用不了的入口（服务器上也会拒绝）
function applyGuestUI() {
  document.body.classList.toggle('is-guest', isGuestUser());
}
