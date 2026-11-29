import test from 'node:test';import assert from 'node:assert/strict';import{rmSync}from'node:fs';import{resolve,sep}from'node:path';import{tmpdir}from'node:os';
import{LibraryWorld}from'../src/world.ts';import{QQ_BRIDGE}from'../src/sharing.ts';import{ctx,INFO}from'./fixtures.ts';
test('connection lamps validate authenticated protocol, recover, and never imply QQ permission or send files',async()=>{
 const c=ctx(),before=JSON.stringify(c.cfg),g=globalThis as any,previous=g[QQ_BRIDGE];let fail=false,calls=0,connected=true,sends=0;
 g[QQ_BRIDGE]={status:()=>({connected,conversations:[]}),sendLibraryFile:()=>{sends++;throw Error('must not send');}};
 const w=new LibraryWorld(c,async u=>{calls++;assert(u.pathname.endsWith('/info'));if(fail)throw Error('service unavailable');return INFO;});
 try{
  assert.equal(w.webUi().lamps?.length,2);assert.equal(calls,0);await w.start();assert.deepEqual(w.webUi().lamps?.map(l=>l.state),['online','online']);
  fail=true;await assert.rejects(w.webUi().invoke!('connection','check',[]));assert.equal(w.webUi().lamps?.[0].state,'error');
  fail=false;await w.webUi().invoke!('connection','check',[]);assert.equal(w.webUi().lamps?.[0].state,'online');
  connected=false;assert.equal(w.webUi().lamps?.[1].state,'error');connected=true;delete g[QQ_BRIDGE].sendLibraryFile;assert.equal(w.webUi().lamps?.[1].state,'error');delete g[QQ_BRIDGE];assert.equal(w.webUi().lamps?.[1].state,'offline');
  c.storeSecret('VRC_LIBRARY_API_TOKEN','');assert.equal(w.webUi().lamps?.[0].state,'offline');assert.equal(sends,0);assert.equal(JSON.stringify(c.cfg),before);
 }finally{await w.stop();if(previous===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=previous;const path=resolve(c.dataDir);if(!path.startsWith(resolve(tmpdir())+sep))throw Error('Unexpected test directory');rmSync(path,{recursive:true,force:true});}
});
