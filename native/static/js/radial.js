'use strict';
// 素材圆盘：在素材卡片上按住右键拖动，按下的地方弹出圆盘；鼠标往哪个方向就选中哪一格，松开右键执行。
// 只是右键单击（没拖动）照旧弹右键菜单（menu.js）。只认鼠标，触屏不管（长按菜单在 drag.js）。
// 格子：收藏、魔法咒语、下载、在 BOOTH 上找（已绑的是「在 BOOTH 打开」）、标记为无公开来源；做不了的格子变灰，停上去说明原因。
// 动效（0.148.17，和桌面版工具轮盘一样的手感）：各格从圆心依次长出来，中心圆边上的小三角跟着鼠标角度转，
// 没选格子时中心显示素材封面，换格时中心弹一下换成那一格的图标，选中格往外探出；松开执行时选中格放大、其余收回圆心，
// 停在灰掉的格子上那格抖一下；按住拖的那张卡片带描边、其余卡片变暗；每个动作执行时卡片上有自己的反馈（radialFx）。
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
const radial = { el: null, item: null, card: null, cells: [], hot: -1, open: false, start: null, x: 0, y: 0, swallow: false, ringDeg: 0 };
const radialCalm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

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
      const ux = Math.cos(rad(a)) * 6, uy = Math.sin(rad(a)) * 6; // 选中时往外探出 6px
      return `<g class="rw-cell${it.why ? ' off' : ''}" data-i="${i}" style="--i:${i};--dx:${ux.toFixed(1)}px;--dy:${uy.toFixed(1)}px">
        <path class="rw-bg" d="${sector(a - step / 2 + GAP, a + step / 2 - GAP, R_IN, R_OUT)}"/>
        <path class="rw-ico" transform="translate(${(x - 12).toFixed(1)} ${(y - 19).toFixed(1)})" d="${RADIAL_ICON[it.icon]}"/>
        <text x="${x.toFixed(1)}" y="${(y + 17).toFixed(1)}">${esc(it.label)}</text>
      </g>`;
    }).join('')}
    <path class="rw-needle" d="M0 ${-(R_IN - 1)}L-5 ${-(R_IN - 9)}L5 ${-(R_IN - 9)}Z"/>
    <g class="rw-hub-g">
      <circle class="rw-hub" r="${R_IN - 6}"/>
      <clipPath id="rwHubClip"><circle r="${R_IN - 8}"/></clipPath>
      <image class="rw-hub-cover" x="${-(R_IN - 8)}" y="${-(R_IN - 8)}" width="${(R_IN - 8) * 2}" height="${(R_IN - 8) * 2}" preserveAspectRatio="xMidYMid slice" clip-path="url(#rwHubClip)"/>
      <path class="rw-hub-ico" transform="translate(-9 -30) scale(.75)" d=""/>
      <text class="rw-hub-t" y="2"></text><text class="rw-hub-s" y="17"></text>
    </g>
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
  radial.hubG = el.querySelector('.rw-hub-g');
  radial.hubIco = el.querySelector('.rw-hub-ico');
  radial.needle = el.querySelector('.rw-needle');
  // 中心圆：没选格子时显示这个素材的封面，确认右键的是哪一个
  const cover = el.querySelector('.rw-hub-cover');
  if (item.cover) cover.setAttribute('href', thumbURL(item, item.cover, 160));
  else cover.remove();
  el.classList.toggle('has-cover', !!item.cover);
  // 被拖的卡片描边，其余卡片变暗
  radialSpot(radial.card = radial.start?.card || null);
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
  radial.el.classList.toggle('picking', i >= 0);
  if (i < 0) {
    radial.ring.classList.remove('show');
    radial.hubIco.setAttribute('d', '');
    radial.hubT.textContent = radial.item.cover ? '' : shownTitle(radial.item).slice(0, 8);
    radial.hubS.textContent = radial.item.cover ? '' : '松开取消';
    return;
  }
  // 换格：中心圆弹一下，换成这一格的图标；灰掉的格子抖一下
  const row0 = radial.rows[i];
  radial.hubIco.setAttribute('d', RADIAL_ICON[row0.icon] || '');
  if (!radialCalm()) {
    radial.hubG.classList.remove('tick'); void radial.hubG.getBBox(); radial.hubG.classList.add('tick');
    if (row0.why) { const c = radial.cells[i]; c.classList.remove('shake'); void c.getBBox(); c.classList.add('shake'); }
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
  const deg = (Math.atan2(dy, dx) * 180 / Math.PI + 90 + 360) % 360;
  const near = Math.hypot(dx, dy) < RADIAL.R_IN - 10;
  radial.needle.style.transform = `rotate(${deg}deg)`; // 小三角跟着鼠标的角度连续转（不对齐到格子）
  radial.needle.classList.toggle('show', !near);
  if (near) { radialHot(-1); return; }
  const n = radial.rows.length;
  radialHot(Math.round(deg / (360 / n)) % n);
}

function radialClose(picked) {
  if (!radial.open) return;
  radial.open = false;
  radial.el.classList.remove('on');
  radial.el.classList.add(picked ? 'picked' : 'out');
  radialSpot(null);
  setTimeout(() => { if (!radial.open) radial.el.hidden = true; }, 260);
}

// radialSpot：被拖的卡片描边，其余卡片变暗（card 为空时恢复）
function radialSpot(card) {
  document.querySelectorAll('.card.rw-focus').forEach((c) => c.classList.remove('rw-focus'));
  document.body.classList.toggle('rw-dim', !!card && !radialCalm());
  if (card) card.classList.add('rw-focus');
}

// radialCellCenter：第 i 格的中心在屏幕上的位置（反馈动效从这里出发）
function radialCellCenter(i) {
  const n = radial.rows.length, a = (i * 360 / n - 90) * Math.PI / 180, r = (RADIAL.R_IN + RADIAL.R_OUT) / 2;
  return { x: radial.x + Math.cos(a) * r, y: radial.y + Math.sin(a) * r };
}

// radialStamp：标好无公开来源后，在还看得见的那几张卡片上盖一个「已标记」印章（一次标很多个时只盖前 6 张）
function radialStamp(ids) {
  if (radialCalm()) return;
  const cards = ids.map((id) => state.items.findIndex((i) => i.id === id)).filter((i) => i >= 0)
    .map((i) => document.querySelector(`.card[data-index="${i}"]`)).filter(Boolean).slice(0, 6);
  for (const card of cards) {
    const box = card.getBoundingClientRect();
    if (box.bottom < 0 || box.top > innerHeight) continue;
    const stamp = document.createElement('div');
    stamp.className = 'rw-fx rw-fx-stamp';
    stamp.textContent = '已标记';
    stamp.style.left = box.left + box.width / 2 + 'px'; stamp.style.top = box.top + box.width * 0.45 + 'px';
    document.body.appendChild(stamp);
    stamp.animate([{ transform: 'translate(-50%,-50%) rotate(-12deg) scale(1.8)', opacity: 0 }, { transform: 'translate(-50%,-50%) rotate(-12deg) scale(1)', opacity: 1, offset: 0.25 }, { transform: 'translate(-50%,-50%) rotate(-12deg) scale(1)', opacity: 1, offset: 0.75 }, { transform: 'translate(-50%,-50%) rotate(-12deg) scale(1)', opacity: 0 }], { duration: 1100, easing: 'ease-out' })
      .finished.catch(() => {}).finally(() => stamp.remove());
  }
}

// radialFx：执行时卡片上的反馈。收藏：星星飞到卡片右上角，落下时迸出小星（取消收藏：灰星掉下去）；
// 下载：箭头从卡片飞向右上角；魔法咒语：卡片四周闪一圈光点；标记无公开来源：选好原因、标好后盖「已标记」印章（radialStamp）；
// 在 BOOTH 上找 / 打开：卡片轻轻弹一下。减少动态效果时不播。
function radialFx(kind, card, item, from) {
  if (radialCalm() || !card || !card.isConnected) return;
  const box = card.getBoundingClientRect();
  const make = (cls, html, x, y) => {
    const el = document.createElement('div');
    el.className = 'rw-fx ' + cls;
    el.innerHTML = html;
    el.style.left = x + 'px'; el.style.top = y + 'px';
    document.body.appendChild(el);
    return el;
  };
  const svg = (d, cls = '') => `<svg viewBox="0 0 24 24" class="${cls}"><path d="${d}"/></svg>`;
  const done = (anim, el) => anim.finished.catch(() => {}).finally(() => el.remove());
  if (kind === 'star') {
    const fav = !item.fav; // 执行前的状态：没收藏的这次是收藏
    const tx = box.right - 22, ty = box.top + 22;
    if (fav) {
      const star = make('rw-fx-star', svg(RADIAL_ICON.star), from.x, from.y);
      const anim = star.animate([{ transform: 'translate(-50%,-50%) scale(1)', offset: 0 }, { transform: `translate(calc(${tx - from.x}px - 50%), calc(${ty - from.y - 40}px - 50%)) scale(1.3)`, offset: 0.55 }, { transform: `translate(calc(${tx - from.x}px - 50%), calc(${ty - from.y}px - 50%)) scale(.9)` }], { duration: 560, easing: 'cubic-bezier(.3,.7,.4,1)' });
      done(anim, star).then(() => {
        for (let k = 0; k < 7; k++) {
          const a = k / 7 * Math.PI * 2, s = make('rw-fx-spark', svg(RADIAL_ICON.star), tx, ty);
          done(s.animate([{ transform: 'translate(-50%,-50%) scale(.6)', opacity: 1 }, { transform: `translate(calc(${Math.cos(a) * 34}px - 50%), calc(${Math.sin(a) * 34}px - 50%)) scale(.2) rotate(90deg)`, opacity: 0 }], { duration: 520, easing: 'ease-out' }), s);
        }
      });
    } else {
      const star = make('rw-fx-star off', svg(RADIAL_ICON.star), tx, ty);
      done(star.animate([{ transform: 'translate(-50%,-50%) rotate(0)', opacity: 1 }, { transform: 'translate(-50%, 60px) rotate(40deg)', opacity: 0 }], { duration: 600, easing: 'cubic-bezier(.5,0,.8,.5)' }), star);
    }
  } else if (kind === 'download') {
    const sx = box.left + box.width / 2, sy = box.top + box.height / 2;
    const arrow = make('rw-fx-arrow', svg(RADIAL_ICON.download), sx, sy);
    done(arrow.animate([{ transform: 'translate(-50%,-50%) scale(1.2)', opacity: 1 }, { transform: `translate(calc(${innerWidth - 40 - sx}px - 50%), calc(${30 - sy}px - 50%)) scale(.5)`, opacity: 0.2 }], { duration: 700, easing: 'cubic-bezier(.5,0,.3,1)' }), arrow);
  } else if (kind === 'spell') {
    const cx = box.left + box.width / 2, cy = box.top + box.height / 2, r = Math.min(box.width, box.height) / 2;
    for (let k = 0; k < 12; k++) {
      const a = k / 12 * Math.PI * 2, s = make('rw-fx-dot', '', cx + Math.cos(a) * r * 0.6, cy + Math.sin(a) * r * 0.6);
      done(s.animate([{ transform: 'translate(-50%,-50%) scale(0)', opacity: 1 }, { transform: `translate(calc(${Math.cos(a) * r * 0.5}px - 50%), calc(${Math.sin(a) * r * 0.5}px - 50%)) scale(1)`, opacity: 0 }], { duration: 650, delay: k * 18, easing: 'ease-out', fill: 'backwards' }), s);
    }
  } else if (kind === 'nosource') {
    // 标记要先选原因：印章等标好了再盖（radialStamp，sources.js 的 setNoSource 里调）
  } else {
    card.animate([{ transform: 'scale(1)' }, { transform: 'scale(1.04)' }, { transform: 'scale(1)' }], { duration: 300, easing: 'cubic-bezier(.2,1.4,.4,1)' });
  }
}

function bindRadial() {
  document.addEventListener('pointerdown', (event) => {
    if (event.pointerType !== 'mouse' || event.button !== 2 || !$('detail').hidden) return;
    const card = event.target.closest('.card[data-index]');
    const item = card && state.items[Number(card.dataset.index)];
    radial.start = item ? { x: event.clientX, y: event.clientY, item, card } : null;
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
    const card = radial.card, item = radial.item, at = radialCellCenter(radial.hot);
    radialClose(true);
    radialFx(row.icon, card, item, at);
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
