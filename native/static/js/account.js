'use strict';
// 账号：当前登录的账号、跟着账号走的显示偏好、收藏、设置里的「账号」页（改密码；管理员管理账号）。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const me = { name: '', role: '', perms: {}, quota: { limit: 0, used: 0 } };
// 成员可以逐项开关的权限（管理员始终全部拥有）；后端也按这个检查
const PERMS = [
  { key: 'organize', label: uiText('整理'), help: uiText('移动、新建文件夹、撤销、合并补全、统一文件名、修改素材显示名称') },
  { key: 'booth', label: uiText('商品来源与 BOOTH'), help: uiText('查看和核对来源候选、BOOTH 搜索和绑定；自动搜图任务由管理员启动') },
  { key: 'delete', label: uiText('删除'), help: uiText('删除素材（进回收站）、合并时删文件；还要「设置 → 记录与恢复 → 回收站」里的总开关打开') },
  { key: 'download', label: uiText('下载原文件'), help: uiText('下载压缩包、查看原图；关掉后只能看缩略图和资料') },
  { key: 'upload', label: uiText('上传'), help: uiText('上传素材到资源库（会往 NAS 里写新文件、占空间）') },
];

// can：当前账号有没有某项权限
function can(perm) {
  return isAdminUser() || Boolean(me.perms[perm]);
}
const STAR = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 3.8 2.5 5.1 5.6.8-4 3.9 1 5.6-5.1-2.7-5 2.7.9-5.6-4-3.9 5.6-.8z"/></svg>';

// 跟着账号走、换设备登录也一样的显示偏好（其余如当前分类、展开的分类只记在这台设备上）
const SYNC_KEYS = ['theme', 'slide', 'showDir', 'showFit', 'showTags', 'moveCategories', 'cleanTitle', 'showSuggest', 'density', 'sort', 'subdirSort', 'noticeSeen'];
let flushAccountPrefs = () => Promise.resolve();

const ROLE_LABEL = { admin: uiText('管理员'), member: uiText('成员'), guest: uiText('访客') };

function isAdminUser() {
  return me.role === 'admin';
}

function applyAccountAccess(data) {
  const enabled = Boolean(data.streamer), dirs = data.streamDirs || [];
  const changed = me.streamer !== undefined && (me.streamer !== enabled ||
    (enabled && JSON.stringify(me.streamDirs) !== JSON.stringify(dirs)));
  me.streamer = enabled;
  me.streamDirs = dirs;
  document.body.classList.toggle('streamer', enabled);
  $('streamerToggle').checked = enabled;
  $('streamDirsSummary').textContent = uiText`已选 ${dirs.length} 个屏蔽分类`;
  $('libraryBrandText').textContent = enabled ? uiText('直播模式') : uiText('素材库');
  if (changed && state.started) reloadStreamerPage();
  me.name = data.name;
  me.role = data.role;
  me.guidePending = Boolean(data.guidePending);
  me.categorySetupPending = Boolean(data.categorySetupPending);
  me.deployment = data.deployment || '';
  me.perms = data.perms || {};
  me.quota = data.quota || { limit: 0, used: 0 };
  document.body.classList.toggle('is-admin', isAdminUser());
  applyGuestUI();
  // 没有的权限：页面上对应的按钮藏起来（styles.css 里 body.no-<权限>）
  for (const p of PERMS) document.body.classList.toggle('no-' + p.key, !can(p.key));
}

// 启动时先取当前账号：把服务器上存的偏好写进本地，再往下初始化
async function loadMe() {
  const data = await api('api/me');
  await uiLocale.syncAccount(data);
  applyAccountAccess(data);
  for (const [key, value] of Object.entries(data.prefs || {})) {
    if (!SYNC_KEYS.includes(key)) continue;
    store.set(key, value, true);
    if (key in prefs) prefs[key] = value;
  }
  const pending = {};
  let timer = 0;
  let writing = Promise.resolve();
  flushAccountPrefs = () => {
    clearTimeout(timer);
    const keys = Object.keys(pending);
    if (!keys.length) return writing;
    const body = JSON.stringify({ prefs: { ...pending } });
    for (const key of keys) delete pending[key];
    writing = writing.then(() => fetch('api/me', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body, signal: AbortSignal.timeout?.(8000),
    })).catch(() => {});
    return writing;
  };
  store.onSet = (key, value) => {
    if (!SYNC_KEYS.includes(key)) return;
    pending[key] = value;
    clearTimeout(timer);
    timer = setTimeout(flushAccountPrefs, 800);
  };
  $('accountName').textContent = me.name;
}

async function logout() {
  try { await fetch('api/logout', { method: 'POST' }); } catch { /* 照样回到登录页 */ }
  location.href = 'login';
}

/* ---------- 收藏 ---------- */

function favButton(item, index) {
  return `<button class="fav-btn" type="button" data-fav="${index}" aria-pressed="${item.fav ? 'true' : 'false'}" title="${item.fav ? uiText('取消收藏') : uiText('收藏')}" aria-label="${item.fav ? uiText('取消收藏') : uiText('收藏')}">${STAR}</button>`;
}

async function setFavorite(item, on) {
  try {
    await api('api/favorite', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, on }) });
    if (on) companionReact('favorite');
    item.fav = on;
    refreshCard(item);
    const btn = document.querySelector('#detailActions [data-fav-detail]');
    if (btn && state.detail === item) btn.outerHTML = favDetailButton(item);
    popFav(item);
    toast(on ? uiText('已收藏，在「★ 收藏」里能看到') : uiText('已取消收藏'));
    if (!on && state.kind === 'fav') softReload();
  } catch (error) {
    toast(error.message);
  }
}

function favDetailButton(item) {
  return `<button class="btn fav-detail${item.fav ? ' on' : ''}" type="button" data-fav-detail aria-pressed="${item.fav ? 'true' : 'false'}">${STAR}${item.fav ? uiText('已收藏') : uiText('收藏')}</button>`;
}

/* ---------- 设置里的「账号」页 ---------- */

// 桌面版素材清单凭证（desktopmatch.go）：在桌面版里或已经有凭证时才显示这一块
async function loadMatchTokens() {
  let tokens = [];
  try { tokens = (await api('api/desktop-match-token')).tokens || []; } catch { /* 旧版本 / 出错：不显示 */ }
  const fmt = (s) => new Date(s * 1000).toLocaleString(uiLanguage, { hour12: false });
  $('matchTokenBlock').hidden = !tokens.length && !(typeof inDesktop !== 'undefined' && inDesktop);
  $('matchTokenList').innerHTML = tokens.length ? tokens.map((t) => uiMarkup`<li class="account-row">
      <span class="who"><b>桌面版凭证 ${esc(t.id.slice(0, 6))}</b><small class="status">领取于 ${fmt(t.created)} · ${t.lastUsed ? uiText('最近用过 ') + fmt(t.lastUsed) : uiText('还没用过')} · ${fmt(t.expires)} 过期</small></span>
      <span class="acts"><button class="text-btn" type="button" data-match-revoke="${esc(t.id)}">撤销</button></span></li>`).join('')
    : uiMarkup('<li class="account-row"><span class="who"><small>还没有凭证</small></span></li>');
}

async function renderAccountPage() {
  try { me.quota = (await api('api/me')).quota || me.quota; } catch { /* 用上次的 */ }
  $('accountSelf').innerHTML = `<b>${esc(me.name)}</b> · ${ROLE_LABEL[me.role] || uiText('成员')}${me.quota.limit ? ` · ${quotaText()}` : ''}`;
  if (!isGuestUser()) { loadActivity(); loadMatchTokens(); }
  if (!isAdminUser()) return;
  loadAdultDirs();
  const list = $('accountList');
  try {
    const data = await api('api/accounts');
    list.innerHTML = data.accounts.map((a) => uiMarkup`<li class="account-row${a.disabled ? ' off' : ''}" data-row="${esc(a.name)}">
      <span class="who"><b>${esc(a.name)}<i class="online-dot${a.online ? ' on' : ''}" title="${a.online ? uiText('在线') : uiText('离线')}"></i></b>${a.self ? uiMarkup('<small>（你）</small>') : ''}
        <small class="status">${statusText(a)}</small></span>
      ${a.role === 'admin' ? '' : `<span class="perms">${PERMS.filter((p) => a.role !== 'guest' || p.key === 'download').map((p) => `<label title="${esc(p.help)}"><input type="checkbox" data-perm="${p.key}" data-name="${esc(a.name)}"${a.perms && a.perms[p.key] ? ' checked' : ''}>${esc(p.label)}</label>`).join('')}</span>`}
      ${a.role === 'guest' ? uiMarkup`<span class="guest-scope">看不到：成人内容${a.blocked && a.blocked.length ? `、${esc(dirsText(a.blocked))}` : ''}<button class="text-btn" type="button" data-account="blocked" data-name="${esc(a.name)}">设置看不到的分类…</button></span>` : ''}
      ${a.role === 'admin' ? '' : uiMarkup`<label class="limit" title="家里宽带上行太多可能被封：每天 0 点重新计算；超了之后不能再开始新的下载，正在下的照常下完">每天最多<input type="number" min="0" step="0.5" inputmode="decimal" data-limit data-name="${esc(a.name)}" value="${a.limit ? +(a.limit / 2 ** 30).toPrecision(3) : ''}" placeholder="不限">GB<small>${a.today ? uiText`今天已下载 ${formatSize(a.today)}` : uiText('今天还没下载')}${a.limit && a.today >= a.limit ? uiText('（已用完）') : ''}</small></label>`}
      <span class="acts">
        <button class="text-btn" type="button" data-account="activity" data-name="${esc(a.name)}">操作记录</button>
        <button class="text-btn" type="button" data-account="reset" data-name="${esc(a.name)}">重置密码</button>
        ${a.self ? '' : uiMarkup`${a.role === 'member' ? uiMarkup`<button class="text-btn" type="button" data-account="role" data-role="admin" data-name="${esc(a.name)}">设为管理员</button><button class="text-btn" type="button" data-account="role" data-role="guest" data-name="${esc(a.name)}">改为访客</button>` : uiMarkup`<button class="text-btn" type="button" data-account="role" data-role="member" data-name="${esc(a.name)}">改为成员</button>`}
        <button class="text-btn" type="button" data-account="${a.disabled ? 'enable' : 'disable'}" data-name="${esc(a.name)}">${a.disabled ? uiText('启用') : uiText('停用')}</button>
        <button class="text-btn danger" type="button" data-account="delete" data-name="${esc(a.name)}">删除</button>`}
      </span>
    </li>`).join('');
    const pick = $('activityUser');
    const chosen = pick.value;
    pick.innerHTML = uiMarkup('<option value="">所有账号</option>') + data.accounts.map((a) => `<option value="${esc(a.name)}">${esc(a.name)}</option>`).join('');
    pick.value = data.accounts.some((a) => a.name === chosen) ? chosen : '';
    clearTimeout(refreshOnline.timer);
    refreshOnline.timer = setTimeout(refreshOnline, 15000);
  } catch (error) {
    list.innerHTML = `<li class="account-row">${esc(error.message)}</li>`;
  }
}

function statusText(a) {
  return `${ROLE_LABEL[a.role] || uiText('成员')}${a.disabled ? (a.autoOff === 'points' ? uiText(' · 积分扣光已停用（加分后自动恢复）') : uiText(' · 已停用')) : ''} · ${onlineText(a)}`;
}

// 账号页开着时每 15 秒刷新一次在线状态（只改在线点和状态文字，不重画整行，正在填的输入框不受影响）
async function refreshOnline() {
  clearTimeout(refreshOnline.timer);
  if ($('settings').hidden || document.querySelector('[data-page="account"]').hidden || !isAdminUser()) return;
  try {
    const data = await api('api/accounts');
    for (const a of data.accounts) {
      const row = document.querySelector(`#accountList [data-row="${CSS.escape(a.name)}"]`);
      if (!row) continue;
      const dot = row.querySelector('.online-dot');
      dot.classList.toggle('on', a.online > 0);
      dot.title = a.online ? uiText('在线') : uiText('离线');
      row.querySelector('.status').innerHTML = statusText(a);
    }
  } catch { /* 下次再试 */ }
  refreshOnline.timer = setTimeout(refreshOnline, 15000);
}

// 在线：现在开着素材库页面的设备数（实时，关页面立即算离线）；离线时写最近一次活动。
// active 只在内存里，应用重启后清空，这时用存在账号里的 lastSeen（每小时更新一次，所以最多差一小时）。
function onlineText(a) {
  const recent = a.recent > a.online ? uiText` · 5 分钟内用过 ${a.recent} 台` : '';
  if (a.online) return uiMarkup`<span class="online-text">在线 · ${a.online} 台设备</span>${recent}`;
  if (a.recent) return uiText`离线${recent}`;
  const last = a.active || a.lastSeen;
  if (!last) return uiText('从未登录');
  return uiText`离线 · 最近 ${esc(timeAgo(last))}`;
}

function timeAgo(sec) {
  const d = Date.now() / 1000 - sec;
  if (d < 3600) return uiText`${Math.max(1, Math.round(d / 60))} 分钟前`;
  if (d < 82800) return uiText`${Math.round(d / 3600)} 小时前`; // 23 小时以上算一天，不显示「24 小时前」
  if (d < 30 * 86400) return uiText`${Math.max(1, Math.round(d / 86400))} 天前`;
  return new Date(sec * 1000).toLocaleDateString(uiLanguage);
}

/* ---------- 每日下载限量 ---------- */

function quotaText() {
  const q = me.quota;
  if (!q.limit) return '';
  const left = q.limit - q.used;
  return left > 0
    ? uiText`今天还能下载 ${formatSize(left)}（每天 ${formatSize(q.limit)}，0 点重置）`
    : uiText`今天的下载额度（${formatSize(q.limit)}）已用完，明天 0 点后恢复`;
}

// 详情文件列表上方的额度提示（只有被限量的账号看得到）
function renderQuotaNote() {
  const note = $('quotaNote');
  const show = Boolean(me.quota.limit) && !$('detail').hidden && document.querySelector('#detailFiles a[download]');
  note.hidden = !show;
  if (!show) return;
  note.textContent = quotaText() + uiText('。超出后正在下的照常下完，只是不能再开始新的下载。');
  note.classList.toggle('out', me.quota.used >= me.quota.limit);
}

// 被限量的账号点下载：先问一声能不能开始，不能就说明原因（不然浏览器只显示「下载失败」）
async function checkDownload(event) {
  const link = event.target.closest('a[download]');
  if (!link || (!inDesktop && !me.quota.limit) || link.dataset.checked) return;
  const url = new URL(link.href, location.href);
  if (url.origin !== location.origin || url.searchParams.get('dl') !== '1' || !url.pathname.endsWith('/raw')) return;
  event.preventDefault();
  try {
    if (me.quota.limit) {
      const data = await api(`api/download-check?id=${encodeURIComponent(url.searchParams.get('id'))}&n=${encodeURIComponent(url.searchParams.get('n'))}`);
      if (data.quota) me.quota = data.quota;
      if (!data.ok) {
        toast(data.error, false, 'error');
        showToast(8000, 'error');
        renderQuotaNote();
        return;
      }
    }
    if (inDesktop && await deskSaveDownload(url)) return;
  } catch (error) {
    toast(error.message);
    return;
  }
  const go = document.createElement('a'); // 不放进页面，点它不会再进这个检查
  go.href = link.href;
  go.download = '';
  go.dataset.checked = '1';
  go.click();
  // 记账在服务器开始发文件时，稍后刷新一下显示
  setTimeout(refreshDownloadQuota, 1500);
}

async function refreshDownloadQuota() {
  if (!me.quota.limit) return;
  try { me.quota = (await api('api/me')).quota || me.quota; renderQuotaNote(); } catch { /* 忽略 */ }
}

/* ---------- 操作记录 ---------- */

const ACTIVITY_KINDS = { login: uiText('登录'), download: uiText('下载'), upload: uiText('上传'), move: uiText('移动'), undo: uiText('撤销'), delete: uiText('删除'), merge: uiText('合并'), rename: uiText('改名'), bind: uiText('绑定'), organize: uiText('整理'), account: uiText('账号') };
const activity = { shown: 0 };

async function loadActivity(more = false) {
  const list = $('activityList');
  if (!more) activity.shown = 0;
  const q = new URLSearchParams({ user: isAdminUser() ? $('activityUser').value : '', kind: $('activityKind').value });
  if (activity.shown) q.set('skip', activity.shown);
  try {
    const data = await api('api/activity?' + q);
    const showUser = isAdminUser() && !$('activityUser').value;
    const rows = data.entries.map((e) => {
      const t = new Date(e.time * 1000);
      return `<li><time datetime="${t.toISOString()}" title="${esc(t.toLocaleString(uiLanguage))}">${esc(activityTime(t))}</time><span class="kind">${esc(ACTIVITY_KINDS[e.kind] || e.kind)}</span><span class="text">${showUser ? `<span class="user">${esc(e.user)}</span>` : ''}${esc(e.text)}</span></li>`;
    }).join('');
    if (more) list.insertAdjacentHTML('beforeend', rows);
    else list.innerHTML = rows || uiMarkup('<li><span class="empty">还没有记录</span></li>');
    activity.shown += data.entries.length;
    $('activityMore').hidden = !data.more;
  } catch (error) {
    list.innerHTML = `<li><span class="empty">${esc(error.message)}</span></li>`;
  }
}

function activityTime(t) {
  const now = new Date();
  const hm = t.toLocaleTimeString(uiLanguage, { hour: '2-digit', minute: '2-digit' });
  if (t.toDateString() === now.toDateString()) return hm;
  if (t.getFullYear() === now.getFullYear()) return `${t.getMonth() + 1}/${t.getDate()} ${hm}`;
  return t.toLocaleDateString(uiLanguage);
}

// 页面开着时每分钟告诉服务器一声，账号列表里据此显示「在线」
// 页面开着就算在线（切到别的标签页也算）：每 30 秒一次，关页面时告诉服务器立即算离线
function startHeartbeat() {
  setInterval(() => api('api/ping').catch(() => {}), 30000);
  document.addEventListener('visibilitychange', () => { if (!document.hidden) api('api/ping').catch(() => {}); });
  window.addEventListener('pagehide', () => {
    try { fetch('api/ping?bye=1', { method: 'POST', keepalive: true, headers: { 'X-VRC-Request': '1' } }); } catch { /* 关页面时发不出去就等 90 秒自然离线 */ }
  });
}

async function accountAction(action, name, extra = {}) {
  try {
    await api('api/accounts', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action, name, ...extra }) });
    renderAccountPage();
    return true;
  } catch (error) {
    toast(error.message);
    return false;
  }
}

function bindAccount() {
  $('accountBtn').addEventListener('click', () => openSettings('account'));
  $('matchTokenList').addEventListener('click', async (event) => {
    const btn = event.target.closest('[data-match-revoke]');
    if (!btn) return;
    btn.disabled = true;
    try {
      await api('api/desktop-match-token', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ revoke: btn.dataset.matchRevoke }) });
      toast(uiText('已撤销'));
    } catch (e) { toast(e.message); }
    loadMatchTokens();
  });
  $('logoutBtn').addEventListener('click', logout);
  $('detail').addEventListener('click', checkDownload);
  $('activityUser').addEventListener('change', () => loadActivity());
  $('activityKind').addEventListener('change', () => loadActivity());
  $('activityMore').addEventListener('click', () => loadActivity(true));
  startHeartbeat();
  // 卡片上的星标：先于打开详情处理
  $('grid').addEventListener('click', (event) => {
    const btn = event.target.closest('[data-fav]');
    if (!btn) return;
    event.preventDefault();
    event.stopPropagation();
    const item = state.items[Number(btn.dataset.fav)];
    if (item) setFavorite(item, !item.fav);
  }, true);
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('[data-fav-detail]') && state.detail) setFavorite(state.detail, !state.detail.fav);
  });
  $('passwordForm').addEventListener('submit', async (event) => {
    event.preventDefault();
    const [oldPassword, newPassword, again] = ['pwOld', 'pwNew', 'pwAgain'].map((id) => $(id).value);
    if (newPassword !== again) { toast(uiText('两次输入的新密码不一样')); return; }
    try {
      await api('api/me', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ oldPassword, newPassword }) });
      $('passwordForm').reset();
      toast(uiText('密码已修改，其他设备上的登录已退出'));
    } catch (error) {
      toast(error.message);
    }
  });
  $('accountCreate').addEventListener('submit', async (event) => {
    event.preventDefault();
    const name = $('newAccountName').value.trim();
    const ok = await accountAction('create', name, { password: $('newAccountPassword').value, role: $('newAccountRole').value });
    if (ok) { $('accountCreate').reset(); toast(uiText`已新建账号 ${name}`); }
  });
  $('accountList').addEventListener('change', async (event) => {
    const limit = event.target.closest('[data-limit]');
    if (limit) {
      const gb = Number(limit.value || 0);
      if (!(gb >= 0)) { toast(uiText('上限请填数字（GB），空着就是不限')); return; }
      if (await accountAction('limit', limit.dataset.name, { limitGB: gb })) {
        toast(gb ? uiText`${limit.dataset.name} 每天最多下载 ${gb} GB，0 点重置` : uiText`${limit.dataset.name} 下载不限量`);
      }
      return;
    }
    const box = event.target.closest('[data-perm]');
    if (!box) return;
    const ok = await accountAction('perms', box.dataset.name, { perms: { [box.dataset.perm]: box.checked } });
    if (ok) toast(uiText`已${box.checked ? uiText('给') : uiText('取消')} ${box.dataset.name} 的「${PERMS.find((p) => p.key === box.dataset.perm).label}」权限，对方刷新页面后生效`);
    else box.checked = !box.checked;
  });
  $('accountList').addEventListener('click', async (event) => {
    const btn = event.target.closest('[data-account]');
    if (!btn) return;
    const { account: action, name, role } = btn.dataset;
    if (action === 'blocked') {
      const row = (await api('api/accounts')).accounts.find((a) => a.name === name);
      editBlocked(name, (row && row.blocked) || []);
    } else if (action === 'activity') {
      $('activityUser').value = name;
      loadActivity();
      $('activityBlock').scrollIntoView({ behavior: 'smooth', block: 'start' });
    } else if (action === 'reset') {
      const password = prompt(uiText`给 ${name} 设一个新密码（至少 6 位）。改后这个账号在所有设备上都要重新登录。`);
      if (password && await accountAction('reset', name, { password })) toast(uiText`已重置 ${name} 的密码`);
    } else if (action === 'delete') {
      if (confirm(uiText`删除账号 ${name}？它的收藏、我的模型和偏好也会一起删掉，不影响素材文件。`)) accountAction('delete', name);
    } else {
      accountAction(action, name, { role });
    }
  });
}
