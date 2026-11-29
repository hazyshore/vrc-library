import {request as httpRequest} from 'node:http';
import {request as httpsRequest} from 'node:https';
import {boothReference,num,row,type Item} from './protocol.ts';

export interface RemoteImageResponse {bytes:Buffer;mime:string}
export type RemoteImageRead=(url:URL,maxBytes:number,signal?:AbortSignal)=>Promise<RemoteImageResponse>;
export const readProductRemote:RemoteImageRead=(url,maxBytes,signal)=>new Promise((resolve,reject)=>{
 const req=(url.protocol==='https:'?httpsRequest:httpRequest)(url,{headers:{Accept:'application/json,image/jpeg,image/png,image/webp,image/gif','User-Agent':'Coopanion-VRC-Library/0.2.5',Referer:'https://booth.pm/'},signal},res=>{
  if(res.statusCode!==200){reject(Error(`商品图服务返回 HTTP ${res.statusCode||0}，未自动重试。`));res.destroy();req.destroy();return;}
  const length=Number(res.headers['content-length']);if(length>maxBytes){reject(Error('商品图响应超过大小上限。'));res.destroy();req.destroy();return;}
  const chunks:Buffer[]=[];let size=0;
  res.on('data',(b:Buffer)=>{size+=b.length;if(size>maxBytes){reject(Error('商品图响应超过大小上限。'));res.destroy();req.destroy();return;}chunks.push(b);});
  res.on('error',()=>reject(Error('商品图响应中断。')));res.on('end',()=>resolve({bytes:Buffer.concat(chunks),mime:String(res.headers['content-type']||'').split(';')[0].trim().toLowerCase()}));
 });
 const timer=setTimeout(()=>req.destroy(Error('商品图读取超时。')),15000);timer.unref();req.once('close',()=>clearTimeout(timer));req.on('error',()=>reject(Error('商品图连接失败、超时或已取消；未自动重试。')));req.end();
});
function imageUrl(value:unknown):URL|undefined {if(typeof value!=='string'||value.length>2048)return;try{const u=new URL(value);if(u.protocol==='https:'&&u.hostname==='booth.pximg.net'&&!u.port&&!u.username&&!u.password&&!u.hash)return u;}catch{}return;}
export function imageMime(bytes:Buffer):string|undefined {
 if(bytes.length>=8&&bytes.subarray(0,8).equals(Buffer.from([137,80,78,71,13,10,26,10])))return 'image/png';
 if(bytes.length>=3&&bytes[0]===255&&bytes[1]===216&&bytes[2]===255)return 'image/jpeg';
 if(bytes.length>=6&&['GIF87a','GIF89a'].includes(bytes.subarray(0,6).toString('ascii')))return 'image/gif';
 if(bytes.length>=12&&bytes.subarray(0,4).toString('ascii')==='RIFF'&&bytes.subarray(8,12).toString('ascii')==='WEBP')return 'image/webp';
}
export class ProductImages {
 private cache=new Map<string,{until:number;bytes:Buffer;mime:string;count:number}>();
 constructor(private read:RemoteImageRead=readProductRemote){}
 async get(item:Item,index=1,signal?:AbortSignal){
  const ref=boothReference(item.sourceUrl);if(!ref)throw Error('此素材没有已确认的 BOOTH 商品来源，无法获取商品图。');num(index,1,5);
  const key=ref.id+':'+index,cached=this.cache.get(key);
  if(cached&&Date.now()<cached.until)return {...cached,bytes:Buffer.from(cached.bytes),boothId:ref.id,index};
  const metadata=await this.read(new URL(ref.url+'.json'),2*1024*1024,signal);
  if(metadata.bytes.length>2*1024*1024||metadata.mime!=='application/json')throw Error('商品图元数据无效或过大。');
  let p:Record<string,unknown>;try{p=row(JSON.parse(metadata.bytes.toString('utf8')));}catch{throw Error('商品图元数据格式无效。');}
  if(String(p.id)!==ref.id||!Array.isArray(p.images))throw Error('商品图来源与素材的 BOOTH 商品号不一致。');
  const count=Math.min(p.images.length,5);if(index>count)throw Error(`没有第 ${index} 张商品图，当前可取 ${count} 张。`);
  const image=row(p.images[index-1]),url=imageUrl(image.original)||imageUrl(image.resized);if(!url)throw Error('商品图地址不在允许的 BOOTH 图片域名内。');
  const result=await this.read(url,8*1024*1024,signal),mime=imageMime(result.bytes);
  if(!mime||mime!==result.mime||result.bytes.length>8*1024*1024)throw Error('商品图类型无效或超过 8 MiB；不返回网页、SVG 或其他文件。');
  if(signal?.aborted)throw Error('商品图请求已取消。');
  const value={until:Date.now()+300_000,bytes:Buffer.from(result.bytes),mime,count};this.cache.set(key,value);while(this.cache.size>4)this.cache.delete(this.cache.keys().next().value!);
  return {...value,bytes:Buffer.from(value.bytes),boothId:ref.id,index};
 }
 clear(){this.cache.clear();}
}
