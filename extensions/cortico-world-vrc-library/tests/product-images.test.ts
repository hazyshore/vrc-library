import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {ProductImages,readProductRemote,type RemoteImageRead} from '../src/product-images.ts';
import {LibraryWorld} from '../src/world.ts';
import {QQ_BRIDGE,type Bridge} from '../src/sharing.ts';
import {ctx,INFO,ITEM} from './fixtures.ts';
const PNG=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/9XkAAAAASUVORK5CYII=','base64');
const url='https://booth.pximg.net/product-cover.png';
const metadata=(patch:Record<string,unknown>={})=>({bytes:Buffer.from(JSON.stringify({id:1234567,images:[{original:url},{original:url+'?second'}],...patch})),mime:'application/json'});

test('product image fetch is source-bound, bounded and cached; it never accepts an arbitrary product URL or raw path',async()=>{
 const calls:URL[]=[];const read:RemoteImageRead=async u=>{calls.push(u);return u.hostname==='booth.pm'?metadata():{bytes:PNG,mime:'image/png'};};const images=new ProductImages(read);
 const a=await images.get(ITEM),b=await images.get(ITEM);assert.deepEqual(a.bytes,PNG);assert.equal(a.mime,'image/png');assert.equal(a.boothId,'1234567');assert.equal(a.index,1);assert.equal(a.count,2);assert.equal(calls.length,2);assert.deepEqual(a.bytes,b.bytes);assert.equal(calls[0].href,'https://booth.pm/ja/items/1234567.json');assert.equal(calls[1].href,url);
 a.bytes[0]=0;assert.equal((await images.get(ITEM)).bytes[0],137);
 await assert.rejects(()=>images.get({...ITEM,sourceUrl:'https://booth.pm.evil.test/items/1234567'}),/没有已确认/);assert.equal(calls.length,2);
 await assert.rejects(()=>images.get(ITEM,0));await assert.rejects(()=>images.get(ITEM,6));
 images.clear();await images.get(ITEM);assert.equal(calls.length,4);
});

test('mismatched products, unapproved image hosts, missing images and non-image content cannot become attachments',async()=>{
 for(const patch of [{id:7654321},{images:[]},{images:[{original:'http://127.0.0.1/private'}]},{images:[{original:'https://booth.pximg.net.evil.test/image.png'}]},{images:[{original:'https://user:pass@booth.pximg.net/image.png'}]}]){let downloads=0;const p=new ProductImages(async u=>{if(u.hostname==='booth.pm')return metadata(patch);downloads++;return {bytes:PNG,mime:'image/png'};});await assert.rejects(()=>p.get(ITEM));assert.equal(downloads,0);}
 for(const result of [{bytes:Buffer.from('<svg>unsafe</svg>'),mime:'image/svg+xml'},{bytes:Buffer.from('<html>login</html>'),mime:'image/png'},{bytes:PNG,mime:'image/jpeg'},{bytes:Buffer.alloc(8*1024*1024+1),mime:'image/png'}]){const p=new ProductImages(async u=>u.hostname==='booth.pm'?metadata():result);await assert.rejects(()=>p.get(ITEM),/类型无效|上限/);}
 const p=new ProductImages(async()=>metadata());await assert.rejects(()=>p.get(ITEM,3),/没有第 3 张/);
});

test('public image HTTP transport sends no credential, does not follow redirects, bounds bodies and supports cancellation',async()=>{
 let mode='ok',requests=0;const server=createServer((req,res)=>{requests++;assert.equal(req.headers.authorization,undefined);assert.equal(req.headers.cookie,undefined);
  if(mode==='redirect'){res.writeHead(302,{location:'http://127.0.0.1/private'});res.end();return;}
  if(mode==='chunked'){res.writeHead(200,{'content-type':'image/png'});res.write(Buffer.alloc(8));res.end(Buffer.alloc(8));return;}
  if(mode==='large'){res.writeHead(200,{'content-length':1000});res.end('small');return;}
  res.writeHead(200,{'content-type':'image/png'});res.end(PNG);
 });await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const u=new URL('http://127.0.0.1:'+(server.address() as any).port+'/image');
 try{assert.deepEqual((await readProductRemote(u,1000)).bytes,PNG);mode='redirect';await assert.rejects(()=>readProductRemote(u,1000),/302/);assert.equal(requests,2);mode='large';await assert.rejects(()=>readProductRemote(u,10));mode='chunked';await assert.rejects(()=>readProductRemote(u,10));const ac=new AbortController();ac.abort();await assert.rejects(()=>readProductRemote(u,1000,ac.signal));}
 finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});

test('image tool returns a native attachment for the current authorized conversation; it does not require or grant material sharing',async()=>{
 const g=globalThis as any,previous=g[QQ_BRIDGE];let active=true,reads=0;
 g[QQ_BRIDGE]={request:()=>active?{messageId:'11',conversation:'private:900000001',userId:'900000001',deliveredAt:Date.now()}:null} satisfies Bridge;
 try{const images=new ProductImages(async u=>{reads++;return u.hostname==='booth.pm'?metadata():{bytes:PNG,mime:'image/png'};});
  const w=new LibraryWorld(ctx({sharingEnabled:false,fileEnabled:false,spellEnabled:false}),async u=>u.pathname.endsWith('/info')?INFO:ITEM,images),tool=w.tools().find(t=>t.name==='vrclibrary_product_image')!;
  assert.equal(tool.barrierAfter,true);const call=(mid='11')=>(tool.handler as any)({message_id:mid,id:ITEM.id},{signal:new AbortController().signal});
  const result=await call();assert.equal(result.blobs[0].mime,'image/png');assert.deepEqual(result.blobs[0].bytes,PNG);const receipt=JSON.parse(result.text);assert.equal(receipt.to,'private:900000001');assert.equal(receipt.sent,false);assert.equal(receipt.boothId,'1234567');assert.doesNotMatch(result.text,/base64|nasPath|password|API_TOKEN/);
  active=false;assert.equal((await call()).failed,true);assert.equal(reads,2);
 }finally{if(previous===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=previous;}
});

test('revoked query permission during product download prevents attachment delivery',async()=>{
 const g=globalThis as any,previous=g[QQ_BRIDGE],c=ctx();g[QQ_BRIDGE]={request:()=>({messageId:'11',conversation:'private:900000001',userId:'900000001',deliveredAt:Date.now()})} satisfies Bridge;
 try{const images=new ProductImages(async u=>{if(u.hostname==='booth.pm')return metadata();c.cfg.queryConversations='';return {bytes:PNG,mime:'image/png'};});const w=new LibraryWorld(c,async u=>u.pathname.endsWith('/info')?INFO:ITEM,images),tool=w.tools().find(t=>t.name==='vrclibrary_product_image')!;const result=await (tool.handler as any)({message_id:'11',id:ITEM.id},{signal:new AbortController().signal});assert.equal(result.failed,true);assert.equal(result.blobs,undefined);}
 finally{if(previous===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=previous;}
});
