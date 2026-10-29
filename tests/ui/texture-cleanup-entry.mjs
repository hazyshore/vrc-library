// 只用本机模拟后端验证桌面入口，不启动 Unity、不写 request.json 或用户工程。
import {createServer} from 'node:http';
import {readFileSync,writeFileSync,mkdirSync} from 'node:fs';
import {launchBrowser,openPage,sleep} from './cdp.mjs';

const html=readFileSync(new URL('../../desktop/modinfo.html',import.meta.url));
const project='C:/Temporary Fixture/Avatar';
let unityOpen=true,oldPlugin=false,calls=[];
const server=createServer(async(req,res)=>{
  const url=new URL(req.url,'http://localhost');
  if(url.pathname==='/modinfo'){res.setHeader('Content-Type','text/html; charset=utf-8');res.end(html);return;}
  res.setHeader('Content-Type','application/json');
  if(url.pathname==='/api/mod/projects'){res.end(JSON.stringify({projects:[{Name:'临时验证工程',Path:project}]}));return;}
  if(url.pathname==='/api/mod/state'){res.end(JSON.stringify({current:{path:project}}));return;}
  if(url.pathname==='/api/modinfo'){
    res.end(JSON.stringify({project:{name:'临时验证工程',path:project},unityOpen,plugin:oldPlugin?'0.10.0':'0.11.0',latest:'0.11.0',key:'fixture',report:{scene:'测试场景',time:Math.floor(Date.now()/1000),avatars:[],scenes:[]}}));return;
  }
  if(url.pathname==='/api/modinfo/texture-cleanup'){
    let body='';for await(const c of req)body+=c;
    calls.push({method:req.method,header:req.headers['x-vrc-desktop'],body:JSON.parse(body)});
    if(oldPlugin){res.statusCode=409;res.end(JSON.stringify({error:'请先安装或更新 Unity 插件到 0.11.0 以上'}));return;}
    res.end('{"ok":true}');return;
  }
  res.statusCode=404;res.end('{}');
});
await new Promise(r=>server.listen(0,'127.0.0.1',r));
const browser=await launchBrowser(9490+Math.floor(Math.random()*50));
const page=await openPage(browser.port);
const check=(v,msg)=>{if(!v)throw new Error(msg);console.log('✓ '+msg);};
try{
  await page.device({width:1280,height:800});
  await page.goto('http://127.0.0.1:'+server.address().port+'/modinfo');
  for(let n=0;n<30&&await page.eval('return $("textureCleanup").disabled');n++)await sleep(100);
  check(await page.eval('return !$("textureCleanup").disabled'),'Unity 打开时入口可用');
  await page.eval('$("textureCleanup").click();return true;');
  for(let n=0;n<30&&calls.length===0;n++)await sleep(100);
  check(calls.length===1&&calls[0].header==='1'&&calls[0].body.path===project&&Object.keys(calls[0].body).length===1,'入口只提交打开窗口请求，不提交删除清单');
  for(let n=0;n<30&&!await page.eval('return $("toast").textContent.includes("工程瘦身")');n++)await sleep(100);
  check(await page.eval('return $("toast").textContent.includes("工程瘦身")'),'成功后提示到 Unity 窗口操作');
  oldPlugin=true;
  await page.eval('$("textureCleanup").click();return true;');
  for(let n=0;n<30&&!await page.eval('return $("toast").textContent.includes("0.11.0")');n++)await sleep(100);
  check(await page.eval('return $("toast").textContent.includes("0.11.0")'),'旧插件的更新提示可见');
  unityOpen=false;
  await page.eval('await poll();return true;');
  check(await page.eval('return $("textureCleanup").disabled'),'Unity 未打开时入口禁用');
  unityOpen=true;oldPlugin=false;
  await page.eval('await poll();return true;');
  for(let n=0;n<35&&await page.eval('return $("toast").classList.contains("show")');n++)await sleep(100);
  check(page.errors.length===0,'页面没有脚本错误');
  mkdirSync(new URL('../../build/texture-cleanup/',import.meta.url),{recursive:true});
  writeFileSync(new URL('../../build/texture-cleanup/desktop-entry.png',import.meta.url),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
}finally{await page.send('Page.close');page.close();await browser.close();server.close();}
