'use strict';

// 自动搜图（浏览器组件 + Google Lens / Bing）。0.65.0 曾隐藏入口，0.65.1 用户决定继续用、持续改进，重新打开。
// enabled 改成 false 就隐藏入口、不再轮询（代码和接口不受影响）。
const sourceAuto = {enabled:true, job:null, timer:null, seq:0, completed:-1, formDirty:false};
function sourceAttemptLabel(s) {
  return ({pending:'等待搜索',running:'正在搜图',candidates:'已自动找到候选',empty:'已搜索，未找到支持的商店商品',failed:'自动搜索失败',skipped:'已跳过'})[s] || s;
}
const SOURCE_ENGINE_NAME = { vision: 'Google 识图 API', lens: 'Google Lens', bing: 'Bing' };
function closeSourceAuto() { clearTimeout(sourceAuto.timer); sourceAuto.seq++; }
// 选的引擎能不能用：识图 API 要有密钥，Lens / Bing 要连好浏览器组件
function sourceEngineReady(j) {
  return $('sourceEngine').value === 'vision' ? Boolean(j.visionKey) : Boolean(j.configured);
}
// 识图 API 和浏览器组件各有各的设置，只显示当前引擎的；验证窗口只对浏览器组件有用
function syncSourceEngineUI() {
  const vision = $('sourceEngine').value === 'vision', admin = isAdminUser();
  $('sourceVisionSetup').hidden = !admin || !vision;
  $('sourceWorkerSetup').hidden = !admin || vision;
  $('sourceVerifyOpen').hidden = vision;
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
  $('sourceAutoResume').disabled=busy||j.running||!pending;
  $('sourceAutoRetry').disabled=busy||j.running||!failed;
  $('sourceEngine').disabled=busy||j.running;
  $('sourceWorkerSave').disabled=busy||j.running;
  $('sourceVisionSave').disabled=$('sourceVisionClear').disabled=busy||j.running;
  const complete=(c.candidates||0)+(c.empty||0)+failed+(c.skipped||0);
  $('sourceAutoBrief').textContent = !ready && !j.running ? '未设置，展开填写' :
    `${SOURCE_ENGINE_NAME[j.engine||$('sourceEngine').value]||''} · ${j.running?'搜索中':'已停止'} ${complete}/${j.total} · 有候选 ${c.candidates||0}${failed?' · 失败 '+failed:''}${j.current?' · 当前：'+j.current:''}`;
  $('sourceJobStatus').textContent = !ready && !j.running ? ($('sourceEngine').value==='vision' ? '还没有填 Google 识图 API 密钥。填好后即可自动搜索。' : '尚未连接浏览器组件。连接后即可自动搜索，无需逐项上传。') :
    `${j.running?'搜索中':'已停止'} · 已处理 ${complete}/${j.total} · 有候选 ${c.candidates||0} · 无结果 ${c.empty||0} · 失败 ${failed} · 跳过 ${c.skipped||0}${j.current?' · 当前：'+j.current:''}${j.message?'。'+j.message:''}`;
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
  if((action==='resume'||action==='retry') && $('sourceEngine').value!==sourceAuto.job?.engine) {
    $('sourceStatus').textContent='继续或重试将使用原任务的搜索引擎，请先切回 '+(SOURCE_ENGINE_NAME[sourceAuto.job?.engine]||sourceAuto.job?.engine)+'。';return;
  }
  await sourceTask(async()=>{
    sourceAuto.job=await sourcePost('api/source-search',{action,engine:$('sourceEngine').value,
      id:one?sourceState.row?.item.id:'',dir:one?'':sourceState.dir,q:one?'':$('sourceQuery').value.trim()});
    $('sourceStatus').textContent=action==='stop'?'正在暂停后台搜索。':(one?'正在图搜这个素材，找到的候选会出现在右边。':'后台任务已开始；可以关闭此窗口，稍后回来核对候选。');
  });
  await pollSourceAuto();
}
function bindSourceAuto() {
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
