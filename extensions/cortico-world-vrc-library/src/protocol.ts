/** Wire contract: native/static/docs/bot-api.md in the VRC library repository. Never pass raw server JSON into model context. */
export type Row=Record<string,unknown>;
export const PREFIX='api/coopanion/v1/';
export function row(v:unknown):Row{if(!v||typeof v!=='object'||Array.isArray(v))throw Error('素材库响应格式不兼容。');return v as Row;}
export function text(v:unknown,max=200,required=false):string {
  if(v===undefined&&!required)return '';if(typeof v!=='string'||v.length>max||required&&!v.trim())throw Error('参数或响应文本无效。');return v.trim();
}
export function short(v:unknown,max=200):string{return typeof v==='string'?v.replace(/[\u0000-\u0008\u000b-\u001f\u007f]/g,'').slice(0,max):'';}
export function num(v:unknown,min=0,max=Number.MAX_SAFE_INTEGER):number{if(typeof v!=='number'||!Number.isSafeInteger(v)||v<min||v>max)throw Error('参数或响应数值无效。');return v;}
export function id(v:unknown):string{const s=text(v,128,true);if(!/^[a-zA-Z0-9_-]+$/.test(s))throw Error('素材或分享编号无效。');return s;}
export function strings(v:unknown,max=12):string[]{return Array.isArray(v)?v.slice(0,max).map(x=>short(x,80)).filter(Boolean):[];}
export function instant(v:unknown):string {const s=text(v,40,true);if(!/(Z|[+-]\d\d:\d\d)$/.test(s)||!Number.isFinite(Date.parse(s)))throw Error('素材库时间格式无效。');return s;}
export interface Info {protocolVersion:1;libraryVersion:string;capabilities:string[];serverTime:string}
export function info(v:unknown):Info {const o=row(v);if(o.protocolVersion!==1)throw Error('素材库机器人协议不兼容，需要 v1。');if(o.authentication!=='bearer')throw Error('需要专用 Bearer 凭据，不能使用管理员 Cookie。');return {protocolVersion:1,libraryVersion:short(o.libraryVersion,40),capabilities:strings(o.capabilities,30),serverTime:instant(o.serverTime)};}
export interface Item {id:string;title:string;kind:string;category:string;avatars:string[];tags:string[];sizeBytes:number|null;fileCount:number;description?:string;descriptionTruncated?:boolean;sourceUrl?:string;boothId?:string;match?:'source'|'keyword';shareAllowed:boolean;files?:{id:string;name:string;sizeBytes:number}[]}
function source(v:unknown):string|undefined{if(typeof v!=='string'||v.length>2048)return;try{const u=new URL(v);if(u.protocol==='https:'&&!u.username&&!u.password)return u.href;}catch{}return;}
export function boothReference(v:unknown):{id:string;url:string}|undefined {
 if(typeof v!=='string')return;const s=v.trim();let product=/^(?:booth\s*(?:号|编号)?\s*(?:为|是|[:：=#])?\s*)?([0-9]{4,9})$/i.exec(s)?.[1];
 if(!product)try{const u=new URL(s);if(['http:','https:'].includes(u.protocol)&&!u.username&&!u.password&&(u.hostname==='booth.pm'||/^[a-z0-9-]+\.booth\.pm$/.test(u.hostname)))product=/^\/(?:[a-z]{2}(?:-[a-z]{2})?\/)?items\/([0-9]{4,9})\/?$/i.exec(u.pathname)?.[1];}catch{}
 return product?{id:product,url:'https://booth.pm/ja/items/'+product}:undefined;
}
export function item(v:unknown,detail=false):Item {const o=row(v),sourceUrl=source(o.sourceUrl),ref=boothReference(sourceUrl);return {id:id(o.id),title:short(o.title,180),kind:short(o.kind,30),category:short(o.category,160),avatars:strings(o.avatars),tags:strings(o.tags),sizeBytes:o.sizeBytes===null?null:num(o.sizeBytes),fileCount:num(o.fileCount),shareAllowed:o.shareAllowed===true,
  ...(sourceUrl?{sourceUrl}:{}),...(ref?{boothId:ref.id}:{}),...(['source','keyword'].includes(String(o.match))?{match:o.match as 'source'|'keyword'}:{}),
  ...(detail?{description:short(o.description,2400),descriptionTruncated:o.descriptionTruncated===true||(typeof o.description==='string'&&o.description.length>2400),sourceUrl:source(o.sourceUrl),files:Array.isArray(o.files)?o.files.slice(0,20).map(v=>{const f=row(v);return {id:id(f.id),name:short(f.name,180),sizeBytes:num(f.sizeBytes)};}):[]}:{} )};}
export function page(v:unknown,limit:number,query?:string){const o=row(v);if(!Array.isArray(o.items)||o.items.length>limit)throw Error('素材库分页未遵守限制。');const ref=boothReference(query),total=num(o.total),items=o.items.map(x=>item(x));
 const exact=ref?items.filter(i=>i.match==='source'||i.boothId===ref.id):[];
 if(ref)for(const i of exact){if(i.boothId&&i.boothId!==ref.id)throw Error('素材库来源匹配证据与商品号不一致。');i.boothId=ref.id;i.sourceUrl=ref.url;}
 return {items,total,nextCursor:o.nextCursor==null?null:text(o.nextCursor,256),asOf:instant(o.asOf),scanning:o.scanning===true,
  ...(ref?{lookup:{kind:'booth',boothId:ref.id,sourceUrl:ref.url,status:exact.length?'exact_match':total===0?'not_found_in_visible_scope':'unverified',exactMatchItemIdsOnPage:exact.map(i=>i.id)}}:{})};}
export function stats(v:unknown){const o=row(v);if(o.scope!=='visible')throw Error('统计必须限定当前凭据可见范围。');return {itemCount:num(o.itemCount),fileCount:num(o.fileCount),sizeBytes:o.sizeBytes===null?null:num(o.sizeBytes),sizeDefinition:short(o.sizeDefinition,120),scope:'visible',asOf:instant(o.asOf),scanning:o.scanning===true};}
export function freebies(v:unknown,limit:number,period:string){const o=row(v);if(!Array.isArray(o.items)||o.items.length>limit)throw Error('免费素材分页无效。');
  if(o.period!==period||!['published_on_date','available_checked_on_date','latest'].includes(String(o.dateMeaning))||period==='today'&&o.dateMeaning==='latest')throw Error('素材库未明确区分今日与最新免费素材。');
  const timezone=text(o.timezone,64,true),date=text(o.date,10,true);let today:string;try{const p=new Intl.DateTimeFormat('en-US',{timeZone:timezone,year:'numeric',month:'2-digit',day:'2-digit'}).formatToParts(new Date());today=['year','month','day'].map(k=>p.find(x=>x.type===k)!.value).join('-');}catch{throw Error('免费素材时区无效。');}if(period==='today'&&date!==today)throw Error('免费素材日期不是该时区的今天。');
  return {items:o.items.map(v=>{const f=row(v);const u=source(f.productUrl);if(!u)throw Error('免费商品链接无效。');if(!['free','partial','unknown'].includes(String(f.freeStatus)))throw Error('免费状态无效。');return {id:id(f.id),title:short(f.title,180),shop:short(f.shop,80),productUrl:u,freeStatus:f.freeStatus,priceLabel:short(f.priceLabel,60),publishedAt:f.publishedAt==null?null:instant(f.publishedAt),endsAt:f.endsAt==null?null:instant(f.endsAt),inLibrary:f.inLibrary===true};}),total:o.total===null?null:num(o.total),nextCursor:o.nextCursor==null?null:text(o.nextCursor,256),asOf:instant(o.asOf),timezone,date,period,dateMeaning:o.dateMeaning};}
