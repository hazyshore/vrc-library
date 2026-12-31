// 工具轮盘：桌面版窗口里按住快捷键呼出，鼠标移到某一格、松开按键就打开那一格。
// 由桌面程序（hotkey.go）在按下时注入当前页面——不管页面是起始页、NAS 上的素材库还是本地素材库，都不用页面自己带。
// 按键由桌面程序截住、页面收不到：按下调 __vrcWheel.open(x, y)（窗口客户区的物理像素），松开调 __vrcWheel.release()。
// 松开时停在中间圆里、或者按 Esc，就是取消；开着时也可以直接点某一格，或按数字键 1～6、←→ 换格、Enter 打开。
// 中心圆边上的小三角跟着光标的角度连续转；所在页面那一格角上有个小点。
// 样式放在 Shadow DOM 里，不受页面样式影响；颜色跟着页面的深浅色（素材库的 data-theme，或者系统设置）。
(() => {
  if (window.__vrcWheel) return;
  const HOME = 'http://wails.localhost/';
  // 顺时针，第一格在正上方。soon：还没做的功能先占位
  const ITEMS = [
    { id: 'projects', label: deskText('Unity 工程'), icon: 'M12 3 4 7.5v9L12 21l8-4.5v-9zM4 7.5 12 12l8-4.5M12 12v9', go: HOME + 'projects' },
    // 起始页不带 ?switch 时会直接打开上次用的素材库（本地的还开着就直接用，登录状态也还在），不停在选择页
    { id: 'modinfo', label: deskText('改模信息'), icon: 'M4 20V10M10 20V4M16 20v-7M22 20H2', go: HOME + 'modinfo' },
    { id: 'library', label: deskText('回到素材库'), icon: 'M4 11.5 12 5l8 6.5M6 10v9h12v-9M10 19v-5h4v5', go: HOME },
    { id: 'switch', label: deskText('切换素材库'), icon: 'M4 8h13l-3.5-3.5M20 16H7l3.5 3.5', go: HOME + '?switch=1' },
    { id: 'ai', label: deskText('AI改模'), icon: 'M12 3l1.8 4.7L18.5 9.5l-4.7 1.8L12 16l-1.8-4.7L5.5 9.5l4.7-1.8zM18 15l.9 2.1L21 18l-2.1.9L18 21l-.9-2.1L15 18l2.1-.9z', go: HOME + 'ai' },
    { id: 'face', label: deskText('捏脸工作台'), icon: 'M12 3a7 7 0 0 0-7 7v2a7 7 0 0 0 14 0v-2a7 7 0 0 0-7-7zM9 10.5h.01M15 10.5h.01M9.5 15c1.5 1 3.5 1 5 0', go: HOME + 'face' },
  ];
  // 现在在哪一格（素材库算「回到素材库」）
  const here = (() => {
    if (!location.href.startsWith(HOME)) return 'library';
    const p = location.pathname.replace(/\/+$/, '');
    return { '/projects': 'projects', '/modinfo': 'modinfo', '/ai': 'ai', '/face': 'face' }[p] || (p === '' && !location.search.includes('switch') ? 'library' : '');
  })();
  const N = ITEMS.length, STEP = 360 / N;
  const R_IN = 58, R_OUT = 150, GAP = 2.2; // 内外半径（px）、格与格之间的缝（度）
  const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches;

  const host = document.createElement('div');
  host.style.cssText = 'position:fixed;inset:0;z-index:2147483647;pointer-events:none;';
  const root = host.attachShadow({ mode: 'open' });
  const rad = (d) => (d - 90) * Math.PI / 180; // 0° 在正上方
  const pt = (r, d) => `${(r * Math.cos(rad(d))).toFixed(2)} ${(r * Math.sin(rad(d))).toFixed(2)}`;
  const sector = (a0, a1, r1, r2) => `M${pt(r2, a0)}A${r2} ${r2} 0 0 1 ${pt(r2, a1)}L${pt(r1, a1)}A${r1} ${r1} 0 0 0 ${pt(r1, a0)}Z`;
  const mid = (R_IN + R_OUT) / 2;

  root.innerHTML = deskMarkup`<style>
    :host { all: initial; }
    .veil { position: fixed; inset: 0; background: var(--veil); opacity: 0; transition: opacity .16s ease-out; }
    .on .veil { opacity: 1; }
    .wheel { position: fixed; width: 340px; height: 340px; margin: -170px 0 0 -170px; pointer-events: auto;
      opacity: 0; transform: scale(.82) rotate(-10deg); transition: opacity .16s ease-out, transform .32s cubic-bezier(.2, 1.3, .35, 1); }
    .on .wheel { opacity: 1; transform: none; }
    /* 圆盘后面先把页面模糊掉：页面上的字、按钮不会透过来干扰（圆盘直径 2 × (R_OUT + 8) = 316px） */
    .wheel::before { content: ""; position: absolute; inset: 12px; border-radius: 50%; backdrop-filter: blur(16px) saturate(1.3); -webkit-backdrop-filter: blur(16px) saturate(1.3); }
    .out .wheel { opacity: 0; transform: scale(.9); transition-duration: .14s; }
    .picked .wheel { opacity: 0; transform: scale(1.08); transition: opacity .2s ease-in .06s, transform .26s ease-out; }
    svg { position: relative; width: 100%; height: 100%; overflow: visible; /* relative：画在模糊层（::before）上面 */ font: 600 12.5px "Segoe UI", "Microsoft YaHei UI", system-ui, sans-serif; }
    .disc { fill: var(--glass); stroke: var(--line); filter: drop-shadow(0 18px 40px rgba(0, 0, 0, .22)); }
    .cell { cursor: pointer; transition: transform .22s cubic-bezier(.2, 1.2, .4, 1); }
    .cell path.bg { fill: var(--cell); transition: fill .15s; }
    .cell .ico { fill: none; stroke: var(--muted); stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; transition: stroke .15s; }
    .cell text { font-size: 11px; fill: var(--ink); text-anchor: middle; transition: fill .15s; }
    .cell.soon text, .cell.soon .ico { opacity: .45; }
    .cell.hot path.bg { fill: var(--accent-soft); }
    .cell.hot:not(.soon) .ico { stroke: var(--accent); }
    .cell.hot:not(.soon) text { fill: var(--accent); }
    .cell { opacity: 0; }
    /* 展开：各格从圆心依次长出来；transform 留给选中时往外探 */
    .cell { scale: .55; transform-box: view-box; transform-origin: 0 0; }
    .on .cell { opacity: 1; scale: 1; transition: opacity .2s ease-out calc(var(--i) * 26ms), scale .34s cubic-bezier(.2, 1.35, .35, 1) calc(var(--i) * 26ms), transform .22s cubic-bezier(.2, 1.2, .4, 1); }
    .cell .here { fill: var(--accent); }
    /* 打开：选中的那格放大，其他格往圆心收 */
    .picked .cell:not(.hot) { opacity: 0; scale: .6; transition: opacity .16s ease-in, scale .2s ease-in; }
    .picked .cell.hot { scale: 1.12; transition: scale .2s cubic-bezier(.2, 1.4, .4, 1); }
    .needle { fill: var(--accent); opacity: 0; transition: opacity .12s; }
    .needle.show { opacity: .9; }
    .hub-g { transform-box: view-box; transform-origin: 0 0; }
    .hub-g.tick { animation: tick .26s cubic-bezier(.2, 1.6, .4, 1); }
    @keyframes tick { 0% { scale: .94; } 100% { scale: 1; } }
    .hub-ico { fill: none; stroke: var(--accent); stroke-width: 1.8; stroke-linecap: round; stroke-linejoin: round; opacity: 0; transition: opacity .12s; }
    .hub-ico.show { opacity: 1; }
    .ring { fill: var(--accent); transform-box: view-box; transform-origin: 0 0; transition: transform .2s cubic-bezier(.3, 1.2, .4, 1), opacity .15s; opacity: 0; }
    .ring.show { opacity: 1; }
    .hub { fill: var(--hub); stroke: var(--line); }
    .hub-t { fill: var(--ink); text-anchor: middle; font-size: 11px; }
    .hub-s { fill: var(--muted); text-anchor: middle; font-size: 10px; font-weight: 500; }
    .flash { fill: var(--accent); opacity: 0; }
    .picked .flash { animation: flash .3s ease-out; }
    @keyframes flash { 0% { opacity: .35; } 100% { opacity: 0; } }
    ${reduce ? '.wheel, .cell, .ring, .veil { transition: opacity .1s !important; transform: none !important; scale: 1 !important; } .hub-g.tick { animation: none; }' : ''}
  </style>
  <div class="box"><div class="veil"></div><div class="wheel">
    <svg viewBox="-170 -170 340 340" aria-label="工具轮盘">
      <circle class="disc" r="${R_OUT + 8}"/>
      <path class="ring" d="${sector(-STEP / 2 + GAP, STEP / 2 - GAP, R_OUT + 3, R_OUT + 7)}"/>
      ${ITEMS.map((it, i) => {
        const a = i * STEP;
        const [x, y] = pt(mid, a).split(' ').map(Number);
        return `<g class="cell${it.soon ? ' soon' : ''}" data-i="${i}" style="--i:${i}">
          <path class="bg" d="${sector(a - STEP / 2 + GAP, a + STEP / 2 - GAP, R_IN, R_OUT)}"/>
          <path class="ico" transform="translate(${(x - 12).toFixed(1)} ${(y - 20).toFixed(1)})" d="${it.icon}"/>
          <text x="${x.toFixed(1)}" y="${(y + 18).toFixed(1)}">${it.label}</text>
          ${it.id === here ? deskMarkup`<circle class="here" cx="${pt(R_OUT - 11, a - STEP / 2 + 9).split(' ')[0]}" cy="${pt(R_OUT - 11, a - STEP / 2 + 9).split(' ')[1]}" r="3.2"><title>当前页面</title></circle>` : ''}
        </g>`;
      }).join('')}
      <path class="needle" d="M0 ${-(R_IN - 1)}L-5 ${-(R_IN - 9)}L5 ${-(R_IN - 9)}Z"/>
      <g class="hub-g"><circle class="hub" r="${R_IN - 6}"/>
      <path class="hub-ico" transform="translate(-9 -34) scale(.75)" d=""/>
      <text class="hub-t" y="2"></text><text class="hub-s" y="18"></text></g>
      <circle class="flash" r="${R_OUT + 8}"/>
    </svg></div></div>`;

  const box = root.querySelector('.box');
  const wheel = root.querySelector('.wheel');
  const ring = root.querySelector('.ring');
  const cells = [...root.querySelectorAll('.cell')];
  const hubT = root.querySelector('.hub-t'), hubS = root.querySelector('.hub-s');
  const hubG = root.querySelector('.hub-g'), hubIco = root.querySelector('.hub-ico'), needle = root.querySelector('.needle');
  const hereLabel = (ITEMS.find((it) => it.id === here) || {}).label;
  let open = false, cx = 0, cy = 0, hot = -1, ringDeg = 0, closing = 0;

  function palette() {
    const t = document.documentElement.dataset.theme;
    const dark = t === 'dark' || (t !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches);
    const v = dark
      ? { veil: 'rgba(8, 9, 12, .32)', glass: 'rgba(32, 33, 38, .86)', cell: 'rgba(255, 255, 255, .04)', hub: 'rgba(22, 23, 27, .92)', line: 'rgba(236, 236, 239, .12)', ink: '#ececef', muted: '#a4a7b0', accent: '#6db0fb', 'accent-soft': 'rgba(109, 176, 251, .18)' }
      : { veil: 'rgba(20, 24, 32, .14)', glass: 'rgba(255, 255, 255, .88)', cell: 'rgba(29, 33, 40, .025)', hub: 'rgba(255, 255, 255, .96)', line: 'rgba(29, 33, 40, .1)', ink: '#1d2128', muted: '#6b7280', accent: '#2f7fe0', 'accent-soft': 'rgba(47, 127, 224, .12)' };
    for (const [k, val] of Object.entries(v)) box.style.setProperty('--' + k, val);
  }

  function setHot(i) {
    if (i === hot) return;
    hot = i;
    cells.forEach((c, k) => {
      c.classList.toggle('hot', k === i);
      // 选中的那格沿自己的方向往外探一点
      const [dx, dy] = k === i && !reduce ? pt(7, k * STEP).split(' ') : [0, 0];
      c.style.transform = `translate(${dx}px, ${dy}px)`;
    });
    if (i < 0) {
      ring.classList.remove('show');
      hubIco.classList.remove('show');
      hubT.textContent = hereLabel ? (document.documentElement.lang.startsWith('zh') ? deskText('当前：') : '') + hereLabel : deskText('工具');
      hubS.textContent = deskText('松开取消');
      return;
    }
    // 换格时中心圆轻轻弹一下，中间换成这一格的图标
    hubIco.setAttribute('d', ITEMS[i].icon);
    hubIco.classList.add('show');
    if (!reduce) { hubG.classList.remove('tick'); void hubG.getBBox(); hubG.classList.add('tick'); }
    // 外圈的指示弧转到这一格：按最短方向累加角度，不会从 350° 绕一大圈回到 10°
    let d = i * STEP - (ringDeg % 360);
    if (d > 180) d -= 360;
    if (d < -180) d += 360;
    ringDeg += d;
    ring.style.transform = `rotate(${ringDeg}deg)`;
    ring.classList.add('show');
    hubT.textContent = ITEMS[i].label;
    hubS.textContent = ITEMS[i].soon ? deskText('即将推出') : ITEMS[i].id === here ? deskText('就是这一页') : deskText('松开打开');
  }

  // 鼠标离中心不到内圈时不选；否则按角度落在哪一格
  function track(x, y) {
    const dx = x - cx, dy = y - cy;
    const deg = (Math.atan2(dy, dx) * 180 / Math.PI + 90 + 360) % 360;
    // 小三角跟着光标的角度连续转（不对齐到格子），离中心太近时藏起来
    const near = Math.hypot(dx, dy) < R_IN - 10;
    needle.style.transform = `rotate(${deg}deg)`;
    needle.classList.toggle('show', !near);
    if (near) { setHot(-1); return; }
    setHot(Math.round(deg / STEP) % N);
  }
  const onMove = (e) => { if (open) track(e.clientX, e.clientY); };
  // 开着时的键盘：Esc 取消；数字键直接打开那一格；←→ 换格；Enter 打开
  const onKey = (e) => {
    if (!open) return;
    let used = true;
    if (e.key === 'Escape') close();
    else if (/^[1-9]$/.test(e.key) && Number(e.key) <= N) { setHot(Number(e.key) - 1); pick(); }
    else if (e.key === 'ArrowRight' || e.key === 'ArrowDown') setHot((Math.max(hot, -1) + 1) % N);
    else if (e.key === 'ArrowLeft' || e.key === 'ArrowUp') setHot((Math.max(hot, 0) - 1 + N) % N);
    else if (e.key === 'Enter' && hot >= 0) pick();
    else used = false;
    if (used) { e.preventDefault(); e.stopPropagation(); }
  };
  const onClick = (e) => {
    if (!open) return;
    e.preventDefault();
    e.stopPropagation();
    const cell = e.composedPath().find((n) => n.classList && n.classList.contains('cell'));
    if (cell) { setHot(Number(cell.dataset.i)); pick(); } else close();
  };

  function show(px, py) {
    clearTimeout(closing);
    palette();
    const s = devicePixelRatio || 1;
    // 轮盘出现在光标处；离窗口边太近时往里挪，整个轮盘都看得见
    const m = R_OUT + 14;
    cx = Math.min(Math.max(px / s, m), innerWidth - m);
    cy = Math.min(Math.max(py / s, m), innerHeight - m);
    if (px < 0 || py < 0 || !(cx > 0 && cy > 0)) { cx = innerWidth / 2; cy = innerHeight / 2; } // 光标不在窗口里（从 Unity 切过来）
    wheel.style.left = cx + 'px';
    wheel.style.top = cy + 'px';
    if (!host.isConnected) document.documentElement.appendChild(host);
    host.style.pointerEvents = 'auto';
    box.className = 'box';
    hot = -2;
    setHot(-1);
    needle.classList.remove('show');
    void wheel.offsetWidth; // 先落下初始状态，展开动画才播得出来
    box.className = 'box on';
    open = true;
    // 光标本来就不在中心（轮盘被挪进来了）：按现在的位置先选一次
    if (px >= 0 && py >= 0 && (px / s !== cx || py / s !== cy)) track(px / s, py / s);
  }

  function close(cls = 'out') {
    if (!open) return;
    open = false;
    box.className = 'box ' + cls;
    host.style.pointerEvents = 'none';
    closing = setTimeout(() => host.remove(), 320);
  }

  function pick() {
    const it = ITEMS[hot];
    if (!it || it.soon) {
      // 占位的格子：轻轻抖一下，不关
      if (it && !reduce) wheel.animate([{ translate: '0 0' }, { translate: '-5px 0' }, { translate: '5px 0' }, { translate: '0 0' }], { duration: 220 });
      if (!it) close();
      return false;
    }
    close('picked');
    if (it.id === here && it.id !== 'library') return true; // 就在这一页：收起就好
    setTimeout(() => { location.href = it.go; }, reduce ? 0 : 180);
    return true;
  }

  window.addEventListener('mousemove', onMove, true);
  window.addEventListener('keydown', onKey, true);
  root.addEventListener('click', onClick);
  window.__vrcWheel = {
    open: show,
    // 松开按键：停在哪一格就打开哪一格；占位的格子当作取消
    release() {
      if (!open) return;
      if (hot < 0 || ITEMS[hot].soon) close();
      else pick();
    },
  };
})();
