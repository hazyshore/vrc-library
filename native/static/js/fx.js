'use strict';
// 界面上的小交互：模型头像（适配模型菜单、选中标签、分类树、子分类卡片）、卡片划过换图、
// 卡片上的快捷按钮（下载 / 移动）、打开详情时从卡片放大。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 模型头像 ---------- */

function avatarInfo(name) {
  return (state.avatars || []).find((a) => a.name === name) || null;
}

// 模型文件夹（树路径）→ 模型
function avatarByDir(path) {
  if (!avatarByDir.map || avatarByDir.src !== state.avatars) {
    avatarByDir.src = state.avatars;
    avatarByDir.map = new Map((state.avatars || []).filter((a) => a.dir).map((a) => [a.dir, a]));
  }
  return avatarByDir.map.get(path) || null;
}

// 没有封面时用名字首字的彩色圆
function avatarHue(name) {
  let h = 0;
  for (const ch of name) h = (h * 31 + ch.codePointAt(0)) % 360;
  return h;
}

function avatarFace(a, width, cls) {
  const name = a ? a.name : '';
  if (a && a.coverId) {
    return `<span class="ava-face ${cls || ''}"><img src="${thumbURL({ id: a.coverId }, a.cover, width || 96)}" alt="" loading="lazy" decoding="async" onload="this.classList.add('loaded')"></span>`;
  }
  const letter = [...(name || '?')][0].toUpperCase();
  return `<span class="ava-face ava-letter ${cls || ''}" style="--hue:${avatarHue(name)}">${esc(letter)}</span>`;
}

// 顶部「适配模型」按钮和列表上方的「适配 xx ×」带上头像
function renderAvatarChip() {
  const name = state.avatar;
  const a = name && name !== '@mine' ? avatarInfo(name) : null;
  const chip = $('avatarChip');
  chip.hidden = !name;
  chip.innerHTML = name ? `${a ? avatarFace(a, 64, 'sm') : ''}适配 ${esc(avatarLabel(name))}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>` : '';
  chip.classList.toggle('with-face', Boolean(a));
  chip.setAttribute('aria-label', name ? `取消适配 ${avatarLabel(name)} 的筛选` : '');
  const btn = $('avatarBtn');
  const old = btn.querySelector('.ava-face');
  if (old) old.remove();
  btn.querySelector('svg').hidden = Boolean(a);
  if (a) btn.insertAdjacentHTML('afterbegin', avatarFace(a, 64, 'sm'));
}

// 适配模型菜单右边的预览：大头像、素材构成（点类型直接筛「这个模型的这类素材」）
function renderAvatarPreview(name) {
  const box = $('avatarPreview');
  if (!box) return;
  const a = avatarInfo(name);
  if (!a) {
    box.innerHTML = '<p class="ava-preview-hint">鼠标移到模型上看预览</p>';
    return;
  }
  if (box.dataset.name === name) return;
  box.dataset.name = name;
  const big = a.coverId
    ? `<img src="${thumbURL({ id: a.coverId }, a.cover, 480)}" alt="" decoding="async" onload="this.classList.add('loaded')">`
    : `<span class="ava-letter" style="--hue:${avatarHue(a.name)}">${esc([...a.name][0].toUpperCase())}</span>`;
  const types = (a.types || []).map((t) => `<button type="button" data-ava-cat="${esc(t.name)}" data-ava-name="${esc(a.name)}">${esc(t.name)}<span>${t.count.toLocaleString()}</span></button>`).join('');
  box.innerHTML = `
    <div class="ava-preview-img">${big}</div>
    <div class="ava-preview-name"><b>${esc(a.name)}</b>${a.ja ? `<span>${esc(a.ja)}</span>` : ''}</div>
    <div class="ava-preview-count">${a.count.toLocaleString()} 个素材${a.mine ? ' · 我的模型' : ''}</div>
    ${types ? `<div class="ava-preview-types">${types}</div>` : ''}`;
}

function bindAvatarFx() {
  const pop = $('avatarPop');
  const show = (event) => {
    const b = event.target.closest('[data-avatar]');
    if (b && b.dataset.avatar && b.dataset.avatar !== '@mine') renderAvatarPreview(b.dataset.avatar);
  };
  pop.addEventListener('pointerover', show);
  pop.addEventListener('focusin', show);
  pop.addEventListener('click', (event) => {
    const t = event.target.closest('[data-ava-cat]');
    if (!t) return;
    event.stopPropagation();
    state.ctags = [];
    state.cat = t.dataset.avaCat;
    setAvatar(t.dataset.avaName);
  });
}

/* ---------- 卡片：划过换图、快捷按钮 ---------- */

const SCRUB_MAX = 8;

function quickButtons(item) {
  const out = [];
  if (canDownload(item) && item.files && item.files.length) {
    out.push(item.files.length === 1
      ? `<a class="quick-btn" href="${rawURL(item, item.files[0].n, true)}" download data-quick title="下载 ${esc(item.files[0].n)}" aria-label="下载">${QUICK_ICON.download}</a>`
      : `<button class="quick-btn" type="button" data-quick="files" title="下载（有 ${item.files.length} 个文件，打开详情选择）" aria-label="下载">${QUICK_ICON.download}</button>`);
  }
  if (can('organize') && !(item.parts && item.parts.length)) {
    out.push(`<button class="quick-btn" type="button" data-quick="move" title="移动到…" aria-label="移动到…">${QUICK_ICON.move}</button>`);
  }
  return out.length ? `<span class="quick">${out.join('')}</span>` : '';
}

const QUICK_ICON = {
  download: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 19h14"/></svg>',
  move: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7.5V18a1.5 1.5 0 0 0 1.5 1.5h13A1.5 1.5 0 0 0 20 18V9.5A1.5 1.5 0 0 0 18.5 8H12l-2-2.5H5.5A1.5 1.5 0 0 0 4 7v.5"/><path d="M10 13.5h6m-2.5-2.5 2.5 2.5-2.5 2.5"/></svg>',
};

function scrubImages(item) {
  const imgs = (item.images || []).slice(0, SCRUB_MAX);
  if (item.cover && !imgs.includes(item.cover)) imgs.unshift(item.cover);
  return imgs;
}

function bindCardFx() {
  const grid = $('grid');
  let current = null; // { cover, item, imgs, at }

  const reset = () => {
    if (!current) return;
    const img = current.cover.querySelector('img');
    if (img && current.item.cover) img.src = thumbURL(current.item, current.item.cover, 360);
    const dots = current.cover.querySelector('.scrub-dots');
    if (dots) dots.remove();
    current = null;
  };

  grid.addEventListener('pointermove', (event) => {
    if (event.pointerType !== 'mouse' || event.buttons) return;
    const cover = event.target.closest('.card[data-index] .cover');
    if (!cover || event.target.closest('.quick, .fav-btn, .booth-link, .dup-badge')) { if (!cover) reset(); return; }
    if (!current || current.cover !== cover) {
      reset();
      const item = state.items[Number(cover.closest('.card').dataset.index)];
      const img = cover.querySelector('img');
      if (!item || !img) return;
      const imgs = scrubImages(item);
      if (imgs.length < 2) return;
      current = { cover, item, imgs, at: Math.max(0, imgs.indexOf(item.cover)) };
      for (const n of imgs) { const pre = new Image(); pre.src = thumbURL(item, n, 360); }
      cover.insertAdjacentHTML('beforeend', `<span class="scrub-dots">${imgs.map(() => '<i></i>').join('')}</span>`);
    }
    const rect = cover.getBoundingClientRect();
    const at = Math.min(current.imgs.length - 1, Math.max(0, Math.floor(((event.clientX - rect.left) / rect.width) * current.imgs.length)));
    const dots = cover.querySelectorAll('.scrub-dots i');
    dots.forEach((d, i) => d.classList.toggle('on', i === at));
    if (at === current.at && cover.querySelector('img').dataset.scrub) return;
    current.at = at;
    const img = cover.querySelector('img');
    img.dataset.scrub = '1';
    img.src = thumbURL(current.item, current.imgs[at], 360);
  });
  grid.addEventListener('pointerleave', reset);
  grid.addEventListener('dragstart', reset);

  // 快捷按钮：先于打开详情处理
  grid.addEventListener('click', (event) => {
    const q = event.target.closest('[data-quick]');
    if (!q) return;
    event.stopPropagation();
    const item = state.items[Number(q.closest('.card').dataset.index)];
    if (!item) return;
    if (q.dataset.quick === 'move') { event.preventDefault(); openMover([item.id], item.path); return; }
    if (q.dataset.quick === 'files') { event.preventDefault(); openDetail(item); return; }
    checkDownload(event); // 限量账号先问能不能开始；不限量时照常下载
  }, true);
}

/* ---------- 打开详情：从卡片放大 ---------- */

function bindDetailZoom() {
  const open = openDetail;
  const reduce = window.matchMedia('(prefers-reduced-motion: reduce)');
  // eslint-disable-next-line no-global-assign
  openDetail = function (item, attempt) {
    const wasHidden = $('detail').hidden;
    const result = open.apply(this, arguments);
    if (!attempt && wasHidden && item && !reduce.matches) {
      const at = state.items.indexOf(item);
      const card = at >= 0 && document.querySelector(`.card[data-index="${at}"] .cover`);
      const panel = $('detailPanel');
      if (card) {
        const r = card.getBoundingClientRect();
        const p = panel.getBoundingClientRect();
        panel.style.transformOrigin = `${r.left + r.width / 2 - p.left}px ${r.top + r.height / 2 - p.top}px`;
      } else {
        panel.style.transformOrigin = '';
      }
      panel.classList.remove('zoom-in');
      void panel.offsetWidth; // 重新开始动画
      panel.classList.add('zoom-in');
    }
    return result;
  };
  $('detailPanel').addEventListener('animationend', (event) => {
    if (event.animationName === 'detail-zoom') $('detailPanel').classList.remove('zoom-in');
  });
}

/* ---------- 移动：卡片缩小飞向目标分类 ---------- */

// 目标：左侧分类树里的那一项 / 上面的子分类 / 路径；都看不见时飞向左侧分类栏（手机上飞向顶部）
function moveTargetRect(path) {
  const visible = (el) => {
    if (!el) return null;
    const r = el.getBoundingClientRect();
    return r.width && r.height && r.bottom > 0 && r.top < innerHeight && r.right > 0 && r.left < innerWidth ? r : null;
  };
  const sel = `[data-dir="${CSS.escape(path)}"]`;
  for (const scope of ['#tree', '#subdirs', '#crumbs']) {
    const r = visible(document.querySelector(`${scope} ${sel}`));
    if (r) return r;
  }
  // 往上找最近的、能看见的上层分类
  const parts = path.split('/');
  for (let i = parts.length - 1; i > 0; i--) {
    const r = visible(document.querySelector(`#tree [data-dir="${CSS.escape(parts.slice(0, i).join('/'))}"]`));
    if (r) return r;
  }
  return visible(document.querySelector('.sidebar')) || { left: innerWidth / 2 - 20, top: 0, width: 40, height: 40 };
}

// total：一共移了几个（看不见的卡片也算），落地时目标分类的数字加这么多
function flyCardsTo(cards, path, total) {
  if (!cards.length || window.matchMedia('(prefers-reduced-motion: reduce)').matches || !Element.prototype.animate) {
    if (total) bumpTarget(path, total);
    return;
  }
  const to = moveTargetRect(path);
  const tx = to.left + to.width / 2;
  const ty = to.top + to.height / 2;
  cards.slice(0, 8).forEach((card, i) => {
    const img = card.querySelector('.cover img, .cover .placeholder');
    const from = (img || card).getBoundingClientRect();
    if (!from.width) return;
    const ghost = document.createElement('div');
    ghost.className = 'fly-ghost';
    if (img && img.tagName === 'IMG') ghost.style.backgroundImage = `url("${img.src}")`;
    Object.assign(ghost.style, { left: `${from.left}px`, top: `${from.top}px`, width: `${from.width}px`, height: `${from.height}px` });
    document.body.appendChild(ghost);
    const dx = tx - (from.left + from.width / 2);
    const dy = ty - (from.top + from.height / 2);
    const scale = Math.max(0.08, 36 / from.width);
    ghost.animate([
      { transform: 'translate(0, 0) scale(1)', opacity: 1, borderRadius: '10px' },
      { transform: `translate(${dx * 0.5}px, ${dy * 0.5 - 40}px) scale(${(1 + scale) / 2})`, opacity: 0.95, offset: 0.55 },
      { transform: `translate(${dx}px, ${dy}px) scale(${scale})`, opacity: 0.2, borderRadius: '50%' },
    ], { duration: 520 + i * 40, delay: i * 50, easing: 'cubic-bezier(.45, 0, .25, 1)', fill: 'forwards' }).finished
      .catch(() => {}).finally(() => {
        ghost.remove();
        const target = document.querySelector(`#tree [data-dir="${CSS.escape(path)}"], #subdirs [data-dir="${CSS.escape(path)}"]`);
        if (target && i === Math.min(cards.length, 8) - 1) {
          target.classList.remove('fly-hit');
          void target.offsetWidth;
          target.classList.add('fly-hit');
        }
        if (i === Math.min(cards.length, 8) - 1) bumpTarget(path, total || cards.length);
      });
  });
}

/* ---------- 收藏：星标弹一下（setFavorite 刷新卡片后调用） ---------- */

// 收藏：弹一下再迸出几颗金色小星；取消收藏：缩一下
function popFav(item) {
  const at = state.items.indexOf(item);
  const btns = [document.querySelector(`.fav-btn[data-fav="${at}"]`), document.querySelector('#detailActions [data-fav-detail]')];
  let burst = false;
  for (const b of btns) {
    if (!b || (b.matches('[data-fav-detail]') && state.detail !== item)) continue;
    b.classList.remove('pop', 'unpop');
    void b.offsetWidth;
    b.classList.add(item.fav ? 'pop' : 'unpop');
    if (item.fav && !burst && b.getBoundingClientRect().width) {
      burst = true;
      const svg = b.querySelector('svg') || b;
      starBurst(svg);
    }
  }
}

function starBurst(el) {
  if (typeof sparkleBurst !== 'function') return;
  const r = el.getBoundingClientRect();
  sparkleBurst(r.left + r.width / 2, r.top + r.height / 2, 9, 0.45);
}

/* ---------- 得分飘字：在刚才操作的位置飘出「+N 贡献」 ---------- */

const lastPoint = { x: 0, y: 0, at: 0 };

function rememberPoint(event) {
  if (event.clientX || event.clientY) Object.assign(lastPoint, { x: event.clientX, y: event.clientY, at: Date.now() });
}

function pointsAnchor(url) {
  const shown = (el) => {
    const r = el && !el.hidden && el.getBoundingClientRect();
    return r && r.width && r.bottom > 0 && r.top < innerHeight ? r : null;
  };
  if (url.includes('api/upload')) {
    const r = shown($('uploadDialog').hidden ? null : $('uploadTitle')) || shown($('uploadFloat')) || shown($('uploadBtn'));
    if (r) return { x: r.left + r.width / 2, y: r.top };
  }
  if (Date.now() - lastPoint.at < 15000) return { x: lastPoint.x, y: lastPoint.y - 12 };
  return { x: innerWidth / 2, y: innerHeight - 90 };
}

let pointsStack = 0;
function showPoints(n, url) {
  const at = pointsAnchor(url);
  const el = document.createElement('div');
  el.className = 'pts-float';
  el.innerHTML = `+${n}<small>贡献</small>`;
  const lift = pointsStack++ * 22; // 连着得分时往上错开，不叠在一起
  setTimeout(() => { pointsStack = Math.max(0, pointsStack - 1); }, 700);
  el.style.left = `${Math.min(Math.max(at.x, 40), innerWidth - 40)}px`;
  el.style.top = `${Math.max(at.y - lift, 30)}px`;
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 1600);
}

/* ---------- 移动落地：目标分类的数字跳一下，旁边飘一个「+N」 ---------- */

function bumpTarget(path, n) {
  const sel = `[data-dir="${CSS.escape(path)}"]`;
  for (const target of document.querySelectorAll(`#tree ${sel}, #subdirs ${sel}`)) {
    const count = target.querySelector('.node-count, small');
    // 数字本身由 loadTree 更新（服务器回来可能比动画落地还早），这里只让它跳一下
    if (count) {
      count.classList.remove('count-bump');
      void count.offsetWidth;
      count.classList.add('count-bump');
    }
    const r = target.getBoundingClientRect();
    if (!r.width || matchMedia('(prefers-reduced-motion: reduce)').matches) continue;
    const tag = document.createElement('div');
    tag.className = 'move-plus';
    tag.textContent = `+${n}`;
    tag.style.left = `${r.right - 18}px`;
    tag.style.top = `${r.top + r.height / 2}px`;
    document.body.appendChild(tag);
    setTimeout(() => tag.remove(), 1000);
  }
}

/* ---------- 左上角的吉祥物：眼睛跟着鼠标看，悬停眨眼，连点 5 下说句话 ---------- */

const MASCOT_LINES = [
  '别戳了，痒 🤭',
  '我是素材库的看门小包 👜',
  '今天整理了吗？📦',
  '再戳我就把素材藏起来 🙈',
  '收藏夹又满了吧 ⭐',
  '咕噜……喂我点素材 🍙',
  '你已经是成熟的整理者了 🧹',
  '嘘，管理员在看 👀',
  '点我不加贡献分哦 😏',
  '我肚子里装的都是宝贝 💎',
];

function bindMascot() {
  const svg = $('brandMascot');
  if (!svg) return;
  const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
  let frame = 0, px = 0, py = 0;
  document.addEventListener('pointermove', (event) => {
    px = event.clientX; py = event.clientY;
    if (frame || calm()) return;
    frame = requestAnimationFrame(() => {
      frame = 0;
      const r = svg.getBoundingClientRect();
      if (!r.width) return;
      const dx = px - (r.left + r.width / 2), dy = py - (r.top + r.height / 2);
      const d = Math.hypot(dx, dy) || 1;
      const k = Math.min(1, d / 160) * 3; // 离得近时眼珠动得少
      svg.style.setProperty('--lx', `${(dx / d * k).toFixed(2)}px`);
      svg.style.setProperty('--ly', `${(dy / d * k * 0.8).toFixed(2)}px`);
    });
  }, { passive: true });
  const wink = () => { svg.classList.remove('wink'); void svg.getBoundingClientRect(); svg.classList.add('wink'); };
  $('brandLink').addEventListener('pointerenter', wink);
  let clicks = 0, clickTimer = 0, line = -1, bubbleTimer = 0;
  $('brandLink').addEventListener('click', () => {
    clicks++;
    clearTimeout(clickTimer);
    clickTimer = setTimeout(() => { clicks = 0; }, 1200);
    svg.classList.remove('hop'); void svg.getBoundingClientRect(); svg.classList.add('hop');
    if (clicks < 5) return;
    clicks = 0;
    let next;
    do { next = Math.floor(Math.random() * MASCOT_LINES.length); } while (next === line && MASCOT_LINES.length > 1);
    line = next;
    let bubble = document.querySelector('.mascot-bubble');
    if (!bubble) {
      bubble = document.createElement('div');
      bubble.className = 'mascot-bubble';
      bubble.setAttribute('role', 'status');
      document.body.appendChild(bubble);
    }
    const r = svg.getBoundingClientRect();
    bubble.style.left = `${r.left}px`;
    bubble.style.top = `${r.bottom + 10}px`;
    bubble.textContent = MASCOT_LINES[line];
    svg.classList.add('happy');
    requestAnimationFrame(() => bubble.classList.add('show'));
    clearTimeout(bubbleTimer);
    bubbleTimer = setTimeout(() => { bubble.classList.remove('show'); svg.classList.remove('happy'); }, 2600);
  });
  svg.addEventListener('animationend', (event) => { if (event.target === svg) svg.classList.remove('hop'); });
}

/* ---------- 左侧分类：悬停半秒弹出小卡片（最新 4 张封面、素材数、子分类数） ---------- */

const peekCache = new Map();

function bindTreePeek() {
  const tree = $('tree');
  let timer = 0;
  let shownFor = '';
  const box = document.createElement('div');
  box.className = 'tree-peek';
  box.hidden = true;
  document.body.appendChild(box);
  const hide = () => { clearTimeout(timer); box.hidden = true; shownFor = ''; };

  tree.addEventListener('pointerover', (event) => {
    if (event.pointerType !== 'mouse') return;
    const link = event.target.closest('.node-link[data-dir]');
    if (!link || link.dataset.dir === shownFor) return;
    clearTimeout(timer);
    box.hidden = true;
    shownFor = '';
    const dir = link.dataset.dir;
    if (!dir || isGuestUser()) return; // 「全部素材」不弹；访客不能用预览接口
    timer = setTimeout(async () => {
      let data = peekCache.get(dir);
      if (!data) {
        try { data = await api('api/peek?dir=' + encodeURIComponent(dir)); } catch { return; }
        peekCache.set(dir, data);
        setTimeout(() => peekCache.delete(dir), 60000);
      }
      if (!link.isConnected || !link.matches(':hover') || document.body.classList.contains('dragging')) return;
      const node = findNode(dir);
      const covers = data.covers.map((c) => `<img src="${thumbURL({ id: c.id }, c.cover, 160)}" alt="" decoding="async" onload="this.classList.add('loaded')">`).join('');
      box.innerHTML = `
        ${covers ? `<div class="tree-peek-covers n${data.covers.length}">${covers}</div>` : ''}
        <b>${esc(node ? node.name : dir.split('/').pop())}</b>
        <span>${data.count.toLocaleString()} 个素材${data.subdirs ? ` · ${data.subdirs} 个子分类` : ''}</span>`;
      const r = link.getBoundingClientRect();
      const side = $('sidebar').getBoundingClientRect();
      box.hidden = false;
      const h = box.offsetHeight;
      box.style.left = `${side.right + 8}px`;
      box.style.top = `${Math.max(8, Math.min(innerHeight - h - 8, r.top + r.height / 2 - h / 2))}px`;
      shownFor = dir;
    }, 480);
  });
  tree.addEventListener('pointerleave', hide);
  tree.addEventListener('scroll', hide, { passive: true });
  tree.addEventListener('pointerdown', hide);
  document.addEventListener('dragstart', hide);
}

/* ---------- 弹窗关闭：淡出缩小 ---------- */

// 打开的动画在 CSS 里（弹窗一显示就播）。关闭时弹窗已经藏起来了，没法再动，
// 所以拍一份快照盖在原处淡出，播完删掉；代码里判断弹窗开没开照旧用 hidden。
// 快照保留 id（样式按 id 写的地方才一样）；它加在 body 最后，按 id 找元素时仍先找到真弹窗。
// 滚动位置藏起来后就读不到了，所以开着时一直记着；输入框里打的字克隆不过来，逐个抄上。
function bindDialogFx() {
  const reduce = window.matchMedia('(prefers-reduced-motion: reduce)');
  for (const dialog of document.querySelectorAll('.detail[role="dialog"]')) {
    if (dialog.id === 'spellDialog') continue; // 咒语窗口有自己的动画
    let wasOpen = false;
    const scrolls = new Map();
    dialog.addEventListener('scroll', (e) => { if (e.target instanceof Element) scrolls.set(e.target, [e.target.scrollTop, e.target.scrollLeft]); }, true);
    new MutationObserver(() => {
      if (!dialog.hidden) { wasOpen = true; return; }
      if (!wasOpen || reduce.matches) { wasOpen = false; scrolls.clear(); return; }
      wasOpen = false;
      const ghost = dialog.cloneNode(true);
      ghost.removeAttribute('role');
      ghost.hidden = false;
      ghost.setAttribute('aria-hidden', 'true');
      ghost.inert = true;
      ghost.classList.add('dialog-ghost');
      const from = [...dialog.querySelectorAll('*')], to = [...ghost.querySelectorAll('*')];
      from.forEach((el, i) => {
        if (el.matches('input, textarea, select')) { to[i].value = el.value; if ('checked' in el) to[i].checked = el.checked; }
      });
      ghost.querySelectorAll('video, audio').forEach((el) => el.remove());
      document.body.appendChild(ghost);
      from.forEach((el, i) => {
        const s = scrolls.get(el);
        if (s && to[i]) { to[i].scrollTop = s[0]; to[i].scrollLeft = s[1]; }
      });
      scrolls.clear();
      setTimeout(() => ghost.remove(), 200);
    }).observe(dialog, { attributes: true, attributeFilter: ['hidden'] });
  }
}

/* ---------- 按钮：按下缩一下，主按钮点开一圈波纹 ---------- */

function bindPressFx() {
  const reduce = window.matchMedia('(prefers-reduced-motion: reduce)');
  document.addEventListener('pointerdown', (event) => {
    if (reduce.matches || event.button !== 0) return;
    const btn = event.target.closest('.btn.primary, .btn.danger-fill');
    if (!btn || btn.disabled) return;
    const r = btn.getBoundingClientRect();
    const size = Math.max(r.width, r.height) * 2;
    const wave = document.createElement('span');
    wave.className = 'ripple';
    wave.style.cssText = `width:${size}px;height:${size}px;left:${event.clientX - r.left - size / 2}px;top:${event.clientY - r.top - size / 2}px`;
    btn.appendChild(wave);
    wave.addEventListener('animationend', () => wave.remove());
  }, { passive: true });
}

function bindFx() {
  bindMascot();
  bindDialogFx();
  bindPressFx();
  // 记住最后点 / 松手的位置：得分飘字从这里飘出
  document.addEventListener('pointerdown', rememberPoint, { capture: true, passive: true });
  document.addEventListener('drop', rememberPoint, { capture: true });
  document.addEventListener('pointerup', rememberPoint, { capture: true, passive: true });
  bindTreePeek();
  bindAvatarFx();
  bindCardFx();
  bindDetailZoom();
}
