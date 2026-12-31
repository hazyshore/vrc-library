'use strict';
// 合并补全。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// ---------- 合并补全 ----------
// 同一个 BOOTH 商品分几次下载存成了几份：合并成一个「<商品号> <精简标题>」文件夹。同名文件逐个选怎么处理。

const mergeState = { item: null, plan: null };

async function openMergeDialog(item) {
  mergeState.item = item;
  mergeState.plan = null;
  $('mergeBody').innerHTML = uiMarkup('<p class="set-help">正在计算合并方案…</p>');
  $('mergeApply').disabled = true;
  $('mergeDialog').hidden = false;
  try {
    const plan = await api('api/merge?id=' + encodeURIComponent(item.id));
    if (mergeState.item !== item) return;
    mergeState.plan = plan;
    renderMergePlan(plan);
  } catch (error) {
    $('mergeBody').innerHTML = `<p class="move-error">${esc(error.message)}</p>`;
  }
}

function closeMergeDialog() {
  mergeState.item = null;
  $('mergeDialog').hidden = true;
}

function mergeFileTags(file) {
  const tags = (file.avatars || []).map((avatar) => `<span>${esc(avatar)}</span>`);
  if (file.kind !== 'folder') {
    const name = file.name.normalize('NFKC').toLowerCase();
    const archive = file.kind === 'archive' || /\.(zip|rar|7z)\.\d{3}$/.test(name);
    const words = name.split(/[^\p{L}\p{N}]+/u);
    if (name.endsWith('.psd') || (archive && words.some((word) => word === 'psd' || word === 'psdpack'))) {
      tags.push('<span class="merge-tag-psd">PSD</span>');
    }
    if (name.endsWith('.mat') || (archive && (
      words.some((word) => /^(mat|mattex|materials?(pack)?)$/.test(word)) || /材[质質]|マテリアル/.test(name)
    ))) {
      tags.push('<span class="merge-tag-mat">Mat</span>');
    }
  }
  return tags.length ? `<span class="merge-file-tags">${tags.join('')}</span>` : '';
}

function renderMergePlan(plan) {
  const date = (s) => (s ? formatDate(s) : '');
  const parts = plan.targetPath.split('/');
  const parent = pathLabel(parts.slice(0, -1).join('/'));
  const vars = plan.variations || [];
  const haveN = vars.filter((v) => v.have).length;
  const missing = vars.filter((v) => !v.have).map((v) => v.name);
  const sameDefault = plan.allowDelete ? 'delete-new' : 'rename';
  const html = [];
  html.push(uiMarkup`<p class="set-help">把同一个 BOOTH 商品（#${esc(plan.booth)}）的 ${plan.members.length} 份合并成一个素材。全部只是移动，可以撤销；删掉的东西进回收站。</p>`);
  html.push(uiMarkup`<div class="merge-target">${plan.targetExists ? uiText('并入已有的文件夹') : uiText('新建文件夹')}：<b>${esc(parts[parts.length - 1])}</b><br><small>位置：${esc(parent)}</small></div>`);
  if (vars.length) {
    html.push(uiMarkup`<section class="merge-sec"><h4>BOOTH 款式 · 合并后 ${haveN}/${vars.length}<small>${missing.length ? uiText('还缺：') + esc(missing.join('、')) : uiText('全都有了')}</small></h4>
      <div class="merge-vars">${vars.map((v) => `<span class="${v.have ? 'have' : ''}" title="${esc(v.avatars.join('、'))}">${v.have ? '✓ ' : ''}${esc(v.name)}</span>`).join('')}</div></section>`);
  }
  html.push(uiMarkup`<section class="merge-sec"><h4>各份内容<small>按入库先后 · 隐藏预览图和下载说明</small></h4>${plan.members.map((m) => uiMarkup`<div class="merge-member">
      <header><b title="${esc(m.title)}">${esc(prefs.cleanTitle && m.display ? m.display : m.title)}</b><small>${m.isTarget ? uiText('目标文件夹 · ') : ''}入库 ${esc(date(m.added))}</small></header>
      <div class="where">${esc(pathLabel(m.path))}</div>
      <ul class="merge-files">${m.files.map((f) => `<li><span class="n" title="${esc(f.name)}">${esc(f.name)}</span><span class="s">${formatSize(f.size)}</span>${mergeFileTags(f)}</li>`).join('') || uiMarkup('<li class="set-help">没有可列出的素材文件</li>')}</ul>
    </div>`).join('')}</section>`);
  if (plan.conflicts.length) {
    html.push(uiMarkup`<section class="merge-sec"><h4>同名文件 · ${plan.conflicts.length} 个<small>放进同一个文件夹会重名，逐个选怎么处理</small></h4>${plan.conflicts.map((c, i) => {
      const def = c.same ? sameDefault : 'rename';
      const off = plan.allowDelete ? '' : ' off';
      const dis = plan.allowDelete ? '' : ' disabled';
      return uiMarkup`<div class="merge-conflict">
        <b>${esc(c.name)}</b>${c.same ? uiMarkup('<small>（大小完全一样，多半是同一个文件）</small>') : ''}
        <div class="cmp"><b>旧</b><span>${esc(pathLabel(c.older.path))}${c.older.added ? uiText` · 入库 ${esc(date(c.older.added))}` : ''}</span><span>${formatSize(c.older.size)}</span><b>新</b><span>${esc(pathLabel(c.newer.path))} · 入库 ${esc(date(c.newer.added))}</span><span>${formatSize(c.newer.size)}</span></div>
        <label><input type="radio" name="mc${i}" value="rename" data-key="${esc(c.key)}"${def === 'rename' ? ' checked' : ''}> 两个都留：新的改名为「${esc(c.renamed)}」</label>
        <label class="${off}"><input type="radio" name="mc${i}" value="delete-new" data-key="${esc(c.key)}"${def === 'delete-new' ? ' checked' : ''}${dis}> 删掉新的，留旧的</label>
        <label class="${off}"><input type="radio" name="mc${i}" value="delete-old" data-key="${esc(c.key)}"${dis}> 删掉旧的，留新的</label>
      </div>`;
    }).join('')}${plan.allowDelete ? '' : uiMarkup('<p class="set-help">删除文件需要账号有「删除」权限，并在「设置 → 记录与恢复 → 回收站」开启「允许删除」。</p>')}</section>`);
  }
  if (plan.redundant.length) {
    html.push(uiMarkup`<section class="merge-sec merge-extra"><h4>合并后多余的压缩包<small>里面的模型别的包都有，可能是重复下载或旧版本</small></h4>
      ${plan.redundant.map((r) => uiMarkup`<label><input type="checkbox" data-extra="${esc(r.from)}"${plan.allowDelete ? ' checked' : ' disabled'}> 同时删掉 ${esc(r.name)} <small>${formatSize(r.size)} · ${esc(r.avatars.join('、'))}</small></label>`).join('')}
      ${plan.allowDelete ? '' : uiMarkup('<p class="set-help">删除压缩包需要账号有「删除」权限，并在「设置 → 记录与恢复 → 回收站」开启「允许删除」。</p>')}</section>`);
  }
  $('mergeBody').innerHTML = html.join('');
  $('mergeApply').disabled = false;
  $('mergeApply').textContent = plan.targetExists ? uiText('并入') : uiText('合并');
}

async function applyMerge() {
  const plan = mergeState.plan;
  const item = mergeState.item;
  if (!plan || !item) return;
  const choices = {};
  $('mergeBody').querySelectorAll('input[type=radio]:checked').forEach((r) => { choices[r.dataset.key] = r.value; });
  const extra = [...$('mergeBody').querySelectorAll('input[data-extra]:checked')].map((c) => c.dataset.extra);
  $('mergeApply').disabled = true;
  try {
    const response = await fetch('api/merge', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, choices, extra }) });
    const data = await response.json();
    if (!response.ok && !data.batch) throw new Error(data.error || uiText`合并失败（${response.status}）`);
    closeMergeDialog();
    if (!$('detail').hidden) closeDetail();
    const name = plan.targetPath.split('/').pop();
    toastAction(response.ok ? uiText`已合并到「${name}」${data.trashed ? uiText`，删掉 ${data.trashed} 个（在回收站里）` : ''}` : data.error, uiText('撤销'), async () => {
      try {
        if (data.batch) await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: data.batch }) });
        if (data.trashBatch) await api('api/trash', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'restore', id: data.trashBatch }) });
        toast(uiText('已撤销合并，正在重新扫描'));
      } catch (error) { toast(error.message); }
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    });
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  } catch (error) {
    toast(error.message);
    $('mergeApply').disabled = false;
  }
}

function bindMerge() {
  $('mergeDialog').addEventListener('click', (event) => { if (event.target.closest('[data-close-merge]')) closeMergeDialog(); });
  $('mergeApply').addEventListener('click', applyMerge);
  $('dupMerge').addEventListener('click', () => { if (state.detail) openMergeDialog(state.detail); });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('mergeDialog').hidden) { event.stopImmediatePropagation(); closeMergeDialog(); }
  }, true);
}
