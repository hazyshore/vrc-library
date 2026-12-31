'use strict';

// BOOTH 已购（boothowned.go）：连上 BOOTH 账号、读已购 / 礼物 / 免费下载，按文件名对上库里的素材，绑定或下载到 NAS。

const owned = { data: null, filter: 'all', timer: 0, picking: '', pending: null, editingCookie: false, browse: null, browseSeq: 0 };
const OWNED_STATUS = {
  bound: { label: uiText('已绑定'), cls: 'ok', help: uiText('库里已有素材绑着这个商品') },
  match: { label: uiText('可绑定'), cls: 'accent', help: uiText('库里有同名的压缩包，还没绑商品号') },
  other: { label: uiText('绑着别的商品'), cls: 'warn', help: uiText('同名压缩包已经绑着另一个商品号，请到详情里核对') },
  missing: { label: uiText('库里没有'), cls: 'muted', help: uiText('没找到同名的压缩包') },
};
const OWNED_KIND = { purchase: uiText('已购'), gift: uiText('礼物'), free: uiText('免费鸡蛋') };
const ownedPost = (body) => api('api/booth-owned', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

async function openOwned() {
  $('ownedDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  owned.editingCookie = false;
  $('ownedList').innerHTML = uiMarkup('<p class="set-help owned-empty">读取中…</p>');
  await loadOwned();
}

function closeOwned() {
  $('ownedDialog').hidden = true;
  document.body.style.overflow = '';
  clearTimeout(owned.timer);
}

async function loadOwned() {
  clearTimeout(owned.timer);
  try { renderOwned(await api('api/booth-owned')); } catch (error) { $('ownedList').innerHTML = `<p class="set-help owned-empty">${esc(error.message)}</p>`; }
}

// 读取或下载进行中：每 1.5 秒刷新一次
function ownedPoll() {
  clearTimeout(owned.timer);
  const d = owned.data;
  if (!$('ownedDialog').hidden && d && (d.syncing || d.downloading)) owned.timer = setTimeout(loadOwned, 1500);
}

function renderOwned(d) {
  owned.data = d;
  const setup = !d.hasCookie || owned.editingCookie;
  $('ownedSetup').hidden = !setup;
  $('ownedCookieCancel').hidden = !d.hasCookie;
  $('ownedHead').hidden = !d.hasCookie;
  // 状态行
  let state;
  if (d.syncing) state = `<span class="owned-dot busy"></span>${esc(d.message || uiText('正在读取…'))}`;
  else if (d.error) state = `<span class="owned-dot bad"></span>${esc(d.error)}`;
  else if (d.synced) state = uiMarkup`<span class="owned-dot good"></span>已连上 · ${timeAgo(d.synced)}读取 · ${d.items.length} 个商品`;
  else state = uiMarkup('<span class="owned-dot"></span>还没读取过');
  $('ownedState').innerHTML = state;
  $('ownedSync').disabled = d.syncing;
  $('ownedAutoSync').checked = Boolean(d.autoSync);
  $('ownedTargetPath').textContent = d.target ? pathLabel(d.target) : uiText('还没选');
  $('ownedTargetChange').classList.toggle('unset', !d.target);
  $('ownedTargetChange').hidden = !d.canDownload;
  $('ownedTargetNote').hidden = d.canDownload;
  $('ownedTargetNote').textContent = uiText('没有「上传」权限，不能下载到 NAS');
  // 筛选
  const c = d.counts || {};
  const tabs = [['all', uiText('全部'), d.items.length], ['missing', uiText('库里没有'), c.missing || 0], ['match', uiText('可绑定'), c.match || 0], ['bound', uiText('已绑定'), c.bound || 0], ['other', uiText('绑着别的商品'), c.other || 0]];
  const changed = d.items.filter(hasOwnedChanges).length;
  if (changed || owned.filter === 'changes') tabs.splice(1, 0, ['changes', uiText('文件更新'), changed]);
  $('ownedFilter').innerHTML = tabs.filter(([k, , n]) => k === 'all' || n).map(([k, label, n]) =>
    `<button type="button" role="tab" data-owned-filter="${k}" aria-selected="${owned.filter === k}">${label}<span class="num">${n}</span></button>`).join('');
  if (d.free) {
    if (owned.free !== d.free) owned.freeImg = 0;
    owned.free = d.free;
  }
  if (!owned.browse || !d.hasCookie) renderOwnedList();
  renderOwnedFree();
  renderOwnedDownloads();
  renderBrowse();
  ownedPoll();
}

// 代理开启时用当前账号的短期票据，主图优先加载，其他图片按需读取。
function ownedImage(src, media, main = false) {
  if (!src) return '';
  const id = media?.[src];
  const url = id ? 'api/booth-owned?image=' + encodeURIComponent(id) : src;
  const fallback = id ? ` data-original="${esc(src)}"` : '';
  return `<img src="${esc(url)}"${fallback} alt="" ${main ? 'fetchpriority="high"' : 'loading="lazy"'} referrerpolicy="no-referrer">`;
}

// 免费鸡蛋详情：商品图（可切换）+ 档位（免费的带文件和下载，收费的列价格）+ 商品介绍。
// 浏览时放在右侧栏；贴链接时放在列表上方。下载状态跟着下载队列走。
function renderOwnedFree() {
  const box = $('ownedFree');
  const f = owned.free;
  const d = owned.data;
  box.hidden = !f || !d || !d.hasCookie;
  if (box.hidden) { box.innerHTML = ''; owned.galleryItem = null; return; }
  const it = f.item;
  const dl = new Map((d.downloads || []).filter((x) => x.booth === it.id).reverse().map((x) => [x.file, x])); // 记录新的在前：反过来让最新一次覆盖
  const byId = new Map(it.files.map((x) => [x.id, x]));
  const waiting = it.files.filter((x) => !x.have && !['queued', 'running', 'done', 'skipped'].includes(dl.get(x.id)?.status));
  const fileRow = (x) => {
    const job = dl.get(x.id);
    const st = job?.status;
    const pct = job && job.size > 0 ? Math.min(100, Math.round((job.got || 0) * 100 / job.size)) : 0;
    const egg = st && !x.have ? eggHTML(x.id, st, pct) : '';
    const again = d.canDownload ? `<button class="btn" type="button" data-free-download="${esc(x.id)}">${st === 'failed' ? uiText('重试') : uiText('下载')}</button>` : '';
    const right = x.have ? uiMarkup('<span class="owned-have egg-ok">✓ 已入库</span>')
      : st === 'queued' ? uiMarkup`${egg}<span class="owned-have">排队中</span>`
      : st === 'running' ? `${egg}<span class="owned-have" title="${esc(job.message || '')}">${job.message ? uiText('续传 / 重试中') : pct + '%'}</span>`
      : st === 'done' ? uiMarkup`${egg}<span class="owned-have egg-ok">已入库</span>`
      : st === 'skipped' ? uiMarkup`${egg}<span class="owned-have egg-ok">已经有了</span>`
      : st === 'failed' ? uiMarkup`${egg}<span class="owned-have egg-bad" title="${esc(job.error || '')}">失败</span>${again}`
      : again;
    return `<li class="${x.have ? 'have' : ''}"><span class="owned-file-name" title="${esc(x.name)}">${esc(x.name)}</span>${x.size ? `<span class="owned-have">${esc(x.size)}</span>` : ''}${right}</li>`;
  };
  // 档位：免费的在前（带文件），收费的列价格；收费档位多时先列 4 个
  const vars = f.variations && f.variations.length ? f.variations : [{ name: '', price: 0, files: it.files.map((x) => x.id) }];
  const isFree = (v) => v.price === 0 && v.files && v.files.length;
  const freeVars = vars.filter(isFree);
  const paidVars = vars.filter((v) => !isFree(v));
  const paidRow = (v) => `<li><span class="free-var-name" title="${esc(v.name)}">${esc(v.name || uiText('收费版'))}</span><span class="free-var-price">${v.soldOut ? uiText('售罄') : '¥ ' + v.price.toLocaleString(uiLanguage)}</span></li>`;
  const freeHTML = freeVars.map((v) => uiMarkup`<div class="free-var">
      <div class="free-var-head"><span class="free-var-name" title="${esc(v.name)}">${esc(v.name || uiText('免费版'))}</span><span class="free-var-price free">免费</span></div>
      <ul class="owned-files">${v.files.map((id) => byId.get(id)).filter(Boolean).map(fileRow).join('')}</ul>
    </div>`).join('');
  const paidHTML = paidVars.length ? uiMarkup`<div class="free-paid">
      <div class="free-sub"><span>${freeVars.length ? uiText`另有 ${paidVars.length} 个收费档位` : uiText`收费档位（${paidVars.length} 个）`}</span><a href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">去 BOOTH 看</a></div>
      <ul class="free-paid-list">${paidVars.slice(0, 4).map(paidRow).join('')}</ul>
      ${paidVars.length > 4 ? uiMarkup`<details><summary>还有 ${paidVars.length - 4} 个</summary><ul class="free-paid-list">${paidVars.slice(4).map(paidRow).join('')}</ul></details>` : ''}
    </div>` : '';
  const kind = !it.files.length ? `<span class="chip">${esc(f.price || uiText('收费'))}</span>`
    : paidVars.length ? uiMarkup('<span class="chip owned-st warn">部分免费</span>') : uiMarkup('<span class="chip owned-st ok">免费鸡蛋</span>');
  const imgs = f.images && f.images.length ? f.images : it.thumb ? [{ full: it.thumb, thumb: it.thumb }] : [];
  const at = Math.min(owned.freeImg || 0, Math.max(0, imgs.length - 1));
  const all = waiting.length > 1 && d.canDownload ? uiMarkup`<button class="btn primary" type="button" data-free-download="">全部下载（${waiting.length} 个）</button>` : '';
  // 下载进度轮询时不重建正在读取的图集。
  if (owned.galleryItem !== f || !box.firstElementChild) {
    owned.galleryItem = f;
    box.innerHTML = uiMarkup`<article class="free-detail">
      <div class="free-gallery">
        <a class="free-main" href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 打开"></a>
        ${imgs.length > 1 ? `<div class="free-thumbs">${imgs.map((g, i) => uiMarkup`<button type="button" data-free-img="${i}" aria-label="第 ${i + 1} 张">${ownedImage(g.thumb, f.media)}</button>`).join('')}</div>` : ''}
      </div>
      <div class="free-info"></div>
    </article>`;
  }
  const main = box.querySelector('.free-main');
  if (main.dataset.index !== String(at)) {
    main.dataset.index = at;
    main.innerHTML = ownedImage(imgs[at]?.full, f.media, true);
    box.querySelectorAll('[data-free-img]').forEach((button, i) => button.classList.toggle('on', i === at));
  }
  box.querySelector('.free-info').innerHTML = uiMarkup`
      <div class="free-head">
        <a class="free-title" href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">${esc(it.title || '#' + it.id)}</a>
        <button class="text-btn free-close" type="button" data-free-close>收起</button>
      </div>
      <div class="owned-meta">${esc(it.shop || '')}${kind}${all}</div>
      ${!it.files.length ? uiMarkup`<p class="set-help">这个商品现在不是免费的${f.price ? `（${esc(f.price)}）` : ''}，没有可以直接下载的文件。</p>` : ''}
      ${freeHTML}
      ${!d.canDownload && it.files.length ? uiMarkup('<p class="set-help">没有「上传」权限，不能下载到 NAS。</p>') : ''}
      ${paidHTML}
      ${f.desc ? uiMarkup`<details class="free-desc"><summary>商品介绍</summary><p>${esc(f.desc)}</p></details>` : ''}
  `;
}

function hasOwnedChanges(item) {
  return item.files?.some(f => f.change && !f.have);
}

function ownedIncrement(items) {
  return items.flatMap(it => (it.files || []).filter(f => !f.have && (owned.filter === 'changes' ? f.change : it.status === 'missing')));
}

function ownedVisible() {
  const d = owned.data;
  if (!d) return [];
  const q = foldQuery($('ownedQuery').value);
  return d.items.filter((it) => (owned.filter === 'all' || it.status === owned.filter || (owned.filter === 'changes' && hasOwnedChanges(it)))
    && (!q || foldQuery([it.title, it.shop, ...(it.files || []).map((f) => f.name)].join(' ')).includes(q)));
}

function foldQuery(s) { return (s || '').normalize('NFKC').toLowerCase().trim(); }

function renderOwnedList() {
  const d = owned.data;
  if (!d || !d.hasCookie) { $('ownedList').innerHTML = ''; return; }
  const items = ownedVisible();
  // 批量按钮：可绑定 → 全部绑定；库里没有 → 全部下载
  const bulk = $('ownedBulk');
  const missingFiles = ownedIncrement(items);
  const bindable = items.filter((it) => it.status === 'match');
  bulk.hidden = true;
  if (owned.filter === 'match' && bindable.length && d.canBind) { bulk.hidden = false; bulk.textContent = uiText`全部绑定（${bindable.length} 个商品）`; bulk.dataset.action = 'bind'; }
  if (owned.filter === 'missing' && missingFiles.length && d.canDownload) { bulk.hidden = false; bulk.textContent = uiText`全部下载到 NAS（${missingFiles.length} 个文件）`; bulk.dataset.action = 'download'; }
  if (owned.filter === 'changes' && missingFiles.length && d.canDownload) {
    bulk.hidden = false;
    bulk.textContent = uiText('增量下载（') + missingFiles.length + uiText(' 个文件）');
    bulk.dataset.action = 'download';
  }
  if (!d.synced && !d.syncing) { $('ownedList').innerHTML = uiMarkup('<p class="set-help owned-empty">点「重新读取」把已购清单读进来。</p>'); return; }
  if (!items.length) { $('ownedList').innerHTML = `<p class="set-help owned-empty">${d.items.length ? uiText('没有符合条件的商品。') : uiText('已购、礼物、免费下载里都还没有商品。')}</p>`; return; }
  const queued = new Set((d.downloads || []).filter((x) => x.status === 'queued' || x.status === 'running').map((x) => x.file));
  $('ownedList').innerHTML = items.slice(0, 400).map((it) => {
    const st = OWNED_STATUS[it.status] || OWNED_STATUS.missing;
    const files = (it.files || []).map((f) => `<li class="${f.have ? 'have' : ''}"><span class="owned-file-name" title="${esc(f.name)}">${esc(f.name)}</span>${!f.have && f.change ? '<span class="owned-have">' + (f.change === 'updated' ? uiText('有新版') : f.change === 'missing' ? uiText('待补下') : uiText('新增')) + '</span>' : ''}${f.size ? `<span class="owned-have">${esc(f.size)}</span>` : ''}${f.have
      ? uiMarkup('<span class="owned-have">✓ 库里有</span>')
      : queued.has(f.id) ? uiMarkup('<span class="owned-have">排队中…</span>') : d.canDownload ? uiMarkup`<button class="btn" type="button" data-owned-download="${esc(f.id)}">下载</button>` : uiMarkup('<span class="owned-have">库里没有</span>')}</li>`).join('');
    const locals = (it.local || []).slice(0, 4).map((l) => `<button type="button" class="owned-local" data-owned-open="${esc(l.id)}" title="${esc(pathLabel(l.path))}">${esc(l.title)}${l.booth && l.booth !== it.id ? ` <small>#${esc(l.booth)}</small>` : ''}</button>`).join('');
    return `<article class="owned-item">
      <a class="owned-thumb" href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">${ownedImage(it.thumb, d.media)}</a>
      <div class="owned-main">
        <div class="owned-title"><a href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">${esc(it.title || '#' + it.id)}</a></div>
        <div class="owned-meta">${esc(it.shop || '')}${(it.kinds || []).map((k) => `<span class="chip">${OWNED_KIND[k] || k}</span>`).join('')}<span class="chip owned-st ${st.cls}" title="${st.help}">${st.label}</span>${it.status === 'match' && d.canBind ? uiMarkup`<button class="btn primary" type="button" data-owned-bind="${esc(it.id)}">绑定</button>` : ''}</div>
        ${locals ? uiMarkup`<div class="owned-locals">库里：${locals}</div>` : ''}
        <ul class="owned-files">${files}</ul>
      </div>
    </article>`;
  }).join('') + (items.length > 400 ? uiMarkup`<p class="set-help owned-empty">还有 ${items.length - 400} 个，用上面的筛选或搜索缩小范围。</p>` : '');
}

// 下载记录：平时只有一行（进度 / 结果汇总），正在下的文件带细进度条；点「详情」才展开全部记录
function renderOwnedDownloads() {
  const d = owned.data;
  const list = (d && d.downloads) || [];
  const box = $('ownedDownloads');
  box.hidden = !list.length;
  if (!list.length) { box.innerHTML = ''; return; }
  const count = (st) => list.filter((x) => x.status === st).length;
  const active = count('queued') + count('running');
  const done = count('done') + count('skipped');
  const failed = count('failed');
  const cur = list.find((x) => x.status === 'running');
  const pct = cur && cur.size > 0 ? Math.min(100, Math.round((cur.got || 0) * 100 / cur.size)) : 0;
  const route = (x) => {
    const label = x?.route === 'proxy' ? uiText('文件代理') : x?.route === 'direct' ? uiText('文件直连') : '';
    const reason = { fallback:uiText('代理失败'), cooldown:uiText('该域名代理冷却中'), 'not-ready':uiText('加速未就绪'), 'no-proxy':uiText('未启用代理'), slow:uiText('低速换线'), retry:uiText('重试换线') }[x?.routeReason];
    return label && reason ? label + '（' + reason + '）' : label;
  };
  const summary = active
    ? uiMarkup`<b>下载中</b> 还剩 ${active} 个${d.speed ? ' · ' + formatSize(d.speed) + '/s' : ''}${route(cur) ? ' · ' + route(cur) : ''}${cur ? ` · <span class="owned-dl-cur" title="${esc(cur.name)}">${esc(cur.name)} ${pct}%${cur.message ? ' · ' + esc(cur.message) : ''}</span>` : ''}`
    : uiMarkup`<b>下载完成</b> ${done} 个已入库${failed ? uiMarkup` · <span class="egg-bad">${failed} 个失败</span>` : ''}`;
  const rows = list.slice(0, 30).map((x) => {
    const p = x.size > 0 ? Math.min(100, Math.round((x.got || 0) * 100 / x.size)) : 0;
    const text = { queued: uiText('排队中'), running: (x.size > 0 ? `${p}% · ${formatSize(x.got || 0)} / ${formatSize(x.size)}` : formatSize(x.got || 0)) + (route(x) ? ' · ' + route(x) : '') + (x.message ? ' · ' + x.message : ''), done: uiText('✓ 已入库') + (route(x) ? ' · ' + route(x) : ''), skipped: uiText('已经有了'), failed: x.error || uiText('失败') }[x.status];
    return `<li class="owned-dl ${x.status}"><span class="owned-file-name" title="${esc(x.title)}">${esc(x.name)}</span><span class="owned-dl-state" title="${esc(x.path || x.error || '')}">${esc(text)}</span></li>`;
  }).join('');
  box.innerHTML = `<div class="owned-dl-head">
      <span class="owned-dl-sum">${summary}</span>
      <button class="text-btn" type="button" id="ownedDlToggle">${owned.dlOpen ? uiText('收起') : uiText('详情')}</button>
      ${active ? uiMarkup('<button class="text-btn owned-danger" type="button" id="ownedStop">停止</button>') : uiMarkup('<button class="text-btn" type="button" id="ownedClear">清除</button>')}
    </div>
    ${cur ? `<span class="owned-bar"><i style="width:${pct}%"></i></span>` : ''}
    ${owned.dlOpen ? `<ul>${rows}</ul>` : ''}`;
}

function formatSize(n) {
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + ' GB';
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB';
  return Math.max(1, Math.round(n / 1024)) + ' KB';
}

/* ---------- 浏览 BOOTH 上的免费商品（VRChat 标签、价格为 0，每页 60 个） ---------- */

const dailyPending = new Set();

function openBrowse(source = 'search') {
  if (!owned.browse) {
    owned.browse = { source, cat: '', q: '', sort: 'new', mode: '', page: 1, group: 'free', date: '' };
    $('ownedBrowseQ').value = '';
    $('ownedDailyDate').replaceChildren(new Option(uiText('最新一期'), ''));
  }
  const b = owned.browse;
  if (b.source !== source) {
    b.source = source;
    b.page = 1;
    b.data = null;
    owned.free = null;
    renderOwnedFree();
  }
  loadBrowse();
}

async function loadBrowse() {
  const b = owned.browse;
  if (!b) return;
  const seq = ++owned.browseSeq;
  b.loading = true; b.error = '';
  renderBrowse();
  try {
    const d = await ownedPost(b.source === 'daily'
      ? { action: 'free-daily', date: b.date, mode: b.group, page: b.page }
      : { action: 'free-browse', cat: b.cat, q: b.q, sort: b.sort, mode: b.mode, page: b.page });
    if (seq !== owned.browseSeq) return;
    b.data = d.browse;
    b.media = d.media;
    if (d.daily) {
      b.issue = d.daily;
      if (!b.date) {
        $('ownedDailyDate').replaceChildren(new Option(uiText('最新 · ') + d.daily.date, ''),
          ...(d.daily.dates || []).map(date => new Option(date, date)));
      }
    } else {
      const sel = $('ownedBrowseCat');
      if (sel.options.length <= 1) sel.insertAdjacentHTML('beforeend', (d.categories || []).map((c) => `<option value="${esc(c)}">${esc(c)}</option>`).join(''));
    }
  } catch (error) {
    if (seq !== owned.browseSeq) return;
    b.error = error.message;
    b.data = null;
  }
  b.loading = false;
  renderBrowse();
  $('ownedBrowseLeft').scrollTop = 0;
}

function renderDailyBar(b) {
  for (const button of $('ownedDailyGroups').children) {
    const group = button.dataset.dailyGroup;
    button.setAttribute('aria-pressed', String(group === b.group));
    button.querySelector('.num').textContent = b.issue?.counts[group] ?? '';
  }
  $('ownedDailyDate').value = b.date;
  const target = $('ownedDailyTarget');
  target.hidden = !owned.data.canDownload;
  target.textContent = owned.data.target ? uiText('入库到 ') + pathLabel(owned.data.target) : uiText('选择入库位置');
  target.title = target.textContent + uiText('（点击更改）');
}

// 同一文件重试成功后，旧失败记录不再影响卡片。
function browseDownloadStates(downloads) {
  const states = new Map();
  const seen = new Set();
  for (const job of downloads) {
    if (seen.has(job.file)) continue;
    seen.add(job.file);
    if (!states.has(job.booth)) states.set(job.booth, new Set());
    states.get(job.booth).add(job.status);
  }
  return states;
}

function dailyCard(c, card, states, done) {
  let action = '';
  if (c.price) {
    action = `<a class="btn" href="${esc(boothURL(c.id))}" target="_blank" rel="noopener noreferrer">${esc(c.price)} ↗</a>`;
  } else if (owned.data.canDownload) {
    const active = states.has('queued') || states.has('running');
    const failed = states.has('failed');
    const checking = dailyPending.has(c.id);
    const disabled = active || checking || (done && !failed);
    let label = uiText('一键入库');
    if (active) label = uiText('入库中…');
    else if (checking) label = uiText('核对中…');
    else if (failed) label = uiText('重试入库');
    else if (done) label = uiText('✓ 已入库');
    const title = owned.data.target ? uiText('下载全部免费文件到「') + pathLabel(owned.data.target) + '」' : uiText('选择分类并下载全部免费文件');
    action = `<button type="button" class="btn" data-daily-add="${esc(c.id)}" title="${esc(title)}"${disabled ? ' disabled' : ''}>${label}</button>`;
  }
  return `<div class="owned-daily-card">${card}${action}</div>`;
}

function renderBrowse() {
  const b = owned.browse;
  const on = !!b && !!owned.data && owned.data.hasCookie;
  $('ownedBrowse').hidden = !on;
  $('ownedList').hidden = on;
  $('ownedFilterRow').hidden = on;
  $('ownedBrowseBtn').hidden = on;
  $('ownedBrowseSources').hidden = !on;
  if (!on) {
    $('ownedBrowseGrid').replaceChildren();
    $('ownedBrowsePager').replaceChildren();
    placeFreeSide(false);
    return;
  }
  const d = b.data;
  const daily = b.source === 'daily';
  $('ownedDailyBar').hidden = !daily;
  $('ownedSearchBar').hidden = daily;
  for (const button of $('ownedBrowseSources').children) {
    button.setAttribute('aria-pressed', String(button.dataset.browseSource === (b.source || 'search')));
  }
  if (daily) renderDailyBar(b);
  $('ownedBrowseCat').value = b.cat;
  $('ownedBrowseSort').value = b.sort;
  $('ownedBrowseMode').value = b.mode;
  $('ownedBrowseTotal').textContent = d && !b.loading ? uiText`共 ${d.total.toLocaleString(uiLanguage)} 件` : '';
  const pick = owned.free?.item.id;
  placeFreeSide(on);
  const grid = $('ownedBrowseGrid');
  if (b.loading) grid.innerHTML = uiMarkup`<p class="set-help owned-empty">正在读取 ${daily ? 'BOOTH Daily' : 'BOOTH'}…</p>`;
  else if (b.error) grid.innerHTML = uiMarkup`<p class="set-help owned-empty">${esc(b.error)} <button type="button" class="text-btn" data-browse-retry>重试</button></p>`;
  else if (!d || !d.cards.length) grid.innerHTML = uiMarkup`<div class="empty-mascot">${mascotHTML('search')}<span>没有符合条件的免费鸡蛋。</span></div>`;
  else {
    const downloads = browseDownloadStates(owned.data.downloads || []);
    const mine = new Map((owned.data.items || []).map(x => [x.id, x]));
    const html = d.cards.map((c) => {
      const states = downloads.get(c.id) || new Set();
      const done = c.have || states.has('done') || states.has('skipped') || mine.get(c.id)?.status === 'bound';
      let tag = '';
      if (done && (!daily || c.price || !owned.data.canDownload)) {
        tag = uiMarkup('<span class="chip owned-st ok">✓ 已入库</span>');
      } else if (c.note) {
        tag = `<span class="chip owned-st warn">${esc(c.note)}</span>`;
      } else if (!done && (c.owned || mine.has(c.id))) {
        tag = uiMarkup('<span class="chip owned-st accent">已领</span>');
      } else if (!daily && c.price) {
        tag = uiMarkup`<span class="chip owned-st warn" title="列表上的价格是 ${esc(c.price)}，标题写着无料 / Free：多半只有部分版本免费，点开确认">部分免费？${esc(c.price)}</span>`;
      }
      const card = `<button type="button" class="owned-card" data-browse-id="${esc(c.id)}" title="${esc(c.name)}">
        <span class="owned-card-img">${ownedImage(c.thumb, b.media)}${tag}</span>
        <span class="owned-card-name">${esc(c.zh || c.name || '#' + c.id)}</span>
        <span class="owned-card-shop">${esc(c.shop || '')}</span>
      </button>`;
      return daily ? dailyCard(c, card, states, done) : card;
    }).join('');
    if (b.gridHTML !== html || !grid.querySelector('.owned-card')) {
      b.gridHTML = html;
      grid.innerHTML = html;
    }
    grid.querySelectorAll('[data-browse-id]').forEach(card => card.classList.toggle('picked', card.dataset.browseId === pick));
  }
  const pages = d ? Math.max(1, d.pages) : 1;
  $('ownedBrowsePager').innerHTML = d && !b.loading && d.cards.length ? uiMarkup`<button class="btn" type="button" data-browse-page="${b.page - 1}"${b.page <= 1 ? ' disabled' : ''}>上一页</button>
    <span>第 ${b.page} / ${pages} 页</span>
    <button class="btn" type="button" data-browse-page="${b.page + 1}"${b.page >= pages ? ' disabled' : ''}>下一页</button>` : '';
}

// 浏览时：商品详情放进右侧栏（左边网格照常滚动；下载记录只有一行，留在网格上方）；不浏览时放回列表上方
function placeFreeSide(on) {
  const side = $('ownedBrowseSide');
  const body = $('ownedBrowse').parentElement;
  if (on) {
    if ($('ownedFree').parentElement !== side) side.append($('ownedFree'));
  } else if ($('ownedFree').parentElement === side) {
    body.insertBefore($('ownedFree'), $('ownedDownloads'));
  }
  const show = on && !$('ownedFree').hidden;
  side.hidden = !show;
  $('ownedBrowse').classList.toggle('has-side', show);
  body.classList.toggle('browsing', on);
}

/* ---------- 下载位置：逐层选分类文件夹（和上传一样） ---------- */

function loadOwnedDir(path) {
  return loadCategoryDestination({list:$('ownedDirList'), crumbs:$('ownedCrumbs'), confirm:$('ownedPickHere'),
    attr:'data-owned-dir', action:uiText('下载到这里'), select:p => { owned.picking = p; } }, path);
}

// 已绑定到唯一商品文件夹时直接补下；其他情况仍选择分类并新建商品文件夹。
async function pickThenDownload(body, what, freeItem = owned.free?.item) {
  const items = body.action === 'free-download'
    ? [freeItem].filter(Boolean)
    : (body.files || []).map(id => owned.data?.items.find(it => it.files?.some(f => f.id === id)));
  if (items.length && items.every(it => it?.downloadDir)) {
    try {
      const d = await ownedPost({ ...body, existing: true });
      renderOwned(d);
      toast(d.queued ? uiText`已开始补下 ${d.queued} 个文件到原商品文件夹` : uiText('已经在下载了'));
    } catch (error) { toast(error.message); }
    return;
  }
  owned.pending = body;
  $('ownedPickHere').disabled = true;
  const last = owned.data?.target || uploadDefaultTarget() || '';
  $('ownedPickNote').innerHTML = uiMarkup`<b>${esc(what)}</b>放到哪个分类？会在里面建一个「商品名」文件夹。`;
  $('ownedPicker').hidden = false;
  // 只有一个商品时预选分类：按商品名、标签、类别推荐（クマリ専用 + テクスチャ → 单模型 / Kumaly / 贴图）
  const ids = [...new Set(items.filter(Boolean).map((it) => it.id))];
  let start = last;
  if (ids.length === 1) {
    const list = $('ownedDirList');
    list.pickerRequest = (list.pickerRequest || 0) + 1;
    list.previousElementSibling.hidden = true;
    $('ownedCrumbs').replaceChildren();
    $('ownedDirList').innerHTML = uiMarkup('<li class="move-empty">正在找合适的分类…</li>');
    try {
      const { suggest } = await ownedPost({ action: 'suggest-dir', url: ids[0], title: items[0].title || '' });
      if (owned.pending !== body) return; // 等的时候已经取消或换了一个
      if (suggest && suggest.path) {
        start = suggest.path;
        $('ownedPickNote').insertAdjacentHTML('beforeend', uiMarkup`<span class="owned-pick-suggest">已预选「${esc(suggest.name)}」${suggest.why && suggest.why.length ? `：${esc(suggest.why.join('；'))}` : ''}${last && last !== suggest.path ? uiMarkup`<button class="text-btn" type="button" data-owned-dir="${esc(last)}">用上次的位置（${esc(pathLabel(last))}）</button>` : ''}</span>`);
      }
    } catch { /* 推荐失败：从上次的位置打开 */ }
  }
  if (owned.pending !== body) return;
  loadOwnedDir(start);
}

/* ---------- 绑定事件 ---------- */

function bindOwned() {
  $('ownedDialog').addEventListener('error', ({ target }) => {
    if (target.tagName !== 'IMG' || !target.dataset.original) return;
    target.src = target.dataset.original;
    delete target.dataset.original;
  }, true);
  $('ownedBtn').addEventListener('click', () => { closeSidebar(); openOwned(); });
  document.querySelectorAll('[data-close-owned]').forEach((el) => el.addEventListener('click', closeOwned));
  const run = async (body, done) => {
    try { const d = await ownedPost(body); renderOwned(d); if (done) done(d); } catch (error) { toast(error.message); }
  };
  $('ownedCookieSave').addEventListener('click', () => {
    const cookie = $('ownedCookie').value.trim();
    if (!cookie) { toast(uiText('请先粘贴 Cookie')); return; }
    owned.editingCookie = false;
    run({ action: 'cookie', cookie }, () => { $('ownedCookie').value = ''; toast(uiText('已保存，正在读取已购清单')); });
  });
  $('ownedCookie').addEventListener('keydown', (e) => { if (e.key === 'Enter') $('ownedCookieSave').click(); });
  $('ownedCookieChange').addEventListener('click', () => { owned.editingCookie = true; renderOwned(owned.data); $('ownedCookie').focus(); });
  $('ownedCookieCancel').addEventListener('click', () => { owned.editingCookie = false; $('ownedCookie').value = ''; renderOwned(owned.data); });
  $('ownedCookieClear').addEventListener('click', () => {
    if (confirm(uiText('断开 BOOTH 账号？会删掉 NAS 上保存的 Cookie；已读到的清单和已下载的文件保留。'))) run({ action: 'cookie', cookie: '' }, () => toast(uiText('已断开 BOOTH 账号')));
  });
  $('ownedAutoSync').addEventListener('change', async (event) => {
    const box = event.target;
    box.disabled = true;
    await run({ action: 'auto-sync', autoSync: box.checked });
    box.checked = Boolean(owned.data.autoSync);
    box.disabled = false;
  });
  $('ownedSync').addEventListener('click', () => run({ action: 'sync' }));
  function chooseTarget() {
    owned.pending = null;
    $('ownedPickNote').textContent = uiText('每日鸡蛋一键入库使用这里选的分类，普通下载时可重新选择。');
    $('ownedPicker').hidden = false;
    const t = owned.data?.target || uploadDefaultTarget();
    loadOwnedDir(t);
  }
  $('ownedTargetChange').addEventListener('click', chooseTarget);
  $('ownedDailyTarget').addEventListener('click', chooseTarget);
  $('ownedPickCancel').addEventListener('click', () => { owned.pending = null; $('ownedPicker').hidden = true; });
  $('ownedPickHere').addEventListener('click', async () => {
    const body = owned.pending;
    const target = owned.picking;
    $('ownedPickHere').disabled = true;
    await run(body ? { ...body, target } : { action: 'target', target }, (d) => {
      if (owned.pending === body) {
        owned.pending = null;
        $('ownedPicker').hidden = true;
      }
      if (!body) toast(uiText('已设好默认下载位置'));
      else toast(d.queued ? uiText`已开始下载 ${d.queued} 个文件到「${pathLabel(target)}」` : uiText('已经在下载了'));
    });
    if (owned.pending === body) $('ownedPickHere').disabled = false;
  });
  $('ownedQuery').addEventListener('input', renderOwnedList);
  const readFree = () => {
    const url = $('ownedFreeURL').value.trim();
    if (!url) { toast(uiText('请先贴 BOOTH 商品链接')); return; }
    $('ownedFreeGo').disabled = true;
    run({ action: 'free', url }, () => { $('ownedFreeURL').value = ''; }).finally(() => { $('ownedFreeGo').disabled = false; });
  };
  $('ownedFreeForm').addEventListener('submit', (e) => { e.preventDefault(); readFree(); });
  $('ownedBrowseBtn').addEventListener('click', () => openBrowse());
  $('ownedBrowseSources').addEventListener('click', (e) => {
    const source = e.target.closest('[data-browse-source]')?.dataset.browseSource;
    if (source && source !== owned.browse?.source) openBrowse(source);
  });
  $('ownedBrowseBack').addEventListener('click', () => { owned.browse = null; owned.browseSeq++; renderOwnedList(); renderBrowse(); });
  const browseBy = (change) => { Object.assign(owned.browse, change, { page: 1 }); loadBrowse(); };
  const changeDaily = (change) => {
    owned.free = null;
    renderOwnedFree();
    browseBy(change);
  };
  $('ownedDailyGroups').addEventListener('click', (e) => {
    const group = e.target.closest('[data-daily-group]')?.dataset.dailyGroup;
    if (group && group !== owned.browse.group) changeDaily({ group });
  });
  $('ownedDailyDate').addEventListener('change', (e) => changeDaily({ date: e.target.value, issue: null }));
  $('ownedBrowseCat').addEventListener('change', (e) => browseBy({ cat: e.target.value }));
  $('ownedBrowseSort').addEventListener('change', (e) => browseBy({ sort: e.target.value }));
  $('ownedBrowseMode').addEventListener('change', (e) => browseBy({ mode: e.target.value }));
  $('ownedBrowseQ').addEventListener('keydown', (e) => { if (e.key === 'Enter') browseBy({ q: e.target.value.trim() }); });
  $('ownedBrowseQ').addEventListener('search', (e) => { if (!e.target.value && owned.browse.q) browseBy({ q: '' }); });
  // 贴进去就读
  $('ownedFreeURL').addEventListener('paste', () => setTimeout(() => { if (/items\/\d+/.test($('ownedFreeURL').value)) readFree(); }, 0));
  $('ownedBulk').addEventListener('click', () => {
    const items = ownedVisible();
    if ($('ownedBulk').dataset.action === 'bind') {
      const ids = items.filter((it) => it.status === 'match').map((it) => it.id);
      run({ action: 'bind', ids }, (d) => toast(uiText`已绑定 ${d.bound} 个素材，正在补资料`));
    } else {
      const files = ownedIncrement(items).map(f => f.id);
      pickThenDownload({ action: 'download', files }, uiText`这 ${files.length} 个文件（会一个一个下，可以随时停止）`);
    }
  });
  $('ownedDialog').addEventListener('click', (event) => {
    const f = event.target.closest('[data-owned-filter]');
    if (f) { owned.filter = f.dataset.ownedFilter; renderOwned(owned.data); return; }
    const dir = event.target.closest('[data-owned-dir]');
    if (dir) { loadOwnedDir(dir.dataset.ownedDir); return; }
    const bind = event.target.closest('[data-owned-bind]');
    if (bind) { run({ action: 'bind', ids: [bind.dataset.ownedBind] }, (d) => toast(d.bound ? uiText`已绑定 ${d.bound} 个素材，正在补资料` : uiText('没有可以绑定的素材'))); return; }
    const dl = event.target.closest('[data-owned-download]');
    if (dl) {
      const name = dl.closest('li')?.querySelector('.owned-file-name')?.textContent || uiText('这个文件');
      pickThenDownload({ action: 'download', files: [dl.dataset.ownedDownload] }, `「${name}」`);
      return;
    }
    const free = event.target.closest('[data-free-download]');
    if (free) {
      const files = free.dataset.freeDownload ? [free.dataset.freeDownload] : [];
      const what = files.length ? `「${free.closest('li')?.querySelector('.owned-file-name')?.textContent || uiText('这个文件')}」` : uiText`「${owned.free.item.title}」的全部免费文件`;
      pickThenDownload({ action: 'free-download', url: owned.free.item.id, files }, what);
      return;
    }
    if (event.target.closest('[data-free-close]')) { owned.free = null; renderOwnedFree(); renderBrowse(); return; }
    const img = event.target.closest('[data-free-img]');
    if (img) { owned.freeImg = Number(img.dataset.freeImg); renderOwnedFree(); return; }
    if (event.target.closest('[data-browse-retry]')) { loadBrowse(); return; }
    const add = event.target.closest('[data-daily-add]');
    if (add) {
      const id = add.dataset.dailyAdd;
      const card = owned.browse.data.cards.find(c => c.id === id);
      if (!card || dailyPending.has(id)) return;
      const body = { action: 'free-download', url: id, files: [] };
      if (!owned.data.target) {
        pickThenDownload(body, uiText`「${card.zh || card.name}」的全部免费文件`, { id, title: card.name });
        return;
      }
      dailyPending.add(id);
      renderBrowse();
      run(body, d => toast(d.queued ? uiText`已加入下载队列，共 ${d.queued} 个文件` : uiText('已经在下载了')))
        .finally(() => { dailyPending.delete(id); renderBrowse(); });
      return;
    }
    const card = event.target.closest('[data-browse-id]');
    if (card) {
      card.classList.add('loading');
      const seq = owned.browseSeq;
      ownedPost({ action: 'free', url: card.dataset.browseId }).then(d => {
        if (seq !== owned.browseSeq) return;
        renderOwned(d);
        $('ownedBrowseSide').scrollTop = 0;
      }).catch(error => { if (seq === owned.browseSeq) toast(error.message); })
        .finally(() => card.classList.remove('loading'));
      return;
    }
    const pg = event.target.closest('[data-browse-page]');
    if (pg) { owned.browse.page = Number(pg.dataset.browsePage); loadBrowse(); return; }
    const open = event.target.closest('[data-owned-open]');
    if (open) {
      api('api/item?id=' + encodeURIComponent(open.dataset.ownedOpen)).then((x) => { closeOwned(); openDetail(x.item); }).catch((e) => toast(e.message));
      return;
    }
    if (event.target.closest('#ownedDlToggle')) { owned.dlOpen = !owned.dlOpen; renderOwnedDownloads(); return; }
    if (event.target.closest('#ownedStop')) run({ action: 'stop' });
    if (event.target.closest('#ownedClear')) run({ action: 'clear' });
  });
}
