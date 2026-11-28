import {test} from 'node:test';
import assert from 'node:assert/strict';
import {join} from 'node:path';
import {readFileSync} from 'node:fs';
import {FreebieDownloads} from '../src/freebie-downloads.ts';
import {LibraryClient} from '../src/client.ts';
import {Journal,Sharing,type Bridge,type Request} from '../src/sharing.ts';
import {Selections} from '../src/selections.ts';
import {libraryCommand} from '@host/qq-economy/library-files.ts';
import {ctx,INFO} from './fixtures.ts';
const preview=()=>({boothId:'8843242',title:'蝙蝠耳环',downloadAccountReady:true,downloadTargetReady:true,variations:[{name:'免费版',price:0,currency:'JPY',free:true,soldOut:false,files:[{id:'8001',name:'bat.zip'}]},{name:'支援版',price:100,currency:'JPY',free:false,soldOut:false,files:[]}]});
function fixture(){const c=ctx(),r:Request={messageId:'1',conversation:'private:900000001',userId:'900000001',deliveredAt:Date.now(),text:'蝙蝠耳环'};let posts=0,uploads=0,polls=0,status='ready',mismatch=false,p=preview(),onPoll=()=>{};
 const b:Bridge={request:()=>r,bindLibraryItem:(mid,item,mode)=>{if(r.messageId!==mid||r.libraryCommand?.mode!==mode)return false;r.libraryCommand={...r.libraryCommand,itemId:item};return true;},sendLibraryFile:async()=>{uploads++;return {status:'sent',detail:'fixture ACK'};}};
 const client=new LibraryClient(c.cfg,()=>c.secret('VRC_LIBRARY_API_TOKEN'),async(u,method,_token,body)=>{if(u.pathname.endsWith('/info'))return {...INFO,capabilities:[...INFO.capabilities,'freebiePreview','freebieDownload']};if(u.pathname.endsWith('/freebies/8843242'))return p;
  if(u.pathname.endsWith('/freebies/downloads')){posts++;assert.deepEqual((body as any).fileIds,['8001']);return {jobId:'job_001',boothId:'8843242',fileIds:['8001'],status:'queued'};}
  if(u.pathname.endsWith('/freebies/downloads/job_001')){polls++;onPoll();return {jobId:'job_001',boothId:mismatch?'9999999':'8843242',fileIds:['8001'],status,itemId:'asset_001'};}
  if(u.pathname.endsWith('/shares'))return {status:'ready',id:'share_001',fileName:'bat.zip',sizeBytes:1,sha256:'a'.repeat(64),expiresAt:new Date(Date.now()+110000).toISOString(),deliveryUrl:'https://nas.test/coopanion-download/fixture'};
  throw Error('Unexpected route '+u.pathname);
 });
 const selections=new Selections(),sharing=new Sharing(c.cfg,client,new Journal(join(c.dataDir,'audit.json')),()=>b,selections),file=join(c.dataDir,'freebies.json');
 const make=(scope='service-a')=>new FreebieDownloads(c.cfg,client,file,()=>scope,()=>b,selections,sharing,async()=>{});const f=make();
 const command=(t:string)=>{r.messageId=String(Number(r.messageId)+1);r.text=t;r.libraryCommand=libraryCommand([{type:'text',data:{text:t}}]);};
 return {c,r,f,file,make,command,focus:async()=>f.rememberPreview(r,await f.preview('8843242')),posts:()=>posts,uploads:()=>uploads,polls:()=>polls,setStatus:(s:string)=>{status=s;},setMismatch:()=>{mismatch=true;},setPreview:(v:ReturnType<typeof preview>)=>{p=v;},onPoll:(fn:()=>void)=>{onPoll=fn;}};
}
test('direct download requests use local intent detection, not quoted questions or purchase instructions',()=>{
 for(const text of ['去booth下载文件发给我','帮我从素材库下载这个免费鸡蛋然后发给我','下载8843242发给我','把刚才那个下载后发我'])assert.equal(libraryCommand([{type:'text',data:{text}}])?.download,true,text);
 for(const text of ['不要下载文件发给我','他说下载文件发给我','下载文件吗','付费购买8843242发给我'])assert.equal(libraryCommand([{type:'text',data:{text}}])?.download,undefined,text);
});
test('focused external offer downloads its free file, polls uncached status and sends once using existing permissions',async()=>{
 const x=fixture();await x.focus();x.command('去booth下载文件发给我');const out=await x.f.start(x.r.messageId,undefined,undefined,0);assert.equal((out as any).delivery.status,'sent');assert.equal(x.posts(),1);assert.equal(x.uploads(),1);
 await x.f.start(x.r.messageId,undefined,undefined,0);assert.equal(x.posts(),1);assert.equal(x.uploads(),1);assert.equal(x.polls(),2);assert.doesNotMatch(readFileSync(x.file,'utf8'),/fixture-secret|Cookie|deliveryUrl/);
});
test('ambiguous candidates, substituted product, paid/changed files and account failures never queue',async()=>{
 const x=fixture();x.f.remember(x.r,[{id:'8843242',title:'耳环'},{id:'1234567',title:'其他'}]);x.command('去booth下载文件发给我');await assert.rejects(()=>x.f.start(x.r.messageId,undefined,undefined,0),/唯一/);
 x.r.libraryCommand=undefined;await x.focus();x.command('去booth下载文件发给我');await assert.rejects(()=>x.f.start(x.r.messageId,'1234567',undefined,0),/不同/);
 x.setPreview({...preview(),downloadAccountReady:false});await assert.rejects(()=>x.f.start(x.r.messageId,undefined,undefined,0),/素材库绑定账号/);
 const p=preview();p.variations[0].price=100;x.setPreview(p);await assert.rejects(()=>x.f.start(x.r.messageId,undefined,undefined,0),/免费文件/);assert.equal(x.posts(),0);
});
test('job ownership, revoked permissions, expiry, changed service and mismatched receipts cannot send',async()=>{
 const x=fixture();await x.focus();x.command('去booth下载文件发给我');x.setStatus('downloading');await x.f.start(x.r.messageId,undefined,undefined,0);assert.equal(x.uploads(),0);
 x.r.userId='9999';await assert.rejects(()=>x.f.status(x.r.messageId,'job_001',0),/没有这个/);x.r.userId='900000001';
 await assert.rejects(()=>x.make('other-service').status(x.r.messageId,'job_001',0),/没有这个/);
 x.setStatus('ready');x.c.cfg.shareUsers='';await assert.rejects(()=>x.f.status(x.r.messageId,'job_001',0),/发送权限/);assert.equal(x.uploads(),0);x.c.cfg.shareUsers='900000001';
 x.setMismatch();await assert.rejects(()=>x.f.status(x.r.messageId,'job_001',0),/不一致/);assert.equal(x.uploads(),0);
});
test('a new status-only turn reports readiness without sending; restored task records do not create another download',async()=>{
 const x=fixture();await x.focus();x.command('去booth下载文件发给我');x.setStatus('queued');await x.f.start(x.r.messageId,undefined,undefined,0);x.command('下载好了吗');x.setStatus('ready');const out=await x.make().status(x.r.messageId,'job_001',0);assert.equal((out as any).downloaded,true);assert.equal((out as any).sent,false);assert.equal(x.posts(),1);assert.equal(x.uploads(),0);
});
test('named selection from multiple free offers is resolved locally, and another read cannot replace the target during a download',async()=>{
 const x=fixture();x.f.remember(x.r,[{id:'8843242',title:'蝙蝠耳环'},{id:'1234567',title:'其他素材'}]);x.command('下载蝙蝠耳环发给我');x.f.remember(x.r,[{id:'1234567',title:'其他素材'}],'1234567');assert.equal((await x.f.start(x.r.messageId,undefined,undefined,0) as any).delivery.status,'sent');assert.equal(x.posts(),1);
});
test('expired current request and recipient changes while polling cannot upload',async()=>{
 const x=fixture();await x.focus();x.command('去booth下载文件发给我');x.r.deliveredAt=0;await assert.rejects(()=>x.f.start(x.r.messageId,undefined,undefined,0),/当前 QQ/);assert.equal(x.posts(),0);x.r.deliveredAt=Date.now();x.onPoll(()=>{x.r.userId='another-user';});await assert.rejects(()=>x.f.start(x.r.messageId,undefined,undefined,0),/请求已变化/);assert.equal(x.uploads(),0);
});
test('multiple free files require a user selection, and download-only requests do not upload',async()=>{
 const x=fixture();await x.focus();const p=preview();p.variations[0].files.push({id:'8002',name:'other.zip'});x.setPreview(p);x.command('下载8843242发给我');assert.equal((await x.f.start(x.r.messageId,undefined,'8002',0) as any).status,'needs_selection');assert.equal(x.posts(),0);
 x.setPreview(preview());x.command('下载8843242');assert.equal((await x.f.start(x.r.messageId,undefined,undefined,0) as any).sent,false);assert.equal(x.posts(),1);assert.equal(x.uploads(),0);
});
