import {test} from 'node:test';
import assert from 'node:assert/strict';
import {LibraryWorld} from '../src/world.ts';
import {boothReference,item,page} from '../src/protocol.ts';
import {QQ_BRIDGE,type Bridge} from '../src/sharing.ts';
import {ctx,INFO,ITEM,pageFixture} from './fixtures.ts';

test('QQ search retains exact BOOTH source evidence and normalizes numbers and official URLs without extra detail requests',async()=>{
 const g=globalThis as any,previous=g[QQ_BRIDGE],seen:URL[]=[];
 const b:Bridge={request:()=>({messageId:'11',conversation:'private:900000001',userId:'900000001',deliveredAt:Date.now()})};g[QQ_BRIDGE]=b;
 try{const raw={...ITEM,title:'Studio release',sourceUrl:undefined,description:undefined,match:'source'};
  const w=new LibraryWorld(ctx(),async u=>{seen.push(u);if(u.pathname.endsWith('/info'))return INFO;assert.ok(u.pathname.endsWith('/search'));assert.equal(u.searchParams.get('query'),'https://booth.pm/ja/items/1234567');return {...pageFixture(),items:[raw]};});
  const search=w.tools().find(t=>t.name==='vrclibrary_search')!;
  for(const query of ['1234567','booth号为1234567','https://booth.pm/en/items/1234567?from=test','https://shop.booth.pm/items/1234567']){
   const result=JSON.parse(await (search.handler as any)({message_id:'11',query},{signal:new AbortController().signal}));
   assert.equal(result.lookup.status,'exact_match');assert.deepEqual(result.lookup.exactMatchItemIdsOnPage,[ITEM.id]);assert.equal(result.lookup.boothId,'1234567');
   assert.equal(result.items[0].match,'source');assert.equal(result.items[0].id,ITEM.id);assert.equal(result.items[0].boothId,'1234567');assert.equal(result.items[0].sourceUrl,'https://booth.pm/ja/items/1234567');assert.doesNotMatch(JSON.stringify(result),/nasPath|password|description/);
  }
  assert.equal(seen.filter(u=>u.pathname.endsWith('/search')).length,1);assert.equal(seen.length,2);
 }finally{if(previous===undefined)delete g[QQ_BRIDGE];else g[QQ_BRIDGE]=previous;}
});

test('keyword matches, missing evidence and empty visible scope stay distinct from verified source matches',()=>{
 const raw={...ITEM,sourceUrl:undefined,match:'keyword'},fixture={...pageFixture(),items:[raw]};
 const uncertain=page(fixture,6,'1234567');assert.equal(uncertain.lookup?.status,'unverified');assert.equal(uncertain.items[0].boothId,undefined);assert.equal(uncertain.items[0].match,'keyword');assert.deepEqual(uncertain.lookup?.exactMatchItemIdsOnPage,[]);
 assert.equal(page({...fixture,items:[],total:0},6,'1234567').lookup?.status,'not_found_in_visible_scope');
 assert.equal(page({...fixture,items:[],total:8,nextCursor:'next'},6,'1234567').lookup?.status,'unverified');
 assert.equal(page({...fixture,items:[{...raw,match:'invented'}]},6,'1234567').items[0].match,undefined);
 assert.equal(page({...fixture,items:[{...raw,match:'source'}]},6,'1234567').lookup?.status,'exact_match');
 assert.throws(()=>page({...fixture,items:[{...ITEM,match:'source',sourceUrl:'https://booth.pm/ja/items/7654321'}]},6,'1234567'),/不一致/);
 assert.equal(page(pageFixture(),6,'1234567').lookup?.status,'exact_match');assert.equal(item(ITEM,true).boothId,'1234567');
});

test('BOOTH recognition does not treat lookalike domains, credentials, paths or arbitrary URLs as product evidence',()=>{
 for(const query of ['https://booth.pm.evil.test/items/1234567','https://booth.pm@evil.test/items/1234567','https://user:pass@booth.pm/items/1234567','https://example.test/items/1234567','file:///items/1234567','123','dress 1234567','https://booth.pm/items/1234567/other'])assert.equal(boothReference(query),undefined);
 const result=page({...pageFixture(),items:[{...ITEM,sourceUrl:'https://booth.pm.evil.test/items/1234567',match:'keyword'}]},6,'1234567');assert.equal(result.lookup?.status,'unverified');assert.equal(result.items[0].boothId,undefined);
});
