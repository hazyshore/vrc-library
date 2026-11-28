import {join} from 'node:path';
import {createHash} from 'node:crypto';
import {fileURLToPath} from 'node:url';
import type {ToolDef,World,WorldWebUiDecl,WorldLamp,WorldHost} from 'cortico/core/types.ts';
import type {WorldContext} from 'cortico/world.ts';
import {LibraryClient,type Wire} from './client.ts';
import {list,configGroup,type LibraryConfig} from './config.ts';
import {TOOLS} from './model-text.ts';
import {authorize,bridge,canReceiveMaterial,Journal,Sharing} from './sharing.ts';
import {boothReference,freebies,id,item,num,page,row,short,stats,text} from './protocol.ts';
import {groupLabel,Permissions} from './permissions.ts';
import {ProductImages} from './product-images.ts';
import {Selections} from './selections.ts';
import {FreebieDownloads} from './freebie-downloads.ts';
import {MaterialInbox} from './material-inbox.ts';
import {GroupImageSearch} from './image-search.ts';
import {coverReader,type ReadCover} from './cover-reader.ts';
export class LibraryWorld implements World {
  readonly id='vrclibrary';readonly client:LibraryClient;private sharing?:Sharing;readonly productImages:ProductImages;private selectionStore?:Selections;private freebieStore?:FreebieDownloads;
  envPromptVars(){return {};}
  private admissionBridge?:unknown;private unbindAdmission?:()=>void;private admissionTimer?:ReturnType<typeof setInterval>;
  private health?:{scope:string;at:number;version?:string;ok:boolean};private healthTimer?:ReturnType<typeof setInterval>;private healthPending?:{scope:string;promise:ReturnType<LibraryClient['info']>;controller:AbortController};private monitoring=false;
  private connectionScope(){return createHash('sha256').update(JSON.stringify([this.ctx.cfg.baseUrl,this.ctx.cfg.allowHttp,this.ctx.secret('VRC_LIBRARY_API_TOKEN')])).digest('hex');}
  private checkConnection(){const scope=this.connectionScope();if(this.healthPending?.scope===scope)return this.healthPending.promise;this.healthPending?.controller.abort();const controller=new AbortController();const promise=this.client.info(true,controller.signal).then(value=>{if(!controller.signal.aborted&&scope===this.connectionScope())this.health={scope,at:Date.now(),ok:true,version:value.libraryVersion};return value;},error=>{if(!controller.signal.aborted&&scope===this.connectionScope())this.health={scope,at:Date.now(),ok:false};throw error;}).finally(()=>{if(this.healthPending?.promise===promise)this.healthPending=undefined;});this.healthPending={scope,promise,controller};return promise;}
  private lamps():WorldLamp[]{
    const scope=this.connectionScope(),cfg=this.ctx.cfg;let library:WorldLamp;
    if(!cfg.baseUrl.trim()||!this.ctx.secret('VRC_LIBRARY_API_TOKEN'))library={label:'素材库连接',state:'offline',hint:'请先配置素材库地址和专用 Token。'};
    else if(!this.health||this.health.scope!==scope||Date.now()-this.health.at>90000){library={label:'素材库连接',state:'loading',hint:'等待素材库接口鉴权与协议检查。'};if(this.monitoring)void this.checkConnection().catch(()=>{});}
    else library={label:'素材库连接',state:this.health.ok?'online':'error',hint:this.health.ok?`接口鉴权正常 · 素材库 ${this.health.version} · 每分钟检查`:'素材库连接、鉴权或协议检查失败；可在连接设置中手动检测。'};
    const b=bridge(),connected=b?.status?.().connected;
    const qq:WorldLamp=!b?{label:'QQ 通道',state:'offline',hint:'QQ 扩展未启用。'}:!connected?{label:'QQ 通道',state:'error',hint:'QQ 协议端未连接。'}:typeof b.sendLibraryFile!=='function'?{label:'QQ 通道',state:'error',hint:'当前 QQ 扩展不支持素材文件发送，请更新配套扩展。'}:{label:'QQ 通道',state:'online',hint:'QQ 已连接，文件发送桥接可用；发送仍受功能开关、会话授权及私聊用户名单限制。'};
    return [library,qq];
  }
  private connectAdmission(){this.imageSearch.connect();const b=bridge();if(this.admissionBridge===b)return;this.unbindAdmission?.();this.admissionBridge=b;this.unbindAdmission=b?.onLibraryIntent?.(r=>this.acceptsDirectRequest(r));}
  acceptsDirectRequest(r:import('./sharing.ts').Request){const c=r.libraryCommand,cfg=this.ctx.cfg;if(!c||c.download||!list(cfg.queryConversations).includes(r.conversation)||!canReceiveMaterial(cfg,r)||c.mode==='file'&&!cfg.fileEnabled||c.mode==='spell'&&!cfg.spellEnabled)return false;return !!(c.reference||c.itemId||this.selections.get(r)?.items.length===1);}
  private readonly inbox:MaterialInbox;
  private readonly imageSearch:GroupImageSearch;
  private host?:WorldHost;
  async start(host?:WorldHost){this.host=host;this.monitoring=true;await this.inbox.start();if(!this.monitoring)return;this.connectAdmission();this.admissionTimer=setInterval(()=>this.connectAdmission(),2000);this.admissionTimer.unref();await this.checkConnection().catch(()=>{});if(this.monitoring){this.healthTimer=setInterval(()=>{void this.checkConnection().catch(()=>{});},60000);this.healthTimer.unref();}}
  constructor(readonly ctx:WorldContext<LibraryConfig>,wire?:Wire,images=new ProductImages(),readCover?:ReadCover){
    this.client=new LibraryClient(ctx.cfg,()=>ctx.secret('VRC_LIBRARY_API_TOKEN'),wire);
    this.imageSearch=new GroupImageSearch(ctx.cfg,this.client,()=>this.selections,readCover??coverReader(ctx.botDir,()=>this.host),
      (stage,status)=>this.host?.log.warn('QQ 搜图未能读取封面',{stage,status}));
    this.productImages=images;
    this.inbox=new MaterialInbox(ctx.cfg,ctx.dataDir,undefined,undefined,{
      checkBooth:async (boothId,signal)=>{
        const ref=boothReference(boothId);
        if(!ref)return undefined;
        const result=page(await this.client.request('search',{query:ref.url,limit:'6'},'GET',undefined,signal),6,boothId);
        if(result.lookup?.status==='exact_match')return true;
        if(result.lookup?.status==='not_found_in_visible_scope'&&!result.scanning)return false;
        return undefined;
      },
      ready:()=>{const qq=bridge();return !!qq?.notifyLibraryInbox&&qq.status?.().connected===true;},
      notify:async (account,group,message)=>await bridge()?.notifyLibraryInbox?.(account,group,message)??false,
    });
  }
  get selections(){return this.selectionStore??=new Selections(join(this.ctx.dataDir,'vrc-library','selections-v1.json'),()=>createHash('sha256').update(this.ctx.cfg.baseUrl.trim()+'\0'+this.ctx.secret('VRC_LIBRARY_API_TOKEN')).digest('hex'));}
  get shares(){return this.sharing??=new Sharing(this.ctx.cfg,this.client,new Journal(join(this.ctx.dataDir,'vrc-library','sharing-v1.json')),bridge,this.selections);}
  get downloads(){return this.freebieStore??=new FreebieDownloads(this.ctx.cfg,this.client,join(this.ctx.dataDir,'vrc-library','freebie-jobs-v1.json'),()=>createHash('sha256').update(this.ctx.cfg.baseUrl.trim()+'\0'+this.ctx.secret('VRC_LIBRARY_API_TOKEN')).digest('hex'),bridge,this.selections,this.shares);}
  private permissions(){return new Permissions(this.ctx.cfg,patch=>this.ctx.persist(patch),()=>bridge()?.status?.());}
  async query(kind:string,args:Record<string,unknown>,signal?:AbortSignal):Promise<unknown>{
    const limit=args.limit===undefined?6:num(args.limit,1,10),params:Record<string,string>={};
    if(kind==='stats')return stats(await this.client.query('stats',{},signal));
    if(kind==='detail'){const expected=id(args.id),result=item(await this.client.query('detail',{id:expected},signal),true);if(result.id!==expected)throw Error('素材库返回了不同编号的素材。');return result;}
    for(const k of ['query','avatar','category','cursor'])if(args[k]!==undefined)params[k]=text(args[k],k==='cursor'?256:k==='query'?200:k==='avatar'?80:160);
    params.limit=String(limit);
    if(kind==='search'){const ref=boothReference(params.query);if(ref)params.query=ref.url;return page(await this.client.query('search',params,signal),limit,params.query);}
    if(kind==='freebies'){params.period=args.period===undefined?'latest':text(args.period,10,true);if(!['today','latest'].includes(params.period))throw Error('免费素材日期范围无效。');return freebies(await this.client.query('freebies',params,signal),limit,params.period);}
    if(kind==='facets'){params.kind=text(args.kind,20,true);if(!['avatars','categories'].includes(params.kind))throw Error('分类类型无效。');const o=row(await this.client.query('facets',params,signal));if(!Array.isArray(o.items)||o.items.length>limit)throw Error('分类分页无效。');return {items:o.items.map(v=>{const f=row(v);return {id:text(f.id,160,true),label:short(f.label,160),count:num(f.count)};}),nextCursor:o.nextCursor==null?null:text(o.nextCursor,256)};}
    throw Error('不支持的查询。');
  }
  async productImage(itemId:unknown,index:unknown=1,signal?:AbortSignal){const detail=await this.query('detail',{id:itemId},signal) as ReturnType<typeof item>;return this.productImages.get(detail,num(index,1,5),signal);}
  tools():ToolDef[]{return TOOLS.map(spec=>({...spec,interruptible:true,...(['vrclibrary_send','vrclibrary_product_image','vrclibrary_freebie_preview','vrclibrary_freebie_download','vrclibrary_freebie_status'].includes(spec.name)?{barrierAfter:true}:{}),handler:async(args,call)=>{try{
    if(spec.name==='vrclibrary_freebie_download')return JSON.stringify(await this.downloads.start(args.message_id,args.boothId,args.fileId,args.waitSeconds,call.signal));
    if(spec.name==='vrclibrary_freebie_status')return JSON.stringify(await this.downloads.status(args.message_id,args.jobId,args.waitSeconds,call.signal));
    if(spec.name==='vrclibrary_freebie_preview'){
      const r=authorize(this.ctx.cfg,bridge(),args.message_id),p=await this.downloads.preview(args.boothId,call.signal);
      const again=authorize(this.ctx.cfg,bridge(),args.message_id);if(again.userId!==r.userId||again.conversation!==r.conversation)throw Error('当前请求已变化。');
      this.downloads.rememberPreview(r,p);
      if(args.image===true){const image=await this.productImages.get({id:p.boothId,sourceUrl:p.productUrl} as ReturnType<typeof item>,args.index===undefined?1:num(args.index,1,5),call.signal);const current=authorize(this.ctx.cfg,bridge(),args.message_id);if(current.userId!==r.userId||current.conversation!==r.conversation||call.signal?.aborted)throw Error('当前请求已变化，未返回商品图。');return {text:JSON.stringify({...p,imageReady:true,to:r.conversation,instruction:'Send the attached public product image with qq_draft and qq_confirm only to this exact conversation. This is not a material file download.'}),blobs:[{bytes:image.bytes,mime:image.mime,name:'booth-'+p.boothId+'-'+image.index,fallbackText:p.title+' product image'}]};}
      return JSON.stringify(p);
    }
    if(spec.name==='vrclibrary_send'){const result=await this.shares.send(args.message_id,args.id,args.mode,call.signal),text=JSON.stringify(result);return ['ready','sent'].includes(result.status)?text:{failed:true as const,text};}
    if(spec.name==='vrclibrary_product_image'){
      const r=authorize(this.ctx.cfg,bridge(),args.message_id),image=await this.productImage(args.id,args.index,call.signal),again=authorize(this.ctx.cfg,bridge(),args.message_id);
      if(r.userId!==again.userId||r.conversation!==again.conversation||call.signal?.aborted)throw Error('当前请求或权限已变化，未返回商品图。');
      this.selections.remember(r,[{id:id(args.id),boothId:image.boothId}]);
      return {text:JSON.stringify({ready:true,sent:false,itemId:args.id,boothId:image.boothId,imageIndex:image.index,imageCount:image.count,to:r.conversation,instruction:'Use the assigned image attachment handle with qq_draft(image=handle, to=this exact conversation) and qq_confirm. No QQ message or material file has been sent. This is a public BOOTH product display image, not a material download or proof of redistribution rights.'}),blobs:[{bytes:image.bytes,mime:image.mime,name:'booth-'+image.boothId+'-'+image.index,fallbackText:'BOOTH '+image.boothId+' product display image '+image.index}]};
    }
    const r=authorize(this.ctx.cfg,bridge(),args.message_id);const result=await this.query(spec.name.slice('vrclibrary_'.length),args,call.signal);
    const again=authorize(this.ctx.cfg,bridge(),args.message_id);if(r.userId!==again.userId||r.conversation!==again.conversation)throw Error('当前请求已变化，未返回素材数据。');
    if(spec.name==='vrclibrary_detail')this.selections.remember(r,[result as ReturnType<typeof item>]);
    if(spec.name==='vrclibrary_search'){const found=result as ReturnType<typeof page>;this.selections.remember(r,found.items,found.total);}
    if(spec.name==='vrclibrary_freebies'){const found=result as ReturnType<typeof freebies>;this.downloads.remember(r,found.items.map(i=>({id:i.id,title:i.title})));}
    return JSON.stringify(result);
  }catch(e){return {failed:true as const,text:e instanceof Error?e.message:'素材库操作失败。'};}}}));}
  webUi():WorldWebUiDecl{return {label:'VRC 素材库',lamps:this.lamps(),panels:[{id:'connection',title:'连接设置'},{id:'permissions',title:'QQ 权限'},{id:'inbox',title:'群素材收件'},{id:'search',title:'素材查询'},{id:'freebies',title:'免费鸡蛋'},{id:'stats',title:'库统计'},{id:'sharing',title:'分享记录'}],config:[configGroup()],
    promptDocs:[{key:'worlds.vrclibrary.envPrompt',title:'素材库使用约定',description:'查询、时效与分享权限。',path:fileURLToPath(new URL('../assets/ENV_PROMPT.md',import.meta.url)),role:'envPrompt'}],
    invoke:async(panel,method,argv)=>{
      if(!['connection','permissions','inbox','search','freebies','stats','sharing'].includes(panel))throw Error('未知面板。');
      const args=argv[0]===undefined?{}:row(argv[0]);
      if(panel==='inbox'&&method==='state'){
        const state=this.inbox.state(),names=bridge()?.status?.().groupNames;
        return {...state,entries:state.entries.map(entry=>({...entry,groupLabel:groupLabel(entry.group,names)}))};
      }
      if(panel==='permissions'){
        if(method==='state')return this.permissions().state();
        if(method==='save')return this.permissions().save(args.revision,args.changes);
      }
      if(panel==='connection'){
        if(method==='state')return {configured:!!this.ctx.secret('VRC_LIBRARY_API_TOKEN'),baseUrl:this.ctx.cfg.baseUrl,allowHttp:this.ctx.cfg.allowHttp,qqFilesSupported:!!bridge()?.sendLibraryFile,directRequestsSupported:!!this.unbindAdmission,queryConversations:this.ctx.cfg.queryConversations,shareConversations:this.ctx.cfg.shareConversations,shareUsers:this.ctx.cfg.shareUsers,sharingEnabled:this.ctx.cfg.sharingEnabled,fileEnabled:this.ctx.cfg.fileEnabled,spellEnabled:this.ctx.cfg.spellEnabled};
        if(method==='token'){const token=text(args.token,4096,true);if(/\s/.test(token))throw Error('Token 不应包含空白字符。');this.ctx.storeSecret('VRC_LIBRARY_API_TOKEN',token);this.client.clear();return {saved:true};}
        if(method==='disconnect'){this.ctx.storeSecret('VRC_LIBRARY_API_TOKEN','');this.client.clear();return {disconnected:true};}
        if(method==='check')return this.checkConnection();
      }
      if(panel==='sharing'){
        if(method==='state')return {entries:this.shares.journal.all().reverse().slice(0,100)};
        if(method==='revoke')return this.shares.revoke(args.id);
      }
      if(panel==='search'&&method==='detail')return this.query('detail',args);
      if(panel==='freebies'&&method==='preview')return this.downloads.preview(args.boothId);
      if(panel==='search'&&method==='image'){const image=await this.productImage(args.id,args.index);return {$binary:{mime:image.mime,base64:image.bytes.toString('base64')}};}
      if(method==='query'&&['search','freebies','stats'].includes(panel))return this.query(panel,args);
      throw Error('此面板不支持该操作。');
    }};}
  async stop(){this.monitoring=false;if(this.healthTimer)clearInterval(this.healthTimer);this.healthPending?.controller.abort();this.health=undefined;if(this.admissionTimer)clearInterval(this.admissionTimer);this.unbindAdmission?.();this.imageSearch.stop();this.client.clear();this.productImages.clear();await this.inbox.stop();}
}
