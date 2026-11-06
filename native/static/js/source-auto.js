'use strict';

// 自动搜图（浏览器组件 + Google Lens / Bing）。0.65.0 曾隐藏入口，0.65.1 用户决定继续用、持续改进，重新打开。
// enabled 改成 false 就隐藏入口、不再轮询（代码和接口不受影响）。
const sourceAuto = {enabled:true, job:null, timer:null, seq:0, completed:-1, formDirty:false};
function sourceAttemptLabel(s) {
  return ({pending:'等待搜索',running:'正在搜图',candidates:'已自动找到候选',empty:'已搜索，未找到支持的商店商品',failed:'自动搜索失败',skipped:'已跳过'})[s] || s;
}
const SOURCE_ENGINE_NAME = { gpt: 'GPT 搜源', vision: 'Google 识图 API', lens: 'Google Lens', bing: 'Bing' };
// showSourceGPTConfig：GPT 搜源设置里显示当前服务商（Base URL、联网工具、代理）
function showSourceGPTConfig(g) {
  sourceAuto.gptProvider = g.provider || 'HeyRoute';
  $('sourceGPTBase').value = g.baseURL || '';
  $('sourceGPTPreset').value = [...$('sourceGPTPreset').options].some((o) => o.value && o.value === g.baseURL) ? g.baseURL : '';
  $('sourceGPTTool').value = g.tool || 'auto';
  $('sourceGPTProxy').checked = !!g.proxy;
  $('sourceGPTProvider').textContent = `（${sourceAuto.gptProvider}）`;
}
function closeSourceAuto() { clearTimeout(sourceAuto.timer); sourceAuto.seq++; }
// 选的引擎能不能用：识图 API 要有密钥，Lens / Bing 要连好浏览器组件
function sourceEngineReady(j) {
  const engine = $('sourceEngine').value;
  return engine === 'gpt' ? Boolean(j.gptKey) : engine === 'vision' ? Boolean(j.visionKey) : Boolean(j.configured);
}
// 识图 API 和浏览器组件各有各的设置，只显示当前引擎的；验证窗口只对浏览器组件有用
function syncSourceEngineUI() {
  const vision = $('sourceEngine').value === 'vision', gpt = $('sourceEngine').value === 'gpt', admin = isAdminUser();
  $('sourceGPTSetup').hidden = !admin || !gpt;
  $('sourceVisionSetup').hidden = !admin || !vision;
  $('sourceWorkerSetup').hidden = !admin || vision || gpt;
  $('sourceVerifyOpen').hidden = vision || gpt;
  // 批量：只有官方接口（识图 API、GPT 搜源）能批量；继续 / 重试跟着批量一起出现
  for (const id of ['sourceAutoStart', 'sourceAutoResume', 'sourceAutoRetry']) $(id).hidden = !admin || !(vision || gpt);
}
async function openSourceAuto() {
  closeSourceAuto(); sourceAuto.completed=-1; sourceAuto.formDirty=false;
  $('sourceAutoPanel').hidden = !sourceAuto.enabled;
  $('sourceAutoOne').hidden = !sourceAuto.enabled || !isAdminUser();
  for (const o of $('sourceFilter').querySelectorAll('[data-auto]')) o.hidden = o.disabled = !sourceAuto.enabled;
  if (!sourceAuto.enabled) return;
  $('sourceAutoControls').hidden = !isAdminUser(); $('sourceWorkerSetup').hidden = !isAdminUser();
  $('sourceAutoPanel').open=store.get('sourceAutoOpen', false);
  const seq=sourceAuto.seq;
  if(isAdminUser()) {
    try {
      const c=await api('api/source-worker');
      if(seq!==sourceAuto.seq)return;
      $('sourceWorkerURL').value=c.url || 'http://127.0.0.1:18892'; $('sourceWorkerToken').value='';
      $('sourceWorkerSetup').open=!c.hasToken;
      const v=await api('api/source-vision');
      if(seq!==sourceAuto.seq)return;
      $('sourceVisionKey').value=''; $('sourceVisionSetup').open=!v.hasKey;
      const g=await api('api/source-gpt');
      if(seq!==sourceAuto.seq)return;
      $('sourceGPTKey').value=''; $('sourceGPTMode').value=g.mode || 'standard'; $('sourceGPTModel').value=g.model || 'gpt-6.1-sol'; $('sourceGPTSetup').open=!g.hasKey;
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
  $('sourceAutoOne').textContent=j.running?'图搜中…':'图搜这个素材';
  if(!$('sourcePasteImg').hidden) $('sourcePasteTip').textContent=j.running?'正在用这张图搜…':'用这张图搜完了，候选在下面；再粘贴一张可以换图重搜';
  $('sourceAutoResume').disabled=busy||j.running||!pending;
  $('sourceAutoRetry').disabled=busy||j.running||!failed;
  $('sourceEngine').disabled=busy||j.running;
  $('sourceWorkerSave').disabled=busy||j.running;
  $('sourceVisionSave').disabled=$('sourceVisionClear').disabled=busy||j.running;
  for (const id of ['sourceGPTSave','sourceGPTClear','sourceGPTKey','sourceGPTModel','sourceGPTMode','sourceGPTBase','sourceGPTPreset','sourceGPTTool','sourceGPTProxy']) $(id).disabled=busy||j.running;
  const complete=(c.candidates||0)+(c.empty||0)+failed+(c.skipped||0);
  const progress=j.engine==='gpt' ? `${j.running&&j.stage?' · 阶段：'+j.stage:''}${Number.isFinite(j.elapsedMs)?' · 用时 '+(Math.max(0,j.elapsedMs)/1000).toFixed(1)+' 秒':''}` : '';
  // 状态写在面板标题行上，折叠时也看得到
  $('sourceJobStatus').textContent = !ready && !j.running ? ($('sourceEngine').value==='gpt' ? '还没有填 GPT 搜源的 API Key，展开 GPT 搜源设置填写。' : $('sourceEngine').value==='vision' ? '还没有填 Google 识图 API 密钥，展开填写。' : '尚未连接浏览器组件，展开填写。') :
    `${SOURCE_ENGINE_NAME[j.engine||$('sourceEngine').value]||''} · ${j.running?'搜索中':'已停止'} · 已处理 ${complete}/${j.total} · 有候选 ${c.candidates||0} · 无结果 ${c.empty||0} · 失败 ${failed} · 跳过 ${c.skipped||0}${j.current?' · 当前：'+j.current:''}${progress}${j.message?'。'+j.message:''}`;
}
async function pollSourceAuto(first=false) {
  clearTimeout(sourceAuto.timer);
  if($('sourceDialog').hidden)return;
  const seq=sourceAuto.seq;
  try {
    const j=await api('api/source-search');
    if(seq!==sourceAuto.seq||$('sourceDialog').hidden)return;
    sourceAuto.job=j;
    if(first && j.engine && j.total) { $('sourceEngine').value=j.engine; syncSourceEngineUI(); }
    renderSourceAuto();
    const c=j.counts||{}, done=(c.candidates||0)+(c.empty||0)+(c.failed||0)+(c.skipped||0);
    if(sourceAuto.completed>=0 && done!==sourceAuto.completed && !sourceState.busy && !sourceAuto.formDirty && !$('sourceReviewed').checked && !document.activeElement?.closest('#sourceDecision')) {
      await loadSources(sourceState.row?.item.id);
    }
    sourceAuto.completed=done;
  } catch(e) { if(seq===sourceAuto.seq)$('sourceJobStatus').textContent='无法读取自动搜索进度：'+e.message; }
  if(seq===sourceAuto.seq&&!$('sourceDialog').hidden) sourceAuto.timer=setTimeout(()=>pollSourceAuto(),3000);
}
async function sourceAutoAction(action, one=false) {
  if(action==='start' && !one) {
    const engine=$('sourceEngine').value, n=sourceState.total||0;
    const cost=engine==='gpt' ? `GPT 搜源每个最多两次模型请求，按 ${sourceAuto.gptProvider||'服务商'} 实际用量计费。` : 'Google 识图 API 按次计费（每月前 1000 次免费，之后按 Google 价目）。';
    if(!confirm(`批量搜索左边这个范围的 ${n} 个素材？\n没有封面的自动跳过，已经用这个引擎搜过、或已有候选的不重搜。\n${cost}\n可以随时停止，关掉窗口也会接着搜。`)) return;
  }
  if((action==='resume'||action==='retry') && $('sourceEngine').value!==sourceAuto.job?.engine) {
    $('sourceStatus').textContent='继续或重试将使用原任务的搜索引擎，请先切回 '+(SOURCE_ENGINE_NAME[sourceAuto.job?.engine]||sourceAuto.job?.engine)+'。';return;
  }
  await sourceTask(async()=>{
    sourceAuto.job=await sourcePost('api/source-search',{action,engine:$('sourceEngine').value,
      id:one?sourceState.row?.item.id:'',dir:one?'':sourceState.dir,q:one?'':$('sourceQuery').value.trim()});
    $('sourceStatus').textContent=action==='stop'?'正在暂停后台搜索。':(one?'':'后台任务已开始；可以关闭此窗口，稍后回来核对候选。');
  });
  await pollSourceAuto();
}
// 用截图搜：粘贴 / 拖进来 / 选的图缩到 1280 宽，代替封面给当前素材搜一次（和「图搜这个素材」用同一个引擎）
async function sourceSearchImage(file) {
  if (!file || !file.type.startsWith('image/')) { $('sourceStatus').textContent = '粘贴的不是图片'; return; }
  if (!sourceState.row) { $('sourceStatus').textContent = '先在左边选中要搜的素材，再粘贴图片'; return; }
  if (!isAdminUser()) { $('sourceStatus').textContent = '图搜需要管理员'; return; }
  if (!sourceEngineReady(sourceAuto.job || {})) { $('sourceStatus').textContent = '先在上面「自动搜图」里设置好搜图引擎'; return; }
  if (sourceAuto.job?.running) { $('sourceStatus').textContent = '正在搜别的，等这一轮结束再粘贴'; return; }
  let image;
  try { image = await pfShrink(file); } catch (e) { $('sourceStatus').textContent = e.message; return; }
  $('sourcePasteImg').src = image; $('sourcePasteImg').hidden = false;
  $('sourcePasteTip').innerHTML = '正在用这张图搜…（再粘贴一张可以换图重搜）';
  await sourceTask(async () => {
    sourceAuto.job = await sourcePost('api/source-search', { action: 'start', engine: $('sourceEngine').value, id: sourceState.row.item.id, image });
    $('sourceStatus').textContent = '正在用你粘贴的图搜「' + shownTitle(sourceState.row.item) + '」，找到的候选会出现在下面。';
  });
  await pollSourceAuto();
}
function resetSourcePaste() {
  $('sourcePasteImg').hidden = true; $('sourcePasteImg').removeAttribute('src');
  $('sourcePasteTip').innerHTML = '<b>用截图搜</b>：截图后按 <kbd>Ctrl</kbd>+<kbd>V</kbd> 粘贴，或把图拖进来、点这里选图，马上用这张图搜当前素材（代替封面）';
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
    $('sourceStatus').textContent=key?'识图 API 密钥已保存，可以开始自动搜索。':'已清除识图 API 密钥。';
    sourceAuto.job=await api('api/source-search');
  });
  $('sourceVisionSave').addEventListener('click',()=>{const key=$('sourceVisionKey').value.trim(); if(!key){$('sourceStatus').textContent='请先粘贴 API 密钥。';return;} saveVision(key);});
  $('sourceVisionClear').addEventListener('click',()=>{ if(confirm('清除 Google 识图 API 密钥？')) saveVision(''); });
  const saveGPT=(clear=false)=>sourceTask(async()=>{
    const body={model:$('sourceGPTModel').value.trim(),mode:$('sourceGPTMode').value,clear,tool:$('sourceGPTTool').value,proxy:$('sourceGPTProxy').checked};
    if(!clear && $('sourceGPTBase').value.trim()) body.base=$('sourceGPTBase').value.trim();
    if(!clear && $('sourceGPTKey').value.trim()) body.key=$('sourceGPTKey').value.trim();
    const g=await sourcePost('api/source-gpt',body);
    $('sourceGPTKey').value=''; $('sourceGPTMode').value=g.mode || 'standard'; $('sourceGPTModel').value=g.model; $('sourceGPTSetup').open=!g.hasKey;
    showSourceGPTConfig(g);
    $('sourceStatus').textContent=clear?`已清除 ${g.provider} 的密钥。`:g.hasKey?`GPT 搜源设置已保存（${g.provider}，联网工具 ${g.toolUsed}）。请选择一个素材检查效果。`:`设置已保存，请填写 ${g.provider} 的 API Key。`;
    sourceAuto.job=await api('api/source-search');
  });
  $('sourceGPTSave').addEventListener('click',()=>saveGPT());
  $('sourceGPTClear').addEventListener('click',()=>{if(confirm(`清除 ${sourceAuto.gptProvider||'GPT 搜源'} 的 API Key？`))saveGPT(true);});
  // 预设服务商：选了就填进 Base URL；「自定义…」让你自己填；Base URL 改了预设跟着变
  $('sourceGPTPreset').addEventListener('change',()=>{ const v=$('sourceGPTPreset').value; if(v) $('sourceGPTBase').value=v; else { $('sourceGPTBase').value=''; $('sourceGPTBase').focus(); } });
  $('sourceGPTBase').addEventListener('input',()=>{ const v=$('sourceGPTBase').value.trim().replace(/\/+$/,''); $('sourceGPTPreset').value=[...$('sourceGPTPreset').options].some(o=>o.value&&o.value===v)?v:''; });
  $('sourceAddForm').addEventListener('input',()=>{sourceAuto.formDirty=true;});
  $('sourceItems').addEventListener('click',()=>{if(!sourceState.busy)sourceAuto.formDirty=false;});
  $('sourceAutoRefresh').addEventListener('click',()=>sourceTask(async()=>{sourceAuto.formDirty=false;await loadSources(sourceState.row?.item.id);}));
  $('sourceWorkerSave').addEventListener('click',()=>sourceTask(async()=>{
    await sourcePost('api/source-worker',{url:$('sourceWorkerURL').value.trim(),token:$('sourceWorkerToken').value});
    $('sourceWorkerToken').value='';$('sourceWorkerSetup').open=false;
    $('sourceStatus').textContent='组件已连接，可以开始自动搜索。';
    sourceAuto.job=await api('api/source-search');
  }));
}
