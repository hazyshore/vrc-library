'use strict';
// 在桌面版（Wails 窗口，仓库里的 desktop/）里打开时：桌面版打开素材库的地址带 #vrc-desktop，
// 记在这个窗口的 sessionStorage 里（登录页 login.go 也会记），刷新、登录后都认得。
// （不能看 User-Agent：Wails 只改发出去的请求头，页面里读到的 navigator.userAgent 不带它的标记。）
// 桌面版的窗口是 Win11 的 Mica 背景，这里给页面加上 html.desktop，底色和侧栏改成半透明（styles.css 末尾）；
// 顶栏显示「切换」，回到桌面版的起始页换素材库（Mica 窗口里看不到菜单栏，快捷键 Ctrl+L 也能回去）。
// 其余和浏览器里一样：登录、下载都直接连这台素材库。
const inDesktop = (() => {
  try {
    if (location.hash === '#vrc-desktop') {
      sessionStorage.setItem('vrc-desktop', '1');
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
const desk = { current: null, flow: null, pending: null, waited: 0 };

function deskModActions(item) {
  if (!inDesktop || isGuestUser() || !canDownload(item) || !(item.files || []).length) return '';
  return `<span class="desk-acts" id="deskActs">${deskActsHTML(item)}</span>`;
}
// 「用它开始改模」只给模型本体：单模型适配下的「本体」，或分类名像模型的（「模型」「Avatar」「本体」「素体」）；
// 衣服、头发、纹身、多模型适配的配件都只给「导入到当前工程」
const deskIsModel = (item) => item.category === '本体' || (!item.model && /模型|avatar|本体|素体/i.test(item.category || ''));
function deskActsHTML(item) {
  const cur = desk.current;
  const unity = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 3 4 7.5v9L12 21l8-4.5v-9zM4 7.5 12 12l8-4.5M12 12v9"/></svg>';
  return (!deskIsModel(item) ? '' : `<button class="btn" type="button" data-desk-mod="start" title="用这个模型新建 Unity 工程，装好依赖、导入模型，之后边改边从素材库导入">${unity}用它开始改模</button>`)
    + `<button class="btn" type="button" data-desk-mod="import" title="${cur ? '导入到「' + esc(cur.name) + '」（可以换一个工程）' : '选一个 Unity 工程导入'}">${unity}${cur ? '导入到当前工程' : '导入到 Unity 工程'}</button>`;
}
function deskRender() {
  const chip = $('deskModChip');
  if (chip) {
    chip.hidden = !desk.current;
    if (desk.current) {
      $('deskModName').textContent = desk.current.name;
      chip.title = '正在改：' + desk.current.name + (desk.current.avatar ? '（素体：' + desk.current.avatar + '）' : '') + '。点这里打开 Unity 工程页';
    }
  }
  const acts = $('deskActs');
  if (acts && state.detail) acts.innerHTML = deskActsHTML(state.detail);
}
// 桌面程序的接口（不经过 core.js 的 fetch 钩子：那是给素材库自己的接口用的）
async function deskFetch(path, body) {
  const init = body === undefined ? {} : { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Desktop': '1' }, body: JSON.stringify(body) };
  const res = await nativeFetch(DESK_ORIGIN + path, init);
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || '桌面版返回 ' + res.status);
  return data;
}
async function deskRefresh() {
  try {
    const s = await deskFetch('/api/mod/state');
    desk.current = s.current && s.exists !== false ? s.current : null;
  } catch { desk.current = null; } // 旧版桌面版没有这个接口：不显示
  deskRender();
}

async function deskOpenFlow(cmd, item) {
  if (desk.flow) return;
  let ticket;
  try {
    ticket = (await api('api/desktop-ticket', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id }) })).ticket;
  } catch (e) {
    toast(/404|405/.test(e.message) ? '素材库版本太旧，不能给桌面版导入，请先升级素材库' : e.message);
    return;
  }
  desk.pending = { type: 'vrc-mod', cmd, ticket, base: new URL('.', location.href).href, theme: document.documentElement.dataset.theme || '',
    item: { id: item.id, title: shownTitle(item), model: item.model || '', category: item.category || '' } };
  const frame = document.createElement('iframe');
  frame.className = 'desk-flow';
  frame.src = DESK_ORIGIN + '/flow';
  frame.title = cmd === 'start' ? '用它开始改模' : '导入到工程';
  document.body.appendChild(frame);
  desk.flow = frame;
  // 桌面版太旧（没有这个页面）时收不到 ready
  desk.waited = setTimeout(() => {
    if (desk.flow === frame && desk.pending) { deskCloseFlow(); toast('桌面版没有响应：请把桌面版更新到最新'); }
  }, 6000);
}
function deskCloseFlow() {
  clearTimeout(desk.waited);
  if (desk.flow) desk.flow.remove();
  desk.flow = null;
  desk.pending = null;
}

if (inDesktop) {
  window.addEventListener('message', async (e) => {
    if (e.origin !== DESK_ORIGIN || !e.data || typeof e.data !== 'object') return;
    if (!desk.flow || e.source !== desk.flow.contentWindow) return;
    const d = e.data;
    if (d.type === 'vrc-mod-ready' && desk.pending) {
      clearTimeout(desk.waited);
      e.source.postMessage(desk.pending, DESK_ORIGIN);
      desk.pending = null;
    } else if (d.type === 'vrc-mod-fetch') {
      // 只转发到桌面程序的 /api/ 下（桌面程序那边还会按来源和接口再查一遍）；不转发的也要回一句，步骤页才不会一直等
      const reply = { type: 'vrc-mod-reply', id: d.id };
      if (typeof d.path !== 'string' || !/^\/api\/[^\s#\\]*$/.test(d.path) || d.path.includes('..')) reply.error = '不转发这个请求';
      else {
        try { reply.data = await deskFetch(d.path, d.body); reply.ok = true; } catch (err) { reply.error = err.message; }
      }
      if (desk.flow && e.source === desk.flow.contentWindow) e.source.postMessage(reply, DESK_ORIGIN);
    } else if (d.type === 'vrc-mod-close') {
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
  deskRefresh();
  // 在 Unity 工程页换了当前工程再回来、或从 Unity 切回来：窗口重新拿到焦点时问一次
  window.addEventListener('focus', deskRefresh);
}
