'use strict';
// 在桌面版（Wails 窗口，仓库里的 desktop/）里打开时：桌面版打开素材库的地址带 #vrc-desktop，
// 记在这个窗口的 sessionStorage 里（登录页 login.go 也会记），刷新、登录后都认得。
// （不能看 User-Agent：Wails 只改发出去的请求头，页面里读到的 navigator.userAgent 不带它的标记。）
// 桌面版的窗口是 Win11 的 Mica 背景，这里给页面加上 html.desktop，底色和侧栏改成半透明（styles.css 末尾）；
// 顶栏显示「切换」，回到桌面版的起始页换素材库（Mica 窗口里看不到菜单栏，快捷键 Ctrl+L 也能回去）。
// 其余和浏览器里一样：登录、下载都直接连这台素材库。
const deskImportLink = location.hash.startsWith('#vrc-desktop&importItem=') ? new URLSearchParams(location.hash.slice(1)) : null;
const deskInboxToken = /^#vrc-desktop&inbox=([a-zA-Z0-9]{26})$/.exec(location.hash)?.[1];
const deskInboxShortcut = location.hash === '#vrc-desktop&open=inbox';
const inDesktop = (() => {
  try {
    const marker = /^#vrc-desktop(?:&netdisk=([0-9a-f]{32}))?$/.exec(location.hash);
    if (marker || deskImportLink || deskInboxToken || deskInboxShortcut) {
      sessionStorage.setItem('vrc-desktop', '1');
      if (deskInboxToken) sessionStorage.setItem('vrc-inbox-token', deskInboxToken);
      if (deskInboxShortcut) sessionStorage.setItem('vrc-inbox-settings', '1');
      if (marker?.[1]) sessionStorage.setItem('vrc-netdisk-token', marker[1]);
      history.replaceState(null, '', location.pathname + location.search);
    }
    return sessionStorage.getItem('vrc-desktop') === '1';
  } catch { return false; }
})();
if (inDesktop) {
  document.documentElement.classList.add('desktop');
  $('desktopSwitchBtn').hidden = false;
}

// ---------- 改模（桌面版 desktop/modding.go、flow.html）----------
// 详情页的「用它开始改模」「导入到当前工程」：先用这个页面的登录向素材库换一张下载票据（/api/desktop-ticket），
// 再盖一层桌面版的 flow.html（iframe，wails.localhost），把票据交给它；下载、检查依赖、交给 Unity 都由桌面程序做。
// iframe 里发出的请求 WebView2 不交给桌面程序，所以步骤页的接口请求由这里转发（vrc-mod-fetch → 桌面程序按 CORS 只认窗口里的素材库）。
// 顶栏的「正在改：…」也是这里直接问桌面程序（/api/mod/state）。只认 wails.localhost 发来的消息，也只把票据发给它。
const DESK_ORIGIN = 'http://wails.localhost';
const desk = { current: null, flow: null, opening: false, imported: new Set(), importedFor: '' };

if (inDesktop) {
  window.addEventListener('pageshow', async () => {
    try {
      const { label } = await deskFetch('/api/wheel-shortcut');
      if (typeof label !== 'string' || !label) return;
      $('desktopWheelShortcut').textContent = $('guideWheelShortcut').textContent = label;
      $('desktopWheelSettings').hidden = false;
    } catch { /* 兼容旧版桌面客户端 */ }
  });
}

let inboxEmbedded = false;

function renderDownloadInboxSettings(tab) {
  const content = $('desktopInboxContent');
  if (tab !== 'inbox') {
    content.replaceChildren();
    return;
  }
  if (content.childElementCount) return;
  if (!inboxEmbedded) {
    const link = document.createElement('a');
    link.className = 'btn'; link.href = DESK_ORIGIN + '/inbox'; link.textContent = uiText('在桌面客户端打开下载待入库');
    content.append(link);
    return;
  }
  const frame = document.createElement('iframe');
  frame.title = uiText('待处理文件和监听目录');
  frame.src = DESK_ORIGIN + '/inbox?theme=' + encodeURIComponent(document.documentElement.dataset.theme || 'system');
  content.append(frame);
}

async function openDownloadInboxSettings() {
  await openSettings('inbox');
}

async function initDownloadInbox() {
  try {
    const { count, embedded } = await deskFetch('/api/inbox-count');
    if (!Number.isInteger(count)) return;
    inboxEmbedded = embedded === true;
    $('desktopInboxTab').hidden = false;
  } catch { return; }
  if (sessionStorage.getItem('vrc-inbox-settings')) {
    sessionStorage.removeItem('vrc-inbox-settings');
    await openDownloadInboxSettings();
  }
  const token = deskInboxToken || sessionStorage.getItem('vrc-inbox-token');
  if (!token) return;
  sessionStorage.removeItem('vrc-inbox-token');
  await importInboxFile(token);
}

window.addEventListener('message', event => {
  if (event.origin !== DESK_ORIGIN) return;
  const frame = $('desktopInboxContent')?.querySelector('iframe');
  if (!frame || event.source !== frame.contentWindow) return;
  const data = event.data;
  if (data?.type === 'inbox-height' && Number.isFinite(data.height)) {
    // 让设置面板负责滚动，包括展开「待确认」后的完整列表。
    frame.style.height = Math.max(160, Math.ceil(data.height)) + 'px';
  }
  if (data?.type === 'inbox-import' && /^[A-Z2-7]{26}$/.test(data.token)) {
    void importInboxFile(data.token);
  }
});

async function importInboxFile(token) {
  if (!can('upload')) { toast(uiText('此账号没有上传权限，文件仍在下载待入库中')); return; }
  try {
    const path = '/api/inbox-transfer';
    const info = await deskFetch(path, { token, action: 'info' });
    const entries = (info.files || [{ ...info, token }]).map(({ name, size, rel, token: fileToken }) => ({ rel, file: {
      name, size,
      async inboxRead(start, end, signal) {
        const response = await nativeFetch(DESK_ORIGIN + path, {
          method: 'POST', signal, headers: { 'Content-Type': 'application/json', 'X-VRC-Desktop': '1' },
          body: JSON.stringify({ token: fileToken, action: 'read', offset: start, length: end - start }),
        });
        if (!response.ok) throw Object.assign(new Error((await response.json()).error || uiText('读取下载文件失败')), { status: response.status });
        const chunk = await response.blob();
        if (chunk.size !== end - start) throw Error(uiText('下载文件读取不完整'));
        return chunk;
      },
      inboxDone: () => deskFetch(path, { token: fileToken, action: 'done' }),
    } }));
    if (!$('settings').hidden) closeSettings();
    openUpload(entries);
    if (info.files) return;
    const file = entries[0].file;
    const name = file.name;
    const group = upload.files.find(entry => entry.file === file)?.group;
    if (!group) return;
    const result = await api('api/items?limit=30&q=' + encodeURIComponent(uploadStem(name)));
    const matches = result.items.filter(item => item.files?.some(f => f.name.toLowerCase() === name.toLowerCase()));
    if (matches.length) {
      group.inboxMatch = uiText('库内同名候选 · ') + matches.slice(0, 3).map(item => item.base || item.title).join('、');
      renderUploadList();
    }
  } catch (error) { toast(error.message); }
}

function renderDesktopRoots(roots) {
  $('desktopRootsList').replaceChildren(...roots.map(path => {
    const li = document.createElement('li');
    li.textContent = path;
    return li;
  }));
}

$('desktopRootAdd').addEventListener('click', async () => {
  const btn = $('desktopRootAdd'), status = $('desktopRootsStatus');
  btn.disabled = true;
  status.textContent = '';
  try {
    const choice = await deskFetch('/local/pick-additional', {});
    if (!choice.path) return;
    const result = await api('api/desktop-roots', {method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(choice)});
    settingsData.roots = result.roots;
    renderDesktopRoots(result.roots);
    status.textContent = uiText('已添加文件夹，扫描后可在「全部素材」查看。');
    void refreshState();
  } catch (error) {
    status.textContent = error.message;
  } finally { btn.disabled = false; }
});

function deskModActions(item) {
  if (!inDesktop || isGuestUser() || !canDownload(item) || !(item.files || []).length) return '';
  return `<span class="desk-acts" id="deskActs">${deskActsHTML(item)}</span>`;
}
// 「用它开始改模」只给模型本体：单模型适配下的「本体」，或分类名像模型的（「模型」「Avatar」「本体」「素体」）；
// 衣服、头发、纹身、多模型适配的配件都只给「导入到当前工程」
const deskIsModel = (item) => !item.pluginKind && (item.category === '本体' ||
  (!item.model && !/^(多模型|multi-avatar)/i.test(item.category || '') && /模型|avatar|本体|素体/i.test(item.category || '')));
function deskActsHTML(item) {
  const cur = desk.current;
  const importLabel = item.pluginKind ? uiText('导入 Unity') : cur ? uiText('导入到当前工程') : uiText('导入到 Unity 工程');
  const unity = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3 4 7.5v9L12 21l8-4.5v-9zM4 7.5 12 12l8-4.5M12 12v9"/></svg>';
  return (!deskIsModel(item) ? '' : uiMarkup`<button class="btn" type="button" data-desk-mod="start" title="用这个模型新建 Unity 工程，装好依赖、导入模型，之后边改边从素材库导入">${unity}用它开始改模</button>`)
    + `<button class="btn" type="button" data-desk-mod="import" title="${cur ? uiText('导入到「') + esc(cur.name) + uiText('」（可以换一个工程）') : uiText('选一个 Unity 工程导入')}">${unity}${importLabel}</button>`;
}
// 当前改模工程的素体对上素材库认得的模型（「适配模型」里的名字）：先看记下的素体名，再看工程名；
// 名字或日文名出现在里面就算，几个都对上时取名字最长的（「Milfy」和「Milfy Eku」之类）
function deskAvatar() {
  const cur = desk.current;
  if (!cur || !(state.avatars || []).length) return '';
  for (const text of [cur.avatar, cur.name]) {
    const t = String(text || '').toLowerCase();
    if (!t) continue;
    const hits = state.avatars.filter((a) => a.name && (t === a.name.toLowerCase() || t.includes(a.name.toLowerCase()) || (a.ja && t.includes(a.ja.toLowerCase()))));
    if (hits.length) return hits.sort((x, y) => y.name.length - x.name.length)[0].name;
  }
  return '';
}

function deskRender() {
  const chip = $('deskModChip');
  if (chip) {
    chip.hidden = !desk.current;
    if (desk.current) {
      $('deskModName').textContent = desk.current.name;
      chip.title = uiText('正在改：') + desk.current.name + (desk.current.avatar ? uiText('（素体：') + desk.current.avatar + '）' : '') + uiText('。点这里打开 Unity 工程页');
    }
  }
  // 「适配 Milfy」：一点只看适配当前素体的素材，再点取消
  const fit = $('deskFitBtn');
  if (fit) {
    const name = deskAvatar();
    fit.hidden = !name;
    if (name) {
      $('deskFitName').textContent = avatarLabel(name) || name;
      fit.setAttribute('aria-pressed', String(state.avatar === name));
      fit.title = state.avatar === name ? uiText('正在只看适配 ') + name + uiText(' 的素材，点一下取消') : uiText('只看适配 ') + name + uiText('（当前改模工程的素体）的素材');
    }
  }
  const acts = $('deskActs');
  if (acts && state.detail) acts.innerHTML = deskActsHTML(state.detail);
}
// 桌面程序的接口（不经过 core.js 的 fetch 钩子：那是给素材库自己的接口用的）
async function deskFetch(path, body, signal) {
  const init = body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Desktop': '1' }, body: JSON.stringify(body) };
  const started = performance.now();
  let res;
  try {
    res = await nativeFetch(DESK_ORIGIN + path, { ...init, signal });
  } catch (error) {
    if (error?.name !== 'AbortError') recordSupportRequest(path, 0, started, true);
    throw error;
  }
  if (!res.ok || performance.now() - started >= 5000) recordSupportRequest(path, res.status, started, true);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '桌面版返回 ' + res.status);
  return data;
}

const deskDownloadPath = '/api/mod/save-download';
const deskDownloads = new Map();
let deskDownloadSupported;

// 桌面端将响应流写到 Windows 下载文件夹，WebView 不打开内置下载浮层。
async function deskSaveDownload(url) {
  if (deskDownloadSupported === undefined) {
    deskDownloadSupported = await deskFetch(deskDownloadPath).then((r) => Boolean(r.supported), (error) => {
      if (error.message === '桌面版返回 404') return false;
      throw error;
    });
  }
  if (!deskDownloadSupported) return false;
  const file = url.searchParams.get('n');
  const key = url.href;
  if (deskDownloads.has(key)) return true;
  const row = { name: file, done: 0, total: 0 };
  deskDownloads.set(key, row);
  renderDeskDownloads();
  try {
    let ticket;
    try {
      ticket = await api('api/desktop-ticket', { method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: url.searchParams.get('id'), file }) });
    } catch (error) {
      // 旧服务端的访客不支持文件票据，原下载入口仍会重新核对咒语权限。
      if (isGuestUser()) return false;
      throw error;
    }
    if (ticket.file !== file) return false; // 旧服务端只签发改模票据
    const job = await deskFetch(deskDownloadPath, { base: new URL('.', location.href).href, ticket: ticket.ticket, file });
    Object.assign(row, job);
    renderDeskDownloads();
    setTimeout(() => refreshDownloadQuota(), 1200);
    void watchDeskDownload(key, row);
    return true;
  } finally {
    if (!row.id) { deskDownloads.delete(key); renderDeskDownloads(); }
  }
}

async function watchDeskDownload(key, row) {
  let failures = 0;
  for (;;) {
    await new Promise((resolve) => setTimeout(resolve, 900));
    try {
      Object.assign(row, await deskFetch(deskDownloadPath + '?id=' + encodeURIComponent(row.id)));
      failures = 0;
    } catch {
      if (++failures < 4) continue;
      toast(uiText('无法读取下载进度，请查看 Windows 下载文件夹'));
      break;
    }
    if (row.phase === 'running') { renderDeskDownloads(); continue; }
    if (row.phase === 'done') toast(uiText('已保存到下载文件夹：') + row.name);
    else if (row.phase === 'canceled') toast(uiText('已取消下载：') + row.name);
    else toast(row.error || uiText('下载失败'), false, 'error');
    break;
  }
  deskDownloads.delete(key);
  renderDeskDownloads();
  refreshDownloadQuota();
}

function renderDeskDownloads() {
  const panel = $('deskDownloads');
  const task = $('deskImportTask');
  const flow = desk.flow;
  // 后台时只藏起 iframe，让里面的步骤和已有的界面状态继续保留。
  task.hidden = !flow?.frame.hidden || !flow.status;
  if (!task.hidden) {
    const [name, progress] = task.children;
    name.textContent = name.title = flow.itemTitle;
    progress.textContent = flow.status.text;
  }
  panel.hidden = task.hidden && !deskDownloads.size;
  // 更新现有进度节点，保留键盘焦点与正在按下的取消按钮。
  for (const el of [...panel.children]) {
    if (el !== task && ![...deskDownloads.values()].some((row) => row.element === el)) el.remove();
  }
  for (const row of deskDownloads.values()) {
    if (!row.element) {
      const el = document.createElement('div');
      el.innerHTML = uiMarkup('<span class="desk-download-name"></span><small></small><button class="btn" type="button">取消</button>');
      el.lastElementChild.onclick = async () => {
        row.canceling = true;
        renderDeskDownloads();
        try { await deskFetch(deskDownloadPath + '?id=' + encodeURIComponent(row.id), {}); }
        catch (error) { row.canceling = false; toast(error.message); renderDeskDownloads(); }
      };
      panel.appendChild(el);
      row.element = el;
    }
    const [name, progress, cancel] = row.element.children;
    name.textContent = row.name;
    name.title = row.name;
    const done = row.done > 0 ? formatSize(row.done) : '0 B';
    progress.textContent = row.canceling ? uiText('正在取消…') : row.total > 0
      ? done + ' / ' + formatSize(row.total)
      : row.done > 0 ? done : uiText('正在连接…');
    cancel.disabled = !row.id || Boolean(row.canceling);
  }
}
// 窗口的标题栏和 Mica 跟着素材库的深浅色（desktop/windowtheme.go）；旧版桌面版没有这个接口，失败不用管
async function deskWindowTheme() {
  deskWindowTheme.pending = {
    theme: document.documentElement.dataset.theme || '',
    material: document.documentElement.dataset.material || '',
  };
  if (deskWindowTheme.busy) return;
  deskWindowTheme.busy = true;
  try {
    while (deskWindowTheme.pending) {
      const next = deskWindowTheme.pending;
      deskWindowTheme.pending = null;
      try { await deskFetch('/api/mod/window-theme', next); } catch { /* 兼容旧桌面版 */ }
    }
  } finally { deskWindowTheme.busy = false; }
}
if (inDesktop) {
  deskWindowTheme();
  new MutationObserver(deskWindowTheme).observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme', 'data-material'] });
}
async function deskRefresh() {
  try {
    const s = await deskFetch('/api/mod/state');
    desk.current = s.current && s.exists !== false ? s.current : null;
  } catch { desk.current = null; } // 旧版桌面版没有这个接口：不显示
  deskRender();
  deskLoadImported();
}

// 桌面版「改模信息 → 素材清单」的只读凭证（native/desktopmatch.go、desktop/assetlist.go）：
// 桌面版还没有这个素材库的凭证、或 7 天内过期时，用这个页面的登录领一张交过去。访客、旧版本的素材库 / 桌面版都跳过。
async function deskMatchToken() {
  if (isGuestUser()) return;
  const base = new URL('.', location.href).href;
  try {
    const have = await deskFetch('/api/mod/match-token?base=' + encodeURIComponent(base));
    if (have.has && have.expires - Date.now() / 1000 > 7 * 86400) return;
    const t = await api('api/desktop-match-token', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
    await deskFetch('/api/mod/match-token', { base, token: t.token, expires: t.expires });
  } catch { /* 不影响别的功能 */ }
}

// 当前工程导入过哪些素材（桌面版的导入记录）：卡片上标「已导入」（list.js 的 cardHTML 调 deskBadge）
async function deskLoadImported() {
  const path = desk.current ? desk.current.path : '';
  let ids = new Set();
  if (path) {
    try { ids = new Set(((await deskFetch('/api/mod/history?path=' + encodeURIComponent(path))).imports || []).map((r) => r.item)); } catch { /* 旧版桌面版：不标 */ }
  }
  const changed = path !== desk.importedFor || ids.size !== desk.imported.size || [...ids].some((id) => !desk.imported.has(id));
  const before = desk.imported;
  desk.imported = ids;
  desk.importedFor = path;
  if (changed) for (const item of state.items || []) if (ids.has(item.id) || before.has(item.id)) refreshCard(item);
}
function deskBadge(item) {
  return inDesktop && desk.imported.has(item.id) ? uiMarkup`<span class="imp-chip" title="${esc(uiText('已导入到「') + (desk.current ? desk.current.name : '') + '」')}">已导入</span>` : '';
}

async function deskOpenFlow(cmd, item, targetProject = '') {
  await deskImportRestore;
  if (desk.flow) {
    const { frame, status } = desk.flow;
    if (!frame.hidden || !['done', 'failed', 'canceled'].includes(status?.phase)) { deskShowFlow(); return; }
    deskCloseFlow();
  }
  if (desk.opening) return;
  desk.opening = true;
  let ticket;
  try {
    ticket = (await api('api/desktop-ticket', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id }) })).ticket;
  } catch (e) {
    toast(/404|405/.test(e.message) ? uiText('素材库版本太旧，不能给桌面版导入，请先升级素材库') : e.message);
    return;
  } finally { desk.opening = false; }
  const itemTitle = shownTitle(item);
  const pending = { cmd, ticket, targetProject, background: true, persistent: true, base: new URL('.', location.href).href,
    item: { id: item.id, title: itemTitle, model: item.model || '', category: item.category || '' } };
  deskMountFlow(pending, itemTitle);
}

function deskMountFlow(pending, itemTitle, hidden = false) {
  const frame = document.createElement('iframe');
  frame.className = 'desk-flow';
  frame.src = DESK_ORIGIN + '/flow';
  frame.title = pending.cmd === 'start' ? uiText('用它开始改模') : uiText('导入到工程');
  frame.hidden = hidden;
  const flow = { frame, pending: { type: 'vrc-mod', theme: document.documentElement.dataset.theme || '', ...pending }, itemTitle,
    status: hidden ? { phase: 'running', text: uiText('正在读取导入进度…') } : null, canceled: false, downloadID: '' };
  desk.flow = flow;
  document.body.appendChild(frame);
  if (hidden) renderDeskDownloads();
  // 桌面版太旧（没有这个页面）时收不到 ready
  flow.waited = setTimeout(() => {
    if (desk.flow === flow && flow.pending) { deskCloseFlow(); toast(uiText('桌面版没有响应：请把桌面版更新到最新')); }
  }, 6000);
}

async function deskRestoreImport() {
  const base = new URL('.', location.href).href;
  try {
    const { flow } = await deskFetch('/api/mod/import-flow?base=' + encodeURIComponent(base), undefined, AbortSignal.timeout(2500));
    if (flow && !desk.flow) deskMountFlow({ cmd: 'import', background: true, persistent: true, base, restore: flow }, flow.title, true);
  } catch { /* 旧客户端或窗口正在离开 */ }
}
function deskShowFlow() {
  const frame = desk.flow.frame;
  frame.hidden = false;
  frame.focus();
  renderDeskDownloads();
}
function deskCloseFlow() {
  clearTimeout(desk.flow.waited);
  desk.flow.frame.remove();
  desk.flow = null;
  renderDeskDownloads();
}
function deskCancelFlowDownload(flow) {
  if (flow.downloadID) deskFetch('/api/mod/cancel', { job: flow.downloadID }).catch(() => {});
}

if (inDesktop) {
  $('deskImportTask').lastElementChild.onclick = deskShowFlow;
  window.addEventListener('message', async (e) => {
    if (e.origin !== DESK_ORIGIN || !e.data || typeof e.data !== 'object') return;
    const flow = desk.flow;
    if (!flow || e.source !== flow.frame.contentWindow) return;
    const d = e.data;
    if (d.type === 'vrc-mod-ready' && flow.pending) {
      clearTimeout(flow.waited);
      e.source.postMessage(flow.pending, DESK_ORIGIN);
      flow.pending = null;
    } else if (d.type === 'vrc-mod-fetch') {
      // 只转发到桌面程序的 /api/ 下（桌面程序那边还会按来源和接口再查一遍）；不转发的也要回一句，步骤页才不会一直等
      const reply = { type: 'vrc-mod-reply', id: d.id };
      if (typeof d.path !== 'string' || !/^\/api\/[^\s#\\]*$/.test(d.path) || d.path.includes('..')) reply.error = uiText('不转发这个请求');
      else {
        try {
          reply.data = await deskFetch(d.path, d.body);
          reply.ok = true;
          if (d.path === '/api/mod/fetch') {
            flow.downloadID = reply.data.job;
            // 取消可能先于下载接口返回，拿到任务 ID 后补发取消。
            if (flow.canceled) deskCancelFlowDownload(flow);
          }
        } catch (err) { reply.error = err.message; }
      }
      if (desk.flow === flow) e.source.postMessage(reply, DESK_ORIGIN);
    } else if (d.type === 'vrc-mod-background') {
      flow.frame.hidden = true;
      renderDeskDownloads();
      $('deskImportTask').lastElementChild.focus({ preventScroll: true });
    } else if (d.type === 'vrc-mod-status' && typeof d.text === 'string') {
      const prev = flow.status?.phase;
      flow.status = { phase: d.phase, text: d.text };
      if (flow.frame.hidden) {
        renderDeskDownloads();
        if (d.phase !== prev) {
          if (d.phase === 'done') toast(uiText('素材已交给 Unity：') + flow.itemTitle);
          if (d.phase === 'action') toast(uiText('导入需要操作，请在右下角查看'));
          if (d.phase === 'failed') toast(uiText('导入失败，请在右下角查看'), false, 'error');
        }
      }
    } else if (d.type === 'vrc-mod-close') {
      if (d.cancel) {
        flow.canceled = true;
        deskCancelFlowDownload(flow);
      }
      deskCloseFlow();
      deskRefresh();
    } else if (d.type === 'vrc-mod-changed') {
      deskRefresh();
    }
  });
  $('detailActions').addEventListener('click', (event) => {
    const btn = event.target.closest('[data-desk-mod]');
    if (btn && state.detail) deskOpenFlow(btn.dataset.deskMod, state.detail);
  });
  $('deskFitBtn').addEventListener('click', () => {
    const name = deskAvatar();
    if (name) setAvatar(state.avatar === name ? '' : name);
    deskRender();
  });
  deskRefresh();
  deskMatchToken();
  // 在 Unity 工程页换了当前工程再回来、或从 Unity 切回来：窗口重新拿到焦点时问一次
  window.addEventListener('focus', deskRefresh);
}
const deskImportRestore = inDesktop ? deskRestoreImport() : Promise.resolve();
