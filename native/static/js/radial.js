'use strict';
// 素材圆盘：在素材卡片上按住右键拖动，按下的地方弹出圆盘；鼠标往哪个方向就选中哪一格，松开右键执行。
// 只是右键单击（没拖动）照旧弹右键菜单（menu.js）。只认鼠标，触屏不管（长按菜单在 drag.js）。
// 格子：收藏、魔法咒语、下载、在 BOOTH 上找（已绑的是「在 BOOTH 打开」）、标记为无公开来源；做不了的格子变灰，停上去说明原因。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const RADIAL = { R_IN: 46, R_OUT: 132, GAP: 2.4, MOVE: 10 };
const RADIAL_ICON = {
  star: 'M12 3.8 14.5 8.9l5.6.8-4 3.9 1 5.6-5.1-2.7-5 2.7.9-5.6-4-3.9 5.6-.8z',
  spell: 'M12 3v4M12 17v4M3 12h4M17 12h4M6 6l2.5 2.5M15.5 15.5 18 18M18 6l-2.5 2.5M8.5 15.5 6 18',
  download: 'M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 19h14',
  booth: 'M10.5 4.5a6 6 0 1 0 0 12 6 6 0 0 0 0-12zM20 20l-5-5',
  open: 'M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5',
  nosource: 'M12 4a8 8 0 1 0 0 16 8 8 0 0 0 0-16zM6.3 6.3l11.4 11.4',
  unity: 'M12 3 4 7.5v9L12 21l8-4.5v-9zM4 7.5 12 12l8-4.5M12 12v9',
};
const radial = { el: null, item: null, cells: [], hot: -1, open: false, start: null, x: 0, y: 0, swallow: false, ringDeg: 0 };

function radialItems(item) {
  const files = item.files || [];
  const guest = isGuestUser();
  const boothOk = can('booth') && !guest;
  const rows = [
    { label: item.fav ? '取消收藏' : '收藏', icon: 'star', run: () => setFavorite(item, !item.fav) },
    { label: '魔法咒语', icon: 'spell', why: guest || !can('download') ? '要有「下载原文件」权限' : !files.length ? '这个素材没有文件' : '', run: () => makeSpell(item) },
    { label: files.length > 1 ? '下载…' : '下载', icon: 'download', why: !canDownload(item) ? '没有下载权限' : !files.length ? '这个素材没有文件' : '', run: () => radialDownload(item) },
    item.booth
      ? { label: '在 BOOTH 打开', icon: 'open', run: () => window.open(boothURL(item.booth), '_blank', 'noopener') }
      : { label: '在 BOOTH 上找', icon: 'booth', why: !boothOk ? '要有「BOOTH」权限' : item.source ? '已经有来源了' : '', run: async () => { await openDetail(item); openBoothFind(); } },
    item.noSource
      ? { label: '撤销无公开来源', icon: 'nosource', why: !boothOk ? '要有「BOOTH」权限' : '', run: () => setNoSource([item.id], '') }
      : { label: '标记无公开来源', icon: 'nosource', why: !boothOk ? '要有「BOOTH」权限' : item.booth || item.source ? '已经有来源了' : '', run: () => noSourceMenu([item.id], radial.x, radial.y) },
  ];
  // 桌面版：多一格导入到当前改模工程（desktop.js）
  if (typeof inDesktop !== 'undefined' && inDesktop && typeof deskOpenFlow === 'function') {
    rows.push({ label: desk.current ? '导入到当前工程' : '导入到工程', icon: 'unity', why: guest || !canDownload(item) ? '没有下载权限' : !files.length ? '这个素材没有文件' : '', run: () => deskOpenFlow('import', item) });
  }
  return rows;
}

// 只有一个文件：直接下载（被限量的账号先问能不能开始，和卡片上的下载按钮一样）；好几个：打开详情选
function radialDownload(item) {
  const files = item.files || [];
  if (files.length !== 1) { openDetail(item); return; }
  const link = document.createElement('a');
  link.href = rawURL(item, files[0].n, true);
  link.download = '';
  if (typeof checkDownload === 'function' && me.quota && me.quota.limit) checkDownload({ target: link, preventDefault() {} });
  else link.click();
}

function radialBuild(rows) {
  const n = rows.length, step = 360 / n, { R_IN, R_OUT, GAP } = RADIAL, mid = (R_IN + R_OUT) / 2;
  const rad = (d) => (d - 90) * Math.PI / 180; // 0° 在正上方
  const pt = (r, d) => `${(r * Math.cos(rad(d))).toFixed(2)} ${(r * Math.sin(rad(d))).toFixed(2)}`;
  const sector = (a0, a1, r1, r2) => `M${pt(r2, a0)}A${r2} ${r2} 0 0 1 ${pt(r2, a1)}L${pt(r1, a1)}A${r1} ${r1} 0 0 0 ${pt(r1, a0)}Z`;
  const size = (R_OUT + 14) * 2;
  return `<svg viewBox="${-size / 2} ${-size / 2} ${size} ${size}" width="${size}" height="${size}" aria-hidden="true">
    <circle class="rw-disc" r="${R_OUT + 7}"/>
    <path class="rw-ring" d="${sector(-step / 2 + GAP, step / 2 - GAP, R_OUT + 2, R_OUT + 6)}"/>
    ${rows.map((it, i) => {
      const a = i * step;
      const [x, y] = pt(mid, a).split(' ').map(Number);
      return `<g class="rw-cell${it.why ? ' off' : ''}" data-i="${i}" style="--i:${i}">
        <path class="rw-bg" d="${sector(a - step / 2 + GAP, a + step / 2 - GAP, R_IN, R_OUT)}"/>
        <path class="rw-ico" transform="translate(${(x - 12).toFixed(1)} ${(y - 19).toFixed(1)})" d="${RADIAL_ICON[it.icon]}"/>
        <text x="${x.toFixed(1)}" y="${(y + 17).toFixed(1)}">${esc(it.label)}</text>
      </g>`;
    }).join('')}
    <circle class="rw-hub" r="${R_IN - 6}"/>
    <text class="rw-hub-t" y="-1"></text><text class="rw-hub-s" y="15"></text>
  </svg>`;
}

function radialShow(item, x, y) {
  hideMenu(); // Mac 上右键按下就弹了菜单：换成圆盘
  const rows = radialItems(item);
  const m = RADIAL.R_OUT + 16;
  radial.item = item;
  radial.rows = rows;
  // 离窗口边太近时往里挪，整个圆盘都看得见（窗口比圆盘还小时贴左上）
  radial.x = Math.max(m, Math.min(x, innerWidth - m));
  radial.y = Math.max(m, Math.min(y, innerHeight - m));
  let el = radial.el;
  if (!el) {
    el = radial.el = document.createElement('div');
    el.className = 'rw';
    document.body.appendChild(el);
  }
  el.innerHTML = `<div class="rw-wheel" style="left:${radial.x}px;top:${radial.y}px">${radialBuild(rows)}</div>`;
  radial.cells = [...el.querySelectorAll('.rw-cell')];
  radial.ring = el.querySelector('.rw-ring');
  radial.hubT = el.querySelector('.rw-hub-t');
  radial.hubS = el.querySelector('.rw-hub-s');
  radial.hot = -2;
  radialHot(-1);
  el.hidden = false;
  void el.offsetWidth; // 先落下初始状态，展开动画才播得出来
  el.className = 'rw on';
  radial.open = true;
}

function radialHot(i) {
  if (i === radial.hot) return;
  radial.hot = i;
  const n = radial.rows.length, step = 360 / n;
  radial.cells.forEach((c, k) => c.classList.toggle('hot', k === i));
  if (i < 0) {
    radial.ring.classList.remove('show');
    radial.hubT.textContent = shownTitle(radial.item).slice(0, 8);
    radial.hubS.textContent = '松开取消';
    return;
  }
  // 外圈指示弧按最短方向转过去
  let d = i * step - (radial.ringDeg % 360);
  if (d > 180) d -= 360;
  if (d < -180) d += 360;
  radial.ringDeg += d;
  radial.ring.style.transform = `rotate(${radial.ringDeg}deg)`;
  radial.ring.classList.add('show');
  const row = radial.rows[i];
  radial.hubT.textContent = row.label;
  radial.hubS.textContent = row.why || '松开执行';
}

function radialTrack(x, y) {
  const dx = x - radial.x, dy = y - radial.y;
  if (Math.hypot(dx, dy) < RADIAL.R_IN - 10) { radialHot(-1); return; }
  const n = radial.rows.length;
  const deg = (Math.atan2(dy, dx) * 180 / Math.PI + 90 + 360) % 360;
  radialHot(Math.round(deg / (360 / n)) % n);
}

function radialClose(picked) {
  if (!radial.open) return;
  radial.open = false;
  radial.el.className = 'rw ' + (picked ? 'picked' : 'out');
  setTimeout(() => { if (!radial.open) radial.el.hidden = true; }, 260);
}

function bindRadial() {
  document.addEventListener('pointerdown', (event) => {
    if (event.pointerType !== 'mouse' || event.button !== 2 || !$('detail').hidden) return;
    const card = event.target.closest('.card[data-index]');
    const item = card && state.items[Number(card.dataset.index)];
    radial.start = item ? { x: event.clientX, y: event.clientY, item } : null;
  });
  window.addEventListener('pointermove', (event) => {
    if (radial.open) { radialTrack(event.clientX, event.clientY); return; }
    const s = radial.start;
    if (!s || !(event.buttons & 2)) return;
    if (Math.hypot(event.clientX - s.x, event.clientY - s.y) >= RADIAL.MOVE) {
      radialShow(s.item, s.x, s.y);
      radialTrack(event.clientX, event.clientY);
    }
  });
  window.addEventListener('pointerup', (event) => {
    if (event.button !== 2) return;
    radial.start = null;
    if (!radial.open) return;
    radial.swallow = true; // 接着来的 contextmenu 不弹右键菜单（Windows 上它在松开时才来）
    setTimeout(() => { radial.swallow = false; }, 400);
    const row = radial.rows[radial.hot];
    if (!row) { radialClose(false); return; }
    if (row.why) { toast(row.label + '：' + row.why); radialClose(false); return; }
    radialClose(true);
    row.run();
  });
  // 用了圆盘就不弹右键菜单（捕获阶段，比 menu.js 的先到）
  document.addEventListener('contextmenu', (event) => {
    if (radial.swallow || radial.open) { event.preventDefault(); event.stopImmediatePropagation(); radial.swallow = false; }
  }, true);
  window.addEventListener('keydown', (event) => { if (radial.open && event.key === 'Escape') { radial.start = null; radialClose(false); } });
  window.addEventListener('blur', () => { radial.start = null; radialClose(false); });
}

bindRadial();
