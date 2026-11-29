import {mkdtempSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join} from 'node:path';
import {pathToFileURL} from 'node:url';
import type {WorldContext} from 'cortico/world.ts';
import {DEFAULTS,type LibraryConfig} from '../src/config.ts';

export function loadQQWorld(kind: 'economy' | 'paced') {
  const directory = kind === 'economy' ? process.env.VRC_QQ_ECONOMY_ROOT : process.env.VRC_QQ_PACED_ROOT;
  if (!directory) throw Error('Run the QQ adapter tests with npm run test:qq.');
  return import(pathToFileURL(join(directory, 'dist', 'index.js')).href);
}
export const NOW=()=>new Date().toISOString();
export const INFO={protocolVersion:1,authentication:'bearer',libraryVersion:'fixture',capabilities:['search','detail','stats','freebies','facets','share','spell'],serverTime:NOW()};
export const ITEM={id:'asset_001',title:'Maya 星月连衣裙',kind:'pair',category:'衣服',avatars:['Maya'],tags:['dress'],sizeBytes:40*1024*1024,fileCount:1,shareAllowed:true,description:'商品介绍：这是测试数据。',files:[{id:'file_001',name:'Maya_Dress.zip',sizeBytes:40*1024*1024}],sourceUrl:'https://booth.pm/ja/items/1234567',nasPath:'/secret/nas/path',passwords:['never show']};
export function pageFixture(){return {items:[ITEM],total:1,nextCursor:null,asOf:NOW(),scanning:false};}
export function statsFixture(){return {itemCount:1280,fileCount:1536,sizeBytes:72*1024**3,scope:'visible',sizeDefinition:'visible_unique_file_entries',asOf:NOW(),scanning:false};}
export function freeFixture(period='today'){return {period,date:new Date().toISOString().slice(0,10),timezone:'UTC',dateMeaning:period==='today'?'available_checked_on_date':'latest',asOf:NOW(),items:[{id:'1234567',title:'Maya 星星发饰',shop:'示例店铺',productUrl:'https://booth.pm/ja/items/1234567',freeStatus:'partial',priceLabel:'¥0 / 支援版 ¥100',publishedAt:null,endsAt:null,inLibrary:false}],total:1,nextCursor:null};}
export function ctx(patch:Partial<LibraryConfig>={}):WorldContext<LibraryConfig>{const dir=mkdtempSync(join(tmpdir(),'vrc-library-'));const secrets:Record<string,string>={VRC_LIBRARY_API_TOKEN:'fixture-secret-token'};const cfg={...DEFAULTS,baseUrl:'https://nas.test/',queryConversations:'private:900000001,group:10001',shareConversations:'private:900000001,group:10001',shareUsers:'900000001',sharingEnabled:true,fileEnabled:true,spellEnabled:true,...patch};return {id:'vrclibrary',cfg,timezone:'UTC',botName:'Coo',botDir:dir,packageDir:dir,dataDir:dir,repoRoot:dir,secret:k=>secrets[k]||'',storeSecret:(k,v)=>{secrets[k]=v;},persist:patch=>Object.assign(cfg,patch),restart:async()=>{}};}
