'use strict';
// 统一文件名、批量找 Booth 号、按建议整理。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 统一文件名 ---------- */

function renderRenameBar(total) {
  const bar = $('renameBar');
  bar.hidden = state.kind !== 'rename' || !total;
  if (bar.hidden) return;
  $('renameBarText').textContent = uiText`${state.dir ? uiText('这个分类里') : ''}有 ${total.toLocaleString(uiLanguage)} 个素材的图片名被截短或多出一截。可以把图片和下载说明改成压缩包的名字，只在原文件夹里改名，不动压缩包，可以撤销。`;
}

function renderRename(item) {
  const list = item.renames || [];
  $('renameBlock').hidden = list.length === 0;
  $('renameList').innerHTML = list.map((r) => `<li>${esc(r.from.split('/').pop())}<br>→ <b>${esc(r.to.split('/').pop())}</b></li>`).join('');
}

// ids 为空：全部（在「文件名不一致」里点「全部统一文件名」时只改当前分类里的）
async function fixNames(ids) {
  try {
    const data = await api('api/fix-names', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids }) });
    const message = uiText`已统一 ${data.renamed} 个素材的文件名${data.skipped ? uiText`，${data.skipped} 个因为文件已变化跳过` : ''}${data.error ? '；' + data.error : ''}`;
    toastAction(message, uiText('撤销'), async () => {
      try {
        await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [...data.batches].reverse() }) });
        toast(uiText('已撤销，文件名改回原样，正在重新扫描'));
        lastState = { ...(lastState || {}), scanning: true };
        setTimeout(refreshState, 400);
      } catch (error) { toast(error.message); }
    });
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
  }
}

async function fixAllNames() {
  const btn = $('renameAllBtn');
  btn.disabled = true;
  try {
    // 只改当前列表（当前分类）里的
    const ids = [];
    for (let offset = 0; ; offset += 500) {
      const params = new URLSearchParams({ dir: state.dir, kind: 'rename', limit: 500, offset });
      const data = await api('api/items?' + params);
      ids.push(...data.items.map((i) => i.id));
      if (ids.length >= data.total || !data.items.length) break;
    }
    if (!ids.length) return;
    if (!confirm(uiText`把 ${ids.length} 个素材里名字不一致的图片和下载说明改成压缩包的名字？\n（只在原文件夹里改名，之后可以撤销）`)) return;
    await fixNames(ids);
  } catch (error) {
    toast(error.message);
  } finally {
    btn.disabled = false;
  }
}

/* ---------- 残留图片 ---------- */

function renderStrayBar(total) {
  const bar = $('strayBar');
  bar.hidden = state.kind !== 'stray' || !total;
  if (bar.hidden) return;
  $('strayBarText').textContent = uiText`${state.dir ? uiText('这个分类里') : ''}有 ${total.toLocaleString(uiLanguage)} 张图片和自己的压缩包分开了（移动时落下的，或匹配商品后留下的旧预览图）。「并回素材」把两边放回同一个文件夹，按最近一次移动的方向，可以撤销；不需要的旧图可以直接删除（进回收站）。`;
  $('strayJoinBtn').hidden = !can('organize');
  $('strayDeleteBtn').hidden = !deleteOn();
}

// 当前列表（当前分类）里的全部残留图片
async function strayItems() {
  const items = [];
  for (let offset = 0; ; offset += 500) {
    const params = new URLSearchParams({ dir: state.dir, kind: 'stray', limit: 500, offset });
    const data = await api('api/items?' + params);
    items.push(...data.items);
    if (items.length >= data.total || !data.items.length) break;
  }
  return items;
}

async function joinAllStrays() {
  const btn = $('strayJoinBtn');
  btn.disabled = true;
  try {
    const items = await strayItems();
    if (!items.length) return;
    if (!confirm(uiText`把 ${items.length} 张残留图片和对应的压缩包放回同一个文件夹？\n（按最近一次移动的方向：图片被移走了就把压缩包移过去，否则把图片并回压缩包那边；可以撤销）`)) return;
    const data = await api('api/strays', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: items.map((i) => i.id) }) });
    const message = uiText`已并回 ${data.joined} 组${data.errors && data.errors.length ? uiText`；${data.errors.length} 组没有移动：${data.errors[0]}` : ''}`;
    toastAction(message, uiText('撤销'), async () => {
      try {
        await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: [...data.batches].reverse() }) });
        toast(uiText('已撤销，正在重新扫描'));
        lastState = { ...(lastState || {}), scanning: true };
        setTimeout(refreshState, 400);
      } catch (error) { toast(error.message); }
    });
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
  } finally {
    btn.disabled = false;
  }
}

async function deleteAllStrays() {
  const btn = $('strayDeleteBtn');
  btn.disabled = true;
  try {
    const items = await strayItems();
    if (!items.length) return;
    const total = items.reduce((sum, i) => sum + (i.size || 0), 0);
    const ok = await confirmDelete({
      title: uiText`删除 ${items.length} 张残留图片`,
      intro: uiText`只删这些落单的图片，对应的压缩包不动。移进回收站，共 ${formatSize(total)}，可以在 设置 → 记录与恢复 → 回收站 里恢复。`,
      lines: items.map((i) => ({ name: `${shownTitle(i)} · ${pathLabel(i.path)}`, size: i.size })),
      total,
    });
    if (!ok) return;
    const data = await api('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: items.map((i) => i.id) }) });
    toastAction(uiText`已删除 ${data.batch.items.length} 张残留图片（在回收站里）`, uiText('撤销'), () => restoreTrash(data.batch.id));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
  } finally {
    btn.disabled = false;
  }
}

/* ---------- 批量找 Booth 号 ---------- */

const batchState = { timer: 0, checked: new Map(), shown: '' };

// 「检查… → 没有 Booth 号」时，列表上方显示批量找的入口
function renderBatchBar(total) {
  const bar = $('batchBar');
  bar.hidden = state.kind !== 'nobooth' || !total;
  if (bar.hidden) return;
  $('batchBarText').textContent = uiText`${state.dir ? uiText('这个分类里') : ''}有 ${total.toLocaleString(uiLanguage)} 个有压缩包、还没有商品来源的素材。可从左侧「以图搜源」逐项核对，也可以按名称批量搜索 BOOTH。`;
}

function openBatchDialog() {
  batchState.shown = '';
  $('batchResults').innerHTML = '';
  $('batchDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  pollBatch();
}

function closeBatchDialog() {
  clearTimeout(batchState.timer);
  $('batchDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
}

async function pollBatch() {
  clearTimeout(batchState.timer);
  if ($('batchDialog').hidden) return;
  try {
    renderBatch(await api('api/booth-batch'));
  } catch (error) {
    $('batchStatus').textContent = error.message;
  }
  if (!$('batchDialog').hidden) batchState.timer = setTimeout(pollBatch, 2000);
}

function renderBatch(b) {
  const found = b.hits.length;
  let text;
  if (b.running) {
    // 等 BOOTH 暂停结束时显示原因和大概还要多久
    text = b.message ? uiText`${b.message}（已找 ${b.done} / ${b.total} 个）` : uiText`正在找第 ${Math.min(b.done + 1, b.total)} / ${b.total} 个${b.current ? `「${b.current}」` : ''}`;
  } else if (b.total) {
    text = (b.message ? b.message + '。' : b.done >= b.total ? uiText('找完了。') : '') + uiText`已找 ${b.done} / ${b.total} 个`;
  } else {
    text = b.message || uiText('还没开始。');
  }
  if (b.total) {
    const review = b.hits.filter(h => h.titleOnly).length;
    const parts = [uiText`封面一致 ${found - review} 个`];
    if (review) parts.push(uiText`同名待核对 ${review} 个`);
    if (b.misses) parts.push(uiText`没找到 ${b.misses} 个`);
    if (b.skipped) parts.push(uiText`没有预览图跳过 ${b.skipped} 个`);
    if (b.errors) parts.push(uiText`搜索失败 ${b.errors} 个`);
    text += '。' + parts.join('，') + '。';
  }
  // 以前找过的不会再找：说清楚跳过了多少，给「全部重找」
  if (b.prior) text += uiText` 另有 ${b.prior.toLocaleString(uiLanguage)} 个以前找过（没找到或等你确认），这次跳过了。`;
  $('batchStatus').textContent = text;
  $('batchStart').hidden = b.running;
  $('batchStart').textContent = b.total && b.done < b.total ? uiText('继续') : b.total ? uiText('找新加入的') : uiText('开始');
  $('batchStart').title = (state.dir ? uiText('只找当前分类里') : uiText('找资源库里')) + uiText('没有 Booth 号、以前没找过的');
  $('batchRestart').hidden = b.running || !b.prior;
  $('batchRestart').title = uiText('以前找过没找到的也重新找一遍（等你确认的结果不重复找）；每个约 3–12 秒，可以随时停止，关掉窗口也会继续');
  $('batchStop').hidden = !b.running;

  const key = b.hits.map((h) => h.id).join('|');
  if (key === batchState.shown) return;
  batchState.shown = key;
  for (const h of b.hits) if (!batchState.checked.has(h.id)) batchState.checked.set(h.id, h.titleMatch && !h.titleOnly && !h.others);
  $('batchResults').innerHTML = b.hits.map((h) => {
    const c = h.cand;
    const tags = [h.titleOnly ? uiMarkup('<b>封面未确认</b>') : uiMarkup('<b class="ok">封面一致</b>'), h.titleOnly ? uiMarkup('<b>商品名一致 · 请核对</b>') : h.titleMatch ? uiMarkup('<b class="ok">标题相符</b>') : uiMarkup('<b>标题不太像</b>')];
    if (h.others) tags.push(uiMarkup`<b>另有 ${h.others} 个封面一致</b>`);
    return uiMarkup`<li><label class="batch-row">
      <input type="checkbox" data-batch-id="${esc(h.id)}"${batchState.checked.get(h.id) ? ' checked' : ''}>
      ${h.cover ? `<img src="${thumbURL(h, h.cover, 160)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
      <span class="batch-side"><span class="t">${esc(h.title)}</span><small>${esc(pathLabel(h.path))}</small><span class="batch-rename">改名为：${esc(h.renameName || boothStemPreview(c.id, c.name))}</span></span>
      <span class="arrow" aria-hidden="true">→</span>
      ${c.thumb ? `<img src="${esc(c.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<div class="noimg"></div>'}
      <span class="batch-side">
        <a class="t" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 打开">${esc(c.name || '#' + c.id)}</a>
        <small>${esc(c.shop || '')}${c.price ? ' · ' + esc(c.price) : ''} · #${esc(c.id)}</small>
        <span class="find-tags">${tags.join('')}</span>
      </span>
    </label></li>`;
  }).join('');
  updateBatchBind();
}

function updateBatchBind() {
  const n = document.querySelectorAll('#batchResults input:checked').length;
  $('batchBind').disabled = n === 0;
  $('batchBind').textContent = n ? uiText`绑定 ${n} 个` : uiText('绑定');
}

async function batchAction(body) {
  try {
    renderBatch(await api('api/booth-batch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }));
  } catch (error) {
    toast(error.message);
  }
}

// 改名预览：和后端 boothFileStem 一样换掉文件名里不能用的字符（长度在后端截）
function boothStemPreview(id, name) {
  const map = { '/': '／', '\\': '＼', ':': '：', '*': '＊', '?': '？', '"': '＂', '<': '＜', '>': '＞', '|': '｜' };
  return `${id} ${String(name || '').replace(/[/\\:*?"<>|]/g, (ch) => map[ch]).replace(/\s+/g, ' ').trim()}`.trim();
}

async function bindBatch() {
  const ids = [...document.querySelectorAll('#batchResults input:checked')].map((box) => box.dataset.batchId);
  if (!ids.length) return;
  $('batchBind').disabled = true;
  try {
    const rename = can('organize') && $('batchRename').checked;
    const data = await api('api/booth-batch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'bind', ids, rename }) });
    for (const id of ids) batchState.checked.delete(id);
    const skipped = (data.renameSkipped || []).length;
    toast(uiText`已绑定 ${data.bound} 个${rename ? uiText`，改名 ${data.renamed || 0} 个${skipped ? uiText`（${skipped} 个没改：${data.renameSkipped[0]}）` : ''}${data.renameError ? uiText`（没改名：${data.renameError}）` : ''}` : ''}，商品资料和商品图在后台逐个补上`);
    batchState.shown = '';
    pollBatch();
    reload();
    refreshState();
  } catch (error) {
    toast(error.message);
    updateBatchBind();
  }
}

function renderItemSuggestions(item) {
  const list = item.suggest || [];
  $('suggestBlock').hidden = list.length === 0;
  $('suggestOptions').innerHTML = list.map((s) => uiMarkup`<button class="suggest-option" type="button" data-suggest-path="${esc(s.path)}">
    <b>${esc(s.name)}</b><small>${s.why && s.why.length ? uiText('依据：') + esc(s.why.join('、')) : ''}</small><span class="go">移过去</span></button>`).join('');
}

/* ---------- 按建议整理 ---------- */

const suggestState = { items: [], batches: [] };

// 当前文件夹里有建议的素材数，显示「按建议整理」按钮；还有没建议的、管理员开了 AI 时，显示「让 AI 分剩下的」
async function refreshSuggestAll() {
  const btn = $('suggestAllBtn'), ai = $('suggestAiBtn');
  btn.hidden = true;
  ai.hidden = true;
  if (!state.dir || state.q || state.avatar) return;
  const dir = state.dir;
  try {
    const data = await api('api/suggestions?dir=' + encodeURIComponent(dir));
    if (dir !== state.dir) return;
    suggestState.items = data.items;
    btn.hidden = data.items.length === 0;
    btn.textContent = uiText`按建议整理 ${data.items.length} 个`;
    renderSuggestAi(data.ai || {}, data.pending || 0);
  } catch { /* 忽略 */ }
}

// AI 兜底的按钮：在跑时显示进度（别的文件夹在跑也显示，免得重复点）
function renderSuggestAi(ai, pending) {
  const btn = $('suggestAiBtn'), job = ai.job;
  const running = job && job.running;
  btn.hidden = !can('organize') || !ai.ready || (!pending && !running);
  btn.disabled = !!running;
  btn.textContent = running ? (job.dir === state.dir ? uiText`AI 正在看 ${job.done}/${job.total}…` : uiText('AI 正在分别的分类…')) : uiText`让 AI 分剩下的 ${Math.min(pending, 200)} 个`;
  if (running) pollSuggestAi();
}

async function pollSuggestAi() {
  clearTimeout(pollSuggestAi.t);
  pollSuggestAi.t = setTimeout(async () => {
    let job;
    try { job = (await api('api/suggest-ai')).job; } catch { pollSuggestAi(); return; }
    if (job && job.running) {
      if (job.dir === state.dir) $('suggestAiBtn').textContent = uiText`AI 正在看 ${job.done}/${job.total}…`;
      pollSuggestAi();
      return;
    }
    if (job && job.dir === state.dir) toast(job.error ? uiText('AI 没看完：') + job.error : uiText`AI 看了 ${job.total} 个，给出 ${job.given} 个建议，在「按建议整理」里确认`);
    refreshSuggestAll();
  }, 2000);
}

async function startSuggestAi() {
  const btn = $('suggestAiBtn');
  btn.disabled = true;
  try {
    const data = await api('api/suggest-ai', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dir: state.dir }) });
    renderSuggestAi({ ready: true, job: data.job }, 0);
  } catch (error) {
    toast(error.message);
    btn.disabled = false;
  }
}

function openSuggestDialog() {
  const groups = new Map();
  for (const it of suggestState.items) {
    if (!groups.has(it.target.path)) groups.set(it.target.path, { name: it.target.name, items: [] });
    groups.get(it.target.path).items.push(it);
  }
  const sorted = [...groups.entries()].sort((a, b) => b[1].items.length - a[1].items.length);
  $('suggestGroups').innerHTML = sorted.map(([path, g]) => uiMarkup`<section class="suggest-group">
    <h4>→ ${esc(g.name)} <small>${g.items.length} 个</small></h4>
    <ul>${g.items.map((it) => `<li><label title="${esc(it.title)}">
      <input type="checkbox"${!it.target.ai || it.target.score >= 0.75 ? ' checked' : ''} data-suggest-id="${esc(it.id)}" data-suggest-target="${esc(path)}">
      ${it.cover ? `<img src="${thumbURL(it, it.cover, 240)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
      <span class="t">${esc(prefs.cleanTitle && it.display ? it.display : it.title)}</span>
      <span class="why">${it.target.ai ? uiMarkup`<span class="ai-tag" title="AI 的把握 ${Math.round(it.target.score * 100)}%">AI</span>${esc((it.target.why || []).join('、').replace(/^AI：/, ''))}` : it.target.why && it.target.why.length ? uiText('依据：') + esc(it.target.why.join('、')) : ''}</span>
    </label></li>`).join('')}</ul></section>`).join('');
  updateSuggestApply();
  $('suggestDialog').hidden = false;
  document.body.style.overflow = 'hidden';
}

function updateSuggestApply() {
  const n = document.querySelectorAll('#suggestGroups input:checked').length;
  $('suggestApply').disabled = n === 0;
  $('suggestApply').textContent = n ? uiText`移动 ${n} 个` : uiText('移动');
}

function closeSuggestDialog() {
  $('suggestDialog').hidden = true;
  document.body.style.overflow = $('detail').hidden ? '' : 'hidden';
}

async function applySuggestions() {
  const byTarget = new Map();
  document.querySelectorAll('#suggestGroups input:checked').forEach((box) => {
    const t = box.dataset.suggestTarget;
    if (!byTarget.has(t)) byTarget.set(t, []);
    byTarget.get(t).push(box.dataset.suggestId);
  });
  const button = $('suggestApply');
  button.disabled = true;
  const batches = [];
  let moved = 0;
  const errors = [];
  try {
    const groups = [...byTarget].map(([target, ids]) => ({ target, ids }));
    const data = await api('api/move', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ groups }) });
    for (const b of data.batches || []) { batches.push(b.id); moved += b.items.length; }
    errors.push(...(data.errors || []));
  } catch (error) {
    errors.push(error.message);
  }
  closeSuggestDialog();
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (!errors.length && item && [...byTarget.values()].some((ids) => ids.includes(item.id))) card.classList.add('moved');
  });
  const message = uiText`已按建议移动 ${moved} 个素材到 ${byTarget.size} 个分类${errors.length ? uiText`；${errors.length} 组没有移动：${errors[0]}` : ''}`;
  if (batches.length) {
    toastAction(message, uiText('全部撤销'), async () => {
      try {
        await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: batches.reverse() }) });
      } catch (error) { toast(error.message); return; }
      toast(uiText('已撤销，素材搬回原位置，正在重新扫描'));
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    });
  } else {
    toast(message);
  }
  lastState = { ...(lastState || {}), scanning: true };
  setTimeout(refreshState, 400);
  button.disabled = false;
}

function bindSubdirsBar() {
  $('subdirsToggle').addEventListener('click', () => {
    store.set('subdirsOpen', !store.get('subdirsOpen', false));
    updateSubdirsCollapse(updateSubdirsCollapse.count || 0);
  });
  $('subdirsBar').addEventListener('click', (event) => {
    const b = event.target.closest('[data-subsort]');
    if (!b) return;
    store.set('subdirSort', b.dataset.subsort);
    const node = state.dir ? findNode(state.dir) : state.tree;
    renderLocation(node ? node.children : []);
  });
  let timer = 0;
  window.addEventListener('resize', () => { clearTimeout(timer); timer = setTimeout(() => updateSubdirsCollapse(updateSubdirsCollapse.count || 0), 150); });
}

function bindSuggest() {
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('#boothRefresh')) refreshFromBooth();
  });
  $('updateIgnore').addEventListener('click', async () => {
    const item = state.detail;
    if (!item || !item.update) return;
    try {
      await api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ignoreUpdate: { booth: item.booth, source: item.booth ? undefined : item.source?.id, sig: item.update.sig } }) });
      item.update = null;
      renderUpdate(item);
      refreshCard(item);
      toast(uiText('已忽略这次更新，商品有新变化时会重新提示'));
      setTimeout(refreshState, 1500);
    } catch (error) { toast(error.message); }
  });
  const dupPop = $('dupPop');
  dupPop.addEventListener('click', (event) => {
    if (event.target.closest('[data-close-dup-pop]')) { hideDupPop(true); return; }
    const open = event.target.closest('[data-dup-open]');
    const locate = event.target.closest('[data-dup-locate]');
    const others = showDupPop.others || [];
    if (open) { hideDupPop(); openItemById(others[Number(open.dataset.dupOpen)].id); }
    if (locate) { hideDupPop(); const o = others[Number(locate.dataset.dupLocate)]; locateItem(o.id, o.path); }
    if (event.target.closest('[data-dup-merge]') && showDupPop.item) { hideDupPop(); openMergeDialog(showDupPop.item); }
  });
  document.addEventListener('pointerdown', (event) => {
    if (!dupPop.hidden && !event.target.closest('#dupPop, [data-dup-pop]')) hideDupPop();
  });
  document.addEventListener('keydown', (event) => { if (event.key === 'Escape' && !dupPop.hidden) { event.stopImmediatePropagation(); hideDupPop(true); } }, true);
  document.addEventListener('scroll', (event) => { if (!dupPop.hidden && !dupPop.contains(event.target)) hideDupPop(); }, { capture: true, passive: true });
  window.addEventListener('resize', () => { if (!dupPop.hidden) hideDupPop(); });
  $('dupList').addEventListener('click', (event) => {
    const button = event.target.closest('[data-dup-index]');
    if (button) openDetail(state.detailDups[Number(button.dataset.dupIndex)]);
  });
  $('suggestAllBtn').addEventListener('click', openSuggestDialog);
  $('suggestAiBtn').addEventListener('click', startSuggestAi);
  $('batchBarBtn').addEventListener('click', openBatchDialog);
  $('renameAllBtn').addEventListener('click', fixAllNames);
  $('strayJoinBtn').addEventListener('click', joinAllStrays);
  $('strayDeleteBtn').addEventListener('click', deleteAllStrays);
  $('renameOne').addEventListener('click', () => { if (state.detail) fixNames([state.detail.id]); });
  $('batchDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-batch]')) closeBatchDialog();
  });
  $('batchResults').addEventListener('change', (event) => {
    const box = event.target.closest('[data-batch-id]');
    if (box) batchState.checked.set(box.dataset.batchId, box.checked);
    updateBatchBind();
  });
  $('batchStart').addEventListener('click', () => batchAction({ action: 'start', dir: state.dir }));
  $('batchRestart').addEventListener('click', () => batchAction({ action: 'restart', dir: state.dir }));
  // 「绑定后重命名」勾上时，每一行显示改名后的名字
  const syncRename = () => document.body.classList.toggle('batch-renaming', $('batchRename').checked && can('organize'));
  $('batchRename').addEventListener('change', syncRename);
  syncRename();
  $('batchStop').addEventListener('click', () => batchAction({ action: 'stop' }));
  $('batchBind').addEventListener('click', bindBatch);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('batchDialog').hidden) { event.stopImmediatePropagation(); closeBatchDialog(); }
  }, true);
  $('suggestDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-suggest]')) closeSuggestDialog();
  });
  $('suggestGroups').addEventListener('change', updateSuggestApply);
  // 详情里所有「在 BOOTH 上找 / 重新绑定」按钮（操作栏、商品介绍、识别不对？）
  $('detail').addEventListener('click', (event) => { if (event.target.closest('[data-booth-find]')) openBoothFind(); });
  $('boothFindDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-find]')) closeBoothFind();
    const local = event.target.closest('[data-local-img]');
    if (local && findState.item) renderFindLocal(findState.item, Number(local.dataset.localImg));
    if (event.target.closest('.find-card img')) showFindCompare(event.target.closest('.find-card'));
    const bind = event.target.closest('[data-bind-booth]');
    if (bind) bindBooth(bind.dataset.bindBooth);
  });
  $('findForm').addEventListener('submit', (event) => { event.preventDefault(); searchBoothFor($('findQuery').value.trim()); });
  $('findSplit').addEventListener('click', () => {
    const input = $('findQuery');
    const next = splitQueryWords(input.value);
    if (next === input.value.trim()) { $('findStatus').textContent = uiText('没有找到能拆开的连写词，可以直接在搜索框里修改。'); return; }
    input.value = next;
    input.focus();
  });
  // 鼠标指到商品图上就放大到左边对比（触屏上点一下）
  $('findResults').addEventListener('pointerover', (event) => {
    if (event.pointerType === 'mouse' && event.target.closest('.find-card img')) showFindCompare(event.target.closest('.find-card'));
  });
  $('findRefForm').addEventListener('submit', (event) => {
    event.preventDefault();
    const ref = $('findRef').value.trim();
    if (ref) bindBooth(ref);
  });
  $('findSyncName').addEventListener('click', () => {
    if (!findState.item?.booth || !can('organize')) return;
    $('findRename').checked = true;
    bindBooth(findState.item.booth, true);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('boothFindDialog').hidden) { event.stopImmediatePropagation(); closeBoothFind(); }
  }, true);
  $('suggestApply').addEventListener('click', applySuggestions);
  $('suggestOptions').addEventListener('click', (event) => {
    const option = event.target.closest('[data-suggest-path]');
    if (option && state.detail) moveItemsTo([state.detail.id], option.dataset.suggestPath, true);
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('suggestDialog').hidden) { event.stopImmediatePropagation(); closeSuggestDialog(); }
  }, true);
}

// 详情里切换上一个 / 下一个素材（按当前列表顺序，到末尾时自动加载更多）
function detailIndex(item) {
  return item ? state.items.findIndex((i) => i.id === item.id) : -1;
}

function updateItemNav(item) {
  const at = detailIndex(item);
  $('prevItem').disabled = at <= 0;
  $('nextItem').disabled = at < 0 || (at >= state.items.length - 1 && state.done);
  $('itemPos').textContent = at >= 0 ? `${at + 1} / ${state.total.toLocaleString(uiLanguage)}` : '';
}

async function stepItem(delta) {
  let at = detailIndex(state.detail);
  if (at < 0) return;
  // 刚移走的素材跳过（列表还没刷新时）
  const moved = (i) => document.querySelector(`.card[data-index="${i}"]`)?.classList.contains('moved');
  do {
    at += delta;
    if (at >= state.items.length && !state.done) await loadMore();
  } while (at >= 0 && at < state.items.length && moved(at));
  if (at < 0 || at >= state.items.length) return;
  const card = document.querySelector(`.card[data-index="${at}"]`);
  if (card) card.scrollIntoView({ block: 'nearest' });
  openDetail(state.items[at]);
}

// 移动是「先动界面、后发请求」：卡片立刻飞走、详情立刻翻到下一个，请求在后台按顺序一个个发出，
// 连续移动几批不用等上一批回应。失败的卡片放回原样并提示。还在排队的素材记在 pendingMoves 里，
// 期间列表刷新了也照样显示成已移走。
const pendingMoves = new Set();
let moveQueue = Promise.resolve();

function markMoved(ids, moved) {
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && ids.includes(item.id)) card.classList.toggle('moved', moved);
  });
}

// 把素材移到目标文件夹（树路径）。不会抛出错误（失败时自己提示）；返回的 Promise 在服务器处理完后结束。
function moveItemsTo(ids, path, suggested = false) {
  ids = ids.filter((id) => !pendingMoves.has(id));
  if (!ids.length) return Promise.resolve(false);
  const target = findNode(path)?.name || path.split('/').pop() || uiText('资源库');
  const fromDetail = !$('detail').hidden && state.detail && ids.length === 1 && ids[0] === state.detail.id;
  if (!$('detail').hidden && !fromDetail) closeDetail();
  setSelecting(false);
  const movedCards = [];
  document.querySelectorAll('.card[data-index]').forEach((card) => {
    const item = state.items[Number(card.dataset.index)];
    if (item && ids.includes(item.id)) movedCards.push(card);
  });
  flyCardsTo(movedCards, path, ids.length);
  movedCards.forEach((card) => card.classList.add('moved'));
  ids.forEach((id) => pendingMoves.add(id));
  if (fromDetail) {
    // 在详情里整理：移完直接看下一个，没有下一个就关闭
    const at = detailIndex(state.detail);
    const hasNext = state.items.slice(at + 1).some((_, k) => !document.querySelector(`.card[data-index="${at + 1 + k}"]`)?.classList.contains('moved')) || !state.done;
    if (hasNext) stepItem(1); else closeDetail();
  }
  const send = async () => {
    let response, data;
    try {
      response = await fetch('api/move', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids, target: path, ...(suggested ? { suggested } : {}) }) });
      data = await response.json();
    } catch {
      data = { error: uiText('网络中断，移动没有完成') };
    }
    ids.forEach((id) => pendingMoves.delete(id));
    const batch = data && data.batch;
    if (!batch) {
      markMoved(ids, false);
      toast(data.error || uiText`移动失败（${response ? response.status : uiText('网络错误')}）`);
      return false;
    }
    // 中途出错：没移成的放回来
    const movedTitles = new Set(batch.items.map((i) => i.title));
    const failed = ids.filter((id) => { const item = state.items.find((i) => i.id === id); return item && !movedTitles.has(item.title); });
    if (failed.length) markMoved(failed, false);
    toastAction(response.ok ? uiText`已移动 ${batch.items.length} 个素材到「${target}」` : data.error, uiText('撤销'), () => undoMove(batch.id));
    loadTree().catch(() => {}); // 服务器已按移动结果改好分类树，左侧数量马上跟着变
    lastState = { ...(lastState || {}), scanning: true };
    clearTimeout(pollTimer);
    pollTimer = setTimeout(refreshState, 400);
    return true;
  };
  moveQueue = moveQueue.then(send, send);
  return moveQueue;
}
