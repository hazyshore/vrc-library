import {request as httpRequest} from 'node:http';
import {request as httpsRequest} from 'node:https';
import type {LibraryConfig} from './config.ts';
import {PREFIX,info,row,text,type Info} from './protocol.ts';
export type Wire=(url:URL,method:string,token:string,body?:unknown,signal?:AbortSignal)=>Promise<unknown>;
export function base(cfg:LibraryConfig):URL {
  let u:URL;try{u=new URL(cfg.baseUrl);}catch{throw Error('请先配置素材库服务地址。');}
  if(!['http:','https:'].includes(u.protocol)||u.username||u.password||u.search||u.hash||u.protocol==='http:'&&!cfg.allowHttp)throw Error('服务地址需为 HTTPS；可信内网 HTTP 必须显式开启，地址不能含凭据或查询参数。');
  if(!u.pathname.endsWith('/'))u.pathname+='/';return u;
}
export const wire:Wire=async(url,method,token,body,signal)=>new Promise((resolve,reject)=>{
  const bytes=body===undefined?undefined:Buffer.from(JSON.stringify(body));
  const req=(url.protocol==='https:'?httpsRequest:httpRequest)(url,{method,headers:{Authorization:'Bearer '+token,Accept:'application/json','User-Agent':'Coopanion-VRC-Library/0.2.0',...(bytes?{'Content-Type':'application/json','Content-Length':bytes.length}: {})},signal},res=>{
    const code=res.statusCode||0;
    if(code===409&&url.pathname.includes('/freebies/')){
      const errors:Record<string,string>={account_not_ready:'素材库绑定账号的 BOOTH 登录尚未就绪或已失效。',target_not_ready:'素材库未配置可用下载目录。',no_longer_free:'选中的文件已不再免费或不属于此商品，未下载。',queue_failed:'素材库未能将文件加入下载队列，请查看素材库任务记录，不会自动重试。'};
      const parts:Buffer[]=[];let size=0;res.on('data',(b:Buffer)=>{size+=b.length;if(size<=4096)parts.push(b);});res.on('end',()=>{let message='素材库未接受免费商品下载请求（HTTP 409），未自动重试。';if(size<=4096)try{const value=JSON.parse(Buffer.concat(parts).toString('utf8'));message=errors[value.code]||message;}catch{}reject(Error(message));});res.on('error',()=>reject(Error('素材库错误回执中断，结果待核实。')));return;
    }
    if(code<200||code>=300){res.resume();reject(Error(code===401?'素材库凭据无效或过期。':code===403?'素材库拒绝此权限。':code===404?(/\/items\/[^/]+$/.test(url.pathname)?'素材详情返回 HTTP 404：编号未找到、不可见或路由不可用。id 必须使用搜索返回的内部编号；BOOTH 商品号请先搜索。不能据此断言详情接口未实现。':'素材库资源或接口返回 HTTP 404，无法仅凭此响应判断接口是否已实现。'):code===429?'素材库请求过快，请稍后再试。':code===503?'素材库索引尚未就绪。':`素材库请求失败（HTTP ${code}）；未自动重试。`));return;}
    if(!String(res.headers['content-type']||'').includes('application/json')){res.resume();reject(Error('素材库返回了非 JSON 内容；请检查机器人接口或反向代理。'));return;}
    let size=0;const parts:Buffer[]=[];
    res.on('data',(b:Buffer)=>{size+=b.length;if(size>512*1024){req.destroy(Error('素材库响应超过 512 KiB。'));return;}parts.push(b);});
    res.on('end',()=>{try{resolve(JSON.parse(Buffer.concat(parts).toString('utf8')));}catch{reject(Error('素材库 JSON 响应无效。'));}});
    res.on('error',()=>reject(Error('素材库响应中断；未自动重试。')));
  });
  const timer=setTimeout(()=>req.destroy(Error('timeout')),10_000);timer.unref();
  req.once('close',()=>clearTimeout(timer));req.on('error',()=>reject(Error('素材库连接失败、超时或已取消；未自动重试。')));
  if(bytes)req.write(bytes);req.end();
});
export class LibraryClient {
  private cachedInfo?:{key:string;until:number;value:Info};
  private cache=new Map<string,{until:number;value:unknown}>();
  constructor(readonly cfg:LibraryConfig,private secret:()=>string,private send:Wire=wire){}
  private identity(){const u=base(this.cfg),token=this.secret();if(!token||token.length>4096||/[\r\n\s]/.test(token))throw Error('请在连接面板保存专用接口 Token。');return {u,token,key:u.href+'\0'+token};}
  async request(path:string,params:Record<string,string>={},method='GET',body?:unknown,signal?:AbortSignal):Promise<unknown>{
    if(!/^(info|search|stats|facets|freebies(?:\/(?:[0-9]{4,9}|downloads(?:\/[A-Za-z0-9_-]+)?))?|items\/[A-Za-z0-9_-]+|spells|shares(?:\/[A-Za-z0-9_-]+)?)$/.test(path)||!['GET','POST','DELETE'].includes(method))throw Error('不允许的素材库接口。');
    const {u,token,key}=this.identity(),target=new URL(PREFIX+path,u);for(const[k,v]of Object.entries(params))if(v)target.searchParams.set(k,v);
    const live=path==='info'||path.startsWith('freebies/')||path.startsWith('shares');
    const cacheKey=key+'\0'+target.href,cached=this.cache.get(cacheKey);if(method==='GET'&&!live&&cached&&Date.now()<cached.until)return structuredClone(cached.value);
    const value=await this.send(target,method,token,body,signal);
    if(method==='GET'&&!live){this.cache.set(cacheKey,{until:Date.now()+30_000,value:structuredClone(value)});while(this.cache.size>40)this.cache.delete(this.cache.keys().next().value!);}
    return value;
  }
  async info(force=false,signal?:AbortSignal):Promise<Info>{const {key}=this.identity();if(!force&&this.cachedInfo?.key===key&&Date.now()<this.cachedInfo.until)return this.cachedInfo.value;const value=info(await this.request('info',{},'GET',undefined,signal));this.cachedInfo={key,until:Date.now()+60_000,value};return value;}
  async need(capability:string,signal?:AbortSignal){if(!(await this.info(false,signal)).capabilities.includes(capability))throw Error('素材库未开放能力：'+capability+'。请按交接文档补充接口或授权。');}
  async query(kind:'search'|'detail'|'stats'|'freebies'|'facets',params:Record<string,string>,signal?:AbortSignal){await this.need(kind,signal);return this.request(kind==='detail'?'items/'+text(params.id,128,true):kind,Object.fromEntries(Object.entries(params).filter(([k])=>k!=='id')),'GET',undefined,signal);}
  clear(){this.cache.clear();this.cachedInfo=undefined;}
}
