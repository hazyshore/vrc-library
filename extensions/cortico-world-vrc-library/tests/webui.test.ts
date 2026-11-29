import {test} from 'node:test';
import assert from 'node:assert/strict';
// @ts-expect-error Shared jsdom runtime has no colocated declarations for this direct path.
import {JSDOM} from '@host/jsdom';
import webui,{bytes} from '../src/webui.ts';
import type {WebUiPanelContext} from 'cortico/web/shared/client-panel.ts';
import {ITEM,pageFixture,freeFixture,statsFixture} from './fixtures.ts';
const wait=async(check:()=>boolean)=>{for(let n=0;n<200;n++){if(check())return;await new Promise(r=>setTimeout(r,5));}throw Error('UI timed out');};
test('native panels keep form styling, safe text, unknown capacity, secrets and today/latest semantics',async()=>{
 const dom=new JSDOM('<main></main>');const old={document:globalThis.document,AbortController:globalThis.AbortController};Object.assign(globalThis,{document:dom.window.document,AbortController:dom.window.AbortController});
 try{for(const panel of ['connection','search','freebies','stats','sharing'] as const){const root=dom.window.document.querySelector('main')!;root.replaceChildren();const ac=new dom.window.AbortController();const calls:{method:string;args:any}[]=[];
  const ctx={root,signal:ac.signal,invoke:async(method:string,args:any[])=>{calls.push({method,args});if(method==='detail')return {...ITEM,boothId:'1234567',title:'<img src=x onerror=alert(1)>'};if(method==='state')return panel==='sharing'?{entries:[]}:{configured:true,baseUrl:'http://nas.test:18891/',allowHttp:true,qqFilesSupported:true};if(panel==='search')return pageFixture();if(panel==='freebies')return freeFixture();if(panel==='stats')return {...statsFixture(),sizeBytes:null};return {saved:true};},invokeBinary:async()=>new Blob([new Uint8Array([137,80,78,71,13,10,26,10])],{type:'image/png'}),setConfig:async()=>''} as unknown as WebUiPanelContext;
  await webui.panels[panel].mount(ctx);
  const click=async(label:string)=>{const b=[...root.querySelectorAll('button')].find(b=>b.textContent===label)!;assert.ok(b);b.click();await wait(()=>!b.disabled);};
  if(panel==='connection'){assert.equal(root.querySelector('input[aria-label="下载链接入口"]'),null);assert.doesNotMatch(root.textContent!,/临时链接|下载链接入口/);assert.match(root.textContent!,/咒语 7 天内有效/);assert.equal((root.querySelector('input[type=checkbox]') as HTMLInputElement).checked,true);assert.equal((root.querySelector('input[type=password]') as HTMLInputElement).value,'');await click('保存连接');assert.equal(calls.some(c=>c.method==='token'),false);}
  if(panel==='search'){await click('查询素材');await click('查看商品介绍');assert.ok(root.textContent?.includes('<img src=x onerror=alert(1)>'));assert.equal(root.querySelector('img'),null);await click('查看商品图');assert.match(root.querySelector('img')!.src,/^blob:/);}
  if(panel==='freebies'){await click('查询免费鸡蛋');assert.match(root.textContent!,/未必是该日新增|不代表今日新增/);}
  if(panel==='stats'){await click('读取统计');assert.match(root.textContent!,/未知/);}
  assert.match(root.querySelector('style')!.textContent!,/vrc-root input/);ac.abort();
 }}finally{Object.assign(globalThis,old);dom.window.close();}
 assert.equal(bytes(null),'未知');assert.equal(bytes(0),'0 B');
});
