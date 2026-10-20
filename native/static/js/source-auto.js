'use strict';

// 自动搜图（浏览器组件 + Google Lens / Bing）：准确率不如手动、几个素材就触发 Google 验证，用户决定不用了（0.65.0）。
// 入口藏起来、不再轮询；代码和接口保留，把 enabled 改成 true 就恢复（前端测试里临时打开）。
const sourceAuto = {enabled:false, job:null, timer:null, seq:0, completed:-1, formDirty:false};
function sourceAttemptLabel(s) {
  return ({pending:'等待搜索',running:'正在搜图',candidates:'已自动找到候选',empty:'已搜索，未找到支持的商店商品',failed:'自动搜索失败',skipped:'已跳过'})[s] || s;
}
function closeSourceAuto() { clearTimeout(sourceAuto.timer); sourceAuto.seq++; }
async function openSourceAuto() {
  closeSourceAuto(); sourceAuto.completed=-1; sourceAuto.formDirty=false;
  $('sourceAutoPanel').hidden = !sourceAuto.enabled;
  for (const o of $('sourceFilter').querySelectorAll('[data-auto]')) o.hidden = o.disabled = !sourceAuto.enabled;
  if (!sourceAuto.enabled) return;
  $('sourceAutoControls').hidden = !isAdminUser(); $('sourceConsentLabel').hidden = !isAdminUser(); $('sourceWorkerSetup').hidden = !isAdminUser();
  $('sourceAutoConsent').checked=false;
  const seq=sourceAuto.seq;
  if(isAdminUser()) {
    try {
      const c=await api('api/source-worker');
      if(seq!==sourceAuto.seq)return;
      $('sourceWorkerURL').value=c.url || 'http://127.0.0.1:18892'; $('sourceWorkerToken').value='';
      $('sourceWorkerSetup').open=!c.hasToken;
    } catch(e) { $('sourceJobStatus').textContent=e.message; }
  }
  await pollSourceAuto(true);
}
function renderSourceAuto() {
  const j=sourceAuto.job, busy=sourceState.busy;
  if(!j)return;
  const c=j.counts || {}, pending=c.pending||0, failed=c.failed||0;
  $('sourceAutoStart').disabled=busy||j.running||!j.configured;
  $('sourceAutoOne').disabled=busy||j.running||!j.configured||!sourceState.row;
  $('sourceAutoStop').disabled=busy||!j.running;
  $('sourceAutoResume').disabled=busy||j.running||!pending;
  $('sourceAutoRetry').disabled=busy||j.running||!failed;
  $('sourceEngine').disabled=busy||j.running;
  $('sourceWorkerSave').disabled=busy||j.running;
  const complete=(c.candidates||0)+(c.empty||0)+failed+(c.skipped||0);
  $('sourceJobStatus').textContent = !j.configured ? '尚未连接浏览器组件。连接后即可自动搜索，无需逐项上传。' :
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
    if(first && j.engine && j.total) $('sourceEngine').value=j.engine;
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
  if(action!=='stop' && !$('sourceAutoConsent').checked) {
    $('sourceStatus').textContent='请先勾选允许把封面缩略图发送到所选搜索引擎。';return;
  }
  if((action==='resume'||action==='retry') && $('sourceEngine').value!==sourceAuto.job?.engine) {
    $('sourceStatus').textContent='继续或重试将使用原任务的搜索引擎，请先切回 '+(sourceAuto.job?.engine==='lens'?'Google Lens':'Bing')+'。';return;
  }
  await sourceTask(async()=>{
    sourceAuto.job=await sourcePost('api/source-search',{action,engine:$('sourceEngine').value,consent:$('sourceAutoConsent').checked,
      id:one?sourceState.row?.item.id:'',dir:one?'':sourceState.dir,q:one?'':$('sourceQuery').value.trim()});
    $('sourceStatus').textContent=action==='stop'?'正在暂停后台搜索。':'后台任务已开始；可以关闭此窗口，稍后回来核对候选。';
  });
  await pollSourceAuto();
}
function bindSourceAuto() {
  $('sourceAutoStart').addEventListener('click',()=>sourceAutoAction('start'));
  $('sourceAutoOne').addEventListener('click',()=>sourceAutoAction('start',true));
  $('sourceAutoStop').addEventListener('click',()=>sourceAutoAction('stop'));
  $('sourceAutoResume').addEventListener('click',()=>sourceAutoAction('resume'));
  $('sourceAutoRetry').addEventListener('click',()=>sourceAutoAction('retry'));
  $('sourceEngine').addEventListener('change',()=>{$('sourceAutoConsent').checked=false;});
  $('sourceAddForm').addEventListener('input',()=>{sourceAuto.formDirty=true;});
  $('sourceItems').addEventListener('click',()=>{if(!sourceState.busy)sourceAuto.formDirty=false;});
  $('sourceAutoRefresh').addEventListener('click',()=>sourceTask(async()=>{sourceAuto.formDirty=false;await loadSources(sourceState.row?.item.id);}));
  $('sourceWorkerSave').addEventListener('click',()=>sourceTask(async()=>{
    await sourcePost('api/source-worker',{url:$('sourceWorkerURL').value.trim(),token:$('sourceWorkerToken').value});
    $('sourceWorkerToken').value='';$('sourceWorkerSetup').open=false;
    $('sourceStatus').textContent='组件已连接。选择引擎并勾选封面发送选项，即可开始自动搜索。';
    sourceAuto.job=await api('api/source-search');
  }));
}
