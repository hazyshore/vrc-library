'use strict';

const dupReview = {
  groups: [], selected: new Map(), skipped: new Set(), undo: [],
  files: new Map(), fileRequests: new Map(), page: 0, pageSize: 20, activeKey: '', onlyDifferences: false, scope: '', busy: false,
  loading: false, reloadPending: false, initialized: false, allowDelete: false, request: 0,
  memberLimits: new Map(), fileLimits: new Map(), searchTimer: 0,
};
const DUP_REVIEW_KIND = {
  file: uiText('组内有部分文件同名同大小'),
  booth: uiText('同一 BOOTH 商品'),
  unzip: uiText('压缩包与疑似解压文件夹'),
};

function dupReviewLocation(member) {
  return member.location || pathLabel(member.base);
}

function dupReviewSearchText(member) {
  return `${member.title} ${member.booth ? 'BOOTH #' + member.booth : ''} ${dupReviewLocation(member)}`.toLocaleLowerCase();
}

function saveDupReview() {
  store.set('dupReview', {
    selected: [...dupReview.selected.values()].map(m => ({ id: m.id, group: m.group })),
    undo: dupReview.undo,
  }, true);
}

function dupReviewStatus(message) {
  $('dupReviewStatus').textContent = message;
  $('dupReviewStatus').hidden = !message;
}

function openDupReview() {
  if (!can('delete') || isGuestUser()) return;
  if (!dupReview.initialized) {
    const saved = store.get('dupReview', {}) || {};
    for (const choice of saved.selected || []) dupReview.selected.set(choice.id, choice);
    dupReview.undo = saved.undo || [];
    const pageSize = Number(store.get('dupReviewPageSize', 20));
    if ([20, 50, 100].includes(pageSize)) dupReview.pageSize = pageSize;
    $('dupReviewPageSize').value = dupReview.pageSize;
    dupReview.initialized = true;
  }
  if (dupReview.scope !== state.dir) dupReview.page = 0;
  dupReview.scope = state.dir;
  $('dupReviewScope').checked = Boolean(state.dir);
  $('dupReviewScopeLabel').hidden = !state.dir;
  $('dupReviewScopeLabel').querySelector('span').textContent = uiText('仅看「') + pathLabel(state.dir) + uiText('」涉及的组（同组其他位置也会列出）');
  $('dupReviewBody').dataset.mobileView = 'list';
  $('dupReviewDialog').hidden = false;
  if (dupReview.groups.length) renderDupReview();
  document.body.style.overflow = 'hidden';
  $('dupReviewSearch').focus();
  loadDupReview();
}

function closeDupReview() {
  dupReview.memberLimits.clear();
  dupReview.fileLimits.clear();
  clearTimeout(dupReview.searchTimer);
  dupReview.searchTimer = 0;
  for (const request of dupReview.fileRequests.values()) request.abort();
  dupReview.fileRequests.clear();
  const files = $('dupReviewGroups').querySelector('[data-review-files][open]');
  if (files) files.open = false;
  $('dupReviewDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
  saveDupReview();
}

async function loadDupReview() {
  if (dupReview.busy) {
    dupReview.reloadPending = true;
    return;
  }
  const request = ++dupReview.request;
  dupReview.loading = true;
  if (!dupReview.groups.length) renderDupReview();
  renderDupReviewFooter();
  try {
    const data = await api('api/dup-review');
    if (request !== dupReview.request) return;
    dupReview.groups = data.groups;
    dupReview.allowDelete = data.allowDelete;
    if (!data.allowDelete) dupReviewStatus(uiText('删除功能尚未开启，请在设置 → 记录与恢复 → 回收站中开启「允许删除」。'));
    dupReview.files.clear();
    const current = new Map();
    for (const group of data.groups) {
      for (const member of group.members) {
        if (!group.kept && !member.locked) current.set(member.id, { ...member, group: group.key });
      }
    }
    let changed = 0;
    for (const [id, choice] of dupReview.selected) {
      const member = current.get(id);
      if (member && member.group === choice.group) dupReview.selected.set(id, member);
      else { dupReview.selected.delete(id); changed++; }
    }
    if (changed) dupReviewStatus(changed + uiText(' 个已选素材或分组已变化，已取消勾选，请重新核对。'));
    saveDupReview();
    renderDupReview();
  } catch (error) {
    if (request === dupReview.request) dupReviewStatus(error.message);
  } finally {
    if (request === dupReview.request) {
      dupReview.loading = false;
      if (!dupReview.groups.length) renderDupReview();
      renderDupReviewFooter();
    }
  }
}

function beginDupReviewWrite() {
  // 写入前发出的列表请求可能带着旧状态，等操作结束后重新读取。
  if (dupReview.loading) {
    dupReview.request++;
    dupReview.loading = false;
    dupReview.reloadPending = true;
  }
  dupReview.busy = true;
  renderDupReviewFooter();
}

function finishDupReviewWrite() {
  dupReview.busy = false;
  if (!dupReview.reloadPending) return;
  dupReview.reloadPending = false;
  if (!$('dupReviewDialog').hidden) loadDupReview();
}

function dupReviewFiltered() {
  const view = $('dupReviewView').value;
  const kind = $('dupReviewKind').value;
  const terms = $('dupReviewSearch').value.toLocaleLowerCase().trim().split(/\s+/).filter(Boolean);
  return dupReview.groups.filter(group => {
    if (kind && group.kind !== kind) return false;
    if (view === 'kept' && !group.kept) return false;
    if (view === 'skipped' && !dupReview.skipped.has(group.key)) return false;
    if (view === 'selected' && !group.members.some(m => dupReview.selected.has(m.id))) return false;
    if (view === 'pending' && (group.kept || dupReview.skipped.has(group.key))) return false;
    if (view !== 'selected' && $('dupReviewScope').checked && dupReview.scope &&
        !group.members.some(m => m.path === dupReview.scope || m.path.startsWith(dupReview.scope + '/'))) return false;
    if (!terms.length) return true;
    const text = group.members.map(dupReviewSearchText).join(' ');
    return terms.every(term => text.includes(term));
  });
}

function dupReviewVisibleMembers(group) {
  let members = group.members;
  const selected = $('dupReviewView').value === 'selected';
  const terms = $('dupReviewSearch').value.toLocaleLowerCase().trim().split(/\s+/).filter(Boolean);
  if (selected || terms.length) {
    const preferred = [], others = [];
    for (const member of members) {
      const text = dupReviewSearchText(member);
      const match = selected ? dupReview.selected.has(member.id) : terms.every(term => text.includes(term));
      (match ? preferred : others).push(member);
    }
    members = preferred.concat(others);
  }
  return members.slice(0, dupReview.memberLimits.get(group.key) || 6);
}

const DUP_REVIEW_SHORT_KIND = {
  file: uiText('部分文件同名同大小'), booth: uiText('同一 BOOTH 商品'), unzip: uiText('疑似解压副本'),
};

function dupReviewShortPath(member) {
  const path = pathLabel(member.base) || dupReviewLocation(member);
  const parts = path.split(' / ');
  return parts.length > 4 ? [parts[0], '…', ...parts.slice(-2)].join(' / ') : path;
}

function dupReviewThumb(member, size, showEmpty = false) {
  return `<span class="dup-review-thumb" aria-hidden="true">
    ${showEmpty ? uiMarkup('<span>无预览图</span>') : ''}
    ${member.cover ? `<img src="${thumbURL(member, member.cover, size)}" alt="" loading="lazy" onerror="this.hidden=true">` : ''}
  </span>`;
}

function renderDupReview() {
  clearTimeout(dupReview.searchTimer);
  dupReview.searchTimer = 0;
  $('dupReviewScopeLabel').hidden = !dupReview.scope || $('dupReviewView').value === 'selected';
  const groups = dupReviewFiltered();
  const pages = Math.max(1, Math.ceil(groups.length / dupReview.pageSize));
  dupReview.page = Math.max(0, Math.min(dupReview.page, pages - 1));
  const shown = groups.slice(dupReview.page * dupReview.pageSize, (dupReview.page + 1) * dupReview.pageSize);
  if (!shown.some(g => g.key === dupReview.activeKey)) dupReview.activeKey = shown[0]?.key || '';
  if (!dupReview.activeKey) $('dupReviewBody').dataset.mobileView = 'list';
  $('dupReviewCount').textContent = groups.length + uiText(' 组');
  $('dupReviewPage').textContent = '/ ' + pages;
  $('dupReviewPageInput').value = dupReview.page + 1;
  $('dupReviewPageInput').max = pages;
  $('dupReviewPrev').disabled = dupReview.page === 0;
  $('dupReviewNext').disabled = dupReview.page + 1 >= pages;
  $('dupReviewQueue').innerHTML = shown.map(group => {
    const member = group.members[0], booth = group.members.find(m => m.booth)?.booth;
    const meta = [booth && 'BOOTH #' + booth, group.members.length + uiText(' 份'), DUP_REVIEW_SHORT_KIND[group.kind] || group.kind].filter(Boolean).join(' · ');
    return `<li><button type="button" class="dup-review-queue-row" data-review-pick="${esc(group.key)}" aria-controls="dupReviewGroups">
      ${dupReviewThumb(member, 80)}
      <span class="dup-review-queue-text"><strong title="${esc(member.title)}">${esc(member.title)}</strong><small title="${esc(meta)}">${esc(meta)}</small></span>
      <small class="dup-review-queue-mark" data-review-mark hidden></small>
    </button></li>`;
  }).join('') || `<li class="move-empty">${dupReview.loading ? uiText('正在加载重复组…') : uiText('当前范围没有这类重复组。')}</li>`;
  renderDupReviewDetail();
}

function renderDupReviewDetail() {
  const panel = $('dupReviewGroups');
  const previous = panel.querySelector('[data-review-group]');
  const sameGroup = previous?.dataset.reviewGroup === dupReview.activeKey;
  const openFiles = sameGroup && previous.querySelector('[data-review-files]').open;
  const openPaths = new Set(sameGroup ? [...previous.querySelectorAll('[data-review-path][open]')].map(el => el.dataset.reviewPath) : []);
  for (const request of dupReview.fileRequests.values()) request.abort();
  dupReview.fileRequests.clear();
  if (!sameGroup) panel.parentElement.scrollTop = 0;
  const group = dupReview.groups.find(g => g.key === dupReview.activeKey);
  if (!group) {
    panel.innerHTML = uiMarkup('<p class="move-empty">选择一组查看副本和文件差异。</p>');
    updateDupReviewChecks();
    return;
  }
  const shown = dupReviewVisibleMembers(group);
  const editable = !group.kept && !dupReview.skipped.has(group.key);
  const differentPaths = new Set(group.members.map(m => m.path)).size > 1;
  const differentNames = new Set(group.members.map(m => m.firstFile?.toLocaleLowerCase()).filter(Boolean)).size > 1;
  const differences = [differentPaths && uiText('存放分类不同'), differentNames && uiText('首个文件名不同')].filter(Boolean).join(' · ');
  panel.innerHTML = uiMarkup`<section class="dup-review-group" data-review-group="${esc(group.key)}">
    <div class="dup-review-head">
      <h3>${esc(group.members[0].title)}<small>${group.members.length} 份 · ${esc(DUP_REVIEW_KIND[group.kind] || group.kind)}</small></h3>
      <div class="dup-review-actions">
        ${group.kept
          ? uiMarkup('<button class="text-btn" type="button" data-review-action="unkeep">重新核对</button>')
          : uiMarkup('<button class="text-btn" type="button" data-review-action="keep">整组保留</button>')}
        <button class="text-btn" type="button" data-review-action="${dupReview.skipped.has(group.key) ? 'unskip' : 'skip'}">${dupReview.skipped.has(group.key) ? uiText('回到待核对') : uiText('跳过本轮')}</button>
      </div>
    </div>
    ${differences ? `<div class="dup-review-differences">${esc(differences)}</div>` : ''}
    <div class="dup-review-copies">${shown.map(m => uiMarkup`<article class="dup-review-copy${dupReview.selected.has(m.id) ? ' selected' : ''}">
      <label class="dup-review-check"><input type="checkbox" aria-label="${esc(m.title + ' · ' + dupReviewLocation(m) + uiText(' 待删除'))}" data-review-select="${esc(m.id)}"${m.locked || !editable ? ' disabled' : ''}>待删除</label>
      ${dupReviewThumb(m, 120, true)}
      <div class="dup-review-info">
        <h4 title="${esc(m.title)}">${esc(m.title)}</h4>
        <div class="dup-review-meta">${m.booth ? `BOOTH #${esc(m.booth)} · ` : ''}${esc(formatBytes(m.size) || '0 B')} · ${m.count} 个文件${m.added ? ' · ' + esc(formatDate(m.added)) + uiText(' 入库') : ''}</div>
        ${m.firstFile && (differentNames || m.title !== m.firstFile) ? `<div class="dup-review-filename" title="${esc(m.firstFile)}">${esc(m.firstFile)}</div>` : ''}
        <details class="dup-review-path" data-review-path="${esc(m.id)}"${openPaths.has(m.id) ? ' open' : ''}><summary title="${esc(dupReviewLocation(m))}">${esc(dupReviewShortPath(m))}</summary><p>${esc(dupReviewLocation(m))}</p></details>
        ${m.locked ? `<p class="set-help">${esc(m.locked)}</p>` : ''}
      </div>
      <div class="dup-review-actions dup-review-copy-actions">
        ${editable && !m.locked ? uiMarkup`<button class="text-btn" type="button" data-review-retain="${esc(m.id)}" title="保留这份，勾选其余可删除副本">保留这份，勾选其余</button>` : ''}
        <button class="text-btn" type="button" data-review-open="${esc(m.id)}">查看详情</button>
      </div>
    </article>`).join('')}</div>
    ${group.members.length > shown.length ? uiMarkup`<div class="dup-review-more"><span>已显示 ${shown.length} / ${group.members.length} 份</span><button class="text-btn" type="button" data-review-more>再显示 6 份</button></div>` : ''}
    <p class="dup-review-warning" data-review-warning hidden>这一组已全部选入待删除，请确认是否需要保留一份。</p>
    <details class="dup-review-files" data-review-files>
      <summary>文件清单与差异</summary>
      <label class="dup-review-diff-filter"><input type="checkbox" data-review-only-differences${dupReview.onlyDifferences ? ' checked' : ''} disabled> 只看差异</label>
      <div data-review-inventory></div>
    </details>
  </section>`;
  if (openFiles) panel.querySelector('[data-review-files]').open = true;
  updateDupReviewChecks();
}

function updateDupReviewQueue() {
  const counts = new Map();
  for (const member of dupReview.selected.values()) counts.set(member.group, (counts.get(member.group) || 0) + 1);
  for (const button of $('dupReviewQueue').querySelectorAll('[data-review-pick]')) {
    const key = button.dataset.reviewPick;
    const active = key === dupReview.activeKey;
    const count = counts.get(key) || 0;
    button.setAttribute('aria-current', String(active));
    button.tabIndex = active ? 0 : -1;
    const mark = button.querySelector('[data-review-mark]');
    mark.hidden = !count;
    mark.textContent = count ? uiText('待删 ') + count : '';
  }
}

function dupReviewFileRows(files) {
  return files.map(file => {
    const note = file.different ? uiText('同名文件大小不同') : file.unique ? uiText('仅此份有该文件名和大小') : file.partial ? uiText('部分副本缺少此文件') : '';
    return `<li><span>${esc(file.name)}</span><small>${esc(formatBytes(file.size) || '0 B')}</small>${note ? `<em>${note}</em>` : ''}</li>`;
  }).join('');
}

function updateDupReviewChecks() {
  for (const box of document.querySelectorAll('#dupReviewGroups [data-review-select]')) {
    box.checked = dupReview.selected.has(box.dataset.reviewSelect);
    box.closest('.dup-review-copy').classList.toggle('selected', box.checked);
  }
  for (const section of document.querySelectorAll('#dupReviewGroups [data-review-group]')) {
    const group = dupReview.groups.find(g => g.key === section.dataset.reviewGroup);
    section.querySelector('[data-review-warning]').hidden = !group.members.every(m => dupReview.selected.has(m.id));
  }
  updateDupReviewQueue();
  saveDupReview();
  renderDupReviewFooter();
}

function renderDupReviewFooter() {
  const selected = [...dupReview.selected.values()];
  const size = selected.reduce((sum, m) => sum + (m.size || 0), 0);
  $('dupReviewSelection').textContent = uiText('已选 ') + selected.length + uiText(' 项 · 素材约 ') + (formatBytes(size) || '0 B');
  $('dupReviewDelete').disabled = !selected.length || !dupReview.allowDelete || dupReview.busy || dupReview.loading || Boolean(lastState?.scanning);
  $('dupReviewDelete').title = dupReview.allowDelete ? '' : uiText('请在设置 → 记录与恢复 → 回收站开启允许删除');
  $('dupReviewUndo').hidden = !dupReview.undo.length;
  $('dupReviewUndo').disabled = dupReview.busy;
  $('dupReviewRefresh').disabled = dupReview.busy || dupReview.loading;
  $('dupReviewClear').disabled = dupReview.busy || !selected.length;
  const group = dupReview.groups.find(g => g.key === dupReview.activeKey);
  for (const box of $('dupReviewGroups').querySelectorAll('[data-review-select]')) {
    const member = group?.members.find(m => m.id === box.dataset.reviewSelect);
    box.disabled = dupReview.busy || !member || !!member.locked || group.kept || dupReview.skipped.has(group.key);
  }
}

async function loadDupReviewFiles(section) {
  const key = section.dataset.reviewGroup;
  const box = section.querySelector('[data-review-inventory]');
  dupReview.fileRequests.get(key)?.abort();
  const request = new AbortController();
  dupReview.fileRequests.set(key, request);
  box.textContent = uiText('正在读取文件清单…');
  try {
    let data = dupReview.files.get(key);
    if (!data) {
      data = await api('api/dup-review?group=' + encodeURIComponent(key), { signal: request.signal });
      if (request.signal.aborted) return;
      dupReview.files.set(key, data);
    }
    const group = dupReview.groups.find(g => g.key === key);
    if (!group || !box.isConnected) return;
    renderDupReviewInventory(section, group, data);
  } catch (error) {
    if (error.name !== 'AbortError') box.textContent = error.message;
  } finally {
    if (dupReview.fileRequests.get(key) === request) dupReview.fileRequests.delete(key);
  }
}

function dupReviewFileList(files, complete) {
  if (!complete) return files;
  const isDifference = f => f.different || f.unique || f.partial;
  const differences = files.filter(isDifference);
  if (dupReview.onlyDifferences) return differences;
  return differences.concat(files.filter(f => !isDifference(f)));
}

function renderDupReviewInventory(section, group, data) {
  const box = section.querySelector('[data-review-inventory]');
  const diff = section.querySelector('[data-review-only-differences]');
  diff.disabled = !data.complete;
  diff.checked = data.complete && dupReview.onlyDifferences;
  const byID = new Map(data.members.map(row => [row.id, row]));
  box.innerHTML = `<p class="set-help">${data.complete ? uiText('按相对文件名和大小对照，差异优先。预览图和下载说明随副本一起移入回收站。') : uiText('部分文件无法读取，暂时无法判断差异。')}</p>
    <div class="dup-review-file-columns">${dupReviewVisibleMembers(group).map(member => {
      const row = byID.get(member.id);
      if (!row) return '';
      const files = dupReviewFileList(row.files, data.complete);
      const limit = dupReview.fileLimits.get(group.key + '/' + row.id) || 100;
      const empty = diff.checked ? uiText('未发现文件名或大小差异') : uiText('没有可列出的素材文件');
      return `<div><h4 title="${esc(dupReviewLocation(member))}">${esc(dupReviewShortPath(member))}</h4>${row.error ? `<p class="move-error">${esc(row.error)}</p>` : ''}
        <ul>${dupReviewFileRows(files.slice(0, limit)) || `<li>${empty}</li>`}</ul>
        ${files.length > limit ? uiMarkup`<button class="text-btn" type="button" data-review-file-more="${esc(row.id)}">再显示 100 个文件（已显示 ${limit} / ${files.length}）</button>` : ''}</div>`;
    }).join('')}</div>`;
}

async function dupReviewAction(action, key) {
  if (dupReview.busy) return;
  const group = dupReview.groups.find(g => g.key === key);
  if (!group) return;
  if (action === 'skip' || action === 'unskip') {
    if (action === 'skip') {
      dupReview.skipped.add(key);
      for (const m of group.members) dupReview.selected.delete(m.id);
    } else dupReview.skipped.delete(key);
    saveDupReview();
    renderDupReview();
    return;
  }
  beginDupReviewWrite();
  try {
    await api('api/dup-review', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action, group: key }) });
    group.kept = action === 'keep';
    dupReview.skipped.delete(key);
    for (const m of group.members) dupReview.selected.delete(m.id);
    dupReviewStatus(group.kept ? uiText('已保留这组副本，可在「已标记保留」中重新核对。') : uiText('这组副本已回到待核对。'));
    saveDupReview();
    refreshState();
    softReload();
  } catch (error) { dupReviewStatus(error.message); }
  finally { finishDupReviewWrite(); renderDupReview(); }
}

async function deleteDupReviewSelection() {
  if (dupReview.busy || dupReview.loading || !dupReview.allowDelete) return;
  const selected = [...dupReview.selected.values()];
  if (!selected.length) return;
  const allGroups = dupReview.groups.filter(g => g.members.every(m => dupReview.selected.has(m.id))).length;
  beginDupReviewWrite();
  try {
    const ok = await confirmDelete({
      title: uiText('移入回收站 ') + selected.length + uiText(' 个副本'),
      intro: uiText('连同预览图和说明移入回收站，可按批次恢复。') + (allGroups ? uiText('其中 ') + allGroups + uiText(' 组的所有副本都被选中了。') : ''),
      lines: selected.map(m => ({ name: dupReviewLocation(m) + ' / ' + m.title, size: m.size })),
      total: selected.reduce((sum, m) => sum + m.size, 0),
    });
    if (!ok) return;
    const data = await api('api/dup-review', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ action: 'delete', choices: selected.map(m => ({ id: m.id, group: m.group })) }),
    });
    const handled = new Set([...data.removed, ...data.partial]);
    if (handled.size) dupReview.files.clear();
    for (const id of handled) dupReview.selected.delete(id);
    if (data.batches.length) dupReview.undo = data.batches;
    dupReview.groups = dupReview.groups.map(g => ({ ...g, members: g.members.filter(m => !handled.has(m.id)) })).filter(g => g.members.length >= 2);
    const message = uiText('已完整移入回收站 ') + data.removed.length + uiText(' 项') +
      (data.partial.length ? uiText('，另有 ') + data.partial.length + uiText(' 项仅部分处理') : '') +
      (data.error ? '。' + data.error : uiText('。可点击「恢复上次删除」整批恢复。'));
    dupReviewStatus(message);
    toast(message);
    saveDupReview();
    if (handled.size) {
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    }
  } catch (error) {
    dupReviewStatus(error.message + uiText('。请刷新后核对；已完成的删除记录可在回收站查看。'));
  } finally {
    finishDupReviewWrite();
    renderDupReview();
  }
}

async function undoDupReview() {
  if (dupReview.busy || !dupReview.undo.length) return;
  beginDupReviewWrite();
  try {
    const data = await api('api/dup-review', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', batches: dupReview.undo }) });
    dupReview.undo = dupReview.undo.filter(id => !data.restored.includes(id));
    saveDupReview();
    dupReviewStatus(data.errors.length ? data.errors.join('。') : uiText('已恢复上次删除，正在重新扫描。'));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) { dupReviewStatus(error.message); }
  finally { finishDupReviewWrite(); renderDupReviewFooter(); }
}

function bindDupReview() {
  $('dupReviewBtn').addEventListener('click', openDupReview);
  const mobile = matchMedia('(max-width: 760px)');
  const goToPage = page => {
    dupReview.page = page;
    $('dupReviewBody').dataset.mobileView = 'list';
    $('dupReviewQueueScroll').scrollTop = 0;
    renderDupReview();
  };
  const showGroup = (key, showMobile) => {
    dupReview.activeKey = key;
    if (showMobile) $('dupReviewBody').dataset.mobileView = 'detail';
    renderDupReviewDetail();
    if (showMobile && mobile.matches) $('dupReviewBack').focus();
  };
  $('dupReviewQueue').addEventListener('click', event => {
    const button = event.target.closest('[data-review-pick]');
    if (button && !dupReview.busy) showGroup(button.dataset.reviewPick, true);
  });
  $('dupReviewQueue').addEventListener('keydown', event => {
    const button = event.target.closest('[data-review-pick]');
    if (!button || dupReview.busy || !['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return;
    event.preventDefault();
    const rows = [...$('dupReviewQueue').querySelectorAll('[data-review-pick]')];
    const index = rows.indexOf(button);
    const next = event.key === 'Home' ? rows[0] : event.key === 'End' ? rows.at(-1) : rows[index + (event.key === 'ArrowUp' ? -1 : 1)];
    if (next) { showGroup(next.dataset.reviewPick, false); next.focus(); }
  });
  $('dupReviewBack').addEventListener('click', () => {
    $('dupReviewBody').dataset.mobileView = 'list';
    $('dupReviewQueue').querySelector('[aria-current="true"]')?.focus();
  });
  $('dupReviewDialog').addEventListener('click', async event => {
    if (event.target.closest('[data-close-dup-review]')) { closeDupReview(); return; }
    if (dupReview.busy) return;
    const section = event.target.closest('[data-review-group]');
    if (!section) return;
    const group = dupReview.groups.find(g => g.key === section.dataset.reviewGroup);
    if (event.target.closest('[data-review-more]')) {
      dupReview.memberLimits.set(group.key, (dupReview.memberLimits.get(group.key) || 6) + 6);
      renderDupReviewDetail();
      return;
    }
    const moreFiles = event.target.closest('[data-review-file-more]');
    if (moreFiles) {
      const data = dupReview.files.get(group.key);
      const row = data?.members.find(m => m.id === moreFiles.dataset.reviewFileMore);
      if (!row) return;
      const key = group.key + '/' + row.id;
      const files = dupReviewFileList(row.files, data.complete);
      const start = dupReview.fileLimits.get(key) || 100;
      const end = Math.min(start + 100, files.length);
      moreFiles.previousElementSibling.insertAdjacentHTML('beforeend', dupReviewFileRows(files.slice(start, end)));
      dupReview.fileLimits.set(key, end);
      if (end === files.length) moreFiles.remove();
      else moreFiles.textContent = uiText('再显示 100 个文件（已显示 ') + end + ' / ' + files.length + '）';
      return;
    }
    const action = event.target.closest('[data-review-action]');
    if (action) { dupReviewAction(action.dataset.reviewAction, group.key); return; }
    const retain = event.target.closest('[data-review-retain]');
    if (retain) {
      for (const m of group.members) {
        if (m.id === retain.dataset.reviewRetain || m.locked) dupReview.selected.delete(m.id);
        else dupReview.selected.set(m.id, { ...m, group: group.key });
      }
      updateDupReviewChecks();
    }
    const open = event.target.closest('[data-review-open]');
    if (open) {
      try {
        const data = await api('api/item?id=' + encodeURIComponent(open.dataset.reviewOpen));
        closeDupReview();
        openDetail(data.item);
      } catch (error) { dupReviewStatus(error.message); }
    }
  });
  $('dupReviewGroups').addEventListener('change', event => {
    if (event.target.matches('[data-review-only-differences]')) {
      const section = event.target.closest('[data-review-group]');
      const key = section.dataset.reviewGroup;
      const data = dupReview.files.get(key);
      const group = dupReview.groups.find(g => g.key === key);
      if (group && data?.complete) {
        dupReview.onlyDifferences = event.target.checked;
        dupReview.fileLimits.clear();
        renderDupReviewInventory(section, group, data);
      }
      return;
    }
    const id = event.target.dataset.reviewSelect;
    if (!id || dupReview.busy) return;
    const group = dupReview.groups.find(g => g.key === event.target.closest('[data-review-group]').dataset.reviewGroup);
    const member = group.members.find(m => m.id === id);
    if (event.target.checked && !member.locked && !group.kept && !dupReview.skipped.has(group.key)) dupReview.selected.set(id, { ...member, group: group.key });
    else dupReview.selected.delete(id);
    if ($('dupReviewView').value === 'selected' && !group.members.some(m => dupReview.selected.has(m.id))) renderDupReview();
    else updateDupReviewChecks();
  });
  $('dupReviewGroups').addEventListener('toggle', event => {
    if (!event.target.matches('[data-review-files]')) return;
    const section = event.target.closest('[data-review-group]');
    if (event.target.open) loadDupReviewFiles(section);
    else dupReview.fileRequests.get(section.dataset.reviewGroup)?.abort();
  }, true);
  for (const id of ['dupReviewView', 'dupReviewKind', 'dupReviewScope']) {
    $(id).addEventListener('change', () => goToPage(0));
  }
  $('dupReviewSearch').addEventListener('input', () => {
    clearTimeout(dupReview.searchTimer);
    dupReview.searchTimer = setTimeout(() => goToPage(0), 150);
  });
  $('dupReviewPrev').addEventListener('click', () => goToPage(dupReview.page - 1));
  $('dupReviewNext').addEventListener('click', () => goToPage(dupReview.page + 1));
  $('dupReviewPageSize').addEventListener('change', event => {
    dupReview.pageSize = Number(event.target.value);
    store.set('dupReviewPageSize', dupReview.pageSize, true);
    goToPage(0);
  });
  $('dupReviewPagination').addEventListener('submit', event => {
    event.preventDefault();
    goToPage(Number($('dupReviewPageInput').value) - 1);
  });
  $('dupReviewRefresh').addEventListener('click', () => { dupReviewStatus(''); loadDupReview(); });
  $('dupReviewClear').addEventListener('click', () => {
    dupReview.selected.clear();
    if ($('dupReviewView').value === 'selected') renderDupReview();
    else updateDupReviewChecks();
  });
  $('dupReviewDelete').addEventListener('click', deleteDupReviewSelection);
  $('dupReviewUndo').addEventListener('click', undoDupReview);
}
