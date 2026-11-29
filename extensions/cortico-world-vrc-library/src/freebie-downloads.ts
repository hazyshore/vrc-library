import {createHash} from 'node:crypto';
import {existsSync,mkdirSync,readFileSync,renameSync,writeFileSync} from 'node:fs';
import {dirname} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {LibraryClient} from './client.ts';
import {authorize,type Bridge,type Request,type Sharing} from './sharing.ts';
import {boothReference,id,num,row,short,text} from './protocol.ts';
import type {LibraryConfig} from './config.ts';
import type {Selections} from './selections.ts';

type Candidate={id:string;title:string};
type Context={scope:string;conversation:string;userId:string;at:number;items:Candidate[];focus?:string;fileId?:string};
type Job={key:string;scope:string;conversation:string;userId:string;messageId:string;boothId:string;fileIds:string[];at:number;jobId?:string;status:string;deliver:boolean};
export class FreebieDownloads {
 private contexts:Context[]=[];private jobs:Job[]=[];
 constructor(private cfg:LibraryConfig,private client:LibraryClient,private file:string,private scope:()=>string,private getBridge:()=>Bridge|undefined,private selections:Selections,private shares:Sharing,private pause=(ms:number,signal?:AbortSignal)=>delay(ms,undefined,{signal})){
  if(existsSync(file)){const d=JSON.parse(readFileSync(file,'utf8'));if(!Array.isArray(d.contexts)||d.contexts.length>64||!Array.isArray(d.jobs)||d.jobs.length>100)throw Error('免费商品任务记录损坏。');this.contexts=d.contexts;this.jobs=d.jobs;}
 }
 private save(){mkdirSync(dirname(this.file),{recursive:true,mode:0o700});writeFileSync(this.file+'.tmp',JSON.stringify({contexts:this.contexts,jobs:this.jobs}),{mode:0o600});renameSync(this.file+'.tmp',this.file);}
 private same(a:{scope:string;conversation:string;userId:string},r:Request){return a.scope===this.scope()&&a.conversation===r.conversation&&a.userId===r.userId;}
 private context(r:Request){return this.contexts.find(c=>this.same(c,r)&&Date.now()-c.at>=0&&Date.now()-c.at<600000);}
 remember(r:Request,items:Candidate[],focus?:string,fileId?:string){
  if(r.libraryCommand?.download)return; // A tool read during a write request cannot substitute its target.
  const unique=[...new Map(items.map(i=>[i.id,{id:boothReference(i.id)!.id,title:short(i.title,160)}])).values()].slice(0,10);
  this.contexts=this.contexts.filter(c=>Date.now()-c.at<600000&&!this.same(c,r)).concat({scope:this.scope(),conversation:r.conversation,userId:r.userId,at:Date.now(),items:unique,...(focus?{focus,fileId}:{})}).slice(-64);this.save();
 }
 private resolve(r:Request,supplied?:unknown){
  const explicit=boothReference(r.libraryCommand?.reference||r.text?.match(/https:\/\/(?:[a-z0-9-]+\.)?booth\.pm\/(?:[a-z]{2}\/)?items\/\d{4,9}|\d{4,9}/i)?.[0]);
  const c=this.context(r),normalize=(s:string)=>s.toLowerCase().replace(/[^\p{L}\p{N}]/gu,''),query=normalize(r.libraryCommand?.downloadQuery||''),matches=query.length>=2?c?.items.filter(i=>normalize(i.title).includes(query)||query.includes(normalize(i.title))):undefined;
  const target=explicit?.id||(query?(matches?.length===1?matches[0].id:undefined):c?.focus||(c?.items.length===1?c.items[0].id:undefined));
  if(!target)throw Error('还没有确认唯一的免费商品，请先选中刚才列表中的商品或提供商品号。');
  if(supplied!==undefined&&boothReference(supplied)?.id!==target)throw Error('工具选择的商品与当前请求或最近确认的免费商品不同，未执行。');
  return target;
 }
 async preview(value:unknown,signal?:AbortSignal){
  const boothId=boothReference(value)?.id;if(!boothId)throw Error('请提供有效的 BOOTH 商品号。');
  await this.client.need('freebiePreview',signal);const raw=row(await this.client.request('freebies/'+boothId,{},'GET',undefined,signal));
  if(String(raw.boothId)!==boothId||!Array.isArray(raw.variations)||raw.variations.length>40)throw Error('免费商品预览格式或来源不一致。');
  const variations=raw.variations.map(v=>{const a=row(v);if(!Array.isArray(a.files)||a.files.length>20)throw Error('免费商品文件列表无效。');return {name:short(a.name,160),price:num(a.price),currency:text(a.currency,8,true),free:a.free===true,soldOut:a.soldOut===true,files:a.files.map(f=>{const b=row(f);return {id:id(b.id),name:text(b.name,180,true),sizeLabel:short(b.sizeLabel,40)};})};});
  return {boothId,title:short(raw.title,160),shop:short(raw.shop,100),productUrl:'https://booth.pm/ja/items/'+boothId,freeStatus:short(raw.freeStatus,16),description:short(raw.description,1200),downloadAccountReady:raw.downloadAccountReady===true,downloadTargetReady:raw.downloadTargetReady===true,downloadCategory:short(raw.downloadCategory,160),variations};
 }
 rememberPreview(r:Request,p:Awaited<ReturnType<FreebieDownloads['preview']>>){
  const files=p.variations.filter(v=>v.free&&v.price===0&&v.currency==='JPY'&&!v.soldOut).flatMap(v=>v.files),chosen=files.length===1?files[0]:files.find(f=>r.text?.includes(f.name)||r.text?.includes(f.id));
  this.remember(r,[{id:p.boothId,title:p.title}],p.boothId,chosen?.id);
 }
 private active(mid:unknown){const r=authorize(this.cfg,this.getBridge(),mid,true);if(!this.cfg.fileEnabled)throw Error('QQ 文件功能未开启，未下载或发送素材。');return r;}
 async start(mid:unknown,value:unknown,fileId:unknown,waitSeconds:unknown=30,signal?:AbortSignal){
  let r=this.active(mid);if(!r.libraryCommand?.download||r.libraryCommand.mode!=='file')throw Error('当前消息没有明确要求下载免费商品，未创建任务。');
  const boothId=this.resolve(r,value),p=await this.preview(boothId,signal);
  if(!p.downloadAccountReady)throw Error('素材库绑定账号尚未连接 BOOTH 或登录失效，请在素材库的“BOOTH 已购与免费鸡蛋”中检查。不是 Coopanion 浏览器登录状态。');
  if(!p.downloadTargetReady)throw Error('素材库未配置可用下载位置，请在素材库设置下载目录。');
  const files=p.variations.filter(v=>v.free&&v.price===0&&v.currency==='JPY'&&!v.soldOut).flatMap(v=>v.files);
  if(!files.length)throw Error('当前商品没有可下载的免费文件，未创建任务。');
  const chosenId=fileId===undefined?this.context(r)?.fileId:id(fileId),chosen=files.length===1?files[0]:files.find(f=>f.id===chosenId&&(r.text?.includes(f.id)||r.text?.includes(f.name)||this.context(r)?.fileId===f.id));
  if(!chosen) return {status:'needs_selection',boothId,files,instruction:'Ask which free file/version the user wants; do not pick the first one automatically.'};
  if(fileId!==undefined&&id(fileId)!==chosen.id)throw Error('所选文件与已确认的免费文件不一致。');
  await this.client.need('freebieDownload',signal);const current=this.active(mid);if(current.userId!==r.userId||current.conversation!==r.conversation||current.messageId!==r.messageId||this.resolve(current,value)!==boothId||!current.libraryCommand?.download||signal?.aborted)throw Error('下载请求或权限已变化。');r=current;
  const key=createHash('sha256').update(JSON.stringify([this.scope(),r.conversation,r.userId,r.messageId,boothId,chosen.id])).digest('hex');
  let j=this.jobs.find(j=>j.key===key);
  if(!j){j={key,scope:this.scope(),conversation:r.conversation,userId:r.userId,messageId:r.messageId,boothId,fileIds:[chosen.id],at:Date.now(),status:'unknown',deliver:/发|传|给我/.test(r.text||'')};this.jobs=this.jobs.concat(j).slice(-100);this.save();
   const raw=await this.client.request('freebies/downloads',{},'POST',{boothId,fileIds:j.fileIds,idempotencyKey:key,audience:{channel:'qq',conversation:r.conversation,userId:r.userId,messageId:r.messageId}},signal);
   const state=this.validate(raw,j);j.jobId=state.jobId;j.status=state.status;this.save();
  }
  if(!j.jobId)return {status:'unknown',operationId:key,instruction:'The creation result is unknown; check the library task list. Do not automatically submit a second download.'};
  return this.status(mid,j.jobId,waitSeconds,signal);
 }
 private validate(raw:unknown,j:Job){const a=row(raw),jobId=id(a.jobId);if(j.jobId&&jobId!==j.jobId||String(a.boothId)!==j.boothId||!Array.isArray(a.fileIds)||JSON.stringify([...a.fileIds].sort())!==JSON.stringify([...j.fileIds].sort())||!['queued','downloading','indexing','ready','failed'].includes(String(a.status)))throw Error('素材库任务回执与已确认商品或文件不一致。');
  return {jobId,boothId:j.boothId,status:String(a.status),...(a.status==='ready'?{itemId:id(a.itemId)}:{}),...(a.code?{code:short(a.code,60)}:{})};}
 async status(mid:unknown,value:unknown,waitSeconds:unknown=30,signal?:AbortSignal){
  const r=authorize(this.cfg,this.getBridge(),mid),jobId=id(value),j=this.jobs.find(j=>j.jobId===jobId&&this.same(j,r));if(!j)throw Error('此用户和会话没有这个下载任务。');
  await this.client.need('freebieDownload',signal);const until=Date.now()+num(waitSeconds,0,45)*1000;
  let result:ReturnType<FreebieDownloads['validate']>;
  do{authorize(this.cfg,this.getBridge(),mid);result=this.validate(await this.client.request('freebies/downloads/'+jobId,{},'GET',undefined,signal),j);j.status=result.status;this.save();
   if(['ready','failed'].includes(result.status)||Date.now()>=until)break;await this.pause(Math.min(2000,until-Date.now()),signal);
  }while(!signal?.aborted);
  const current=authorize(this.cfg,this.getBridge(),mid);if(current.userId!==r.userId||current.conversation!==r.conversation||signal?.aborted)throw Error('当前请求已变化，未发送。');
  if(result!.status==='ready'){
   if(j.deliver&&current.messageId===j.messageId&&current.libraryCommand?.download||current.libraryCommand?.mode==='file'&&!current.libraryCommand.download&&this.resolve(current)===j.boothId){
    this.active(mid);if(!this.getBridge()?.bindLibraryItem?.(current.messageId,result!.itemId!,'file'))throw Error('无法绑定已入库素材，请确认配套 QQ 已更新。');
    this.selections.remember(current,[{id:result!.itemId!,boothId:j.boothId}]);
    const delivery=await this.shares.send(mid,result!.itemId,'file',signal);return {...result!,downloaded:true,delivery,instruction:'Only delivery.status=sent confirms QQ upload. Do not send a duplicate file, create a spell or claim success on an uncertain receipt.'};
   }
   return {...result!,downloaded:true,sent:false,instruction:'Download and indexing finished. No QQ file was sent. A current explicit file request is required to send.'};
  }
  return {...result!,sent:false,instruction:result!.status==='failed'?'The NAS download failed; report the code accurately, do not retry automatically or switch to a paid version.':'The NAS download is still running. You may use vrclibrary_freebie_status with this jobId and the current message_id; each call waits locally without model progress chatter. Never claim the file is already sent.'};
 }
}
