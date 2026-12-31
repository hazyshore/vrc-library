'use strict';
// 分类方案、模型子分类。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 分类方案 ---------- */

// 分类名 → 一眼判断（标签、分类树悬停与移动窗口里显示，提醒这个分类该放什么）
let planRules = {};
function planRule(name) { return planRules[name] || ''; }
async function loadPlanRules() {
  try {
    const data = await api('api/plan');
    planRules = data.rules || Object.fromEntries((data.plan.rows || []).filter((r) => r.rule).map((r) => [r.name, r.rule]));
  } catch { planRules = {}; }
}

const planState = { plan: null, children: [], defaults: [], preview: null, dirty: false, single: '' };

// loadPlan：读某个文件夹的方案（每个文件夹各一份；不填是上次看的）
async function loadPlan(parent) {
  try {
    const data = await api('api/plan' + (parent ? '?parent=' + encodeURIComponent(parent) : ''));
    planState.plan = data.plan;
    planState.children = data.children || [];
    planState.defaults = data.defaults || [];
    planState.single = data.single || '';
    planState.dirty = false;
    if (data.rules) planRules = data.rules;
    $('planParent').innerHTML = (data.parents || []).map((p) => `<option value="${esc(p)}"${p === data.plan.parent ? ' selected' : ''}>${esc(pathLabel(p))}</option>`).join('');
    renderPlan();
    previewPlan();
  } catch (error) { $('planStatus').textContent = error.message; }
}

function renderPlanGuide() {
  const plan = planState.plan;
  if (!plan) return;
  const counts = Object.fromEntries(planState.children.map((c) => [c.name, c.count]));
  let lastTier = null;
  const rows = plan.rows.map((r) => {
    const head = r.tier !== lastTier ? `<tr><th colspan="4">${esc(r.tier || uiText('未分组'))}</th></tr>` : '';
    lastTier = r.tier;
    const n = counts[r.name];
    return head + `<tr class="${n === undefined ? 'missing' : ''}"><td class="n">${esc(r.name)}</td><td>${esc(r.rule || '')}</td><td class="k">${esc((r.keywords || []).join(' '))}</td><td class="c">${n === undefined ? uiText('没有这个文件夹') : n}</td></tr>`;
  }).join('');
  $('planGuide').innerHTML = `<table>${rows}</table>`;
  // 空文件夹
  const empty = planState.children.filter((c) => !c.count).map((c) => c.name);
  $('planEmptyBlock').hidden = !empty.length;
  $('planEmpty').innerHTML = empty.map((n) => `<li>${esc(n)}</li>`).join('');
  planState.emptyPaths = empty.map((n) => nasPathOfTree(plan.parent + '/' + n));
  planState.emptyTree = empty.map((n) => plan.parent + '/' + n);
  $('planEmptyDelete').hidden = !deleteOn();
}

function nasPathOfTree(treePathValue) {
  const parts = treePathValue.split('/');
  const rootPath = ((lastState && lastState.roots) || [])[Number(parts[0])] || '';
  return [rootPath, ...parts.slice(1)].join('/');
}

function renderPlan() {
  renderPlanGuide();
  const plan = planState.plan;
  if (!plan) return;
  const counts = Object.fromEntries(planState.children.map((c) => [c.name, c.count]));
  const used = new Set(plan.rows.flatMap((r) => [r.name, ...(r.sources || [])]));
  const unused = planState.children.filter((c) => !used.has(c.name)).map((c) => `${c.name}（${c.count}）`);
  $('planUnused').innerHTML = unused.length ? uiMarkup`方案里没提到的分类：${esc(unused.join('、'))}。<button class="text-btn" type="button" id="planAddUnused">给它们补上规则</button>` : '';
  // 方案里有、文件夹里还没有的分类：可以一键建成空文件夹
  const have = new Set(planState.children.map((c) => c.name));
  const missing = plan.rows.filter((r) => r.name && !have.has(r.name)).map((r) => r.name);
  const isSingle = planState.single && plan.parent === planState.single;
  $('planCreate').hidden = !missing.length || isSingle || !isAdminUser();
  $('planCreate').textContent = uiText`建出缺的 ${missing.length} 个分类文件夹`;
  $('planCreate').title = missing.length ? uiText`在「${pathLabel(plan.parent)}」下新建：${missing.join('、')}。之后用整理建议、「让 AI 分剩下的」往里分` : '';
  // 「单模型适配」下面是一个个模型（按模型名分），不用分类方案；每个模型里的类型文件夹在「模型子分类」统一
  if (planState.single && plan.parent === planState.single) {
    $('planUnused').innerHTML = uiMarkup`「${esc(pathLabel(plan.parent))}」下面是一个个模型（${planState.children.length} 个），按模型名分就好，不用分类方案。每个模型里的衣服、发型、贴图等类型文件夹，在「模型子分类」里统一。<button class="text-btn" type="button" id="planGoSub">去「模型子分类」</button>`;
  }
  const tiers = [...new Set([...planState.defaults.map((r) => r.tier), ...plan.rows.map((r) => r.tier)])];
  let lastTier = null;
  $('planRows').innerHTML = plan.rows.map((r, i) => {
    const head = r.tier !== lastTier ? `<div class="plan-tier">${esc(r.tier || uiText('未分组'))}</div>` : '';
    lastTier = r.tier;
    const options = planState.children.filter((c) => !used.has(c.name)).map((c) => `<option value="${esc(c.name)}">${esc(c.name)}（${c.count}）</option>`).join('');
    const st = planState.preview && planState.preview[i];
    return head + uiMarkup`<div class="plan-row" data-row="${i}">
      <div><select data-f="tier">${tiers.map((t) => `<option${t === r.tier ? ' selected' : ''}>${esc(t)}</option>`).join('')}</select></div>
      <div class="fields">
        <input class="name" data-f="name" value="${esc(r.name)}" placeholder="分类名（文件夹名）" aria-label="分类名">
        <input data-f="rule" value="${esc(r.rule || '')}" placeholder="一眼判断" aria-label="一眼判断">
        <input data-f="keywords" value="${esc((r.keywords || []).join(' '))}" placeholder="建议关键词（空格分隔，日文 / 英文）" aria-label="建议关键词" style="grid-column: 1 / -1">
        <div class="sources"><span class="label">合并自</span>${(r.sources || []).map((s) => uiMarkup`<span class="plan-chip${counts[s] === undefined && s !== r.name ? ' missing' : ''}" title="${counts[s] === undefined ? uiText('这个文件夹不存在') : ''}">${esc(s)}<small>${counts[s] ?? ''}</small><button type="button" data-remove-src="${esc(s)}" aria-label="移除 ${esc(s)}">×</button></span>`).join('')}
          <select data-add-src><option value="">＋ 添加旧分类</option>${options}</select></div>
      </div>
      <div class="side"><span class="state ${st ? (st.error ? 'bad' : st.noop ? '' : 'todo') : ''}">${st ? esc(planRowState(st)) : ''}</span>
        <button class="btn" type="button" data-merge-row="${i}"${st && (st.noop || st.error) ? ' disabled' : ''}>合并</button>
        <button class="del" type="button" data-del-row="${i}">删除这一行</button></div>
    </div>`;
  }).join('');
}

function planRowState(st) {
  if (st.error) return st.error;
  if (st.noop) return st.targetExists ? uiText('已是这个样子') : uiText('还没有对应的文件夹（不会新建）');
  const srcs = (st.sources || []).filter((s) => s.exists && s.entries > 0);
  const items = srcs.reduce((n, s) => n + (s.items || 0), 0);
  const rename = srcs.find((s) => s.rename);
  const others = srcs.filter((s) => !s.rename);
  const parts = [];
  if (rename) parts.push(uiText`「${rename.name}」改名`);
  if (others.length) parts.push(uiText`并入 ${others.length} 个分类`);
  return uiText`${parts.join('，')}，共 ${items} 个素材`;
}

async function previewPlan() {
  try {
    const data = await api('api/plan?merge=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: planState.plan.parent, rows: planState.plan.rows.map((_, i) => i), dryRun: true }) });
    planState.preview = data.results;
    renderPlan();
    const todo = data.results.filter((r) => !r.noop && !r.error).length;
    const bad = data.results.filter((r) => r.error).length;
    $('planMergeBlock').hidden = !(todo || bad);
    $('planStatus').textContent = planState.dirty ? uiText('方案有改动还没保存，预览按已保存的方案计算。') : (todo || bad ? uiText`按方案还有 ${todo} 行要合并${bad ? uiText`，${bad} 行有冲突不会动` : ''}。` : uiText('分类已经和方案一致，没有需要合并的。'));
  } catch (error) { $('planStatus').textContent = error.message; }
}

function readPlanForm() {
  document.querySelectorAll('#planRows .plan-row').forEach((el) => {
    const r = planState.plan.rows[Number(el.dataset.row)];
    r.tier = el.querySelector('[data-f="tier"]').value;
    r.name = el.querySelector('[data-f="name"]').value.trim();
    r.rule = el.querySelector('[data-f="rule"]').value.trim();
    r.keywords = el.querySelector('[data-f="keywords"]').value.split(/\s+/).filter(Boolean);
  });
}

async function savePlan(quiet) {
  readPlanForm();
  const names = planState.plan.rows.map((r) => r.name);
  if (names.some((n) => !n)) { toast(uiText('有一行没填分类名')); return false; }
  if (new Set(names).size !== names.length) { toast(uiText('有两行的分类名相同')); return false; }
  try {
    await api('api/plan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(planState.plan) });
    planState.dirty = false;
    for (const r of planState.plan.rows) if (r.rule) planRules[r.name] = r.rule;
    if (!quiet) toast(uiText('分类方案已保存'));
    await previewPlan();
    return true;
  } catch (error) { toast(error.message); return false; }
}

async function mergePlanRows(rows) {
  if (planState.dirty && !(await savePlan(true))) return;
  const preview = planState.preview || [];
  const todo = rows.filter((i) => preview[i] && !preview[i].noop && !preview[i].error);
  if (!todo.length) { toast(uiText('没有需要合并的')); return; }
  const lines = todo.map((i) => `· ${planState.plan.rows[i].name}：${planRowState(preview[i])}`);
  if (!confirm(uiText`将按方案合并 ${todo.length} 个分类：\n${lines.slice(0, 20).join('\n')}${lines.length > 20 ? '\n……' : ''}\n\n只移动、不删除，可以在「移动记录」里撤销。继续吗？`)) return;
  $('planStatus').textContent = uiText('正在合并…');
  try {
    const data = await api('api/plan?merge=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: planState.plan.parent, rows: todo }) });
    const ok = data.results.filter((r) => r.batchId);
    const moved = ok.reduce((n, r) => n + (r.moved || 0), 0);
    const errors = data.results.filter((r) => r.error).map((r) => `${r.target}：${r.error}`);
    const message = uiText`已合并 ${ok.length} 个分类，移动 ${moved} 项${errors.length ? uiText`；${errors.length} 个没有完成：${errors[0]}` : ''}`;
    if (ok.length) {
      toastAction(message, uiText('全部撤销'), async () => {
        try {
          await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: ok.map((r) => r.batchId).reverse() }) });
          toast(uiText('已撤销合并，正在重新扫描'));
          lastState = { ...(lastState || {}), scanning: true };
          setTimeout(refreshState, 400);
          setTimeout(() => loadPlan(planState.plan.parent), 4000);
        } catch (error) { toast(error.message); }
      });
    } else toast(message);
    $('planStatus').textContent = message;
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(() => loadPlan(planState.plan.parent), 4000);
  } catch (error) { $('planStatus').textContent = error.message; toast(error.message); }
}

/* ---------- 模型子分类 ---------- */

const subState = { plan: null, defaults: [], results: null, dirty: false };

async function loadSubPlan() {
  try {
    const data = await api('api/subplan');
    subState.plan = data.plan;
    subState.defaults = data.defaults;
    subState.dirty = false;
    $('subSingle').textContent = data.single ? uiText`作用于：${data.single} 下的每个模型` : uiText('没有找到「单模型适配」文件夹');
    renderSubPlan();
    previewSubPlan();
  } catch (error) { $('subStatus').textContent = error.message; }
}

function renderSubPlan() {
  $('subRows').innerHTML = subState.plan.rows.map((r, i) => uiMarkup`<div class="sub-row" data-sub="${i}">
    <input class="name" data-s="name" value="${esc(r.name)}" placeholder="标准名" aria-label="标准名">
    <input data-s="aliases" value="${esc((r.aliases || []).join(' | '))}" placeholder="其他写法，用 | 分隔" aria-label="其他写法">
    <input data-s="rule" value="${esc(r.rule || '')}" placeholder="放什么" aria-label="放什么">
    <button class="del" type="button" data-sub-del="${i}">删除</button></div>`).join('');
}

function readSubForm() {
  document.querySelectorAll('#subRows .sub-row').forEach((el) => {
    const r = subState.plan.rows[Number(el.dataset.sub)];
    r.name = el.querySelector('[data-s="name"]').value.trim();
    r.aliases = el.querySelector('[data-s="aliases"]').value.split('|').map((s) => s.trim()).filter(Boolean);
    r.rule = el.querySelector('[data-s="rule"]').value.trim();
  });
}

async function saveSubPlan(quiet) {
  readSubForm();
  if (subState.plan.rows.some((r) => !r.name)) { toast(uiText('有一行没填标准名')); return false; }
  try {
    await api('api/subplan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(subState.plan) });
    subState.dirty = false;
    if (!quiet) toast(uiText('模型子分类已保存'));
    return true;
  } catch (error) { toast(error.message); return false; }
}

function subSummary(results) {
  const acts = results.flatMap((r) => r.actions.map((a) => ({ ...a, model: r.model })));
  const ok = acts.filter((a) => !(a.conflicts || []).length);
  const bad = acts.filter((a) => (a.conflicts || []).length);
  const unknown = results.flatMap((r) => (r.unknown || []).map((u) => `${r.model}/${u}`));
  const empty = results.flatMap((r) => (r.empty || []).map((u) => `${r.model}/${u}`));
  return { acts, ok, bad, unknown, empty, models: new Set(ok.map((a) => a.model)).size };
}

async function previewSubPlan() {
  $('subStatus').textContent = uiText('正在计算…');
  try {
    const data = await api('api/subplan?apply=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dryRun: true }) });
    subState.results = data.results;
    const s = subSummary(data.results);
    $('subStatus').textContent = s.ok.length
      ? uiText`${s.models} 个模型里有 ${s.ok.length} 个子文件夹要统一${s.bad.length ? uiText`；${s.bad.length} 个因为有同名文件不会动` : ''}；认不出的子文件夹 ${s.unknown.length} 个（不动）。`
      : uiText`子文件夹名已经统一${s.bad.length ? uiText`（${s.bad.length} 个有同名文件没动）` : ''}；认不出的子文件夹 ${s.unknown.length} 个。`;
    const byModel = data.results.filter((r) => r.actions.length);
    $('subPreviewList').innerHTML = byModel.map((r) => uiMarkup`<details><summary>${esc(r.model)} · ${r.actions.length} 处</summary><ul>${r.actions.map((a) => `<li class="${(a.conflicts || []).length ? 'bad' : ''}">${esc(a.from)} → ${esc(a.to)}（${a.mode === 'rename' ? uiText('改名') : uiText`并入 ${a.files} 项`}${(a.conflicts || []).length ? uiText`，同名文件 ${a.conflicts.length} 个，不动` : ''}）</li>`).join('')}</ul></details>`).join('')
      + (s.empty.length ? uiMarkup`<details><summary>已经移空、可以删除的旧子文件夹 · ${s.empty.length} 个</summary><ul>${s.empty.map((u) => `<li>${esc(u)}</li>`).join('')}</ul><button class="text-btn" type="button" id="subEmptyCopy">复制全部位置</button>${deleteOn() ? uiMarkup('<button class="text-btn danger" type="button" id="subEmptyDelete">全部删除</button>') : ''}</details>` : '')
      + (s.unknown.length ? uiMarkup`<details><summary>认不出的子文件夹 · ${s.unknown.length} 个（多半是直接放在模型下的商品，不动）</summary><ul>${s.unknown.slice(0, 300).map((u) => `<li>${esc(u)}</li>`).join('')}</ul></details>` : '');
  } catch (error) { $('subStatus').textContent = error.message; }
}

async function applySubPlan() {
  if (subState.dirty && !(await saveSubPlan(true))) return;
  await previewSubPlan();
  const s = subSummary(subState.results || []);
  if (!s.ok.length) { toast(uiText('没有需要统一的')); return; }
  if (!confirm(uiText`将统一 ${s.models} 个模型里的 ${s.ok.length} 个子文件夹（改名或并入标准名文件夹）。\n只移动、不删除，可以在「移动记录」里撤销。继续吗？`)) return;
  $('subStatus').textContent = uiText('正在统一…');
  try {
    const data = await api('api/subplan?apply=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dryRun: false }) });
    const batches = data.results.filter((r) => r.batchId).map((r) => r.batchId);
    const moved = data.results.reduce((n, r) => n + (r.moved || 0), 0);
    const errors = data.results.filter((r) => r.error);
    const message = uiText`已统一 ${batches.length} 个模型，移动 ${moved} 项${errors.length ? uiText`；${errors.length} 个模型中途出错：${errors[0].model} ${errors[0].error}` : ''}`;
    if (batches.length) {
      toastAction(message, uiText('全部撤销'), async () => {
        try {
          await api('api/undo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ids: batches.reverse() }) });
          toast(uiText('已撤销，正在重新扫描'));
          lastState = { ...(lastState || {}), scanning: true };
          setTimeout(refreshState, 400);
          setTimeout(previewSubPlan, 4000);
        } catch (error) { toast(error.message); }
      });
    } else toast(message);
    $('subStatus').textContent = message;
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    setTimeout(previewSubPlan, 4000);
  } catch (error) { $('subStatus').textContent = error.message; }
}

function showPlanView(view) {
  document.querySelectorAll('[data-plan-view]').forEach((b) => b.setAttribute('aria-pressed', String(b.dataset.planView === view)));
  document.querySelectorAll('[data-plan-pane]').forEach((p) => { p.hidden = p.dataset.planPane !== view; });
  store.set('planView', view);
  if (view === 'sub' && !subState.plan) loadSubPlan();
}

function bindSubPlan() {
  document.querySelector('.plan-views').addEventListener('click', (event) => {
    const b = event.target.closest('[data-plan-view]');
    if (b) showPlanView(b.dataset.planView);
  });
  $('planUnused').addEventListener('click', (event) => { if (event.target.closest('#planGoSub')) showPlanView('sub'); });
  $('subRows').addEventListener('input', () => { subState.dirty = true; });
  $('subRows').addEventListener('click', (event) => {
    const del = event.target.closest('[data-sub-del]');
    if (!del) return;
    readSubForm();
    subState.plan.rows.splice(Number(del.dataset.subDel), 1);
    subState.dirty = true;
    renderSubPlan();
  });
  $('subAdd').addEventListener('click', () => { readSubForm(); subState.plan.rows.push({ name: '', aliases: [], rule: '' }); subState.dirty = true; renderSubPlan(); });
  $('subReset').addEventListener('click', async () => {
    if (!confirm(uiText('恢复默认的模型子分类？表格里的改动会丢失（不会移动任何文件）。'))) return;
    try { await api('api/subplan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rows: [] }) }); } catch (error) { toast(error.message); }
    loadSubPlan();
  });
  $('subSave').addEventListener('click', async () => { if (await saveSubPlan(false)) previewSubPlan(); });
  $('subPreview').addEventListener('click', async () => { if (!subState.dirty || (await saveSubPlan(true))) previewSubPlan(); });
  $('subApply').addEventListener('click', applySubPlan);
  $('subPreviewList').addEventListener('click', async (event) => {
    const copy = event.target.closest('#subEmptyCopy');
    const del = event.target.closest('#subEmptyDelete');
    if (!copy && !del) return;
    const info = await api('api/subplan');
    const s = subSummary(subState.results || []);
    const tree = s.empty.map((u) => `${info.singleRoot}/${info.single}/${u}`);
    if (copy) copyText(tree.map(nasPathOfTree).join('\n'), uiText('空文件夹位置'));
    else if (await deleteEmptyDirs(tree, s.empty)) previewSubPlan();
  });
  $('planEmptyDelete').addEventListener('click', async () => {
    const tree = planState.emptyTree || [];
    if (await deleteEmptyDirs(tree, tree.map((p) => p.split('/').pop()))) setTimeout(() => loadPlan(planState.plan.parent), 1500);
  });
  $('planCreate').addEventListener('click', async () => {
    const parent = planState.plan.parent;
    if (planState.dirty && !(await savePlan(true))) return;
    const btn = $('planCreate');
    btn.disabled = true;
    try {
      const out = await api('api/plan?create=1', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent }) });
      toast(out.created.length ? uiText`已新建 ${out.created.length} 个分类文件夹：${out.created.join('、')}` : uiText('要建的文件夹都已经有了'));
    } catch (error) { toast(error.message); }
    btn.disabled = false;
    try { await loadTree(); renderTree(); } catch { /* 树稍后会自己刷新 */ }
    loadPlan(parent);
  });
  $('planEditToggle').addEventListener('click', () => {
    const editing = $('planEditor').hidden;
    $('planEditor').hidden = !editing;
    $('planGuide').hidden = editing;
    $('planEditToggle').textContent = editing ? uiText('完成') : uiText('编辑方案');
    if (!editing && planState.dirty) savePlan(false);
  });
  $('planUnused').addEventListener('click', (event) => {
    if (!event.target.closest('#planAddUnused')) return;
    readPlanForm();
    const used = new Set(planState.plan.rows.flatMap((r) => [r.name, ...(r.sources || [])]));
    for (const c of planState.children) if (!used.has(c.name) && c.count) planState.plan.rows.push({ tier: '未分组', name: c.name, rule: '', keywords: [], sources: [c.name] });
    planState.dirty = true;
    $('planEditor').hidden = false;
    $('planGuide').hidden = true;
    $('planEditToggle').textContent = uiText('完成');
    renderPlan();
  });
  $('planEmptyCopy').addEventListener('click', () => copyText((planState.emptyPaths || []).join('\n'), uiText('空文件夹位置')));
}

function bindPlan() {
  bindSubPlan();
  $('planRows').addEventListener('input', () => { planState.dirty = true; });
  $('planRows').addEventListener('change', (event) => {
    planState.dirty = true;
    const add = event.target.closest('[data-add-src]');
    if (add && add.value) {
      readPlanForm();
      const r = planState.plan.rows[Number(add.closest('.plan-row').dataset.row)];
      r.sources = [...(r.sources || []), add.value];
      renderPlan();
    }
  });
  $('planRows').addEventListener('click', (event) => {
    const rm = event.target.closest('[data-remove-src]');
    const del = event.target.closest('[data-del-row]');
    const merge = event.target.closest('[data-merge-row]');
    if (rm) {
      readPlanForm();
      const r = planState.plan.rows[Number(rm.closest('.plan-row').dataset.row)];
      r.sources = r.sources.filter((s) => s !== rm.dataset.removeSrc);
      planState.dirty = true;
      renderPlan();
    } else if (del) {
      readPlanForm();
      planState.plan.rows.splice(Number(del.dataset.delRow), 1);
      planState.preview = null;
      planState.dirty = true;
      renderPlan();
    } else if (merge) {
      mergePlanRows([Number(merge.dataset.mergeRow)]);
    }
  });
  $('planAdd').addEventListener('click', () => {
    readPlanForm();
    const tier = planState.plan.rows.length ? planState.plan.rows[planState.plan.rows.length - 1].tier : uiText('5 日常');
    planState.plan.rows.push({ tier, name: '', rule: '', keywords: [], sources: [] });
    planState.preview = null;
    planState.dirty = true;
    renderPlan();
  });
  $('planReset').addEventListener('click', async () => {
    if (!confirm(uiText('恢复成默认方案？你对表格的改动会丢失（不会移动任何文件）。'))) return;
    planState.plan.rows = [];
    try { await api('api/plan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ parent: planState.plan.parent, rows: [] }) }); } catch (error) { toast(error.message); }
    loadPlan(planState.plan.parent);
  });
  $('planSave').addEventListener('click', () => savePlan(false));
  $('planPreview').addEventListener('click', () => (planState.dirty ? savePlan(true) : previewPlan()));
  $('planMergeAll').addEventListener('click', () => mergePlanRows(planState.plan.rows.map((_, i) => i)));
  // 换文件夹：每个文件夹各一份方案，没保存的改动先存到原来的文件夹，再读新文件夹的
  $('planParent').addEventListener('change', async () => {
    const next = $('planParent').value;
    if (planState.dirty && !(await savePlan(true))) { $('planParent').value = planState.plan.parent; return; }
    loadPlan(next);
  });
}
