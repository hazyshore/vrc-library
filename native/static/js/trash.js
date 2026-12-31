'use strict';
// 删除与回收站。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// ---------- 删除与回收站 ----------
// 删除会把素材移进资源库里的隐藏文件夹 .vrc-回收站。删除开关在「设置 → 回收站」。

function deleteOn() {
  if (!can('delete')) return false; // 管理员，或有「删除」权限的成员（后端也会检查）
  return Boolean((lastState && lastState.allowDelete) || (settingsData && settingsData.allowDelete));
}

// 开关变化后：多选栏、空文件夹按钮、打开着的详情跟着变
function applyDeleteUI() {
  if (selection.on) refreshSelection();
  $('planEmptyDelete').hidden = !deleteOn();
  if (state.detail && !$('detail').hidden) openDetail(state.detail, 1);
}

let deleteResolve = null;

// 确认窗口：列出要删的东西和总大小。超过 20 项或 5 GB、以及彻底删除时要点两下：
// 先点右下角的按钮，再点清单下面新出现的红色按钮（位置不同，手快连点两下不会误删；5 秒内不点就恢复原样）。
const deleteArm = { needed: false, armedAt: 0, timer: 0, label: '' };

function disarmDelete() {
  clearInterval(deleteArm.timer);
  deleteArm.armedAt = 0;
  $('deleteArm').hidden = true;
  $('deleteConfirm').disabled = false;
  $('deleteConfirm').textContent = deleteArm.label;
}

function armDelete(summary) {
  deleteArm.armedAt = Date.now();
  $('deleteConfirm').disabled = true;
  $('deleteConfirm').textContent = uiText('点上面的红色按钮确认');
  $('deleteArm').hidden = false;
  $('deleteArmBtn').textContent = uiText`再点这里确认：${summary}`;
  let left = 5;
  const tick = () => { $('deleteArmHint').textContent = uiText`${left} 秒内不点就取消`; };
  tick();
  clearInterval(deleteArm.timer);
  deleteArm.timer = setInterval(() => { left--; if (left <= 0) disarmDelete(); else tick(); }, 1000);
  $('deleteArmBtn').focus();
}

function confirmDelete({ title, intro, lines, total, permanent }) {
  if (deleteResolve) deleteResolve(false);
  return new Promise((resolve) => {
    deleteArm.needed = permanent || lines.length > 20 || (total || 0) > 5 * 1024 ** 3;
    deleteArm.label = permanent ? uiText('彻底删除') : uiText('删除');
    deleteArm.summary = `${deleteArm.label}${lines.length > 1 ? uiText` ${lines.length} 项` : ''}${total ? uiText('，共 ') + formatSize(total) : ''}`;
    $('deleteTitle').textContent = title;
    $('deleteIntro').textContent = intro;
    $('deleteList').innerHTML = lines.slice(0, 300).map((l) => `<li><span title="${esc(l.name)}">${esc(l.name)}</span><small>${l.size != null ? formatSize(l.size) : ''}</small></li>`).join('')
      + (lines.length > 300 ? uiMarkup`<li><span>……还有 ${lines.length - 300} 项</span></li>` : '');
    disarmDelete();
    $('deleteDialog').hidden = false;
    $('deleteConfirm').focus();
    deleteResolve = (ok) => {
      deleteResolve = null;
      disarmDelete();
      $('deleteDialog').hidden = true;
      resolve(ok);
    };
  });
}

function itemByID(id) {
  return state.items.find((i) => i.id === id) || (state.detail && state.detail.id === id ? state.detail : null);
}

async function deleteItems(ids) {
  const items = ids.map(itemByID).filter(Boolean);
  if (!items.length) return;
  const total = items.reduce((sum, i) => sum + (i.size || 0), 0);
  const ok = await confirmDelete({
    title: items.length > 1 ? uiText`删除 ${items.length} 个素材` : uiText('删除素材'),
    intro: uiText`连同预览图、下载说明一起移进回收站，共 ${formatSize(total)}。可以在 设置 → 记录与恢复 → 回收站 里恢复。`,
    lines: items.map((i) => ({ name: shownTitle(i), size: i.size })),
    total,
  });
  if (!ok) return;
  let data;
  try {
    data = await api('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }) });
  } catch (error) {
    toast(error.message);
    return;
  }
  companionReact('deleted');
  const fromDetail = !$('detail').hidden && state.detail && ids.length === 1 && ids[0] === state.detail.id;
  if (!$('detail').hidden && !fromDetail) closeDetail();
  setSelecting(false);
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && ids.includes(item.id)) card.classList.add('moved');
  });
  toastAction(uiText`已删除 ${data.batch.items.length} 个素材（在回收站里）`, uiText('撤销'), () => restoreTrash(data.batch.id));
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  if (fromDetail) {
    const at = detailIndex(state.detail);
    const hasNext = state.items.slice(at + 1).some((_, k) => !document.querySelector(`.card[data-index="${at + 1 + k}"]`)?.classList.contains('moved')) || !state.done;
    if (hasNext) stepItem(1); else closeDetail();
  }
}

// 只删除素材里的一个压缩包
async function deleteFile(item, name) {
  const file = (item.files || []).find((f) => f.n === name);
  const ok = await confirmDelete({
    title: uiText('删除压缩包'),
    intro: uiText`只删除「${shownTitle(item)}」里的这一个压缩包，其余文件不动。移进回收站，可以恢复。`,
    lines: [{ name, size: file ? file.s : null }],
    total: file ? file.s : 0,
  });
  if (!ok) return;
  try {
    const data = await api('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, file: name }) });
    toastAction(uiText`已删除 ${name}（在回收站里）`, uiText('撤销'), () => restoreTrash(data.batch.id));
    item.files = item.files.filter((f) => f.n !== name);
    item.size = item.files.reduce((sum, f) => sum + f.s, 0);
    if (state.detail === item) renderDetail(item, null);
    refreshCard(item);
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(() => { if (state.detail === item) openDetail(item, 1); }, 3000);
  } catch (error) {
    toast(error.message);
  }
}

async function deletePreviewImage(item, name, confirmCover = false) {
  const ok = await confirmDelete({
    title: confirmCover ? uiText('删除头图') : uiText('删除预览图'),
    intro: confirmCover
      ? uiText('这张头图可能来自 BOOTH。删除后可从回收站恢复，剩余的预览图会接替。') +
        (item.booth ? uiText('这件素材会暂停自动补图，直到你手动从 BOOTH 重新获取。') : '')
      : uiText`把「${shownTitle(item)}」的这张预览图移进回收站，可恢复。`,
    lines: [{ name }],
    total: 0,
  });
  if (!ok) return;
  try {
    const data = await api('api/delete-preview', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ id: item.id, name, confirmCover }) });
    const detail = state.detail?.id === item.id ? state.detail : null;
    const card = state.items.find(row => row.id === item.id);
    const shown = detail?.images?.[state.imageIndex];
    for (const row of new Set([item, detail, card])) {
      if (row) Object.assign(row, { images: data.images, cover: data.cover, deletableImages: data.deletableImages || [],
        confirmableCover: data.confirmableCover || '' });
    }
    if (detail) {
      const index = detail.images.indexOf(shown);
      state.imageIndex = index >= 0 ? index : Math.max(0, Math.min(state.imageIndex, detail.images.length - 1));
      renderStage();
    }
    if (card) refreshCard(card);
    const message = uiText`已将「${name}」移进回收站${data.warning ? '。' + data.warning : ''}`;
    if (isAdminUser()) toastAction(message, uiText('撤销'), () => restoreTrash(data.batch.id));
    else toast(message + uiText('，管理员可以恢复'));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
  }
}

// 空文件夹：真正空的直接删，只有系统小文件的进回收站
async function deleteEmptyDirs(treePaths, names) {
  if (!treePaths.length) return false;
  const ok = await confirmDelete({
    title: uiText`删除 ${treePaths.length} 个空文件夹`,
    intro: uiText('这些文件夹里已经没有素材。真正空的直接删掉；只剩 Thumbs.db 这类系统小文件的移进回收站。有内容的不会动。'),
    lines: names.map((name) => ({ name })),
    total: 0,
  });
  if (!ok) return false;
  try {
    const response = await fetch('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ emptyDirs: treePaths }) });
    const data = await response.json();
    toast(response.ok ? uiText`已删除 ${data.removed} 个空文件夹` : (data.error || uiText`删除失败（${response.status}）`));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    return (data.removed || 0) > 0;
  } catch (error) {
    toast(error.message);
    return false;
  }
}

async function restoreTrash(id) {
  try {
    const data = await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', id }) });
    toast(uiText`已恢复 ${data.restored} 项，正在重新扫描`);
  } catch (error) {
    toast(error.message);
  }
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  if (!$('settings').hidden) loadTrash();
}

const trashState = { batches: [], leftovers: 0, purging: false, submitting: false, poll: 0, request: 0 };

function setTrashPurging(purging) {
  trashState.purging = purging;
  const button = $('trashPurgeAll');
  button.disabled = purging;
  button.textContent = purging ? uiText('正在清理…') : uiText('清空回收站');
  for (const action of $('trashList').querySelectorAll('button')) action.disabled = purging;
  if (purging) {
    for (const image of $('trashList').querySelectorAll('img[src]')) image.removeAttribute('src');
    $('trashSummary').textContent = uiText('正在清理回收站，请稍候。');
  }
}

async function loadTrash() {
  clearTimeout(trashState.poll);
  const request = ++trashState.request;
  let data;
  try {
    data = await api('api/trash');
  } catch (error) {
    if (request === trashState.request && !trashState.submitting) {
      setTrashPurging(false);
      $('trashSummary').textContent = error.message;
    }
    return;
  }
  if (request !== trashState.request) return;
  if (data.purging || trashState.submitting) {
    setTrashPurging(true);
    if (data.purging && !trashState.submitting) trashState.poll = setTimeout(loadTrash, 1200);
    return;
  }
  trashState.batches = data.batches;
  trashState.leftovers = data.leftovers || 0;
  $('allowDeleteToggle').checked = data.allowDelete;
  const count = data.batches.reduce((sum, b) => sum + b.items.length, 0);
  const hasTrash = data.batches.length || trashState.leftovers;
  const remaining = trashState.leftovers ? uiText` 另有 ${trashState.leftovers} 批旧清理残留。` : '';
  const summary = hasTrash ? uiText`共 ${count} 项，${formatSize(data.size)}。彻底删除后无法恢复。${remaining}` : uiText('回收站是空的。');
  $('trashSummary').textContent = data.readWarning ? `${hasTrash ? summary + ' ' : ''}${data.readWarning}。` : summary;
  $('trashPurgeAll').hidden = !hasTrash || !data.allowDelete;
  setTrashPurging(false);
  const where = (entry) => {
    const dir = entry.from.split('/').slice(0, -1).join('/');
    return dir || uiText('资源库根目录');
  };
  $('trashList').innerHTML = data.batches.map((b) => uiMarkup`<li class="trash-batch">
      <div class="trash-head">
        <span>${esc(new Date(b.time).toLocaleString(uiLanguage))} 删除 · ${b.items.length} 项 · ${formatSize(b.size)}</span>
        <span class="trash-acts">
          <button class="text-btn" type="button" data-trash-restore="${esc(b.id)}">恢复</button>
          ${data.allowDelete ? uiMarkup`<button class="text-btn danger" type="button" data-trash-purge="${esc(b.id)}">彻底删除</button>` : ''}
        </span>
      </div>
      <ul>${b.items.map((it) => uiMarkup`<li>
        ${it.cover ? `<img src="api/trash-file?root=${b.root}&p=${encodeURIComponent(it.cover)}" alt="" loading="lazy" onerror="this.replaceWith(Object.assign(document.createElement('div'),{className:'noimg'}))">` : '<div class="noimg"></div>'}
        <div><b title="${esc(it.title)}">${esc(it.title)}</b><small title="${esc(where(it.entries[0]))}">原位置：${esc(where(it.entries[0]))}${it.entries.length > 1 ? uiText` · ${it.entries.length} 个文件` : ''}</small></div>
      </li>`).join('')}</ul>
    </li>`).join('') || (hasTrash || data.readWarning ? '' : uiMarkup`<li class="empty-mascot">${mascotHTML('clean')}<span>干干净净，什么都没有</span></li>`);
}

async function purgeTrash(id) {
  if (trashState.purging) return;
  const batches = id ? trashState.batches.filter((b) => b.id === id) : trashState.batches;
  const leftovers = id ? 0 : trashState.leftovers;
  if (!batches.length && !leftovers) return;
  const lines = batches.flatMap((b) => b.items.map((it) => ({ name: it.title, size: it.entries.reduce((sum, e) => sum + e.size, 0) })));
  const total = batches.reduce((sum, b) => sum + b.size, 0);
  const ok = await confirmDelete({
    title: id ? uiText('彻底删除这一批') : uiText('清空回收站'),
    intro: uiText`从存储中彻底删除，之后无法恢复。${leftovers ? uiText`包括 ${leftovers} 批旧清理残留。` : uiText`共 ${formatSize(total)}。`}`,
    lines,
    total,
    permanent: true,
  });
  if (!ok || trashState.purging) return;
  trashState.submitting = true;
  setTrashPurging(true);
  try {
    await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(id ? { action: 'purge', id } : { action: 'purgeAll' }) });
    toast(id ? uiText('已彻底删除') : uiText('回收站已清空'));
  } catch (error) {
    toast(error.message);
  } finally {
    trashState.submitting = false;
    await loadTrash();
  }
}

function bindTrash() {
  $('allowDeleteToggle').addEventListener('change', async (event) => {
    await saveSettings({ allowDelete: event.target.checked }, event.target.checked ? uiText('已允许删除（删除的东西会进回收站）') : uiText('已关闭删除'));
    lastState = { ...(lastState || {}), allowDelete: event.target.checked };
    applyDeleteUI();
    loadTrash();
  });
  $('trashList').addEventListener('click', (event) => {
    const restore = event.target.closest('[data-trash-restore]');
    if (restore) restoreTrash(restore.dataset.trashRestore);
    const purge = event.target.closest('[data-trash-purge]');
    if (purge) purgeTrash(purge.dataset.trashPurge);
  });
  $('trashPurgeAll').addEventListener('click', () => purgeTrash(''));
  $('deleteDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-delete]') && deleteResolve) deleteResolve(false);
  });
  $('deleteConfirm').addEventListener('click', () => {
    if (!deleteResolve) return;
    if (deleteArm.needed) armDelete(deleteArm.summary); // 要点两下的：先亮出第二个按钮
    else deleteResolve(true);
  });
  $('deleteArmBtn').addEventListener('click', () => {
    // 第二个按钮刚出现的一小会儿不算：手快连点（或连按两下回车）时不会直接删掉
    if (deleteResolve && deleteArm.armedAt && Date.now() - deleteArm.armedAt > 400) deleteResolve(true);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('deleteDialog').hidden) { event.stopImmediatePropagation(); if (deleteResolve) deleteResolve(false); }
  }, true);
  $('selectDelete').addEventListener('click', () => { if (selection.ids.size) deleteItems([...selection.ids]); });
  $('detail').addEventListener('click', (event) => {
    if (event.target.closest('[data-delete-one]') && state.detail) deleteItems([state.detail.id]);
    const file = event.target.closest('[data-del-file]');
    if (file && state.detail) deleteFile(state.detail, file.dataset.delFile);
  });
}
