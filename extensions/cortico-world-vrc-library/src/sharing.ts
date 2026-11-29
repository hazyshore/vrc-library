import {createHash} from 'node:crypto';
import {existsSync,mkdirSync,readFileSync,renameSync,writeFileSync} from 'node:fs';
import {dirname} from 'node:path';
import type {LibraryConfig} from './config.ts';
import {list} from './config.ts';
import {LibraryClient,base} from './client.ts';
import {boothReference,id,instant,num,page,row,text} from './protocol.ts';
import {Selections} from './selections.ts';
export const QQ_BRIDGE=Symbol.for('coopanion.qq.enhance.v1');
export interface Request {messageId:string;conversation:string;userId:string;deliveredAt:number;text?:string;libraryCommand?:{itemId?:string;reference?:string;mode:'spell'|'file';download?:boolean;downloadQuery?:string}}
export interface Bridge {onLibraryIntent?(check:(r:Request)=>boolean):()=>void;status?():{connected:boolean;conversations:string[];groupNames?:Record<string,string>};request(id:string):Request|null;bindLibraryItem?(messageId:string,itemId:string,mode:'spell'|'file'):boolean;notifyLibraryInbox?(account:string,group:string,message:string):Promise<boolean>;sendLibraryFile?(id:string,file:{operationId:string;itemId:string;url:string;name:string;expiresAt:string}):Promise<{status:'sent'|'blocked'|'failed'|'unknown';detail:string}>}
export const bridge=()=>(globalThis as Record<symbol,unknown>)[QQ_BRIDGE] as Bridge|undefined;
export interface Audit {operationId:string;itemId:string;conversation:string;userId:string;mode:'link'|'spell'|'file';at:string;status:string;shareId?:string;spellId?:string;detail:string}
export class Journal {
  private entries:Audit[];
  constructor(private file:string){this.entries=existsSync(file)?JSON.parse(readFileSync(file,'utf8')):[];if(!Array.isArray(this.entries)||this.entries.length>500||this.entries.some(e=>!/^[a-f0-9]{64}$/.test(e.operationId)))throw Error('分享记录损坏，请管理员检查。');}
  all(){return structuredClone(this.entries);}
  get(key:string){return this.entries.find(e=>e.operationId===key);}
  put(entry:Audit){const next=this.entries.filter(e=>e.operationId!==entry.operationId).concat(entry).slice(-500);mkdirSync(dirname(this.file),{recursive:true,mode:0o700});const tmp=this.file+'.tmp';writeFileSync(tmp,JSON.stringify(next,null,2),{mode:0o600});renameSync(tmp,this.file);this.entries=next;}
}
export function canReceiveMaterial(cfg:LibraryConfig, request:Request):boolean {
  if (!cfg.sharingEnabled || !list(cfg.shareConversations).includes(request.conversation)) return false;
  return /^group:[1-9]\d{4,15}$/.test(request.conversation) || list(cfg.shareUsers).includes(request.userId);
}
export function authorize(cfg:LibraryConfig,b:Bridge|undefined,messageId:unknown,sharing=false){
  const mid=text(messageId,80,true).replace(/^#/,'');const r=b?.request(mid);
  if(!r||Date.now()-r.deliveredAt>600_000||!list(cfg.queryConversations).includes(r.conversation))throw Error('当前 QQ 请求未投递、已结束或不在素材库查询名单。');
  if(sharing&&!canReceiveMaterial(cfg,r))throw Error('此会话或用户未获素材发送权限。');
  return {...r,...(r.libraryCommand?{libraryCommand:{...r.libraryCommand}}:{})};
}
function downloadUrl(raw:unknown,expected:URL,allowHttp:boolean):string{
  const u=new URL(text(raw,2048,true));
  if(u.origin!==expected.origin||!u.pathname.startsWith(expected.pathname+'coopanion-download/')||u.username||u.password||u.hash||u.protocol!=='https:'&&!(u.protocol==='http:'&&allowHttp))throw Error('素材库返回的下载入口不在配置允许范围。');
  return u.href;
}
export class Sharing {
  constructor(private cfg:LibraryConfig,private client:LibraryClient,readonly journal:Journal,private getBridge=bridge,private selections=new Selections()){}
  private async resolve(r:Request,value:unknown,mode:'spell'|'file',signal?:AbortSignal):Promise<string>{
    const supplied=value===undefined?'':text(value,2048,true),command=r.libraryCommand;if(command?.mode!==mode)throw Error('当前消息没有明确请求生成咒语或发送素材文件。可直接说“生成魔法咒语”或“发这个素材文件”。');
    let target:string,boothId:string|undefined;
    if(command.itemId){target=id(command.itemId);boothId=boothReference(command.reference)?.id||this.selections.get(r)?.items.find(i=>i.id===target)?.boothId;}
    else if(command.reference){const ref=boothReference(command.reference);if(ref){const result=page(await this.client.query('search',{query:ref.url,limit:'2'},signal),2,ref.url);if(result.total!==1||result.lookup?.status!=='exact_match'||result.lookup.exactMatchItemIdsOnPage.length!==1)throw Error('这个商品号没有唯一确认的素材，请先明确具体哪一份。');target=result.lookup.exactMatchItemIdsOnPage[0];boothId=ref.id;}else target=id(command.reference);}
    else {const selection=this.selections.get(r);if(selection?.items.length!==1)throw Error('当前会话没有最近确认的唯一素材，请发商品号、链接或先查询具体素材。');target=selection.items[0].id;boothId=selection.items[0].boothId;}
    if(supplied&&supplied!==target&&(!boothId||boothReference(supplied)?.id!==boothId))throw Error('工具选择的素材与当前消息或最近确认的素材不一致，未执行。');
    const current=authorize(this.cfg,this.getBridge(),r.messageId,true);if(current.userId!==r.userId||current.conversation!==r.conversation||current.libraryCommand?.mode!==mode||current.libraryCommand.reference!==command.reference||signal?.aborted)throw Error('当前发送请求已变化。');
    if(current.libraryCommand.itemId!==target&&!this.getBridge()?.bindLibraryItem?.(r.messageId,target,mode))throw Error('QQ 适配器尚未完成当前素材绑定，请更新配套 QQ 扩展。');
    if(boothId)this.selections.remember(r,[{id:target,boothId}]);
    return target;
  }
  async send(messageId:unknown,itemId:unknown,mode:unknown,signal?:AbortSignal){
    if(mode!=='file'&&mode!=='spell')throw Error('仅支持 QQ 文件或魔法咒语；已移除下载链接方式。');
    let b=this.getBridge(),r=authorize(this.cfg,b,messageId,true);const mid=r.messageId;
    const item=await this.resolve(r,itemId,mode,signal);
    if(mode==='file'&&(!this.cfg.fileEnabled||!b?.sendLibraryFile))throw Error('QQ 文件发送未开启或缺少配套 QQ economy.7。');
    if(mode==='spell'&&!this.cfg.spellEnabled)throw Error('QQ 魔法咒语功能未开启。');
    const ttl=120,maxBytes=num(this.cfg.maxFileMiB,1,1024)*1024*1024;
    const operationId=createHash('sha256').update(JSON.stringify([base(this.cfg).href,r.conversation,r.userId,mid,item,mode])).digest('hex');
    const previous=this.journal.get(operationId);if(previous)return {operationId,status:previous.status,shareId:previous.shareId,detail:'此消息已处理过。请核实原结果；不会重复创建分享或上传文件。',sent:previous.status==='sent'};
    await this.client.need(mode==='spell'?'spell':'share',signal);
    b=this.getBridge();const latest=authorize(this.cfg,b,mid,true);
    if(latest.userId!==r.userId||latest.conversation!==r.conversation)throw Error('当前发送请求已变化。');
    r=latest;
    if(r.libraryCommand?.itemId!==item||r.libraryCommand.mode!==mode||signal?.aborted||mode==='file'&&(!this.cfg.fileEnabled||!b?.sendLibraryFile)||mode==='spell'&&!this.cfg.spellEnabled)throw Error('请求或权限已变化，未提供素材。');
    if(this.journal.get(operationId))return {operationId,status:'unknown',sent:false,detail:'相同消息已开始处理，不会重复发送。'};
    const entry:Audit={operationId,itemId:item,conversation:r.conversation,userId:r.userId,mode,at:new Date().toISOString(),status:'unknown',detail:'请求已经开始；结果不明时禁止自动重试。'};
    // A durable claim precedes every external side effect. Server uses the same idempotency key.
    this.journal.put(entry);
    try{
      if(mode==='spell'){
        const raw=row(await this.client.request('spells',{},'POST',{itemId:item,idempotencyKey:operationId,audience:{channel:'qq',conversation:r.conversation,userId:r.userId,messageId:mid}},signal));
        if(raw.status!=='ready'||id(raw.itemId)!==item||raw.unlockSeconds!==604800||raw.multiUse!==true||raw.visibilityRequired!==true)throw Error('素材库未确认咒语授权规则，未返回咒语。');
        const spell=text(raw.spell,80,true),expiresAt=instant(raw.expiresAt),remain=Date.parse(expiresAt)-Date.now();
        if(!/^[\p{Script=Han}]{2}(?:·[\p{Script=Han}]{2}){3}$/u.test(spell)||remain<1000||remain>604800000+1000)throw Error('素材库咒语或有效期无效。');
        const current=authorize(this.cfg,this.getBridge(),mid,true);
        if(!this.cfg.spellEnabled||current.userId!==r.userId||current.conversation!==r.conversation||current.libraryCommand?.itemId!==item||current.libraryCommand.mode!=='spell'||signal?.aborted)throw Error('请求或咒语权限已变化，未返回咒语。');
        entry.spellId=id(raw.id);entry.status='ready';entry.detail='咒语已生成，尚未发送 QQ；访客须登录素材库并兑换，获得单个素材 7 天下载权限。';this.journal.put(entry);
        const rememberedBooth=boothReference(r.libraryCommand?.reference)?.id||this.selections.get(r)?.items.find(i=>i.id===item)?.boothId;this.selections.remember(r,[{id:item,...(rememberedBooth?{boothId:rememberedBooth}:{})}]);
        return {status:'ready',sent:false,itemId:item,spell,expiresAt,unlockSeconds:604800,multiUse:true,visibilityRequired:true,to:r.conversation,instruction:'Send this spell only to this exact to conversation using qq_draft and qq_confirm once. The visitor must log in to the library and redeem it. It grants seven days of download permission only for a visible item; multiple people may redeem it. No file or QQ message has been sent. Never expose internal file tickets or API tokens.'};
      }
      const raw=row(await this.client.request('shares',{},'POST',{itemId:item,mode,expiresInSeconds:ttl,maxBytes,idempotencyKey:operationId,audience:{channel:'qq',conversation:r.conversation,userId:r.userId,messageId:mid}},signal));
      if(raw.status!=='ready')throw Error('素材库未确认分享已就绪；请查看分享管理，不要反复调用。');
      entry.shareId=id(raw.id);const expiresAt=instant(raw.expiresAt),remain=Date.parse(expiresAt)-Date.now();
      if(remain<1000||remain>ttl*1000+1000||num(raw.sizeBytes)>maxBytes)throw Error('分享有效期或大小不符合本次限制。');
      const fileName=text(raw.fileName,180,true);if(/[\\/\x00-\x1f\x7f]/.test(fileName)||! /^[a-f0-9]{64}$/.test(text(raw.sha256,64,true)))throw Error('素材库文件名或校验值无效。');
      const url=downloadUrl(raw.deliveryUrl,base(this.cfg),this.cfg.allowHttp);
      const current=authorize(this.cfg,this.getBridge(),mid,true);if(current.userId!==r.userId||current.conversation!==r.conversation||current.libraryCommand?.itemId!==item||current.libraryCommand?.mode!==mode||signal?.aborted)throw Error('接收会话或请求已失效，分享未发送。');
      if(!this.cfg.fileEnabled||num(raw.sizeBytes)>num(this.cfg.maxFileMiB,1,1024)*1024*1024)throw Error('QQ 文件发送开关或大小限制已变化。');
      const result=await this.getBridge()!.sendLibraryFile!(mid,{operationId,itemId:item,url,name:fileName,expiresAt});
      if(!['sent','failed','blocked','unknown'].includes(result.status))throw Error('QQ 文件发送回执格式无效。');
      entry.status=result.status;entry.detail=result.detail;this.journal.put(entry);
      return {status:result.status,sent:result.status==='sent',shareId:entry.shareId,to:r.conversation,detail:result.detail};
    }catch(error){entry.detail='分享或上传未确认完成；请在网页与 QQ 核实，不会自动重试。';this.journal.put(entry);throw error;}
  }
  async revoke(value:unknown,signal?:AbortSignal){const shareId=id(value);await this.client.need('share',signal);const o=row(await this.client.request('shares/'+shareId,{},'DELETE',undefined,signal));if(o.status!=='revoked')throw Error('素材库尚未确认撤销。');for(const e of this.journal.all().filter(e=>e.shareId===shareId))this.journal.put({...e,status:'revoked',detail:'素材库确认下载票据已撤销；已下载或已上传到 QQ 的文件不会被收回。'});return {status:'revoked',id:shareId};}
}
