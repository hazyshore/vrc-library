'use strict';
// 公告板（native/notices.go）：管理员发布，所有账号都能看。有没看过的公告时，「公告板」按钮带红点、列表上方有一条提示。
// 看过到哪里记在 noticeSeen（发布时间），跟着账号走。修改公告不算新公告，不再提示。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const noticeBoard = { list: [], editing: null, barAt: 0 };
const NOTICE_CHECK_MS = 5 * 60 * 1000; // 页面一直开着时多久看一次有没有新公告

const noticeSeen = () => Number(store.get('noticeSeen', 0)) || 0;

// noticeTick：refreshState 拿到新状态后调用。公告的标题要另外取，同一条只取一次。
async function noticeTick(s) {
  const at = Number(s.noticeAt) || 0;
  const unread = at > noticeSeen();
  $('noticeDot').hidden = !unread;
  if (!unread) { $('noticeBar').hidden = true; return; }
  if (noticeBoard.barAt === at) return;
  noticeBoard.barAt = at;
  try {
    const { notices } = await api('api/notices');
    const fresh = notices.filter((n) => n.created > noticeSeen()).sort((a, b) => b.created - a.created);
    if (!fresh.length) return;
    $('noticeBarText').textContent = fresh.length > 1 ? `有 ${fresh.length} 条新公告：${fresh[0].title}` : `新公告：${fresh[0].title}`;
    $('noticeBar').hidden = false;
  } catch { noticeBoard.barAt = 0; /* 下次再试 */ }
}

function noticeMarkRead() {
  const at = noticeBoard.list.reduce((most, n) => Math.max(most, n.created), noticeSeen());
  store.set('noticeSeen', at);
  $('noticeDot').hidden = true;
  $('noticeBar').hidden = true;
}

function renderNotices() {
  const admin = isAdminUser();
  $('noticeNew').hidden = !admin || Boolean(noticeBoard.editing);
  $('noticeForm').hidden = !noticeBoard.editing;
  const seen = noticeBoard.seen;
  $('noticeList').innerHTML = noticeBoard.list.map((n) => `<li class="notice-item${n.pinned ? ' pinned' : ''}">
      <h3>${n.pinned ? '<span class="chip accent">置顶</span>' : ''}${n.created > seen ? '<span class="chip notice-new">新</span>' : ''}<span>${esc(n.title)}</span></h3>
      <p class="notice-meta">${esc([n.author, new Date(n.created * 1000).toLocaleString(), n.updated ? '改过' : ''].filter(Boolean).join(' · '))}</p>
      ${n.body ? `<p class="notice-text">${linkify(n.body)}</p>` : ''}
      ${admin ? `<div class="notice-acts"><button class="text-btn" type="button" data-notice-edit="${esc(n.id)}">修改</button><button class="text-btn danger-text" type="button" data-notice-delete="${esc(n.id)}">删除</button></div>` : ''}
    </li>`).join('') || `<li class="notice-empty">还没有公告${admin ? '，点上面的「发布公告」写第一条' : ''}</li>`;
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
  $('noticeList').innerHTML = '<li class="notice-empty">读取中…</li>';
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
  if (!title) { toast('公告要有标题'); $('noticeTitleInput').focus(); return; }
  $('noticeSave').disabled = true;
  try {
    await noticePost({ id: editing.id || '', title, body: $('noticeBodyInput').value, pinned: $('noticePinned').checked });
    noticeBoard.editing = null;
    await loadNotices();
    noticeMarkRead(); // 自己发的不用提示自己
    toast(editing.id ? '公告已修改' : '公告已发布');
  } catch (error) { toast(error.message); }
  finally { $('noticeSave').disabled = false; }
}

async function deleteNotice(item) {
  if (!confirm(`删除公告「${item.title}」？删除后不能恢复。`)) return;
  try {
    await noticePost({ delete: item.id });
    await loadNotices();
    toast('公告已删除');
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
