import {test} from 'node:test';
import assert from 'node:assert/strict';
// @ts-expect-error Shared jsdom runtime has no colocated declarations for this direct path.
import {JSDOM} from '@host/jsdom';
import type {WebUiPanelContext} from 'cortico/web/shared/client-panel.ts';
import {Permissions} from '../src/permissions.ts';
import {configGroup} from '../src/config.ts';
import webui from '../src/webui.ts';
import {LibraryWorld} from '../src/world.ts';
import {QQ_BRIDGE} from '../src/sharing.ts';
import {ctx} from './fixtures.ts';
function setup(){const c=ctx({queryConversations:'group:10001,private:900000001,group:99999',shareConversations:'group:10001',maxFileMiB:1024,shareUsers:'900000001'}),patches:unknown[]=[];let watched=['group:10001','private:900000001','private:22222'];const p=new Permissions(c.cfg,patch=>{patches.push(patch);c.persist(patch);},()=>({connected:true,conversations:watched}));return {c,p,patches,removeRoster:()=>{watched=[];}};}
test('permission view preserves all existing selections and derives known group/private choices without expanding permissions',()=>{
 const x=setup(),state=x.p.state();assert.equal(state.rows.length,4);assert.equal(x.patches.length,0);assert.equal(state.rows.find(r=>r.conversation==='group:99999')!.watched,false);assert.equal(state.rows.find(r=>r.conversation==='private:22222')!.query,false);assert.equal(state.rows.find(r=>r.conversation==='group:10001')!.label,'群聊 10001');
 const fields=configGroup().schema.properties;assert.equal(fields['worlds.vrclibrary.queryConversations'],undefined);assert.equal(fields['worlds.vrclibrary.shareConversations'],undefined);
 x.p.save(state.revision,[{conversation:'private:22222',query:true,send:true}]);assert.equal(x.patches.length,1);assert.match(x.c.cfg.shareConversations,/private:22222/);assert.match(x.c.cfg.queryConversations,/group:99999/);assert.equal(x.c.cfg.maxFileMiB,1024);assert.equal(x.c.cfg.shareUsers,'900000001');assert.equal(x.c.cfg.fileEnabled,true);
});
test('permission writes reject stale state, unknown recipients, duplicate rows and grants outside the QQ roster; stale saved grants can be removed',()=>{
 const x=setup(),revision=x.p.state().revision;
 for(const changes of [[{conversation:'private:54321',query:true,send:true}],[{conversation:'group:99999',query:true,send:true}],[{conversation:'group:10001',query:false,send:true}],[{conversation:'private:22222',query:'true',send:false}],[{conversation:'group:10001',query:false,send:false},{conversation:'group:10001',query:true,send:false}]])assert.throws(()=>x.p.save(revision,changes));assert.equal(x.patches.length,0);
 x.p.save(revision,[{conversation:'group:99999',query:false,send:false}]);assert.doesNotMatch(x.c.cfg.queryConversations,/99999/);assert.throws(()=>x.p.save(revision,[]),/名单已变化/);
 const current=x.p.state().revision;x.removeRoster();assert.throws(()=>x.p.save(current,[{conversation:'private:22222',query:true,send:true}]),/名单已变化/);
});
test('native operator invoke persists only selected permission changes through the World context',async()=>{
 const c=ctx(),globals=globalThis as Record<symbol,unknown>;globals[QQ_BRIDGE]={status:()=>({connected:true,conversations:['group:10001','private:900000001'],groupNames:{'10001':'模型交流群'}}),request:()=>null};
 try{const w=new LibraryWorld(c),invoke=w.webUi().invoke!,before=JSON.stringify(c.cfg);const state=await invoke('permissions','state',[]) as ReturnType<Permissions['state']>;assert.equal(JSON.stringify(c.cfg),before);assert.equal(state.rows[0].label,'模型交流群（10001）');await invoke('permissions','save',[{revision:state.revision,changes:[{conversation:'group:10001',query:false,send:false}]}]);assert.equal(c.cfg.shareUsers,'900000001');assert.equal(c.cfg.fileEnabled,true);assert.doesNotMatch(c.cfg.queryConversations,/group:10001/);}finally{delete globals[QQ_BRIDGE];}
});
test('checkbox permission UI couples query/receive, filters without losing drafts, saves once and keeps stale writes from overwriting current settings',async()=>{
 const dom=new JSDOM('<main></main>'),previous={document:globalThis.document,AbortController:globalThis.AbortController};Object.assign(globalThis,{document:dom.window.document,AbortController:dom.window.AbortController});const ac=new dom.window.AbortController(),x=setup(),root=dom.window.document.querySelector('main')!;
 const wait=async(check:()=>boolean)=>{for(let n=0;n<200;n++){if(check())return;await new Promise(r=>setTimeout(r,5));}throw Error('UI timed out');};
 try{await webui.panels.permissions.mount({root,signal:ac.signal,invoke:async(method:string,args:any[])=>method==='state'?x.p.state():x.p.save(args[0].revision,args[0].changes)} as unknown as WebUiPanelContext);
  const input=(label:string)=>root.querySelector(`input[aria-label="${label}"]`) as HTMLInputElement,save=[...root.querySelectorAll('button')].find(b=>b.textContent==='保存权限')!;
  assert.equal(save.disabled,true);input('私聊 22222 可接收素材').click();assert.equal(input('私聊 22222 可查询').checked,true);input('私聊 22222 可查询').click();assert.equal(input('私聊 22222 可接收素材').checked,false);assert.equal(save.disabled,true);
  input('私聊 22222 可接收素材').click();const filter=input('搜索群名、群号或 QQ 号');filter.value='10001';filter.dispatchEvent(new dom.window.Event('input'));assert.equal(input('私聊 22222 可查询'),null);filter.value='';filter.dispatchEvent(new dom.window.Event('input'));assert.equal(input('私聊 22222 可接收素材').checked,true);
  save.click();await wait(()=>root.textContent!.includes('权限已保存'));assert.equal(x.patches.length,1);assert.equal(save.disabled,true);assert.match(x.c.cfg.shareConversations,/private:22222/);
  input('群聊 10001 可查询').click();x.c.cfg.queryConversations+=',private:44444';save.click();await wait(()=>root.textContent!.includes('名单已变化'));assert.match(x.c.cfg.queryConversations,/private:44444/);assert.match(x.c.cfg.queryConversations,/group:10001/);assert.equal(x.patches.length,1);
 }finally{ac.abort();Object.assign(globalThis,previous);dom.window.close();}
});
