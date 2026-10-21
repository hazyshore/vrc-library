'use strict';

// BOOTH 已购（boothowned.go）：连上 BOOTH 账号、读已购 / 礼物 / 免费下载，按文件名对上库里的素材，绑定或下载到 NAS。

const owned = { data: null, filter: 'all', timer: 0, picking: '', editingCookie: false };
const OWNED_STATUS = {
  bound: { label: '已绑定', cls: 'ok', help: '库里已有素材绑着这个商品' },
  match: { label: '可绑定', cls: 'accent', help: '库里有同名的压缩包，还没绑商品号' },
  other: { label: '绑着别的商品', cls: 'warn', help: '同名压缩包已经绑着另一个商品号，请到详情里核对' },
  missing: { label: '库里没有', cls: 'muted', help: '没找到同名的压缩包' },
};
const OWNED_KIND = { purchase: '已购', gift: '礼物', free: '免费' };
const ownedPost = (body) => api('api/booth-owned', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

async function openOwned() {
  $('ownedDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  owned.editingCookie = false;
  $('ownedList').innerHTML = '<p class="set-help owned-empty">读取中…</p>';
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
  if (d.syncing) state = `<span class="owned-dot busy"></span>${esc(d.message || '正在读取…')}`;
  else if (d.error) state = `<span class="owned-dot bad"></span>${esc(d.error)}`;
  else if (d.synced) state = `<span class="owned-dot good"></span>已连上 · ${timeAgo(d.synced)}读取 · ${d.items.length} 个商品`;
  else state = '<span class="owned-dot"></span>还没读取过';
  $('ownedState').innerHTML = state;
  $('ownedSync').disabled = d.syncing;
  $('ownedTargetPath').textContent = d.target ? pathLabel(d.target) : '还没选';
  $('ownedTargetChange').classList.toggle('unset', !d.target);
  $('ownedTargetChange').hidden = !d.canDownload;
  $('ownedTargetNote').hidden = d.canDownload;
  $('ownedTargetNote').textContent = '没有「上传」权限，不能下载到 NAS';
  // 筛选
  const c = d.counts || {};
  const tabs = [['all', '全部', d.items.length], ['missing', '库里没有', c.missing || 0], ['match', '可绑定', c.match || 0], ['bound', '已绑定', c.bound || 0], ['other', '绑着别的商品', c.other || 0]];
  $('ownedFilter').innerHTML = tabs.filter(([k, , n]) => k === 'all' || n).map(([k, label, n]) =>
    `<button type="button" role="tab" data-owned-filter="${k}" aria-selected="${owned.filter === k}">${label}<span class="num">${n}</span></button>`).join('');
  renderOwnedList();
  renderOwnedDownloads();
  ownedPoll();
}

function ownedVisible() {
  const d = owned.data;
  if (!d) return [];
  const q = foldQuery($('ownedQuery').value);
  return d.items.filter((it) => (owned.filter === 'all' || it.status === owned.filter)
    && (!q || foldQuery([it.title, it.shop, ...(it.files || []).map((f) => f.name)].join(' ')).includes(q)));
}

function foldQuery(s) { return (s || '').normalize('NFKC').toLowerCase().trim(); }

function renderOwnedList() {
  const d = owned.data;
  if (!d || !d.hasCookie) { $('ownedList').innerHTML = ''; return; }
  const items = ownedVisible();
  // 批量按钮：可绑定 → 全部绑定；库里没有 → 全部下载
  const bulk = $('ownedBulk');
  const missingFiles = items.filter((it) => it.status === 'missing').flatMap((it) => (it.files || []).filter((f) => !f.have));
  const bindable = items.filter((it) => it.status === 'match');
  bulk.hidden = true;
  if (owned.filter === 'match' && bindable.length && d.canBind) { bulk.hidden = false; bulk.textContent = `全部绑定（${bindable.length} 个商品）`; bulk.dataset.action = 'bind'; }
  if (owned.filter === 'missing' && missingFiles.length && d.canDownload) { bulk.hidden = false; bulk.textContent = `全部下载到 NAS（${missingFiles.length} 个文件）`; bulk.dataset.action = 'download'; }
  if (!d.synced && !d.syncing) { $('ownedList').innerHTML = '<p class="set-help owned-empty">点「重新读取」把已购清单读进来。</p>'; return; }
  if (!items.length) { $('ownedList').innerHTML = `<p class="set-help owned-empty">${d.items.length ? '没有符合条件的商品。' : '已购、礼物、免费下载里都还没有商品。'}</p>`; return; }
  const queued = new Set((d.downloads || []).filter((x) => x.status === 'queued' || x.status === 'running').map((x) => x.file));
  $('ownedList').innerHTML = items.slice(0, 400).map((it) => {
    const st = OWNED_STATUS[it.status] || OWNED_STATUS.missing;
    const files = (it.files || []).map((f) => `<li class="${f.have ? 'have' : ''}"><span class="owned-file-name" title="${esc(f.name)}">${esc(f.name)}</span>${f.have
      ? '<span class="owned-have">✓ 库里有</span>'
      : queued.has(f.id) ? '<span class="owned-have">排队中…</span>' : d.canDownload ? `<button class="btn" type="button" data-owned-download="${esc(f.id)}">下载</button>` : '<span class="owned-have">库里没有</span>'}</li>`).join('');
    const locals = (it.local || []).slice(0, 4).map((l) => `<button type="button" class="owned-local" data-owned-open="${esc(l.id)}" title="${esc(pathLabel(l.path))}">${esc(l.title)}${l.booth && l.booth !== it.id ? ` <small>#${esc(l.booth)}</small>` : ''}</button>`).join('');
    return `<article class="owned-item">
      <a class="owned-thumb" href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">${it.thumb ? `<img src="${esc(it.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : ''}</a>
      <div class="owned-main">
        <div class="owned-title"><a href="${esc(boothURL(it.id))}" target="_blank" rel="noopener noreferrer">${esc(it.title || '#' + it.id)}</a></div>
        <div class="owned-meta">${esc(it.shop || '')}${(it.kinds || []).map((k) => `<span class="chip">${OWNED_KIND[k] || k}</span>`).join('')}<span class="chip owned-st ${st.cls}" title="${st.help}">${st.label}</span>${it.status === 'match' && d.canBind ? `<button class="btn primary" type="button" data-owned-bind="${esc(it.id)}">绑定</button>` : ''}</div>
        ${locals ? `<div class="owned-locals">库里：${locals}</div>` : ''}
        <ul class="owned-files">${files}</ul>
      </div>
    </article>`;
  }).join('') + (items.length > 400 ? `<p class="set-help owned-empty">还有 ${items.length - 400} 个，用上面的筛选或搜索缩小范围。</p>` : '');
}

function renderOwnedDownloads() {
  const d = owned.data;
  const list = (d && d.downloads) || [];
  const box = $('ownedDownloads');
  box.hidden = !list.length;
  if (!list.length) { box.innerHTML = ''; return; }
  const active = list.filter((x) => x.status === 'queued' || x.status === 'running').length;
  const failed = list.filter((x) => x.status === 'failed').length;
  const head = `<div class="owned-dl-head"><b>下载到 NAS</b><span>${active ? `还剩 ${active} 个${d.speed ? ' · ' + formatSize(d.speed) + '/s' : ''}` : `已结束${failed ? ` · ${failed} 个失败` : ''}`}</span>
    ${active ? '<button class="btn" type="button" id="ownedStop">停止</button>' : '<button class="btn" type="button" id="ownedClear">清除记录</button>'}</div>`;
  const rows = list.slice(0, 30).map((x) => {
    const pct = x.size > 0 ? Math.min(100, Math.round((x.got || 0) * 100 / x.size)) : 0;
    const text = { queued: '排队中', running: x.size > 0 ? `${pct}% · ${formatSize(x.got || 0)} / ${formatSize(x.size)}` : formatSize(x.got || 0), done: '✓ 已入库', skipped: '已经有了，跳过', failed: x.error || '失败' }[x.status];
    return `<li class="owned-dl ${x.status}"><span class="owned-file-name" title="${esc(x.title)}">${esc(x.name)}</span><span class="owned-dl-state" title="${esc(x.path || x.error || '')}">${esc(text)}</span>${x.status === 'running' ? `<span class="owned-bar"><i style="width:${pct}%"></i></span>` : ''}</li>`;
  }).join('');
  box.innerHTML = head + `<ul>${rows}</ul>`;
}

function formatSize(n) {
  if (n >= 1 << 30) return (n / (1 << 30)).toFixed(1) + ' GB';
  if (n >= 1 << 20) return (n / (1 << 20)).toFixed(1) + ' MB';
  return Math.max(1, Math.round(n / 1024)) + ' KB';
}

/* ---------- 下载位置：逐层选分类文件夹（和上传一样） ---------- */

async function loadOwnedDir(path) {
  const list = $('ownedDirList');
  list.innerHTML = '<li class="move-empty">读取中…</li>';
  let data;
  try { data = await api('api/dirs?path=' + encodeURIComponent(path) + '&only=category'); } catch (error) { list.innerHTML = `<li class="move-empty">${esc(error.message)}</li>`; return; }
  if (!data.path && state.singleRoot && data.dirs.length === 1) return loadOwnedDir(data.dirs[0].path);
  owned.picking = data.path;
  const parts = data.path ? data.path.split('/') : [];
  const crumbs = [];
  for (let i = state.singleRoot ? 1 : 0; i <= parts.length; i++) {
    const p = parts.slice(0, i).join('/');
    if (i === 0) { crumbs.push({ name: '授权目录', path: '' }); continue; }
    const node = findNode(p);
    crumbs.push({ name: i === 1 && state.singleRoot ? '资源库' : node ? node.name : parts[i - 1], path: p });
  }
  $('ownedCrumbs').innerHTML = crumbs.map((c, i) => i < crumbs.length - 1
    ? `<button type="button" data-owned-dir="${esc(c.path)}">${esc(c.name)}</button><span class="sep">/</span>`
    : `<span class="here">${esc(c.name)}</span>`).join('');
  data.dirs.sort((a, b) => nameCompare(a.name, b.name));
  list.innerHTML = data.dirs.length
    ? data.dirs.map((x) => `<li><button type="button" data-owned-dir="${esc(x.path)}">${ICON.folder}<span class="name">${esc(x.name)}</span>${x.count ? `<span class="num">${x.count}</span>` : ''}${ICON.chevron}</button></li>`).join('')
    : '<li class="move-empty">这里没有子分类，可以直接选这里。</li>';
  $('ownedPickHere').disabled = !data.path;
  $('ownedPickHere').textContent = data.path ? `下载到「${crumbs.at(-1).name}」` : '先选一个文件夹';
}

/* ---------- 绑定事件 ---------- */

function bindOwned() {
  $('ownedBtn').addEventListener('click', () => { closeSidebar(); openOwned(); });
  document.querySelectorAll('[data-close-owned]').forEach((el) => el.addEventListener('click', closeOwned));
  const run = async (body, done) => {
    try { const d = await ownedPost(body); renderOwned(d); if (done) done(d); } catch (error) { toast(error.message); }
  };
  $('ownedCookieSave').addEventListener('click', () => {
    const cookie = $('ownedCookie').value.trim();
    if (!cookie) { toast('请先粘贴 Cookie'); return; }
    owned.editingCookie = false;
    run({ action: 'cookie', cookie }, () => { $('ownedCookie').value = ''; toast('已保存，正在读取已购清单'); });
  });
  $('ownedCookie').addEventListener('keydown', (e) => { if (e.key === 'Enter') $('ownedCookieSave').click(); });
  $('ownedCookieChange').addEventListener('click', () => { owned.editingCookie = true; renderOwned(owned.data); $('ownedCookie').focus(); });
  $('ownedCookieCancel').addEventListener('click', () => { owned.editingCookie = false; $('ownedCookie').value = ''; renderOwned(owned.data); });
  $('ownedCookieClear').addEventListener('click', () => {
    if (confirm('断开 BOOTH 账号？会删掉 NAS 上保存的 Cookie；已读到的清单和已下载的文件保留。')) run({ action: 'cookie', cookie: '' }, () => toast('已断开 BOOTH 账号'));
  });
  $('ownedSync').addEventListener('click', () => run({ action: 'sync' }));
  $('ownedTargetChange').addEventListener('click', () => {
    $('ownedPicker').hidden = false;
    const t = owned.data?.target || uploadDefaultTarget();
    loadOwnedDir(t.includes('/') ? t.slice(0, t.lastIndexOf('/')) : '');
  });
  $('ownedPickCancel').addEventListener('click', () => { $('ownedPicker').hidden = true; });
  $('ownedPickHere').addEventListener('click', () => run({ action: 'target', target: owned.picking }, () => { $('ownedPicker').hidden = true; toast('已设好下载位置'); }));
  $('ownedQuery').addEventListener('input', renderOwnedList);
  $('ownedBulk').addEventListener('click', () => {
    const items = ownedVisible();
    if ($('ownedBulk').dataset.action === 'bind') {
      const ids = items.filter((it) => it.status === 'match').map((it) => it.id);
      run({ action: 'bind', ids }, (d) => toast(`已绑定 ${d.bound} 个素材，正在补资料`));
    } else {
      const files = items.filter((it) => it.status === 'missing').flatMap((it) => (it.files || []).filter((f) => !f.have).map((f) => f.id));
      if (!owned.data.target) { toast('请先选下载位置'); $('ownedTargetChange').click(); return; }
      if (confirm(`把 ${files.length} 个文件下载到「${pathLabel(owned.data.target)}」？会一个一个下，可以随时停止。`)) run({ action: 'download', files }, (d) => toast(`已排进 ${d.queued} 个文件`));
    }
  });
  $('ownedDialog').addEventListener('click', (event) => {
    const f = event.target.closest('[data-owned-filter]');
    if (f) { owned.filter = f.dataset.ownedFilter; renderOwned(owned.data); return; }
    const dir = event.target.closest('[data-owned-dir]');
    if (dir) { loadOwnedDir(dir.dataset.ownedDir); return; }
    const bind = event.target.closest('[data-owned-bind]');
    if (bind) { run({ action: 'bind', ids: [bind.dataset.ownedBind] }, (d) => toast(d.bound ? `已绑定 ${d.bound} 个素材，正在补资料` : '没有可以绑定的素材')); return; }
    const dl = event.target.closest('[data-owned-download]');
    if (dl) {
      if (!owned.data.target) { toast('请先选下载位置'); $('ownedTargetChange').click(); return; }
      run({ action: 'download', files: [dl.dataset.ownedDownload] }, (d) => toast(d.queued ? '已开始下载' : '已经在下载了'));
      return;
    }
    const open = event.target.closest('[data-owned-open]');
    if (open) {
      api('api/item?id=' + encodeURIComponent(open.dataset.ownedOpen)).then((x) => { closeOwned(); openDetail(x.item); }).catch((e) => toast(e.message));
      return;
    }
    if (event.target.closest('#ownedStop')) run({ action: 'stop' });
    if (event.target.closest('#ownedClear')) run({ action: 'clear' });
  });
}
