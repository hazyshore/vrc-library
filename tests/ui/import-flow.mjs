// Real-browser retry UI regression. Uses mock desktop replies, never a real Unity project.
import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
import { launchBrowser, openPage } from './cdp.mjs';
const server=createServer((req,res)=>{res.setHeader('Content-Type','text/html; charset=utf-8');res.end(readFileSync('desktop/flow.html'));});
await new Promise(resolve=>server.listen(0,'127.0.0.1',resolve));
let browser,page;
try {
  browser=await launchBrowser(9700+Math.floor(Math.random()*100));page=await openPage(browser.port);
  await page.goto('http://127.0.0.1:'+server.address().port);
  const result=await page.eval(`
    job={id:'cached-job',selected:[{label:'fixture'}]};steps([['unity','交给测试工程导入']]);
    const calls=[];api=async(path,body)=>{calls.push({path,body});return calls.length===1?{how:'retry',error:'尚未接收'}:{how:'dialog'};};
    try{await toUnity('unity','C:/TestProject');}catch(e){failed('unity',e);}
    if(!$('retryUnity'))throw Error('安全撤回后应有重试按钮');
    $('retryUnity').click();
    for(let i=0;i<50&&running;i++)await sleep(20);
    const reused=calls.length===2&&calls.every(c=>c.path==='/api/mod/import'&&c.body.job==='cached-job'&&c.body.path==='C:/TestProject');
    failed('unity',new Error('已认领但未收到回执'));
    return {reused,noUnsafeRetry:!$('retryUnity'),notRunning:!running};
  `);
  if(!Object.values(result).every(Boolean)||page.errors.length)throw Error(JSON.stringify({result,errors:page.errors}));
  console.log('PASS: cached import retry and no retry after ambiguous acknowledgement');
  const dependencies = await page.eval(`
    const writes=[];
    const inspect={assets:23,uses:[],sdkHints:['VRChat SDK - Worlds'],missing:[{id:'fixture.shader',name:'Test shader',available:true,from:['Assets/test.mat']}]};
    api=async(route,body)=>{if(route==='/api/mod/inspect')return inspect;writes.push(body);return {};};
    steps([['deps','检查依赖']]);
    const skipped=deps('deps','C:/TestProject');await sleep(50);
    if(writes.length||document.querySelectorAll('[data-install-dep]').length!==1)throw Error('inspection installed a package or exposed an SDK install');
    $('continueDeps').click();await skipped;
    if(writes.length)throw Error('continue should not install any package');
    steps([['deps','检查依赖']]);const approved=deps('deps','C:/TestProject');await sleep(30);
    document.querySelector('[data-install-dep]').click();await sleep(30);$('continueDeps').click();await approved;
    return writes.length===1 && writes[0].op==='install-import-dependency' && writes[0].name==='fixture.shader';`);
  if(!dependencies||page.errors.length)throw Error('dependency installation consent failed: '+page.errors.join('\n'));
  console.log('PASS: SDK advisory, no automatic installation, explicit plugin installation');
} finally {page?.close();if(browser)await browser.close();server.closeAllConnections();server.close();}
