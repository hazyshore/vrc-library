import {existsSync,mkdirSync,readFileSync,renameSync,writeFileSync} from 'node:fs';
import {dirname} from 'node:path';
import {boothReference,id,type Item} from './protocol.ts';
import type {Request} from './sharing.ts';
export interface Selection {conversation:string;userId:string;at:number;scope:string;items:{id:string;boothId?:string}[]}
/** Recent verified targets are scoped to both the requesting user and conversation. */
export class Selections {
 private entries:Selection[]=[];
 constructor(private file?:string,private scope=()=>''){if(file&&existsSync(file)){const raw=JSON.parse(readFileSync(file,'utf8'));if(!Array.isArray(raw)||raw.length>128)throw Error('素材会话上下文损坏。');this.entries=raw.filter(e=>e&&typeof e.scope==='string'&&typeof e.conversation==='string'&&typeof e.userId==='string'&&Number.isFinite(e.at)&&Array.isArray(e.items)&&e.items.length<=1).map(e=>({conversation:e.conversation,userId:e.userId,at:e.at,scope:e.scope,items:e.items.map((i:any)=>({id:id(i.id),...(boothReference(i.boothId)?{boothId:boothReference(i.boothId)!.id}:{})}))}));}}
 get(r:Pick<Request,'conversation'|'userId'>):Selection|undefined {const e=this.entries.find(e=>e.scope===this.scope()&&e.conversation===r.conversation&&e.userId===r.userId);return e&&Date.now()-e.at>=0&&Date.now()-e.at<600_000?structuredClone(e):undefined;}
 remember(r:Request,items:Pick<Item,'id'|'boothId'>[],total=items.length){
  const current=this.get(r),followup=r.libraryCommand&&!r.libraryCommand.itemId&&!r.libraryCommand.reference;
  if(followup&&(!current?.items.length||items.length!==1||items[0].id!==current.items[0].id))return;
  const selection:Selection={scope:this.scope(),conversation:r.conversation,userId:r.userId,at:Date.now(),items:total===1&&items.length===1?[{id:items[0].id,...(items[0].boothId?{boothId:items[0].boothId}:{})}]:[]};
  this.entries=this.entries.filter(e=>Date.now()-e.at<600_000&&(e.conversation!==r.conversation||e.userId!==r.userId)).concat(selection).slice(-128);
  if(this.file){mkdirSync(dirname(this.file),{recursive:true,mode:0o700});writeFileSync(this.file+'.tmp',JSON.stringify(this.entries),{mode:0o600});renameSync(this.file+'.tmp',this.file);}
 }
}
