'use strict';

// 聚光灯搜索：Ctrl+K（Mac 上 ⌘K）在任何地方呼出，屏幕变暗、中间一个大搜索框。
// 边输入边列出：分类（读本地分类树）、素材（api/items，带封面），以及「在素材库里搜」「在 BOOTH 商店搜」两个动作。
// ↑ ↓ 选择，Enter 打开，Esc 关闭。没输入时列出常用入口。

const spot = { seq: 0, controller: null, rows: [], active: 0, timer: 0, focus: null };

const SPOT_ICON = {
  dir: ICON.folder,
  search: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="6.5"/><path d="m16 16 4 4"/></svg>',
  booth: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 10v9a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-9"/><path d="M3 10 5 4h14l2 6"/><path d="M3 10a3 3 0 0 0 6 0 3 3 0 0 0 6 0 3 3 0 0 0 6 0"/></svg>',
  go: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M5 12h13m-5-5 5 5-5 5"/></svg>',
};

function openSpotlight() {
  if (!$('spotlight').hidden) return;
  spot.focus = document.activeElement;
  $('spotlight').hidden = false;
  $('spotInput').value = '';
  renderSpot('');
  $('spotInput').focus();
}

function closeSpotlight() {
  spot.seq++;
  spot.controller?.abort();
  clearTimeout(spot.timer);
  $('spotlight').hidden = true;
  spot.focus?.focus?.({ preventScroll: true });
}

// spotCategories：分类树里名字含关键词的分类（按名字越短越靠前），最多 6 个
function spotCategories(q) {
  const key = q.toLowerCase(), out = [];
  const walk = (node) => {
    for (const c of node.children || []) {
      if (c.name.toLowerCase().includes(key)) out.push(c);
      walk(c);
    }
  };
  if (state.tree) walk(state.tree);
  out.sort((a, b) => a.name.length - b.name.length || b.count - a.count);
  return out.slice(0, 6);
}

// spotShortcuts：没输入时的常用入口（只列当前账号看得到的侧栏按钮）
function spotShortcuts() {
  const rows = [{ kind: 'go', label: uiText('全部素材'), run: () => go('') }];
  for (const [id, label] of [['storeBrowserBtn', uiText('BOOTH 商店')], ['partFindBtn', uiText('照图找件')], ['ownedBtn', uiText('BOOTH 已购与免费鸡蛋')], ['boardBtn', uiText('搭配图')], ['noticeBtn', uiText('公告板')], ['sourceQueueBtn', uiText('以图搜源')], ['tagPageBtn', uiText('浏览（标签 · 店铺 · 模型）')]]) {
    const b = $(id);
    if (b && !b.hidden && b.offsetParent !== null) rows.push({ kind: id === 'storeBrowserBtn' ? 'booth' : 'go', label, run: () => b.click() });
  }
  return rows;
}

function renderSpot(q) {
  q = q.trim();
  spot.seq++;
  spot.controller?.abort();
  clearTimeout(spot.timer);
  if (!q) {
    spot.rows = spotShortcuts();
    drawSpot([[uiText('常用'), spot.rows]]);
    return;
  }
  const dirs = spotCategories(q).map((n) => ({ kind: 'dir', label: n.name, sub: pathLabel(n.path), count: n.count, run: () => go(n.path) }));
  const actions = [{ kind: 'search', label: uiText`在素材库里搜「${q}」`, run: () => { $('searchInput').value = q; state.q = q; reload(); } }];
  if (can('booth') && !isGuestUser()) {
    actions.push({ kind: 'booth', label: uiText`在 BOOTH 商店搜「${q}」`, run: async () => { await openStoreBrowser(); $('catalogQuery').value = q; searchCatalog(); } });
  }
  const draw = (items, loading) => {
    spot.rows = [...items, ...dirs, ...actions];
    drawSpot([[uiText('素材'), items, loading ? uiText('正在找…') : uiText('没有名字相近的素材')], [uiText('分类'), dirs], [uiText('操作'), actions]]);
  };
  draw([], true);
  // 素材要问服务器：停顿 150 毫秒再发，新的输入取消旧请求
  const seq = spot.seq;
  spot.timer = setTimeout(async () => {
    spot.controller = new AbortController();
    try {
      const res = await fetch('api/items?' + new URLSearchParams({ q, limit: 6, offset: 0 }), { signal: spot.controller.signal, credentials: 'same-origin' });
      const data = await res.json();
      if (seq !== spot.seq) return;
      draw((data.items || []).map((item) => ({ kind: 'item', item, label: item.customName || item.title, sub: pathLabel(item.path), run: () => openDetail(item) })), false);
    } catch (e) {
      if (e.name !== 'AbortError' && seq === spot.seq) draw([], false);
    }
  }, 150);
}

// drawSpot：分组画出结果；spot.active 指向当前选中的一行
function drawSpot(groups) {
  let i = 0;
  spot.active = Math.min(spot.active, Math.max(0, spot.rows.length - 1));
  if (spot.rows.length && !spot.rows[spot.active]) spot.active = 0;
  $('spotList').innerHTML = groups.map(([title, rows, empty]) => {
    if (!rows.length && !empty) return '';
    const body = rows.length ? rows.map((r) => {
      const n = i++;
      const thumb = r.kind === 'item'
        ? (r.item.cover ? `<span class="spot-thumb"><img src="${thumbURL(r.item, r.item.cover, 96)}" alt="" loading="lazy"></span>` : `<span class="spot-thumb none">${ICON.folder}</span>`)
        : `<span class="spot-ico">${SPOT_ICON[r.kind] || SPOT_ICON.go}</span>`;
      return `<li role="option" id="spot-${n}" class="spot-row${n === spot.active ? ' on' : ''}" aria-selected="${n === spot.active}" data-spot="${n}" style="--n:${Math.min(n, 12)}">${thumb}<span class="spot-text"><b>${esc(r.label)}</b>${r.sub ? `<small>${esc(r.sub)}</small>` : ''}</span>${r.count != null ? `<em>${r.count}</em>` : ''}</li>`;
    }).join('') : `<li class="spot-empty">${esc(empty)}</li>`;
    return `<li class="spot-group" role="presentation"><span>${esc(title)}</span><ul role="group">${body}</ul></li>`;
  }).join('');
  $('spotInput').setAttribute('aria-activedescendant', spot.rows.length ? 'spot-' + spot.active : '');
}

function moveSpot(step) {
  if (!spot.rows.length) return;
  spot.active = (spot.active + step + spot.rows.length) % spot.rows.length;
  for (const el of $('spotList').querySelectorAll('[data-spot]')) {
    const on = Number(el.dataset.spot) === spot.active;
    el.classList.toggle('on', on);
    el.setAttribute('aria-selected', String(on));
    if (on) el.scrollIntoView({ block: 'nearest' });
  }
  $('spotInput').setAttribute('aria-activedescendant', 'spot-' + spot.active);
}

function runSpot(i) {
  const row = spot.rows[i];
  if (!row) return;
  closeSpotlight();
  // 跳去别处前先关掉挡在前面的商店 / 详情
  if (row.kind !== 'booth' && !$('storeCatalogDialog').hidden) closeCatalog();
  if (row.kind !== 'item' && !$('detail').hidden) closeDetail();
  row.run();
}

function bindSpotlight() {
  $('spotInput').addEventListener('input', (e) => { spot.active = 0; renderSpot(e.target.value); });
  $('spotInput').addEventListener('keydown', (e) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); moveSpot(e.key === 'ArrowDown' ? 1 : -1); }
    else if (e.key === 'Enter') { e.preventDefault(); runSpot(spot.active); }
    else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); closeSpotlight(); }
  });
  $('spotList').addEventListener('click', (e) => {
    const row = e.target.closest('[data-spot]');
    if (row) runSpot(Number(row.dataset.spot));
  });
  $('spotList').addEventListener('pointermove', (e) => {
    const row = e.target.closest('[data-spot]');
    if (row && Number(row.dataset.spot) !== spot.active) moveSpot(Number(row.dataset.spot) - spot.active);
  });
  $('spotlight').addEventListener('click', (e) => { if (e.target.closest('[data-spot-close]')) closeSpotlight(); });
  $('spotBtn')?.addEventListener('click', openSpotlight);
}
