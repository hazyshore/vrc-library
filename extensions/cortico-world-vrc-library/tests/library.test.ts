import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer,type ServerResponse} from 'node:http';
import {join} from 'node:path';
import {readFileSync} from 'node:fs';
import {LibraryWorld} from '../src/world.ts';
import {LibraryClient,wire} from '../src/client.ts';
import {authorize,Journal,Sharing,QQ_BRIDGE,type Bridge,type Request} from '../src/sharing.ts';
import {freebies,stats} from '../src/protocol.ts';
import {ctx,INFO,ITEM,NOW,pageFixture,statsFixture,freeFixture} from './fixtures.ts';

test('HTTP transport uses only fixed authenticated routes, rejects redirects, HTML, permission errors and oversized JSON',async()=>{
 const requests:string[]=[];let answer=(res:ServerResponse)=>{res.setHeader('content-type','application/json');res.end(JSON.stringify(INFO));};
 const server=createServer((req,res)=>{requests.push(req.url!);assert.equal(req.headers.authorization,'Bearer fixture-secret-token');answer(res);});
 await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const port=(server.address() as {port:number}).port;
 try{const c=ctx({baseUrl:`http://127.0.0.1:${port}/library/`,allowHttp:true}),client=new LibraryClient(c.cfg,()=>c.secret('VRC_LIBRARY_API_TOKEN'));
  assert.equal((await client.info()).protocolVersion,1);assert.equal(requests[0],'/library/api/coopanion/v1/info');
  await assert.rejects(()=>client.request('../accounts'),/不允许/);
  answer=res=>{res.writeHead(302,{location:'https://evil.test/steal'});res.end();};await assert.rejects(()=>client.info(true),/302/);assert.equal(requests.length,2);
  answer=res=>{res.writeHead(401,{'content-type':'application/json'});res.end('{"error":"secret password"}');};await assert.rejects(()=>client.info(true),e=>/凭据/.test(String(e))&&!/password/.test(String(e)));
  answer=res=>{res.writeHead(404,{'content-type':'application/json'});res.end('{"error":"secret internal path"}');};
  await assert.rejects(()=>client.request('items/1234567'),e=>/404/.test(String(e))&&/内部编号/.test(String(e))&&/先搜索/.test(String(e))&&!/secret/.test(String(e))&&!/尚未实现此机器人接口/.test(String(e)));
  await assert.rejects(()=>client.info(true),e=>/404/.test(String(e))&&/无法仅凭/.test(String(e))&&!/secret/.test(String(e)));
  answer=res=>{res.setHeader('content-type','application/json');res.end(JSON.stringify(ITEM));};
  assert.equal((await client.request('items/asset_001') as any).id,ITEM.id);
  answer=res=>{res.setHeader('content-type','text/html');res.end('<html>Login</html>');};await assert.rejects(()=>client.info(true),/非 JSON/);
  answer=res=>{res.setHeader('content-type','application/json');res.end(JSON.stringify({payload:'x'.repeat(600000)}));};await assert.rejects(()=>client.info(true));
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});
test('search, detail, stats, free offers and facets are compact, paginated, cached and do not reveal raw paths/passwords',async()=>{
 const c=ctx(),seen:URL[]=[];const w=new LibraryWorld(c,async u=>{seen.push(u);if(u.pathname.endsWith('/info'))return INFO;if(u.pathname.endsWith('/stats'))return statsFixture();if(u.pathname.endsWith('/freebies'))return freeFixture(u.searchParams.get('period')!);if(u.pathname.endsWith('/facets'))return {items:[{id:'Maya',label:'Maya',count:20}],nextCursor:null};if(u.pathname.includes('/items/'))return ITEM;return pageFixture();});
 const result=await w.query('search',{query:'连衣裙',avatar:'Maya',limit:6});await w.query('search',{query:'连衣裙',avatar:'Maya',limit:6});
 assert.equal(seen.filter(u=>u.pathname.endsWith('/search')).length,1);assert.equal(seen.at(-1)!.searchParams.get('avatar'),'Maya');
 assert.doesNotMatch(JSON.stringify(result),/secret|password|description/);assert.doesNotMatch(JSON.stringify(await w.query('detail',{id:'asset_001'})),/secret|password/);
 assert.equal((await w.query('stats',{}) as any).sizeBytes,72*1024**3);assert.equal((await w.query('freebies',{period:'today'}) as any).items[0].publishedAt,null);
 assert.equal((await w.query('facets',{kind:'avatars'}) as any).items[0].id,'Maya');await assert.rejects(()=>w.query('search',{limit:500}));
 assert.equal(stats({...statsFixture(),sizeBytes:null}).sizeBytes,null);assert.throws(()=>stats({...statsFixture(),scope:'all'}));
 assert.throws(()=>freebies({...freeFixture(),dateMeaning:'latest'},6,'today'));assert.throws(()=>freebies({...freeFixture(),date:'2000-01-01'},6,'today'));
});
test('unsupported capabilities, 404 and wrong protocol never become an empty successful search',async()=>{
 const c=ctx();const w=new LibraryWorld(c,async()=>({...INFO,capabilities:['stats']}));await assert.rejects(()=>w.query('search',{}),/未开放/);
 const bad=new LibraryClient(c.cfg,()=>c.secret('VRC_LIBRARY_API_TOKEN'),async()=>({...INFO,protocolVersion:2}));await assert.rejects(()=>bad.info(),/不兼容/);
});
function setup(mode:'spell'|'file'='spell',responsePatch:Record<string,unknown>={}){
 const c=ctx(),req:Request={messageId:'11',conversation:'group:10001',userId:'900000001',deliveredAt:Date.now(),libraryCommand:{itemId:'asset_001',mode}};let live=true,posts=0,uploads=0;
 const b:Bridge={request:()=>live?req:null,sendLibraryFile:async()=>{uploads++;return {status:'sent',detail:'fixture ACK'};}};
 const client=new LibraryClient(c.cfg,()=>c.secret('VRC_LIBRARY_API_TOKEN'),async(u,m,_t,body)=>{if(u.pathname.endsWith('/info'))return INFO;if(m==='DELETE')return {status:'revoked'};posts++;if(u.pathname.endsWith('/spells'))return {status:'ready',id:'spell_001',itemId:'asset_001',spell:'星光·猫耳·奶茶·流星',expiresAt:new Date(Date.now()+604799000).toISOString(),unlockSeconds:604800,multiUse:true,visibilityRequired:true,...responsePatch};assert.equal((body as any).audience.conversation,'group:10001');return {status:'ready',id:'share_001',deliveryUrl:'https://nas.test/coopanion-download/fixture',sizeBytes:1024,fileName:'asset.zip',sha256:'a'.repeat(64),expiresAt:new Date(Date.now()+110*1000).toISOString(),...responsePatch};});
 const journal=new Journal(join(c.dataDir,'sharing.json')),shares=new Sharing(c.cfg,client,journal,()=>b);
 return {c,req,b,shares,journal,client,counters:()=>({posts,uploads}),end:()=>{live=false;}};
}
test('empty allowlists, unauthorized users, wrong intent and stale messages block sharing before network access',async()=>{
 const mutations:Array<(x:ReturnType<typeof setup>)=>void>=[x=>{x.req.conversation='private:900000001';x.c.cfg.shareUsers='';},x=>{x.req.userId='99999';x.req.conversation='private:99999';x.c.cfg.queryConversations=x.c.cfg.shareConversations='private:99999';},x=>{x.c.cfg.shareConversations='';},x=>{x.req.libraryCommand=undefined;},x=>{x.req.libraryCommand!.mode='file';},x=>{x.req.deliveredAt=0;},x=>{x.c.cfg.queryConversations='';},x=>{x.c.cfg.sharingEnabled=false;}];
 for(const mutate of mutations){
  const x=setup();mutate(x);await assert.rejects(()=>x.shares.send('11','asset_001','spell'));assert.deepEqual(x.counters(),{posts:0,uploads:0});
 }
 assert.throws(()=>authorize(ctx({queryConversations:''}).cfg,undefined,'11'));
});
test('spell generation does not send QQ; file mode acknowledges upload and durable records prevent replay across restarts',async()=>{
 const x=setup(),link=await x.shares.send('11','asset_001','spell');assert.equal(link.sent,false);assert.equal(link.status,'ready');assert.equal(link.to,'group:10001');assert.equal(x.counters().uploads,0);
 const y=setup('file');y.c.cfg.shareUsers='';const sent=await y.shares.send('11','asset_001','file');assert.equal(sent.sent,true);assert.deepEqual(y.counters(),{posts:1,uploads:1});
 const restarted=new Sharing(y.c.cfg,y.client,new Journal(join(y.c.dataDir,'sharing.json')),()=>y.b);await restarted.send('11','asset_001','file');assert.deepEqual(y.counters(),{posts:1,uploads:1});
 assert.doesNotMatch(readFileSync(join(y.c.dataDir,'sharing.json'),'utf8'),/fixture-secret-token|https:|coopanion-download/);
 await y.shares.revoke('share_001');assert.equal(y.journal.all()[0].status,'revoked');
});
test('concurrent send, untrusted ticket URL, size excess and uncertain upload never cause a second upload',async()=>{
 const x=setup('file');await Promise.all([x.shares.send('11','asset_001','file'),x.shares.send('11','asset_001','file')]);assert.deepEqual(x.counters(),{posts:1,uploads:1});
 for(const patch of [{deliveryUrl:'https://evil.test/coopanion-download/a'},{deliveryUrl:'https://nas.test/api/accounts'},{sizeBytes:200*1024**2},{fileName:'../../secret.zip'},{status:'pending'},{expiresAt:new Date(Date.now()+3600000).toISOString()}]){
  const y=setup('file',patch);await assert.rejects(()=>y.shares.send('11','asset_001','file'));await y.shares.send('11','asset_001','file');assert.deepEqual(y.counters(),{posts:1,uploads:0});
 }
 const y=setup('file');y.b.sendLibraryFile=async()=>({status:'unknown',detail:'timeout'});const result=await y.shares.send('11','asset_001','file');assert.equal(result.sent,false);assert.equal(result.status,'unknown');
});
test('authorization is rechecked after waiting for the library; query tools require a current QQ event',async()=>{
 const c=ctx(),r:Request={messageId:'12',userId:'900000001',conversation:'group:10001',deliveredAt:Date.now()};let live=true;const globals=globalThis as Record<symbol,unknown>;globals[QQ_BRIDGE]={request:()=>live?r:null};
 const w=new LibraryWorld(c,async u=>{if(u.pathname.endsWith('/info'))return INFO;live=false;return pageFixture();});
 try{const tool=w.tools().find(t=>t.name==='vrclibrary_search')!;assert.equal((await tool.handler({message_id:'12'},{} as never) as any).failed,true);live=true;c.cfg.queryConversations='';assert.equal((await tool.handler({message_id:'12'},{} as never) as any).failed,true);}finally{delete globals[QQ_BRIDGE];}
});

test('magic spell requires its own switch and server capability; never returns an internal URL or persists the spell',async()=>{
 const x=setup('spell'),result=await x.shares.send('11','asset_001','spell');assert.equal(result.sent,false);assert.equal((result as any).spell,'星光·猫耳·奶茶·流星');assert.equal((result as any).unlockSeconds,604800);assert.equal((result as any).multiUse,true);assert.doesNotMatch(JSON.stringify(result),/https?:|deliveryUrl/);
 assert.doesNotMatch(readFileSync(join(x.c.dataDir,'sharing.json'),'utf8'),/星光|猫耳|奶茶|流星|fixture-secret-token/);
 await x.shares.send('11','asset_001','spell');assert.deepEqual(x.counters(),{posts:1,uploads:0});
 const off=setup('spell');off.c.cfg.spellEnabled=false;await assert.rejects(()=>off.shares.send('11','asset_001','spell'));assert.equal(off.counters().posts,0);
 const removed=setup('file');await assert.rejects(()=>removed.shares.send('11','asset_001','link'),/已移除/);assert.equal(removed.counters().posts,0);
 const c=ctx(),b:Bridge={request:()=>({messageId:'1',userId:'900000001',conversation:'group:10001',deliveredAt:Date.now(),libraryCommand:{itemId:'asset_001',mode:'spell'}})};let writes=0;
 const client=new LibraryClient(c.cfg,()=>c.secret('VRC_LIBRARY_API_TOKEN'),async(_u,m)=>{if(m==='POST')writes++;return {...INFO,capabilities:['share']};});
 await assert.rejects(()=>new Sharing(c.cfg,client,new Journal(join(c.dataDir,'cap.json')),()=>b).send('1','asset_001','spell'),/未开放能力：spell/);assert.equal(writes,0);
 for(const patch of [{unlockSeconds:3600},{multiUse:false},{visibilityRequired:false},{itemId:'other'},{spell:'not-a-magic-spell'},{expiresAt:new Date(Date.now()+8*86400000).toISOString()}]){const y=setup('spell',patch);await assert.rejects(()=>y.shares.send('11','asset_001','spell'));assert.doesNotMatch(JSON.stringify(y.journal.all()),/星光|猫耳|奶茶|流星/);}
});
