'use strict';

const sourceState = { rows: [], row: null, candidate: null, offset: 0, total: 0, dir: '', seq: 0, busy: false, opener: null };
const sourcePlatform = (p) => ({ booth: 'BOOTH', gumroad: 'Gumroad', jinxxy: 'Jinxxy', 'itch.io': 'itch.io', payhip: 'Payhip', 'payhip.com': 'Payhip' }[p] || p);
const sourcePost = (path, body) => api(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
function sourceParams() {
  return new URLSearchParams({ status: $('sourceFilter').value, q: $('sourceQuery').value.trim(), dir: sourceState.dir, offset: sourceState.offset });
}
async function openSources(item = null) {
  if (!can('booth')) return;
  sourceState.opener = document.activeElement;
  sourceState.dir = item ? '' : state.dir;
  sourceState.offset = 0;
  $('sourceFilter').value = item ? 'all' : 'pending'; $('sourceQuery').value = '';
  $('sourceDialog').hidden = false; closeSidebar();
  await loadSources(item?.id);
  await openSourceAuto();
  $('sourceQuery').focus();
}
function closeSources() {
  // 处理中也能关：请求在后台照常完成，关掉后回来的结果按 seq 丢弃
  sourceState.seq++; $('sourceDialog').hidden = true;
  closeSourceAuto();
  sourceState.opener?.focus();
}
async function loadSources(selectID = '') {
  const seq = ++sourceState.seq;
  $('sourceStatus').textContent = uiText('正在读取清单…');
  try {
    const data = await api('api/sources?' + sourceParams());
    if (seq !== sourceState.seq) return;
    sourceState.rows = data.rows; sourceState.total = data.total;
    if (!data.rows.length && sourceState.offset > 0) { sourceState.offset = Math.max(0, sourceState.offset - 50); return loadSources(selectID); }
    $('sourceCount').textContent = uiText`${sourceState.dir ? pathLabel(sourceState.dir) : uiText('全部分类')} · ${data.total} 项${data.total ? ` · ${data.offset + 1}–${data.offset + data.rows.length}` : ''}`;
    $('sourcePrev').disabled = data.offset === 0; $('sourceNext').disabled = data.offset + data.rows.length >= data.total;
    $('sourceItems').innerHTML = data.rows.map((r, i) => `<button type="button" class="source-row" data-source-row="${i}">${r.item.cover ? `<img src="${thumbURL(r.item, r.item.cover, 120)}" alt="" loading="lazy">` : '<span class="noimg"></span>'}<span><b>${esc(shownTitle(r.item))}</b><small>${r.item.source ? sourcePlatform(r.item.source.platform) + uiText(' · 已确认') : r.item.booth ? uiText('BOOTH · 已绑定') : uiText`${r.review.candidates.filter(c => !c.rejected).length} 个候选`}</small></span></button>`).join('') || uiMarkup('<p class="set-help">此范围没有素材。可切换状态查看。</p>');
    let row = data.rows.find(r => r.item.id === selectID);
    if (selectID && !row) {
      const single = await api('api/sources?id=' + encodeURIComponent(selectID));
      if (seq !== sourceState.seq) return;
      row = single.rows[0];
    }
    selectSourceRow(row || data.rows[0] || null);
    $('sourceStatus').textContent = uiText('候选会保留到下次打开；只有逐项确认后才记录商品来源。');
  } catch (e) { if (seq === sourceState.seq) $('sourceStatus').textContent = e.message; }
}
function selectSourceRow(row) {
  if (sourceState.row?.item.id !== row?.item.id) resetSourcePaste(); // 换了素材：上一个粘贴的图不再显示
  sourceState.row = row; sourceState.candidate = null;
  $('sourceEditor').scrollTop = $('sourcePreviewPane').scrollTop = $('sourcePicksPane').scrollTop = 0;
  $('sourceEditor').hidden = !row;
  document.querySelectorAll('[data-source-row]').forEach(el => el.classList.toggle('on', sourceState.rows[Number(el.dataset.sourceRow)]?.item.id === row?.item.id));
  if (!row) return;
  $('sourceItemTitle').textContent = shownTitle(row.item); $('sourceItemPath').textContent = pathLabel(row.item.path);
  $('sourceItemSearch').textContent = !sourceAuto.enabled ? '' : row.search ? `${sourceAttemptLabel(row.search.status)}${row.search.error ? ' · ' + row.search.error : ''}` : (isAdminUser() ? uiText('尚未图搜。点右边「图搜这个素材」。') : uiText('尚未图搜。'));
  $('sourceItemSearch').hidden = !$('sourceItemSearch').textContent;
  $('sourceLocalSelect').innerHTML = row.item.images.map((name, i) => `<option value="${i}">${esc(name)}</option>`).join('');
  $('sourceLocalSelect').hidden = row.item.images.length < 2;
  renderSourceLocal();
  $('sourceAddForm').reset(); $('sourceAddDetails').open = !row.review.candidates.length;
  $('sourceBoothQuery').value = row.item.display || row.item.title;
  $('sourceCandidates').innerHTML = row.review.candidates.map((c, i) => `<button type="button" class="source-candidate${c.rejected ? ' rejected' : ''}" data-source-candidate="${i}"><strong>${esc(c.name || c.url)}</strong><span>${esc(sourcePlatform(c.platform))}${c.shop ? ' · ' + esc(c.shop) : ''} · ${row.review.confirmed === c.id ? uiText('已确认') : c.rejected ? uiText('已排除') : uiText('待核对')}</span>${c.evidence ? `<small>${esc(c.evidence)}</small>` : ''}</button>`).join('') || uiMarkup('<p class="set-help">还没有候选。可以图搜后添加链接，也可以导入清单。</p>');
  selectSourceCandidate(row.review.candidates.find(c => c.id === row.review.confirmed) || row.review.candidates.find(c => !c.rejected) || row.review.candidates[0] || null);
}
function renderSourceLocal() {
  const item = sourceState.row?.item; if (!item) return;
  const name = item.images[Number($('sourceLocalSelect').value) || 0];
  $('sourceLocalImage').innerHTML = name ? uiMarkup`<img src="${thumbURL(item, name, 720)}" alt="本地预览图">` : uiMarkup('<span>没有本地封面</span>');
  $('sourceDownload').hidden = !name;
  $('sourceNoSource').hidden = !can('booth') || isGuestUser() || Boolean(item.booth || item.source || item.noSource);
  if (name) $('sourceDownload').href = thumbURL(item, name, 1600);
  $('sourceReviewed').checked = false; updateSourceConfirm();
}
function selectSourceCandidate(c) {
  sourceState.candidate = c; const row = sourceState.row;
  document.querySelectorAll('[data-source-candidate]').forEach(el => el.classList.toggle('on', row.review.candidates[Number(el.dataset.sourceCandidate)]?.id === c?.id));
  $('sourceDecision').hidden = !c; $('sourceOpen').hidden = !c;
  $('sourceReviewed').checked = false;
  $('sourceRemoteImage').innerHTML = (c?.thumb || c?.preview) ? uiMarkup`<img src="api/source-image?${new URLSearchParams({ id: row.item.id, candidate: c.id })}" alt="候选商品图"><span class="source-image-error" hidden>商品图暂时无法读取，请打开商品页核对。</span>` : uiMarkup('<span>没有商品图，请打开商品页核对</span>');
  const img = $('sourceRemoteImage').querySelector('img');
  if (img) img.addEventListener('error', () => { img.hidden = true; img.nextElementSibling.hidden = false; });
  $('sourceRemoteCaption').textContent = c ? `${sourcePlatform(c.platform)} · ${c.name || uiText('商品候选')}` : uiText('选择候选查看商品图');
  if (c) {
    $('sourceOpen').href = c.url;
    $('sourceReject').textContent = c.rejected ? uiText('恢复为待核对') : uiText('排除此候选');
    $('sourceReject').disabled = row.review.confirmed === c.id;
    $('sourceUnconfirm').hidden = !row.review.confirmed || Boolean(row.item.booth);
    $('sourceConfirmHelp').textContent = c.platform === 'booth' ? uiText('确认后记录 BOOTH 号，后续按现有设置补全资料。文件名不变。') : uiText('确认后保存来源链接，从“没有商品来源”中移出。');
  }
  updateSourceConfirm();
}
function updateSourceConfirm() {
  const c = sourceState.candidate, row = sourceState.row;
  $('sourceConfirm').disabled = sourceState.busy || !c || c.rejected || row.review.confirmed === c.id || !$('sourceReviewed').checked;
  $('sourceConfirm').textContent = row?.review.confirmed && row.review.confirmed !== c?.id ? uiText('替换已确认来源') : uiText('确认来源');
}
async function sourceTask(fn) {
  if (sourceState.busy) return;
  sourceState.seq++;
  sourceState.busy = true;
  const controls = [...$('sourceDialog').querySelectorAll('button:not([data-close-source]),input,select,summary')];
  const previous = controls.map(el => el.disabled);
  controls.forEach(el => { el.disabled = true; });
  $('sourceStatus').textContent = uiText('正在处理…');
  try { await fn(); } catch (e) { $('sourceStatus').textContent = e.message; }
  finally {
    controls.forEach((el, i) => { el.disabled = previous[i]; }); sourceState.busy = false; updateSourceConfirm();
    $('sourcePrev').disabled = sourceState.offset === 0; $('sourceNext').disabled = sourceState.offset + sourceState.rows.length >= sourceState.total;
    if (sourceState.candidate) $('sourceReject').disabled = sourceState.candidate.id === sourceState.row.review.confirmed;
    renderSourceAuto();
  }
}
async function reviewSource(action) {
  const row = sourceState.row, c = sourceState.candidate; if (!row || !c) return;
  await sourceTask(async () => {
    await sourcePost('api/source-review', { id: row.item.id, action, candidateId: c.id, expected: row.review.confirmed || '', reviewed: $('sourceReviewed').checked });
    await loadSources(row.item.id);
    // 主列表、侧栏计数、详情在后台刷新，不挡着继续核对下一项
    (async () => { await reload(); await refreshState(); if (state.detail?.id === row.item.id) await openDetail(row.item, 1); })().catch(() => {});
    $('sourceStatus').textContent = action === 'confirm' ? uiText('已确认商品来源。可在左侧继续核对下一项。') : uiText('核对状态已保存。');
  });
}
function bindSources() {
  bindProductDetail();
  bindSourceAuto();
  bindNoSource();
  $('sourceQueueBtn').addEventListener('click', () => openSources());
  // 找不到的直接标无公开来源：标好后这个素材从清单里消失，选中下一个（原来这里是 Google Lens / Bing 的外链，用不上，0.148.18 换掉）
  $('sourceNoSource').addEventListener('click', (e) => {
    const row = sourceState.row;
    if (!row || sourceState.busy) return;
    const at = sourceState.rows.indexOf(row);
    const next = sourceState.rows[at + 1] || sourceState.rows[at - 1];
    const r = e.currentTarget.getBoundingClientRect();
    noSourceMenu([row.item.id], r.left, r.bottom + 4, () => loadSources(next ? next.item.id : ''));
  });
  $('detail').addEventListener('click', e => { if (e.target.closest('[data-source-find]')) openSources(state.detail); });
  document.querySelectorAll('[data-close-source]').forEach(el => el.addEventListener('click', closeSources));
  $('sourceItems').addEventListener('click', e => { const el = e.target.closest('[data-source-row]'); if (el && !sourceState.busy) selectSourceRow(sourceState.rows[Number(el.dataset.sourceRow)]); });
  $('sourceCandidates').addEventListener('click', e => { const el = e.target.closest('[data-source-candidate]'); if (el && !sourceState.busy) { selectSourceCandidate(sourceState.row.review.candidates[Number(el.dataset.sourceCandidate)]); $('sourcePreviewPane').scrollTop = 0; if (getComputedStyle($('sourceEditor')).display === 'block') $('sourceEditor').scrollTop = 0; } });
  $('sourceDialog').addEventListener('keydown', e => {
    if (e.key !== 'Tab') return;
    const els = [...$('sourceDialog').querySelectorAll('button,input,select,a[href],summary')].filter(el => !el.disabled && el.getClientRects().length);
    if (!els.length) { e.preventDefault(); return; }
    if (e.shiftKey && document.activeElement === els[0]) { e.preventDefault(); els[els.length - 1].focus(); }
    else if (!e.shiftKey && document.activeElement === els[els.length - 1]) { e.preventDefault(); els[0].focus(); }
  });
  $('sourceLocalSelect').addEventListener('change', renderSourceLocal);
  $('sourceReviewed').addEventListener('change', updateSourceConfirm);
  const search = () => { if (!sourceState.busy) { sourceState.offset = 0; loadSources(); } };
  $('sourceSearch').addEventListener('click', search); $('sourceFilter').addEventListener('change', search);
  $('sourceQuery').addEventListener('keydown', e => { if (e.key === 'Enter') search(); });
  $('sourcePrev').addEventListener('click', () => { sourceState.offset = Math.max(0, sourceState.offset - 50); loadSources(); });
  $('sourceNext').addEventListener('click', () => { sourceState.offset += 50; loadSources(); });
  $('sourceConfirm').addEventListener('click', () => reviewSource('confirm'));
  $('sourceReject').addEventListener('click', () => reviewSource(sourceState.candidate.rejected ? 'restore' : 'reject'));
  $('sourceUnconfirm').addEventListener('click', () => reviewSource('unconfirm'));
  $('sourcePreview').addEventListener('click', () => sourceTask(async () => {
    const c = await sourcePost('api/source-preview', { url: $('sourceURL').value });
    $('sourceName').value = c.name || ''; $('sourceShop').value = c.shop || ''; $('sourceThumb').value = c.thumb || '';
    $('sourceStatus').textContent = uiText('已读取商品资料，请保存为候选后核对。');
  }));
  $('sourceAddForm').addEventListener('submit', e => {
    e.preventDefault(); const id = sourceState.row?.item.id; if (!id) return;
    sourceTask(async () => {
      await sourcePost('api/source-review', { id, action: 'add', candidate: { url: $('sourceURL').value, name: $('sourceName').value, shop: $('sourceShop').value, thumb: $('sourceThumb').value, evidence: $('sourceEvidence').value } });
      await loadSources(id); $('sourceStatus').textContent = uiText('候选已保存，尚未绑定。相同商品链接不会重复添加。');
    });
  });
  $('sourceBoothSearch').addEventListener('click', () => sourceTask(async () => {
    const row = sourceState.row; if (!row) return;
    const data = await api('api/booth-search?' + new URLSearchParams({ id: row.item.id, q: $('sourceBoothQuery').value }));
    const candidates = (data.results || []).map(c => ({ url: c.url, name: c.name, shop: c.shop, thumb: c.thumb, evidence: uiText`BOOTH 名称搜索：${data.query}${c.coverDist >= 0 ? uiText`；封面指纹距离 ${c.coverDist}/64（仅供参考）` : ''}` }));
    if (!candidates.length) { $('sourceStatus').textContent = uiText('名称搜索没有结果，可以下载封面后使用外部图搜。'); return; }
    const saved = await sourcePost('api/source-import', { rows: [{ id: row.item.id, candidates }] });
    await loadSources(row.item.id); $('sourceStatus').textContent = uiText`新增 ${saved.added} 个候选，尚未绑定。`;
  }));
  $('sourceExport').addEventListener('click', () => sourceTask(async () => {
    const params = sourceParams(); params.set('export', '1');
    const data = await api('api/sources?' + params);
    const url = URL.createObjectURL(new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' }));
    const a = document.createElement('a'); a.href = url; a.download = 'source-candidates.json'; a.click(); setTimeout(() => URL.revokeObjectURL(url), 1000);
    $('sourceStatus').textContent = uiText`已导出当前范围的 ${data.total} 项。导入时只接收候选，不接受确认状态。`;
  }));
  $('sourceImport').addEventListener('click', () => $('sourceImportFile').click());
  $('sourceImportFile').addEventListener('change', e => sourceTask(async () => {
    const file = e.target.files[0]; if (!file) return;
    try {
      if (file.size > 8 * 1024 * 1024) throw new Error(uiText('导入文件最多 8 MB'));
      const data = JSON.parse(await file.text());
      const result = await sourcePost('api/source-import', data);
      $('sourceFilter').value = 'candidates'; sourceState.offset = 0;
      await loadSources(); $('sourceStatus').textContent = uiText`已导入 ${result.added} 个新候选，尚未绑定。`;
    } finally { e.target.value = ''; }
  }));
}

/* ---------- 无公开来源：自制、别人做的没在商店卖、商店里已经下架、找不到来源 ---------- */

const NO_SOURCE_LABEL = { self: uiText('自制'), private: uiText('未公开发售'), delisted: uiText('商店已下架'), unknown: uiText('来源未知') };
const NO_SOURCE_OPTIONS = [
  ['self', uiText('自制素材')],
  ['private', uiText('他人制作，未公开发售')],
  ['delisted', uiText('商店已下架')],
  ['unknown', uiText('来源未知，暂不查找')],
];

// 选原因的小菜单；标过的素材不再算「没有商品来源」，批量找 Booth 号、自动搜图、候选清单都跳过
function noSourceMenu(ids, x, y, done) {
  if (!ids.length) return;
  showMenu(NO_SOURCE_OPTIONS.map(([reason, label]) => ({ label: ids.length > 1 ? uiText`${label}（${ids.length} 个）` : label, run: () => setNoSource(ids, reason, done) })), x, y);
}

// done：标好后再做的事（比如关掉「在 BOOTH 上找」窗口）
async function setNoSource(ids, reason, done) {
  try {
    const r = await sourcePost('api/no-source', { ids, reason });
    toast(reason
      ? uiText`已把 ${r.changed} 个素材标记为无公开来源（${NO_SOURCE_LABEL[reason]}）${r.skipped ? uiText`，${r.skipped} 个已有来源的没改` : ''}。可在「质量检查… → 无公开来源」中撤销`
      : uiText`已撤销 ${r.changed} 个素材的「无公开来源」`);
    if (reason && r.changed && typeof radialStamp === 'function') radialStamp(ids); // 卡片上盖「已标记」印章
    if (selection.on) setSelecting(false);
    if (state.detail && !$('detail').hidden && ids.includes(state.detail.id)) {
      state.detail.noSource = reason;
      openDetail(state.detail, 1);
    }
    softReload();
    refreshState();
    if (done) done();
  } catch (error) {
    toast(error.message);
  }
}

function bindNoSource() {
  // 详情里已标记的素材可以撤销
  $('detail').addEventListener('click', (e) => {
    if (e.target.closest('[data-nosource-clear]') && state.detail) setNoSource([state.detail.id], '');
  });
  // 「在 BOOTH 上找」窗口里：找不到时直接标记，标好就关掉窗口（另有卡片右键菜单、选择工具栏可以批量标）
  $('findNoSource').addEventListener('click', (e) => {
    if (!findState.item) return;
    const r = e.currentTarget.getBoundingClientRect();
    noSourceMenu([findState.item.id], r.left, r.bottom + 4, closeBoothFind);
  });
  // 「在 BOOTH 上找」窗口里填其他商店链接：一步记成已确认来源
  $('findOtherForm').addEventListener('submit', async (e) => {
    e.preventDefault();
    const item = findState.item;
    const url = $('findOther').value.trim();
    if (!item || !url) return;
    const btn = e.currentTarget.querySelector('button');
    btn.disabled = true;
    try {
      const r = await sourcePost('api/source-direct', { id: item.id, url, action: 'link' });
      const name = sourcePlatform(r.source.platform);
      if (state.detail?.id === item.id) {
        detailProduct.localIntro = false;
        state.imageIndex = 0;
      }
      if (!r.source.details) productReadFailed(item, r.source, r.notice || uiText('暂未读到商品资料，请重试。'));
      else productReads.delete(productKey(item, r.source));
      toast(r.source.details ? uiText('已关联 ') + name + ' · ' + r.source.name : uiText('已保存 ') + name + uiText(' 链接，商品资料暂未读取成功'));
      closeBoothFind();
      if (state.detail && state.detail.id === item.id && !$('detail').hidden) openDetail(state.detail, 1);
      softReload();
      refreshState();
    } catch (error) {
      $('findStatus').textContent = error.message;
    } finally {
      btn.disabled = false;
    }
  });
  $('selectNoSource').addEventListener('click', (e) => {
    const r = e.currentTarget.getBoundingClientRect();
    noSourceMenu([...selection.ids], r.left, r.top - 4 - 120);
  });
}
