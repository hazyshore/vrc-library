'use strict';

// 自动搜图（AI 搜源和 Google 识图 API）。
// enabled 改成 false 就隐藏入口、不再轮询（代码和接口不受影响）。
const sourceAuto = {enabled:true, job:null, timer:null, seq:0, completed:-1, formDirty:false};
function sourceAttemptLabel(s) {
  return ({pending:uiText('等待搜索'),running:uiText('正在搜图'),candidates:uiText('已自动找到候选'),empty:uiText('已搜索，未找到支持的商店商品'),failed:uiText('自动搜索失败'),skipped:uiText('已跳过')})[s] || s;
}
const SOURCE_ENGINE_NAME = { gpt: uiText('AI 搜源'), vision: uiText('Google 识图 API') };
function showSourceGPTConfig(g) {
  sourceAuto.gptProvider = g.provider || uiText('服务商');
  sourceAuto.gptHasKey = g.hasKey;
  $('sourceGPTBase').value = g.baseURL || '';
  $('sourceGPTModel').value = g.model || '';
  $('sourceGPTKey').value = '';
  $('sourceGPTKey').placeholder = g.hasKey && g.baseURL ? uiText('API Key（留空保留，换地址需重填）') : 'API Key';
  $('sourceGPTMode').value = g.mode || 'standard';
  $('sourceGPTTool').value = g.tool || 'auto';
  $('sourceGPTProxy').checked = !!g.proxy;
  $('sourceGPTSetup').open = !g.ready;
}
function closeSourceAuto() { clearTimeout(sourceAuto.timer); sourceAuto.seq++; }
function sourceEngineReady(j) {
  return $('sourceEngine').value === 'gpt' ? Boolean(j.gptReady) : Boolean(j.visionKey);
}
function syncSourceEngineUI() {
  const gpt = $('sourceEngine').value === 'gpt', admin = isAdminUser();
  $('sourceGPTSetup').hidden = !admin || !gpt;
  $('sourceVisionSetup').hidden = !admin || gpt;
  for (const id of ['sourceAutoStart', 'sourceAutoResume', 'sourceAutoRetry']) $(id).hidden = !admin;
}
async function openSourceAuto() {
  closeSourceAuto(); sourceAuto.completed=-1; sourceAuto.formDirty=false;
  $('sourceAutoPanel').hidden = !sourceAuto.enabled;
  $('sourceAutoOne').hidden = !sourceAuto.enabled || !isAdminUser();
  for (const o of $('sourceFilter').querySelectorAll('[data-auto]')) o.hidden = o.disabled = !sourceAuto.enabled;
  if (!sourceAuto.enabled) return;
  $('sourceAutoControls').hidden = !isAdminUser();
  $('sourceAutoPanel').open=store.get('sourceAutoOpen', false);
  const seq=sourceAuto.seq;
  if(isAdminUser()) {
    try {
      const [g,v]=await Promise.all([api('api/source-gpt'),api('api/source-vision')]);
      if(seq!==sourceAuto.seq)return;
      $('sourceVisionKey').value=''; $('sourceVisionSetup').open=!v.hasKey;
      showSourceGPTConfig(g);
    } catch(e) { $('sourceJobStatus').textContent=e.message; }
  }
  syncSourceEngineUI();
  await pollSourceAuto(true);
}
function renderSourceAuto() {
  const j=sourceAuto.job, busy=sourceState.busy;
  if(!j)return;
  const c=j.counts || {}, pending=c.pending||0, failed=c.failed||0;
  const ready=sourceEngineReady(j);
  $('sourceAutoStart').disabled=busy||j.running||!ready;
  $('sourceAutoOne').disabled=busy||j.running||!ready||!sourceState.row;
  $('sourceAutoStop').disabled=busy||!j.running; $('sourceAutoStop').hidden=!j.running;
  $('sourceAutoOne').textContent=j.running?uiText('图搜中…'):uiText('图搜这个素材');
  if(!$('sourcePasteImg').hidden) $('sourcePasteTip').textContent=j.running?uiText('正在用这张图搜…'):uiText('用这张图搜完了，候选在下面；再粘贴一张可以换图重搜');
  $('sourceAutoResume').disabled=busy||j.running||!pending||!ready;
  $('sourceAutoRetry').disabled=busy||j.running||!failed||!ready;
  $('sourceEngine').disabled=busy||j.running;
  $('sourceVisionSave').disabled=$('sourceVisionClear').disabled=busy||j.running;
  for (const id of ['sourceGPTSave','sourceGPTKey','sourceGPTModel','sourceGPTMode','sourceGPTBase','sourceGPTTool','sourceGPTProxy']) $(id).disabled=busy||j.running;
  $('sourceGPTClear').disabled=busy||j.running||!sourceAuto.gptHasKey;
  const complete=(c.candidates||0)+(c.empty||0)+failed+(c.skipped||0);
  const progress=j.engine==='gpt' ? `${j.running&&j.stage?uiText(' · 阶段：')+j.stage:''}${Number.isFinite(j.elapsedMs)?uiText(' · 用时 ')+(Math.max(0,j.elapsedMs)/1000).toFixed(1)+uiText(' 秒'):''}` : '';
  // 状态写在面板标题行上，折叠时也看得到
  $('sourceJobStatus').textContent = !ready && !j.running ? ($('sourceEngine').value==='gpt' ? uiText('请在 AI 搜源设置中填写 Base URL、模型名称和 API Key。') : uiText('请在设置中填写 Google 识图 API 密钥。')) :
    uiText`${SOURCE_ENGINE_NAME[j.engine||$('sourceEngine').value]||''} · ${j.running?uiText('搜索中'):uiText('已停止')} · 已处理 ${complete}/${j.total} · 有候选 ${c.candidates||0} · 无结果 ${c.empty||0} · 失败 ${failed} · 跳过 ${c.skipped||0}${j.current?uiText(' · 当前：')+j.current:''}${progress}${j.message?'。'+j.message:''}`;
}
async function pollSourceAuto(first=false) {
  clearTimeout(sourceAuto.timer);
  if($('sourceDialog').hidden)return;
  const seq=sourceAuto.seq;
  try {
    const j=await api('api/source-search');
    if(seq!==sourceAuto.seq||$('sourceDialog').hidden)return;
    sourceAuto.job=j;
    if(first && Object.hasOwn(SOURCE_ENGINE_NAME,j.engine) && j.total) { $('sourceEngine').value=j.engine; syncSourceEngineUI(); }
    renderSourceAuto();
    const c=j.counts||{}, done=(c.candidates||0)+(c.empty||0)+(c.failed||0)+(c.skipped||0);
    if(sourceAuto.completed>=0 && done!==sourceAuto.completed && !sourceState.busy && !sourceAuto.formDirty && !$('sourceReviewed').checked && !document.activeElement?.closest('#sourceDecision')) {
      await loadSources(sourceState.row?.item.id);
    }
    sourceAuto.completed=done;
  } catch(e) { if(seq===sourceAuto.seq)$('sourceJobStatus').textContent=uiText('无法读取自动搜索进度：')+e.message; }
  if(seq===sourceAuto.seq&&!$('sourceDialog').hidden) sourceAuto.timer=setTimeout(()=>pollSourceAuto(),3000);
}
async function sourceAutoAction(action, one=false) {
  if(action==='start' && !one) {
    const engine=$('sourceEngine').value, n=sourceState.total||0;
    const cost=engine==='gpt' ? uiText`AI 搜源每个最多两次模型请求，按 ${sourceAuto.gptProvider||uiText('服务商')} 实际用量计费。` : uiText('Google 识图 API 按次计费（每月前 1000 次免费，之后按 Google 价目）。');
    if(!confirm(uiText`批量搜索左边这个范围的 ${n} 个素材？\n没有封面的自动跳过，已经用这个引擎搜过、或已有候选的不重搜。\n${cost}\n可以随时停止，关掉窗口也会接着搜。`)) return;
  }
  if((action==='resume'||action==='retry') && $('sourceEngine').value!==sourceAuto.job?.engine) {
    $('sourceStatus').textContent=uiText('继续或重试将使用原任务的搜索引擎，请先切回 ')+(SOURCE_ENGINE_NAME[sourceAuto.job?.engine]||sourceAuto.job?.engine)+'。';return;
  }
  await sourceTask(async()=>{
    sourceAuto.job=await sourcePost('api/source-search',{action,engine:$('sourceEngine').value,
      id:one?sourceState.row?.item.id:'',dir:one?'':sourceState.dir,q:one?'':$('sourceQuery').value.trim()});
    $('sourceStatus').textContent=action==='stop'?uiText('正在暂停后台搜索。'):(one?'':uiText('后台任务已开始；可以关闭此窗口，稍后回来核对候选。'));
  });
  await pollSourceAuto();
}
// 用截图搜：粘贴 / 拖进来 / 选的图缩到 1280 宽，代替封面给当前素材搜一次（和「图搜这个素材」用同一个引擎）
async function sourceSearchImage(file) {
  if (!file || !file.type.startsWith('image/')) { $('sourceStatus').textContent = uiText('粘贴的不是图片'); return; }
  if (!sourceState.row) { $('sourceStatus').textContent = uiText('先在左边选中要搜的素材，再粘贴图片'); return; }
  if (!isAdminUser()) { $('sourceStatus').textContent = uiText('图搜需要管理员'); return; }
  if (!sourceEngineReady(sourceAuto.job || {})) { $('sourceStatus').textContent = uiText('先在上面「自动搜图」里设置好搜图引擎'); return; }
  if (sourceAuto.job?.running) { $('sourceStatus').textContent = uiText('正在搜别的，等这一轮结束再粘贴'); return; }
  let image;
  try { image = await pfShrink(file); } catch (e) { $('sourceStatus').textContent = e.message; return; }
  $('sourcePasteImg').src = image; $('sourcePasteImg').hidden = false;
  $('sourcePasteTip').innerHTML = uiText('正在用这张图搜…（再粘贴一张可以换图重搜）');
  await sourceTask(async () => {
    sourceAuto.job = await sourcePost('api/source-search', { action: 'start', engine: $('sourceEngine').value, id: sourceState.row.item.id, image });
    $('sourceStatus').textContent = uiText('正在用你粘贴的图搜「') + shownTitle(sourceState.row.item) + uiText('」，找到的候选会出现在下面。');
  });
  await pollSourceAuto();
}
function resetSourcePaste() {
  $('sourcePasteImg').hidden = true; $('sourcePasteImg').removeAttribute('src');
  $('sourcePasteTip').innerHTML = uiMarkup('<b>用截图搜</b>：截图后按 <kbd>Ctrl</kbd>+<kbd>V</kbd> 粘贴，或把图拖进来、点这里选图，马上用这张图搜当前素材（代替封面）');
}

function bindSourceAuto() {
  $('sourcePaste').hidden = !sourceAuto.enabled;
  $('sourcePasteFile').addEventListener('change', (e) => { if (e.target.files[0]) sourceSearchImage(e.target.files[0]); e.target.value = ''; });
  $('sourcePaste').addEventListener('keydown', (e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); $('sourcePasteFile').click(); } });
  $('sourcePaste').addEventListener('dragover', (e) => { e.preventDefault(); $('sourcePaste').classList.add('over'); });
  $('sourcePaste').addEventListener('dragleave', () => $('sourcePaste').classList.remove('over'));
  $('sourcePaste').addEventListener('drop', (e) => {
    e.preventDefault(); $('sourcePaste').classList.remove('over');
    const f = [...(e.dataTransfer?.files || [])].find((x) => x.type.startsWith('image/'));
    if (f) sourceSearchImage(f);
  });
  // 弹窗开着时在任何地方 Ctrl+V：剪贴板里是图就直接搜（输入框里粘贴文字不受影响）
  document.addEventListener('paste', (e) => {
    if ($('sourceDialog').hidden) return;
    const f = [...(e.clipboardData?.files || [])].find((x) => x.type.startsWith('image/'));
    if (!f) return;
    e.preventDefault();
    sourceSearchImage(f);
  });
  $('sourceAutoStart').addEventListener('click',()=>sourceAutoAction('start'));
  $('sourceAutoOne').addEventListener('click',()=>sourceAutoAction('start',true));
  $('sourceAutoStop').addEventListener('click',()=>sourceAutoAction('stop'));
  $('sourceAutoResume').addEventListener('click',()=>sourceAutoAction('resume'));
  $('sourceAutoRetry').addEventListener('click',()=>sourceAutoAction('retry'));
  $('sourceAutoPanel').addEventListener('toggle',()=>{ if(!$('sourceDialog').hidden) store.set('sourceAutoOpen',$('sourceAutoPanel').open,true); });
  $('sourceEngine').addEventListener('change',()=>{syncSourceEngineUI();renderSourceAuto();});
  const saveVision=(key)=>sourceTask(async()=>{
    await sourcePost('api/source-vision',{key});
    $('sourceVisionKey').value='';$('sourceVisionSetup').open=!key;
    $('sourceStatus').textContent=key?uiText('识图 API 密钥已保存，可以开始自动搜索。'):uiText('已清除识图 API 密钥。');
    sourceAuto.job=await api('api/source-search');
  });
  $('sourceVisionSave').addEventListener('click',()=>{const key=$('sourceVisionKey').value.trim(); if(!key){$('sourceStatus').textContent=uiText('请先粘贴 API 密钥。');return;} saveVision(key);});
  $('sourceVisionClear').addEventListener('click',()=>{ if(confirm(uiText('清除 Google 识图 API 密钥？'))) saveVision(''); });
  const saveGPT=(clear=false)=>sourceTask(async()=>{
    const body=clear?{clear:true}:{base:$('sourceGPTBase').value.trim(),model:$('sourceGPTModel').value.trim(),key:$('sourceGPTKey').value.trim(),mode:$('sourceGPTMode').value,tool:$('sourceGPTTool').value,proxy:$('sourceGPTProxy').checked};
    const g=await sourcePost('api/source-gpt',body);
    showSourceGPTConfig(g);
    $('sourceStatus').textContent=clear?uiText('已清除 AI 搜源的 API Key。'):g.ready?uiText('AI 搜源设置已保存，可以开始搜图。'):uiText('设置已保存，请填写 API Key。');
    sourceAuto.job=await api('api/source-search');
  });
  $('sourceGPTSave').addEventListener('click',()=>saveGPT());
  $('sourceGPTClear').addEventListener('click',()=>{if(confirm(uiText('清除 AI 搜源的 API Key？')))saveGPT(true);});
  $('sourceAddForm').addEventListener('input',()=>{sourceAuto.formDirty=true;});
  $('sourceItems').addEventListener('click',()=>{if(!sourceState.busy)sourceAuto.formDirty=false;});
  $('sourceAutoRefresh').addEventListener('click',()=>sourceTask(async()=>{sourceAuto.formDirty=false;await loadSources(sourceState.row?.item.id);}));
}
