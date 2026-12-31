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
  chip.innerHTML = name ? uiMarkup`${a ? avatarFace(a, 64, 'sm') : ''}适配 ${esc(avatarLabel(name))}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>` : '';
  chip.classList.toggle('with-face', Boolean(a));
  chip.setAttribute('aria-label', name ? uiText`取消适配 ${avatarLabel(name)} 的筛选` : '');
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
    box.innerHTML = uiMarkup('<p class="ava-preview-hint">鼠标移到模型上看预览</p>');
    return;
  }
  if (box.dataset.name === name) return;
  box.dataset.name = name;
  const big = a.coverId
    ? `<img src="${thumbURL({ id: a.coverId }, a.cover, 480)}" alt="" decoding="async" onload="this.classList.add('loaded')">`
    : `<span class="ava-letter" style="--hue:${avatarHue(a.name)}">${esc([...a.name][0].toUpperCase())}</span>`;
  const types = (a.types || []).map((t) => `<button type="button" data-ava-cat="${esc(t.name)}" data-ava-name="${esc(a.name)}">${esc(t.name)}<span>${t.count.toLocaleString(uiLanguage)}</span></button>`).join('');
  box.innerHTML = uiMarkup`
    <div class="ava-preview-img">${big}</div>
    <div class="ava-preview-name"><b>${esc(a.name)}</b>${a.ja ? `<span>${esc(a.ja)}</span>` : ''}</div>
    <div class="ava-preview-count">${a.count.toLocaleString(uiLanguage)} 个素材${a.mine ? uiText(' · 我的模型') : ''}</div>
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
      ? uiMarkup`<a class="quick-btn" href="${rawURL(item, item.files[0].n, true)}" download data-quick title="下载 ${esc(item.files[0].n)}" aria-label="下载">${QUICK_ICON.download}</a>`
      : uiMarkup`<button class="quick-btn" type="button" data-quick="files" title="下载（有 ${item.files.length} 个文件，打开详情选择）" aria-label="下载">${QUICK_ICON.download}</button>`);
  }
  if (can('organize') && !(item.parts && item.parts.length)) {
    out.push(uiMarkup`<button class="quick-btn" type="button" data-quick="move" title="移动到…" aria-label="移动到…">${QUICK_ICON.move}</button>`);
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
  // 懒加载的屏外图片可能长期没加载，不能让它们一直运行占位动画。
  const loading = (cover) => {
    if (cover.closest('.skeleton')) return true;
    const img = cover.querySelector('img');
    return img && !img.classList.contains('loaded') && !(img.complete && img.naturalWidth);
  };
  const stopLoading = (cover) => {
    loadingObserver.unobserve(cover);
    cover.classList.remove('thumbnail-visible');
  };
  const loadingObserver = new IntersectionObserver((entries) => {
    for (const entry of entries) {
      if (loading(entry.target)) {
        entry.target.classList.toggle('thumbnail-visible', entry.isIntersecting && !document.hidden);
      } else stopLoading(entry.target);
    }
  }, { root: $('main') });
  const watchCover = (node, added) => {
    const cover = node.nodeType === 1 ? node.querySelector('.cover') : null;
    if (!cover) return;
    if (added && !document.hidden && loading(cover)) loadingObserver.observe(cover);
    else stopLoading(cover);
  };
  const imageSettled = (event) => {
    const cover = event.target.closest?.('.cover');
    if (!cover) return;
    // 等图片自身的 load/error 处理完成，包含最终失败后换成占位文字的情况。
    queueMicrotask(() => { if (!loading(cover)) stopLoading(cover); });
  };
  grid.addEventListener('load', imageSettled, true);
  grid.addEventListener('error', imageSettled, true);
  new MutationObserver((records) => {
    for (const record of records) {
      for (const node of record.removedNodes) watchCover(node, false);
      for (const node of record.addedNodes) watchCover(node, true);
    }
  }).observe(grid, { childList: true });
  for (const node of grid.children) watchCover(node, true);
  document.addEventListener('visibilitychange', () => {
    loadingObserver.disconnect();
    for (const node of grid.children) {
      watchCover(node, false);
      watchCover(node, true);
    }
  });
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
    if (!attempt && wasHidden && item && !me.streamer && !reduce.matches) {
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
  if (me.streamer) return;
  const at = pointsAnchor(url);
  const el = document.createElement('div');
  el.className = 'pts-float';
  el.innerHTML = uiMarkup`+${n}<small>贡献</small>`;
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
  uiText('别戳了，痒 🤭'),
  uiText('我是素材库的看门小包 👜'),
  uiText('今天整理了吗？📦'),
  uiText('再戳我就把素材藏起来 🙈'),
  uiText('收藏夹又满了吧 ⭐'),
  uiText('咕噜……喂我点素材 🍙'),
  uiText('你已经是成熟的整理者了 🧹'),
  uiText('嘘，管理员在看 👀'),
  uiText('点我不加贡献分哦 😏'),
  uiText('我肚子里装的都是宝贝 💎'),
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
  // SVG 的无限动画即使长时间停在同一帧也会持续触发重绘，闲置时只定时播放一次眨眼。
  setInterval(() => {
    if (!document.hidden && !calm() && !svg.classList.contains('happy')) wink();
  }, 5200);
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
      box.innerHTML = uiMarkup`
        ${covers ? `<div class="tree-peek-covers n${data.covers.length}">${covers}</div>` : ''}
        <b>${esc(node ? node.name : dir.split('/').pop())}</b>
        <span>${data.count.toLocaleString(uiLanguage)} 个素材${data.subdirs ? uiText` · ${data.subdirs} 个子分类` : ''}</span>`;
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
    if (dialog.id === 'spellDialog' || dialog.id === 'dupReviewDialog') continue; // 重复整理可能很大，关闭时避免克隆整份清单。
    let wasOpen = false;
    const scrolls = new Map();
    dialog.addEventListener('scroll', (e) => { if (e.target instanceof Element) scrolls.set(e.target, [e.target.scrollTop, e.target.scrollLeft]); }, true);
    new MutationObserver(() => {
      if (!dialog.hidden) { wasOpen = true; return; }
      if (!wasOpen || reduce.matches || (dialog.id === 'detail' && me.streamer)) { wasOpen = false; scrolls.clear(); return; }
      wasOpen = false;
      const ghost = dialog.cloneNode(true);
      ghost.removeAttribute('role');
      ghost.hidden = false;
      ghost.setAttribute('aria-hidden', 'true');
      ghost.inert = true;
      ghost.classList.add('dialog-ghost');
      const from = [...dialog.querySelectorAll('*')], to = [...ghost.querySelectorAll('*')];
      from.forEach((el, i) => {
        if (el.matches('input:not([type="file"]), textarea, select')) { to[i].value = el.value; if ('checked' in el) to[i].checked = el.checked; }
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
  // 复制成功时把刚点的按钮变成 ✓（右键菜单里的复制项点完菜单就关了，只有提示条）
  document.addEventListener('click', (event) => {
    const el = event.target.closest('button, .text-btn');
    if (el) Object.assign(lastPress, { el, at: Date.now() });
  }, { capture: true, passive: true });
  bindTreePeek();
  bindAvatarFx();
  bindCardFx();
  bindDetailZoom();
}

/* ---------- 新入库小圆点：上次来过以后才入库的素材，打开看过就消失 ---------- */

// 隔 30 分钟以上再打开算新的一次：以上一次活动的时间为界；同一次里刷新页面，圆点还在
const NEW_KEY = 'vrc-new-since';
const newMarks = (() => {
  const now = Math.floor(Date.now() / 1000);
  let saved = {};
  try { saved = JSON.parse(localStorage.getItem(NEW_KEY)) || {}; } catch { /* 隐私模式等：不标 */ }
  const fresh = !saved.at || now - saved.at > 1800;
  const marks = { since: fresh ? saved.at || 0 : saved.since || 0, seen: new Set(fresh ? [] : saved.seen || []), at: now };
  const save = () => {
    marks.at = Math.floor(Date.now() / 1000);
    try { localStorage.setItem(NEW_KEY, JSON.stringify({ since: marks.since, at: marks.at, seen: [...marks.seen].slice(-500) })); } catch { /* 存不了就算了 */ }
  };
  save();
  addEventListener('pagehide', save);
  document.addEventListener('visibilitychange', () => { if (document.visibilityState === 'hidden') save(); });
  marks.save = save;
  return marks;
})();

function isNewItem(item) {
  return !!newMarks.since && item.added > newMarks.since && !newMarks.seen.has(item.id);
}

function markItemSeen(item) {
  if (!isNewItem(item)) return;
  newMarks.seen.add(item.id);
  newMarks.save();
  const i = state.items ? state.items.indexOf(item) : -1;
  const dot = i >= 0 && document.querySelector(`.card[data-index="${i}"] .new-dot`);
  if (dot) { dot.classList.add('gone'); setTimeout(() => dot.remove(), 300); }
}

/* ---------- 复制：刚点的按钮变成 ✓「已复制」，1.2 秒后变回 ---------- */

const lastPress = { el: null, at: 0 };

function copiedFx() {
  const el = lastPress.el;
  if (!el || !el.isConnected || Date.now() - lastPress.at > 3000 || el.classList.contains('copied')) return;
  const html = el.innerHTML;
  const width = el.getBoundingClientRect().width;
  el.classList.add('copied');
  el.style.minWidth = `${width}px`; // 文字变短时按钮不缩，旁边的东西不跳
  el.innerHTML = el.querySelector('svg') && !el.textContent.trim()
    ? '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>'
    : uiMarkup('<svg class="copied-check" viewBox="0 0 24 24" aria-hidden="true"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>已复制');
  setTimeout(() => {
    if (!el.isConnected) return;
    el.innerHTML = html;
    el.classList.remove('copied');
    el.style.minWidth = '';
  }, 1200);
}

/* ---------- 空状态：吉祥物配表情 ---------- */

// mood：search 歪头找（问号）/ empty 往下看 / error 晕了（× 眼）/ busy 忙着（眼睛左右转）/ clean 干净（眯眼笑、星星）
function mascotHTML(mood) {
  const eyes = mood === 'error'
    ? '<path class="mx" d="m22.5 27 7 7m0-7-7 7M34.5 27l7 7m0-7-7 7" stroke="#1d232a" stroke-width="2.6" stroke-linecap="round"/>'
    : mood === 'clean'
      ? '<path d="M22.5 31.5q3.5-4 7 0M34.5 31.5q3.5-4 7 0" fill="none" stroke="#1d232a" stroke-width="2.6" stroke-linecap="round"/>'
      : '<g class="m-eyes"><ellipse class="pupil" cx="26" cy="30.5" rx="2.8" ry="3.2" fill="#1d232a"/><ellipse class="pupil" cx="38" cy="30.5" rx="2.8" ry="3.2" fill="#1d232a"/></g>';
  const extra = {
    search: '<text class="m-q" x="52" y="15" font-size="15" font-weight="800" fill="var(--accent)">?</text>',
    error: '<path class="m-drop" d="M53 14q3 5 0 7a3 3 0 0 1-3-3q0-2 3-4z" fill="#5aa9e6"/>',
    clean: '<path class="m-star" d="m54 8 1.4 3.2 3.4.4-2.6 2.2.8 3.4-3-1.8-3 1.8.8-3.4-2.6-2.2 3.4-.4z" fill="#f5b301"/>',
  }[mood] || '';
  return `<svg class="mascot-big m-${mood}" viewBox="-4 -4 72 72" aria-hidden="true">
    <g class="m-body"><path d="M24 22v-3a8 8 0 0 1 16 0v3" fill="none" stroke="#fc4d50" stroke-width="3.5" stroke-linecap="round"/>
    <rect x="12" y="22" width="40" height="34" rx="7" fill="#fc4d50"/><rect x="16" y="25" width="32" height="27" rx="5" fill="#fff"/>
    <path d="m20 49 8-9 5 6 4-4 6 7z" fill="#fc4d50" opacity=".85"/>${eyes}</g>${extra}</svg>`;
}

/* ---------- 免费鸡蛋：排队时轻轻晃，下载中随进度裂开，下完破壳跳出小鸡，失败变灰晃两下 ---------- */

const eggLast = new Map(); // 文件编号 → 上次画的状态：只有刚从下载中变成完成时才播破壳

function eggHTML(file, status, pct) {
  const prev = eggLast.get(file);
  eggLast.set(file, status);
  const top = '<path class="egg-top" d="M5.2 13C5.5 7.8 8.3 2.5 12 2.5s6.5 5.3 6.8 10.5l-1.6 1-2.4-1.9-2.1 2.2-2.2-2.4-2 2.2z"/>';
  const bottom = '<path class="egg-bottom" d="m5.2 13 3 1.6 2-2.2 2.2 2.4 2.1-2.2 2.4 1.9 1.9-1.5c.1.3.1.5.1.8a7 7 0 0 1-14 0c0-.3 0-.5.1-.8z"/>';
  if (status === 'done' || status === 'skipped') {
    const hatch = prev === 'running' || prev === 'queued';
    return `<svg class="egg${hatch ? ' hatch' : ' hatched'}" viewBox="0 0 24 24" aria-hidden="true">
      <g class="chick"><circle cx="12" cy="10.5" r="5" fill="#ffd34d"/><circle cx="13.6" cy="9.6" r=".9" fill="#1d232a"/><path d="m16.4 10.6 2.2.8-2.2.8z" fill="#ff9a3c"/></g>${bottom}${hatch ? top : ''}</svg>`;
  }
  // 没破的蛋画成一整个（看不到分界线）；下载中裂纹从左往右随进度变长
  const whole = '<path class="egg-whole" d="M12 2.5c-3.7 0-6.9 5.6-6.9 10.8a6.9 6.9 0 0 0 13.8 0C18.9 8.1 15.7 2.5 12 2.5z"/>';
  const crack = `<path class="egg-crack" pathLength="1" style="stroke-dashoffset:${1 - Math.min(1, Math.max(0, pct || 0) / 100)}" d="m5.6 13 2.6 1.6 2-2.2 2.2 2.4 2.1-2.2 2.4 1.9 1.7-1.3"/>`;
  return `<svg class="egg ${status}" viewBox="0 0 24 24" aria-hidden="true">${whole}${status === 'running' ? crack : ''}</svg>`;
}
