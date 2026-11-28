import {test} from 'node:test';
import assert from 'node:assert/strict';
import {readFileSync,writeFileSync} from 'node:fs';
import {join} from 'node:path';
import {libraryCommand} from '@host/qq-economy/library-files.ts';
import {LibraryWorld} from '../src/world.ts';
import {Selections} from '../src/selections.ts';
import {QQ_BRIDGE,type Bridge,type Request} from '../src/sharing.ts';
import {ctx,INFO,ITEM,pageFixture} from './fixtures.ts';

function fixture(){
 const c=ctx(),r:Request={messageId:'1',conversation:'private:900000001',userId:'900000001',deliveredAt:Date.now()};let posts=0,total=1;
 let uploads=0;
 const b:Bridge={request:mid=>mid===r.messageId?r:null,bindLibraryItem:(mid,itemId,mode)=>{if(mid!==r.messageId||r.libraryCommand?.mode!==mode||r.libraryCommand.itemId&&r.libraryCommand.itemId!==itemId)return false;r.libraryCommand={...r.libraryCommand,itemId};return true;},sendLibraryFile:async()=>{uploads++;return {status:'sent',detail:'fixture upload acknowledged'};}};
 const w=new LibraryWorld(c,async(u,m)=>{if(u.pathname.endsWith('/info'))return INFO;if(u.pathname.endsWith('/search'))return {...pageFixture(),total,items:total?[{...ITEM,match:'source'}]:[]};if(m==='POST'){posts++;if(u.pathname.endsWith('/shares'))return {status:'ready',id:'share_'+posts,fileName:'fixture.zip',sizeBytes:100,sha256:'a'.repeat(64),expiresAt:new Date(Date.now()+110000).toISOString(),deliveryUrl:'https://nas.test/coopanion-download/fixture'};return {status:'ready',id:'spell_'+posts,itemId:ITEM.id,spell:'星光·猫耳·奶茶·流星',expiresAt:new Date(Date.now()+600000).toISOString(),unlockSeconds:604800,multiUse:true,visibilityRequired:true};}return ITEM;});
 const request=(text:string)=>{r.messageId=String(Number(r.messageId)+1);r.libraryCommand=libraryCommand([{type:'text',data:{text}}]);r.deliveredAt=Date.now();};
 const invoke=(name:string,args:Record<string,unknown>={})=>(w.tools().find(t=>t.name===name)!.handler as any)({message_id:r.messageId,...args},{signal:new AbortController().signal});
 return {c,r,b,w,request,invoke,posts:()=>posts,uploads:()=>uploads,setTotal:(n:number)=>{total=n;w.client.clear();}};
}
test('after a spell, ordinary requests switch to file using the same verified material without another lookup or duplicate upload',async()=>{
 const g=globalThis as any,old=g[QQ_BRIDGE],f=fixture();g[QQ_BRIDGE]=f.b;
 try{await f.invoke('vrclibrary_detail',{id:ITEM.id});f.request('很好 生成魔法咒语');assert.equal(JSON.parse(await f.invoke('vrclibrary_send',{mode:'spell'})).status,'ready');
  f.request('直接发我文件');assert.equal(JSON.parse(await f.invoke('vrclibrary_send',{mode:'file'})).status,'sent');assert.equal(f.uploads(),1);await f.invoke('vrclibrary_send',{mode:'file'});assert.equal(f.uploads(),1);
  f.request('能把刚才那个文件发给我吗？');assert.equal(JSON.parse(await f.invoke('vrclibrary_send',{mode:'file'})).status,'sent');assert.equal(f.uploads(),2);
  f.request('不要直接发我文件');assert.equal((await f.invoke('vrclibrary_send',{mode:'file'})).failed,true);assert.equal(f.posts(),3);
 }finally{if(old===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=old;}
});
test('a verified QQ lookup supports contextual natural spell requests, persists the target and accepts the BOOTH alias',async()=>{
 const g=globalThis as any,old=g[QQ_BRIDGE],f=fixture();g[QQ_BRIDGE]=f.b;
 try{await f.invoke('vrclibrary_search',{query:'1234567'});assert.equal(f.w.selections.get(f.r)?.items[0].id,ITEM.id);
  f.request('很好 生成魔法咒语');let result=JSON.parse(await f.invoke('vrclibrary_send',{mode:'spell'}));assert.equal(result.status,'ready');assert.equal(result.itemId,ITEM.id);assert.equal(f.posts(),1);await f.invoke('vrclibrary_send',{mode:'spell'});assert.equal(f.posts(),1);
  f.request('再次 生成魔法咒语');result=JSON.parse(await f.invoke('vrclibrary_send',{id:'1234567',mode:'spell'}));assert.equal(result.status,'ready');assert.equal(f.posts(),2);
  const file=join(f.c.dataDir,'vrc-library','selections-v1.json'),scope=JSON.parse(readFileSync(file,'utf8'))[0].scope,saved=new Selections(file,()=>scope);assert.equal(saved.get(f.r)?.items[0].boothId,'1234567');assert.equal(new Selections(file,()=>'other-library').get(f.r),undefined);assert.doesNotMatch(readFileSync(file,'utf8'),/星光|Token|sourceUrl|description|fixture-secret-token/);
 }finally{if(old===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=old;}
});
test('explicit BOOTH requests resolve from source evidence without prior context and reject substituted or ambiguous targets',async()=>{
 const g=globalThis as any,old=g[QQ_BRIDGE],f=fixture();g[QQ_BRIDGE]=f.b;
 try{f.request('生成 BOOTH 1234567 的魔法咒语');assert.equal((await f.invoke('vrclibrary_send',{id:'wrong_asset',mode:'spell'})).failed,true);assert.equal(f.posts(),0);
  assert.equal(JSON.parse(await f.invoke('vrclibrary_send',{mode:'spell'})).itemId,ITEM.id);assert.equal(f.posts(),1);assert.equal(f.w.selections.get(f.r)?.items[0].boothId,'1234567');
  f.request('生成1234567的魔法咒语');f.setTotal(2);assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);assert.equal(f.posts(),1);
  f.setTotal(0);assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);assert.equal(f.posts(),1);
 }finally{if(old===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=old;}
});
test('context cannot cross users or conversations, be replaced during a followup, or bypass query/share permission',async()=>{
 const g=globalThis as any,old=g[QQ_BRIDGE],f=fixture();g[QQ_BRIDGE]=f.b;
 try{await f.invoke('vrclibrary_detail',{id:ITEM.id});f.request('生成魔法咒语');f.r.userId='5000';f.c.cfg.shareUsers+=',5000';assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);
  f.r.userId='900000001';f.r.conversation='group:10001';assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);f.r.conversation='private:900000001';
  f.w.selections.remember(f.r,[{id:'unrelated'}]);assert.equal(f.w.selections.get(f.r)?.items[0].id,ITEM.id);assert.equal((await f.invoke('vrclibrary_send',{id:'unrelated',mode:'spell'})).failed,true);
  f.c.cfg.shareConversations='';assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);assert.equal(f.posts(),0);
 }finally{if(old===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=old;}
});
test('expired or multiple-result context and question-only messages never authorize generation',async()=>{
 const g=globalThis as any,old=g[QQ_BRIDGE],f=fixture();g[QQ_BRIDGE]=f.b;
 try{await f.invoke('vrclibrary_detail',{id:ITEM.id});const file=join(f.c.dataDir,'vrc-library','selections-v1.json'),raw=JSON.parse(readFileSync(file,'utf8'));raw[0].at=Date.now()-600001;writeFileSync(file,JSON.stringify(raw));assert.equal(new Selections(file).get(f.r),undefined);
  f.w.selections.remember(f.r,[ITEM],2);f.request('再次生成魔法咒语');assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);
  f.request('生成魔法咒语吗');await f.invoke('vrclibrary_detail',{id:ITEM.id});assert.equal((await f.invoke('vrclibrary_send',{mode:'spell'})).failed,true);assert.equal(f.posts(),0);
 }finally{if(old===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=old;}
});
