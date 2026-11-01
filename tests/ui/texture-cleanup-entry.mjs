// 只用本机模拟后端验证桌面版「Unity 工程 → 管理 → 工程瘦身」面板，不启动 Unity、不写 request.json 或用户工程。
import {createServer} from 'node:http';
import {readFileSync,writeFileSync,mkdirSync} from 'node:fs';
import {launchBrowser,openPage,sleep} from './cdp.mjs';

const html=readFileSync(new URL('../../desktop/projects.html',import.meta.url));
const modinfo=readFileSync(new URL('../../desktop/modinfo.html',import.meta.url),'utf8');
const project='C:/Temporary Fixture/Avatar';
const G=(c)=>c.repeat(32);
// 候选链：a.prefab → b.mat → c.png（互相引用，同一关联组）；另有场景在用、其它保留各一个
const rows=[
  {path:'Assets/Unused/a.prefab',guid:G('a'),kind:'预制体',reason:'场景与保护根不可达',bytes:1000,group:1,groupSize:3,candidate:true,sceneUsed:false,deps:[1]},
  {path:'Assets/Unused/b.mat',guid:G('b'),kind:'材质',reason:'场景与保护根不可达',bytes:2000,group:1,groupSize:3,candidate:true,sceneUsed:false,deps:[2]},
  {path:'Assets/Unused/c.png',guid:G('c'),kind:'贴图',reason:'场景与保护根不可达',bytes:3*2**20,group:1,groupSize:3,candidate:true,sceneUsed:false,deps:[]},
  {path:'Assets/Avatar/body.png',guid:G('d'),kind:'贴图',reason:'场景对象 / 环境引用，禁止清理',bytes:4000,group:0,groupSize:0,candidate:false,sceneUsed:true},
  {path:'Assets/Avatar/body.psd',guid:G('e'),kind:'贴图',reason:'自动保护：可编辑源文件',bytes:5000,group:0,groupSize:0,candidate:false,sceneUsed:false},
];
let unityOpen=true,plugin='0.14.0',state={},calls=[],polls=0,previews=[];
// 1x1 的 PNG：只有 a.prefab 的缩略图「已经生成」
const PNG=Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==','base64');
const server=createServer(async(req,res)=>{
  const url=new URL(req.url,'http://localhost');
  if(url.pathname==='/projects'){res.setHeader('Content-Type','text/html; charset=utf-8');res.end(html);return;}
  if(url.pathname==='/modinfo'){res.setHeader('Content-Type','text/html; charset=utf-8');res.end(modinfo);return;}
  if(url.pathname==='/api/mod/projects'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({projects:[{Path:project,Name:'临时验证工程'}]}));return;}
  if(url.pathname==='/api/modinfo/assets'){res.setHeader('Content-Type','application/json');res.end(JSON.stringify({server:'http://nas.test/',files:9,items:[{id:'a1',title:'衣服',booth:'123',shop:'店A',price:'¥ 500',hits:9},{id:'b&2',title:'头发',shop:'店B',price:'¥ 0',hits:1},{id:'c3',title:'鞋',imported:true}]}));return;}
  res.setHeader('Content-Type','application/json');
  if(url.pathname==='/api/projects'){res.end(JSON.stringify({projects:[{name:'临时验证工程',path:project,exists:true,unity:'2022.3.22f1',kind:'avatars',packages:[]}]}));return;}
  if(url.pathname==='/api/cleanup/state'){
    polls++;
    // 插件接到请求后过一会才更新状态
    if(state.next&&polls>=state.after){Object.assign(state,state.next);delete state.next;}
    const out={...state,unityOpen,plugin,minPlugin:'0.14.0'};delete out.next;delete out.after;
    if(url.searchParams.get('rows')==='0')delete out.rows;
    res.end(JSON.stringify(out));return;
  }
  if(url.pathname==='/api/cleanup/thumb'){if(url.searchParams.get('guid')===G('a')){res.setHeader('Content-Type','image/png');res.end(PNG);}else{res.statusCode=404;res.end();}return;}
  if(url.pathname==='/api/cleanup/file'){res.statusCode=404;res.end();return;}
  if(req.method==='POST'&&url.pathname==='/api/cleanup/preview'){let body='';for await(const c of req)body+=c;previews.push(JSON.parse(body));res.end('{"ok":true}');return;}
  if(req.method==='POST'&&url.pathname.startsWith('/api/cleanup/')){
    let body='';for await(const c of req)body+=c;
    calls.push({path:url.pathname,header:req.headers['x-vrc-desktop'],body:JSON.parse(body)});
    if(url.pathname==='/api/cleanup/scan'){state={id:'scan1',state:'done',rows:[{path:'old'}],next:{id:'scan1',state:'done',rows,groupCount:1,scenes:'测试场景'},after:polls+2};res.end('{"id":"scan1"}');return;}
    if(url.pathname==='/api/cleanup/recycle'){state={...state,next:{id:'scan1',state:'confirming'},after:polls+1};setTimeout(()=>{state={id:'scan1',state:'recycled',done:3,skipped:0,errors:[]};},1500);res.end('{"ok":true}');return;}
  }
  res.statusCode=404;res.end('{}');
});
await new Promise(r=>server.listen(0,'127.0.0.1',r));
const browser=await launchBrowser(9490+Math.floor(Math.random()*50));
const page=await openPage(browser.port);
const check=(v,msg)=>{if(!v)throw new Error(msg);console.log('✓ '+msg);};
const until=async(js,ms=6000)=>{for(let n=0;n<ms/100;n++){if(await page.eval('return '+js))return true;await sleep(100);}return false;};
try{
  check(!modinfo.includes('id="textureCleanup"'),'改模信息里不再放工程瘦身按钮');
  await page.device({width:1280,height:860});
  await page.goto('http://127.0.0.1:'+server.address().port+'/modinfo?page=assets&path='+encodeURIComponent(project));
  check(await until('document.querySelectorAll(".agrid .acard").length===3'),'素材清单是卡片网格');
  check(await page.eval(`return $('aBoard').disabled&&!$('aCopy').disabled&&creditsText().includes('头发');`),'没选时不能发送，署名含全部');
  check(await page.eval(`document.querySelectorAll('.acover input')[1].click();const n=$('aBoard').textContent,u=new URL(boardLink());return n==='发送到搭配图（1）'&&u.searchParams.getAll('board').join()==='b&2'&&u.hash==='#vrc-desktop'&&!creditsText().includes('衣服')&&csvText().split('\\r\\n').length===3;`),'选中后只发送选中的，署名和 CSV 跟着变');
  check(await page.eval(`$('aAll').click();const all=picked().length===3&&$('aAll').textContent==='全不选';$('aAll').click();return all&&!picked().length&&$('aBoard').disabled;`),'全选和全不选');
  await page.goto('http://127.0.0.1:'+server.address().port+'/projects');
  for(let n=0;n<60;n++){try{if(await page.eval('return typeof openSlim==="function"&&!!document.getElementById("dSlim")'))break;}catch{}await sleep(100);}
  check(await page.eval('return !!$("dSlim")'),'管理抽屉里有「工程瘦身」');
  check(await page.eval(`const saved=projects;projects=[{name:'a',path:'A',exists:true},{name:'b',path:'B',exists:false,error:'文件夹不在了'},{name:'c',path:'C',exists:true}];render();const card=(i)=>document.querySelector('[data-proj="'+i+'"]');const ok=card(1).querySelector('[data-forget]')&&!card(1).querySelector('[data-manage]')&&!card(0).querySelector('[data-forget]')&&!card(0).querySelector('[data-top]')&&card(2).querySelector('[data-top]');const real=window.fetch,bodies=[];window.fetch=async(u,o)=>{bodies.push([String(u),JSON.parse(o?.body||'{}')]);return new Response('{"ok":true,"projects":[]}');};card(1).querySelector('[data-forget]').click();const armed=!bodies.length&&card(1).querySelector('[data-forget]').textContent.includes('确认');card(1).querySelector('[data-forget]').click();await new Promise(r=>setTimeout(r,50));const removed=bodies[0]?.[0]==='/api/project/remove'&&bodies[0][1].path==='B';window.fetch=real;projects=saved;render();return ok&&armed&&removed;`),'工程文件夹不在时卡片上能移除，点两下确认');
  check(await page.eval(`const saved=projects;projects=[{name:'a',path:'A',exists:true},{name:'b',path:'B',exists:true},{name:'c',path:'C',exists:true}];render();const real=window.fetch,bodies=[];window.fetch=async(u,o)=>{bodies.push(JSON.parse(o.body));return new Response('{"ok":true}');};const names=()=>projects.map(p=>p.path).join('');document.querySelector('[data-top="2"]').click();const top=names()==='CAB';const fire=(type,el,y)=>{const e=new DragEvent(type,{bubbles:true,cancelable:true,clientY:y,dataTransfer:new DataTransfer()});el.dispatchEvent(e);};const card=(i)=>document.querySelector('[data-proj="'+i+'"]');fire('dragstart',document.querySelector('[data-grip="0"]'),0);const r=card(2).getBoundingClientRect();fire('dragover',card(2),r.bottom-1);const mark=card(2).classList.contains('drop-after');fire('drop',card(2),r.bottom-1);fire('dragend',$('list'),0);const dragged=names()==='ABC';await new Promise(r=>setTimeout(r,30));window.fetch=real;projects=saved;render();return top&&mark&&dragged&&bodies.length===2&&bodies[1].paths.join('')==='ABC';`),'工程能置顶，也能拖动排序，顺序会保存');
  check(await page.eval(`const net="e: fetching remote repo 'https://vpm.anatawa12.com/vpm.json': error sending request for url (https://vpm.anatawa12.com/vpm.json) (client error (Connect))\\ne: fetching remote repo 'https://packages.vrchat.com/official?download': error sending request";const t=opWhy(net);return t.includes('网络')&&t.includes('packages.vrchat.com')&&t.length<120&&opWhy('no matching package not found')==='no matching package not found';`),'连不上仓库时说明是网络问题，其它错误原样显示');
  check(await page.eval(`const real=window.fetch,bodies=[];window.fetch=async(u,o)=>{if(String(u).includes('/api/project/op')){const b=JSON.parse(o.body);bodies.push(b);if(b.name==='bad.pkg')return new Response(JSON.stringify({error:'no matching package not found'}),{status:502});}return new Response(JSON.stringify({ok:true,project:mgr.project,outdated:[],requiredBy:{},missing:{}}));};const saved={...mgr};Object.assign(mgr,{path:'p',project:{name:'x',packages:[]},requiredBy:{},outdated:[{package_name:'bad.pkg'},{package_name:'good.pkg'}]});$('dUpAll').click();for(let i=0;i<60&&(queue.running||!bodies.length);i++)await new Promise(r=>setTimeout(r,50));window.fetch=real;delete queue.state[qKey('p','bad.pkg')];Object.assign(mgr,saved);return bodies.length===2&&bodies.every(b=>b.op==='upgrade')&&bodies[1].name==='good.pkg';`),'全部升级逐个进行，一个失败不影响其它');
  check(await page.eval(`const real=window.fetch,bodies=[];window.fetch=async(u,o)=>{if(String(u).includes('/api/project/op'))bodies.push(JSON.parse(o.body));return new Response(JSON.stringify({ok:true,project:mgr.project,outdated:[],requiredBy:{},missing:{}}));};const saved={...mgr};Object.assign(mgr,{path:'p',project:{name:'x',packages:[]},requiredBy:{'a.dep':['b.user']}});await runOp('remove','a.dep');const asked=mgr.confirm==='a.dep'&&bodies.length===0;await runOp('remove','a.dep');await runOp('reinstall','c.other');for(let i=0;i<40&&queue.running;i++)await new Promise(r=>setTimeout(r,50));window.fetch=real;Object.assign(mgr,saved);return asked&&bodies[0]?.op==='remove'&&bodies[0].force===true&&bodies.some(b=>b.op==='reinstall');`),'被依赖的包确认后能卸载，也能重装');
  check(await page.eval(`const job=(log,step)=>({needs:'',job:{kind:'unityVersion',step,running:true,log:[log]}});mig.data=job('a','backup');renderMigration();const box=$('dMig').querySelector('.mig'),pill=box.querySelector('.steps span');mig.data=job('b','backup');renderMigration();const same=$('dMig').querySelector('.mig')===box&&box.querySelector('.steps span')===pill&&$('migLog').textContent==='b';mig.data=job('b','migrate');renderMigration();const moved=$('dMig').querySelector('.mig')===box&&box.querySelector('.steps span.now').textContent.includes('迁移');mig.data=null;renderMigration();return same&&moved&&$('dMig').innerHTML==='';`),'迁移进度刷新时不重建，不会闪');
  check(await page.eval(`mig.data={needs:'unityVersion',unity:'2022.3.6f1',unityVersion:'2022.3.22f1'};renderMigration();const t=$('dMig').textContent;mig.data=null;$('dMig').innerHTML='';return t.includes('2022.3.6f1')&&t.includes('升级到 2022.3.22f1');`),'工程版本低时管理面板提示升级');
  check(await page.eval(`const a=document.createElement('div');a.innerHTML='<div class="row" data-row="pkg.queue"><div class="t"><b>x</b></div><button class="btn primary" data-op="upgrade">升级</button></div>';$('dList')?.appendChild(a);document.body.appendChild(a);const old=mgr.path;mgr.path='p';queue.state[qKey('p','pkg.queue')]={s:'wait',op:'upgrade'};markQueue();const b=a.querySelector('button'),s=getComputedStyle(b),wait=b.textContent==='排队中'&&s.color!==s.backgroundColor&&s.backgroundColor==='rgba(0, 0, 0, 0)';queue.state[qKey('p','pkg.queue')]={s:'fail',op:'upgrade',error:'下载失败\\n第二行'};markQueue();const why=a.querySelector('.why')?.textContent||'';queue.state[qKey('p','pkg.queue')]={s:'wait',op:'upgrade'};markQueue();const gone=!a.querySelector('.why');delete queue.state[qKey('p','pkg.queue')];mgr.path=old;a.remove();return wait&&why.includes('下载失败')&&gone;`),'排队按钮文字看得见，失败原因留在行里，重试时清掉');
  await page.eval(`Object.assign(mgr,{path:${JSON.stringify(project)},project:{name:'临时验证工程'}});openSlim();return true;`);
  check(await until('!$("slimScan").disabled'),'Unity 开着、插件够新时可以扫描');
  check(await page.eval('return $("slimNote").textContent.includes("扫描场景并反选")'),'还没扫描时说明怎么用');
  await page.eval('$("slimScan").click();return true;');
  check(await until('slim.rows.length===5'),'扫描完读到插件写的清单');
  check(calls[0].path==='/api/cleanup/scan'&&calls[0].header==='1'&&Object.keys(calls[0].body).join()==='path','扫描只发工程路径');
  check(await page.eval('return $("slimSum").textContent.includes("3")&&$("slimList").querySelectorAll("input[type=checkbox]").length===3'),'默认只列 3 个候选');
  check(await page.eval('return document.querySelectorAll("#slimList .s-grid .s-card").length===3'),'默认是大图网格');
  for(let n=0;n<30&&!previews.length;n++)await sleep(100);
  check(previews.length&&previews[0].guids.length===3&&previews[0].path===project,'请插件生成这一页的缩略图');
  check(await until('document.querySelector(\'[data-card="0"] img\').naturalWidth===1&&document.querySelectorAll("#slimList img.miss").length===2'),'已生成的缩略图显示，还没生成的先显示占位');
  await page.eval('document.querySelector(\'[data-card="1"] b\').click();return true;');
  check(await page.eval('return slim.sel.has(1)&&document.querySelector(\'[data-card="1"]\').classList.contains("on")'),'点卡片勾选');
  await page.eval('document.querySelector(\'[data-card="1"] b\').click();return true;');
  check(await page.eval('return !slim.sel.has(1)'),'再点取消');
  await page.eval('document.querySelector(\'[data-zoom="0"]\').click();return true;');
  check(await page.eval('return !$("slimZoom").hidden&&$("zoomSide").textContent.includes("a.prefab")&&!slim.sel.has(0)'),'点图片放大看，不会顺便勾选');
  await page.eval('document.dispatchEvent(new KeyboardEvent("keydown",{key:"ArrowRight"}));return true;');
  check(await page.eval('return $("zoomSide").textContent.includes("b.mat")'),'放大时右方向键换下一张');
  await page.eval('document.dispatchEvent(new KeyboardEvent("keydown",{key:" "}));return true;');
  check(await page.eval('return slim.sel.has(1)&&$("zoomPick").textContent.includes("取消")'),'放大时空格勾选');
  await page.eval('document.dispatchEvent(new KeyboardEvent("keydown",{key:"Escape"}));slim.sel.clear();renderSlim();return true;');
  check(await page.eval('return $("slimZoom").hidden&&$("slimDlg").classList.contains("open")'),'Esc 先关放大，不关面板');
  check(await page.eval('return !$("slimTreeBox").hidden&&$("slimTree").querySelectorAll(".s-node").length===1&&$("slimTree").textContent.includes("Unused")'),'文件夹树默认只显示有可回收的文件夹');
  await page.eval('document.querySelector(\'[data-pick="Assets/Unused"]\').click();return true;');
  check(await page.eval('return slim.sel.size===3&&!$("slimRecycle").disabled'),'勾一个文件夹就选上里面所有可回收的');
  await page.eval('document.querySelector(\'[data-pick="Assets/Unused"]\').click();return true;');
  check(await page.eval('return slim.sel.size===0'),'再点取消整个文件夹');
  await page.eval('slim.sel.add(0);renderSlim();return true;');
  check(await page.eval('return document.querySelector(\'[data-pick="Assets/Unused"]\').indeterminate'),'文件夹里只选了一部分时显示半选');
  await page.eval('slim.sel.clear();$("slimTreeOnly").click();return true;');
  check(await page.eval('return $("slimTree").textContent.includes("Avatar")'),'关掉「只显示有可回收的」能看到全部文件夹');
  await page.eval('$("slimTreeOnly").click();document.querySelector(\'[data-folder="Assets/Unused"]\').click();return true;');
  check(await page.eval('return slim.folder==="Assets/Unused"&&!$("slimFolder").hidden&&document.querySelectorAll("#slimList .s-card").length===3'),'点文件夹名只看这个文件夹');
  await page.eval('$("slimFolderClear").click();return true;');
  check(await page.eval('return slim.folder===""&&$("slimFolder").hidden'),'一键回到看全部文件夹');
  await page.eval('$("slimView").click();return true;');
  check(await page.eval('return !document.querySelector("#slimList .s-grid")&&document.querySelectorAll("#slimList .s-row img.th").length===3'),'切到列表，每行也有缩略图');
  await page.eval('$("slimView").click();return true;');
  await page.eval('document.querySelector(\'[data-i="2"]\').click();return true;');
  check(await page.eval('return $("slimRecycle").disabled&&$("slimSel").textContent.includes("会保留")'),'只选被引用的贴图时，没选的预制体 / 材质还引用它：不能回收并说明原因');
  await page.eval('$("slimPickGroup").click();return true;');
  check(await page.eval('return slim.sel.size===3&&!$("slimRecycle").disabled&&$("slimSel").textContent.includes("可回收 3 项")'),'补全关联组后整组可回收');
  await page.eval('document.querySelector(\'[data-show="scene"]\').click();return true;');
  check(await page.eval('return $("slimList").textContent.includes("body.png")&&!$("slimList").textContent.includes("c.png")'),'能切换看场景在用的资源');
  await page.eval('document.querySelector(\'[data-show="cand"]\').click();$("slimRecycle").click();return true;');
  for(let n=0;n<30&&calls.length<2;n++)await sleep(100);
  check(calls.length===2,'点回收发出请求');
  check(calls[1].path==='/api/cleanup/recycle'&&calls[1].body.id==='scan1'&&calls[1].body.guids.length===3&&Object.keys(calls[1].body).sort().join()==='guids,id,path','回收只发扫描编号和选中的资源编号，不发文件路径');
  check(await until('$("slimStatus").textContent.includes("Unity")'),'提示到 Unity 里确认');
  check(await until('$("toast").textContent.includes("已回收 3 项")'),'Unity 里确认后显示回收结果');
  check(await page.eval('return slim.rows.length===0'),'回收后清单作废，要重新扫描');
  plugin='0.13.0';
  await page.eval('await slimPoll(false);return true;');
  check(await page.eval('return $("slimScan").disabled&&$("slimNote").textContent.includes("0.14.0")'),'插件太旧时提示更新、不能扫描');
  plugin='0.14.0';unityOpen=false;
  await page.eval('await slimPoll(false);return true;');
  check(await page.eval('return $("slimScan").disabled&&$("slimNote").textContent.includes("Unity 打开")'),'Unity 没开时提示先打开');
  check(page.errors.length===0,'页面没有脚本错误：'+page.errors.join(' | '));
  unityOpen=true;state={id:'scan1',state:'done',rows,groupCount:1,scenes:'测试场景'};
  await page.eval('await slimPoll(true);document.querySelector(\'[data-i="0"]\').click();return true;');
  mkdirSync(new URL('../../build/texture-cleanup/',import.meta.url),{recursive:true});
  writeFileSync(new URL('../../build/texture-cleanup/desktop-slim.png',import.meta.url),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
}finally{await page.send('Page.close');page.close();await browser.close();server.close();}
