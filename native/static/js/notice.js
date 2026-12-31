'use strict';
// 公告板（native/notices.go）：管理员发布，所有账号都能看。发布和修改都算没看过：打开页面时有没看过的就弹出来，看过不再弹；
// 页面开着时才出现的，只给「公告板」按钮加红点、列表上方加一条提示，不打断正在做的事。
// 看过到哪里记在 noticeSeen（最后一次发布或修改的时间），跟着账号走。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const noticeBoard = { list: [], editing: null, barAt: 0, ticked: false };
const NOTICE_CHECK_MS = 5 * 60 * 1000; // 页面一直开着时多久看一次有没有新公告

const noticeSeen = () => Number(store.get('noticeSeen', 0)) || 0;
const noticeAt = (n) => Math.max(n.created, n.updated || 0);

// noticeTick：refreshState 拿到新状态后调用。公告的标题要另外取，同一条只取一次。
async function noticeTick(s) {
  const at = Number(s.noticeAt) || 0;
  const first = !noticeBoard.ticked; // 这次打开页面后的第一次
  noticeBoard.ticked = true;
  const unread = at > noticeSeen();
  $('noticeDot').hidden = !unread;
  if (!unread) { $('noticeBar').hidden = true; return; }
  if (first && !/[?&](item|board)=/.test(location.search)) { openNotices(); return; } // 带着素材链接进来的要打开别的窗口，只留提示
  if (noticeBoard.barAt === at) return;
  noticeBoard.barAt = at;
  try {
    const { notices } = await api('api/notices');
    const seen = noticeSeen();
    const fresh = notices.filter((n) => noticeAt(n) > seen).sort((a, b) => noticeAt(b) - noticeAt(a));
    if (!fresh.length) return;
    const label = fresh.length > 1 ? uiText`有 ${fresh.length} 条公告没看过` : fresh[0].created > seen ? uiText('新公告') : uiText('公告有更新');
    $('noticeBarText').textContent = `${label}：${fresh[0].title}`;
    $('noticeBar').hidden = false;
    companionReact('notice');
  } catch { noticeBoard.barAt = 0; /* 下次再试 */ }
}

function noticeMarkRead() {
  const at = noticeBoard.list.reduce((most, n) => Math.max(most, noticeAt(n)), noticeSeen());
  if (at !== noticeSeen()) {
    store.set('noticeSeen', at, true);
    // 马上存到账号上：弹出来看一眼就关页面时，下次登录不能再弹
    fetch('api/me', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ prefs: { noticeSeen: at } }) }).catch(() => {});
  }
  $('noticeDot').hidden = true;
  $('noticeBar').hidden = true;
}

function renderNotices() {
  const admin = isAdminUser();
  $('noticeNew').hidden = !admin || Boolean(noticeBoard.editing);
  $('noticeForm').hidden = !noticeBoard.editing;
  const seen = noticeBoard.seen;
  $('noticeList').innerHTML = noticeBoard.list.map((n) => `<li class="notice-item${n.pinned ? ' pinned' : ''}">
      <h3>${n.pinned ? uiMarkup('<span class="chip accent">置顶</span>') : ''}${n.remote ? uiMarkup('<span class="chip">GitHub 公告</span>') : ''}${noticeAt(n) > seen ? `<span class="chip notice-new">${n.created > seen ? uiText('新') : uiText('有更新')}</span>` : ''}<span>${esc(n.title)}</span></h3>
      <p class="notice-meta">${esc(n.remote ? uiText`同步于 ${new Date(noticeAt(n) * 1000).toLocaleString(uiLanguage)}` : [n.author, new Date(n.created * 1000).toLocaleString(uiLanguage), n.updated ? uiText('改过') : ''].filter(Boolean).join(' · '))}</p>
      ${n.body ? `<p class="notice-text">${linkify(n.body)}</p>` : ''}
      ${admin && !n.remote ? uiMarkup`<div class="notice-acts"><button class="text-btn" type="button" data-notice-edit="${esc(n.id)}">修改</button><button class="text-btn danger-text" type="button" data-notice-delete="${esc(n.id)}">删除</button></div>` : ''}
    </li>`).join('') || uiMarkup`<li class="notice-empty">还没有公告${admin ? uiText('，点上面的「发布公告」写第一条') : ''}</li>`;
}

async function loadNotices() {
  noticeBoard.list = (await api('api/notices')).notices;
  renderNotices();
}

async function openNotices() {
  $('noticeDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  noticeBoard.seen = noticeSeen(); // 这次打开时还标「新」，下次就不标了
  noticeBoard.editing = null;
  $('noticeList').innerHTML = uiMarkup('<li class="notice-empty">读取中…</li>');
  try {
    await loadNotices();
    noticeMarkRead();
  } catch (error) { $('noticeList').innerHTML = `<li class="notice-empty">${esc(error.message)}</li>`; }
}

function closeNotices() {
  $('noticeDialog').hidden = true;
  document.body.style.overflow = '';
}

function editNotice(item) {
  noticeBoard.editing = item || {};
  $('noticeTitleInput').value = item ? item.title : '';
  $('noticeBodyInput').value = item ? item.body : '';
  $('noticePinned').checked = Boolean(item && item.pinned);
  renderNotices();
  $('noticeTitleInput').focus();
}

const noticePost = (body) => api('api/notices', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

async function saveNotice() {
  const editing = noticeBoard.editing;
  const title = $('noticeTitleInput').value.trim();
  if (!title) { toast(uiText('公告要有标题')); $('noticeTitleInput').focus(); return; }
  $('noticeSave').disabled = true;
  try {
    await noticePost({ id: editing.id || '', title, body: $('noticeBodyInput').value, pinned: $('noticePinned').checked });
    noticeBoard.editing = null;
    await loadNotices();
    noticeMarkRead(); // 自己发的不用提示自己
    toast(editing.id ? uiText('公告已修改') : uiText('公告已发布'));
  } catch (error) { toast(error.message); }
  finally { $('noticeSave').disabled = false; }
}

async function deleteNotice(item) {
  if (!confirm(uiText`删除公告「${item.title}」？删除后不能恢复。`)) return;
  try {
    await noticePost({ delete: item.id });
    await loadNotices();
    toast(uiText('公告已删除'));
  } catch (error) { toast(error.message); }
}

function bindNotices() {
  $('noticeBtn').addEventListener('click', () => { closeSidebar(); openNotices(); });
  $('noticeBarBtn').addEventListener('click', openNotices);
  $('noticeNew').addEventListener('click', () => editNotice(null));
  $('noticeSave').addEventListener('click', saveNotice);
  $('noticeCancel').addEventListener('click', () => { noticeBoard.editing = null; renderNotices(); });
  $('noticeDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-notice]')) { closeNotices(); return; }
    const find = (id) => noticeBoard.list.find((n) => n.id === id);
    const edit = event.target.closest('[data-notice-edit]');
    if (edit) editNotice(find(edit.dataset.noticeEdit));
    const drop = event.target.closest('[data-notice-delete]');
    if (drop) deleteNotice(find(drop.dataset.noticeDelete));
  });
  setInterval(() => { if (!document.hidden) api('api/state').then(noticeTick).catch(() => {}); }, NOTICE_CHECK_MS);
}
