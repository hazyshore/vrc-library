'use strict';

const dupReview = {
  groups: [], selected: new Map(), skipped: new Set(), undo: [],
  files: new Map(), fileRequests: new Map(), page: 0, pageSize: 6, scope: '', busy: false,
  loading: false, initialized: false, allowDelete: false, request: 0,
  memberLimits: new Map(), fileLimits: new Map(), searchTimer: 0,
};
const DUP_REVIEW_KIND = {
  file: '组内有部分文件同名同大小',
  booth: '同一 BOOTH 商品',
  unzip: '压缩包与疑似解压文件夹',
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
    dupReview.initialized = true;
  }
  if (dupReview.scope !== state.dir) dupReview.page = 0;
  dupReview.scope = state.dir;
  $('dupReviewScope').checked = Boolean(state.dir);
  $('dupReviewScopeLabel').hidden = !state.dir;
  $('dupReviewScopeLabel').querySelector('span').textContent = '仅看「' + pathLabel(state.dir) + '」涉及的组（同组其他位置也会列出）';
  if (dupReview.groups.length) renderDupReview();
  $('dupReviewDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  $('dupReviewSearch').focus();
  if (!dupReview.busy) loadDupReview();
}

function closeDupReview() {
  dupReview.memberLimits.clear();
  dupReview.fileLimits.clear();
  clearTimeout(dupReview.searchTimer);
  dupReview.searchTimer = 0;
  for (const request of dupReview.fileRequests.values()) request.abort();
  dupReview.fileRequests.clear();
  $('dupReviewDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
  saveDupReview();
}

async function loadDupReview() {
  const request = ++dupReview.request;
  dupReview.loading = true;
  renderDupReviewFooter();
  try {
    const data = await api('api/dup-review');
    if (request !== dupReview.request) return;
    dupReview.groups = data.groups;
    dupReview.allowDelete = data.allowDelete;
    if (!data.allowDelete) dupReviewStatus('删除功能尚未开启，请在设置 → 回收站中开启「允许删除」。');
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
    if (changed) dupReviewStatus(changed + ' 个已选素材或分组已变化，已取消勾选，请重新核对。');
    saveDupReview();
    renderDupReview();
  } catch (error) {
    dupReviewStatus(error.message);
  } finally {
    if (request === dupReview.request) {
      dupReview.loading = false;
      renderDupReviewFooter();
    }
  }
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

function renderDupReview() {
  clearTimeout(dupReview.searchTimer);
  dupReview.searchTimer = 0;
  const openFiles = new Set([...$('dupReviewGroups').querySelectorAll('details[open]')].map(el => el.closest('[data-review-group]').dataset.reviewGroup));
  for (const request of dupReview.fileRequests.values()) request.abort();
  dupReview.fileRequests.clear();
  $('dupReviewScopeLabel').hidden = !dupReview.scope || $('dupReviewView').value === 'selected';
  const groups = dupReviewFiltered();
  const pages = Math.max(1, Math.ceil(groups.length / dupReview.pageSize));
  dupReview.page = Math.min(dupReview.page, pages - 1);
  const shown = groups.slice(dupReview.page * dupReview.pageSize, (dupReview.page + 1) * dupReview.pageSize);
  $('dupReviewPage').textContent = groups.length + ' 组 · ' + (dupReview.page + 1) + ' / ' + pages;
  $('dupReviewPrev').disabled = dupReview.page === 0;
  $('dupReviewNext').disabled = dupReview.page + 1 >= pages;
  $('dupReviewGroups').innerHTML = shown.map(group => `<section class="dup-review-group" data-review-group="${esc(group.key)}">
    <div class="dup-review-head">
      <h3>${esc(group.members[0].title)}<small>${group.members.length} 份 · ${esc(DUP_REVIEW_KIND[group.kind] || group.kind)}</small></h3>
      ${group.kept
        ? '<button class="text-btn" type="button" data-review-action="unkeep">重新核对</button>'
        : '<button class="text-btn" type="button" data-review-action="keep">保留这些副本</button>'}
      <button class="text-btn" type="button" data-review-action="${dupReview.skipped.has(group.key) ? 'unskip' : 'skip'}">${dupReview.skipped.has(group.key) ? '回到待核对' : '跳过本轮'}</button>
    </div>
    <div class="dup-review-copies">${dupReviewVisibleMembers(group).map(m => `<article class="dup-review-copy${dupReview.selected.has(m.id) ? ' selected' : ''}">
      <label><input type="checkbox" aria-label="${esc(m.title + ' · ' + dupReviewLocation(m) + ' 待删除')}" data-review-select="${esc(m.id)}"${dupReview.selected.has(m.id) ? ' checked' : ''}${m.locked || group.kept || dupReview.skipped.has(group.key) || dupReview.busy ? ' disabled' : ''}>待删除</label>
      <div class="dup-review-info">
        ${m.cover ? `<img src="${thumbURL(m, m.cover, 160)}" alt="" loading="lazy" onerror="this.hidden=true">` : '<div class="noimg">无预览图</div>'}
        <div><h4>${esc(m.title)}</h4><div class="dup-review-meta">${m.booth ? `BOOTH #${esc(m.booth)} · ` : ''}${esc(formatBytes(m.size) || '0 B')} · ${m.count} 个素材文件${m.added ? ' · ' + esc(new Date(m.added * 1000).toLocaleDateString()) + ' 入库' : ''}</div></div>
      </div>
      <p class="dup-review-path">${esc(dupReviewLocation(m))}</p>
      ${m.locked ? `<p class="set-help">${esc(m.locked)}</p>` : ''}
      <div class="dup-review-actions">
        ${!group.kept && !dupReview.skipped.has(group.key) ? `<button class="text-btn" type="button" data-review-retain="${esc(m.id)}">保留这份，勾选其余 ${group.members.length - 1} 份</button>` : ''}
        <button class="text-btn" type="button" data-review-open="${esc(m.id)}">查看详情</button>
      </div>
    </article>`).join('')}</div>
    ${group.members.length > (dupReview.memberLimits.get(group.key) || 6) ? `<div class="dup-review-more"><span>已显示 ${dupReview.memberLimits.get(group.key) || 6} / ${group.members.length} 份</span><button class="text-btn" type="button" data-review-more>再显示 6 份</button></div>` : ''}
    <p class="dup-review-warning" data-review-warning hidden>这一组已全部选入待删除，请确认是否需要保留一份。</p>
    <details class="dup-review-files" data-review-files>
      <summary>展开文件清单与差异</summary><div data-review-inventory></div>
    </details>
  </section>`).join('') || '<p class="move-empty">当前范围没有这类重复组。</p>';
  for (const section of $('dupReviewGroups').querySelectorAll('[data-review-group]')) {
    if (openFiles.has(section.dataset.reviewGroup)) section.querySelector('details').open = true;
  }
  updateDupReviewChecks();
}

function dupReviewFileRows(files) {
  return files.map(file => `<li><span>${esc(file.name)}</span><small>${esc(formatBytes(file.size) || '0 B')}</small>
    ${file.different ? '<em>同名文件大小不同</em>' : file.unique ? '<em>仅此份有该文件名和大小</em>' : ''}</li>`).join('');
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
  saveDupReview();
  renderDupReviewFooter();
}

function renderDupReviewFooter() {
  const selected = [...dupReview.selected.values()];
  const size = selected.reduce((sum, m) => sum + (m.size || 0), 0);
  $('dupReviewSelection').textContent = '已选 ' + selected.length + ' 项 · 素材约 ' + (formatBytes(size) || '0 B');
  $('dupReviewDelete').disabled = !selected.length || !dupReview.allowDelete || dupReview.busy || dupReview.loading || Boolean(lastState?.scanning);
  $('dupReviewDelete').title = dupReview.allowDelete ? '' : '请在设置 → 回收站开启允许删除';
  $('dupReviewUndo').hidden = !dupReview.undo.length;
  $('dupReviewUndo').disabled = dupReview.busy;
  $('dupReviewRefresh').disabled = dupReview.busy || dupReview.loading;
  $('dupReviewClear').disabled = dupReview.busy || !selected.length;
}

async function loadDupReviewFiles(section) {
  const key = section.dataset.reviewGroup;
  const box = section.querySelector('[data-review-inventory]');
  dupReview.fileRequests.get(key)?.abort();
  const request = new AbortController();
  dupReview.fileRequests.set(key, request);
  box.textContent = '正在读取文件清单…';
  try {
    let data = dupReview.files.get(key);
    if (!data) {
      data = await api('api/dup-review?group=' + encodeURIComponent(key), { signal: request.signal });
      dupReview.files.set(key, data);
    }
    const group = dupReview.groups.find(g => g.key === key);
    if (!group || !box.isConnected) return;
    const visible = dupReviewVisibleMembers(group).map(m => data.members.find(row => row.id === m.id)).filter(Boolean);
    box.innerHTML = `<p class="set-help">${data.complete ? '按相对文件名和大小比较。清单隐藏预览图和下载说明，移入回收站时会一并处理。' : '本组清单未能完整读取，以下列出已读取的文件，独有文件标记暂不可用。'}</p>
      <div class="dup-review-file-columns">${visible.map(row => {
        const member = group.members.find(m => m.id === row.id);
        if (!member) return '';
        const limit = dupReview.fileLimits.get(key + '/' + row.id) || 100;
        return `<div><h4>${esc(dupReviewLocation(member))}</h4>${row.error ? `<p class="move-error">${esc(row.error)}</p>` : ''}
          <ul>${dupReviewFileRows(row.files.slice(0, limit)) || '<li>没有可列出的文件</li>'}</ul>
          ${row.files.length > limit ? `<button class="text-btn" type="button" data-review-file-more="${esc(row.id)}">再显示 100 个文件（已显示 ${limit} / ${row.files.length}）</button>` : ''}</div>`;
      }).join('')}</div>`;
  } catch (error) {
    if (error.name !== 'AbortError') box.textContent = error.message;
  } finally {
    if (dupReview.fileRequests.get(key) === request) dupReview.fileRequests.delete(key);
  }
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
  dupReview.busy = true;
  renderDupReviewFooter();
  try {
    await api('api/dup-review', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action, group: key }) });
    group.kept = action === 'keep';
    dupReview.skipped.delete(key);
    for (const m of group.members) dupReview.selected.delete(m.id);
    dupReviewStatus(group.kept ? '已保留这组副本，可在「已标记保留」中重新核对。' : '这组副本已回到待核对。');
    saveDupReview();
    refreshState();
    softReload();
  } catch (error) { dupReviewStatus(error.message); }
  finally { dupReview.busy = false; renderDupReview(); }
}

async function deleteDupReviewSelection() {
  if (dupReview.busy || dupReview.loading || !dupReview.allowDelete) return;
  const selected = [...dupReview.selected.values()];
  if (!selected.length) return;
  const allGroups = dupReview.groups.filter(g => g.members.every(m => dupReview.selected.has(m.id))).length;
  dupReview.busy = true;
  renderDupReviewFooter();
  try {
    const ok = await confirmDelete({
      title: '移入回收站 ' + selected.length + ' 个副本',
      intro: '连同预览图和说明移入回收站，可按批次恢复。' + (allGroups ? '其中 ' + allGroups + ' 组的所有副本都被选中了。' : ''),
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
    const message = '已完整移入回收站 ' + data.removed.length + ' 项' +
      (data.partial.length ? '，另有 ' + data.partial.length + ' 项仅部分处理' : '') +
      (data.error ? '。' + data.error : '。可点击「恢复上次删除」整批恢复。');
    dupReviewStatus(message);
    toast(message);
    saveDupReview();
    if (handled.size) {
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    }
  } catch (error) {
    dupReviewStatus(error.message + '。请刷新后核对；已完成的删除记录可在回收站查看。');
  } finally {
    dupReview.busy = false;
    renderDupReview();
  }
}

async function undoDupReview() {
  if (dupReview.busy || !dupReview.undo.length) return;
  dupReview.busy = true;
  renderDupReviewFooter();
  try {
    const data = await api('api/dup-review', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', batches: dupReview.undo }) });
    dupReview.undo = dupReview.undo.filter(id => !data.restored.includes(id));
    saveDupReview();
    dupReviewStatus(data.errors.length ? data.errors.join('。') : '已恢复上次删除，正在重新扫描。');
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) { dupReviewStatus(error.message); }
  finally { dupReview.busy = false; renderDupReviewFooter(); }
}

function bindDupReview() {
  $('dupReviewBtn').addEventListener('click', openDupReview);
  $('dupReviewDialog').addEventListener('click', async event => {
    if (event.target.closest('[data-close-dup-review]')) { closeDupReview(); return; }
    if (dupReview.busy) return;
    const section = event.target.closest('[data-review-group]');
    if (!section) return;
    const group = dupReview.groups.find(g => g.key === section.dataset.reviewGroup);
    if (event.target.closest('[data-review-more]')) {
      dupReview.memberLimits.set(group.key, (dupReview.memberLimits.get(group.key) || 6) + 6);
      renderDupReview();
      return;
    }
    const moreFiles = event.target.closest('[data-review-file-more]');
    if (moreFiles) {
      const row = dupReview.files.get(group.key)?.members.find(m => m.id === moreFiles.dataset.reviewFileMore);
      if (!row) return;
      const key = group.key + '/' + row.id;
      const start = dupReview.fileLimits.get(key) || 100;
      const end = Math.min(start + 100, row.files.length);
      moreFiles.previousElementSibling.insertAdjacentHTML('beforeend', dupReviewFileRows(row.files.slice(start, end)));
      dupReview.fileLimits.set(key, end);
      if (end === row.files.length) moreFiles.remove();
      else moreFiles.textContent = '再显示 100 个文件（已显示 ' + end + ' / ' + row.files.length + '）';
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
    const id = event.target.dataset.reviewSelect;
    if (!id || dupReview.busy) return;
    const group = dupReview.groups.find(g => g.key === event.target.closest('[data-review-group]').dataset.reviewGroup);
    const member = group.members.find(m => m.id === id);
    if (event.target.checked && !member.locked && !group.kept) dupReview.selected.set(id, { ...member, group: group.key });
    else dupReview.selected.delete(id);
    updateDupReviewChecks();
  });
  $('dupReviewGroups').addEventListener('toggle', event => {
    if (!event.target.matches('[data-review-files]')) return;
    const section = event.target.closest('[data-review-group]');
    if (event.target.open) loadDupReviewFiles(section);
    else dupReview.fileRequests.get(section.dataset.reviewGroup)?.abort();
  }, true);
  for (const id of ['dupReviewView', 'dupReviewKind', 'dupReviewScope']) {
    $(id).addEventListener('change', () => { dupReview.page = 0; renderDupReview(); });
  }
  $('dupReviewSearch').addEventListener('input', () => {
    clearTimeout(dupReview.searchTimer);
    dupReview.searchTimer = setTimeout(() => { dupReview.page = 0; renderDupReview(); }, 150);
  });
  $('dupReviewPrev').addEventListener('click', () => { dupReview.page--; renderDupReview(); $('dupReviewBody').scrollTop = 0; });
  $('dupReviewNext').addEventListener('click', () => { dupReview.page++; renderDupReview(); $('dupReviewBody').scrollTop = 0; });
  $('dupReviewRefresh').addEventListener('click', () => { dupReviewStatus(''); loadDupReview(); });
  $('dupReviewClear').addEventListener('click', () => { dupReview.selected.clear(); updateDupReviewChecks(); });
  $('dupReviewDelete').addEventListener('click', deleteDupReviewSelection);
  $('dupReviewUndo').addEventListener('click', undoDupReview);
}
