// Real-browser import regressions with mock desktop replies and no real Unity project.
import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
import { launchBrowser, openPage } from './cdp.mjs';
const tray = readFileSync('native/static/index.html', 'utf8').match(/<aside class="desk-downloads"[\s\S]*?<\/aside>/)[0];
const fixture = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><link rel="stylesheet" href="/styles.css"><body>
  <button class="btn" id="browse">继续浏览素材</button><button id="desktopSwitchBtn" hidden>切换</button>
  <div id="detailActions"></div><div id="desktopInboxContent" hidden></div><button id="deskFitBtn" hidden></button><button id="desktopRootAdd" hidden></button>${tray}
  <script>
    const locale = (${readFileSync('desktop/i18n.js','utf8')})('zh-CN','system',{});
    const uiText = locale.text, deskText = locale.text, uiMarkup = locale.markup, deskMarkup = locale.markup, uiLanguage = 'zh-CN';
    const $ = id => document.getElementById(id);
    const state = { items: [] };
    const shownTitle = item => item.title;
    const isGuestUser = () => true;
    const formatSize = n => n + ' B';
    const notices = [];
    const recordSupportRequest = () => {};
    const toast = text => notices.push(text);
    const api = async () => ({ ticket: 'fixture-ticket' });
    const mock = { ready: false, missing: true, calls: [], unityReply: null, startReply: null };
    const nativeFetch = async (url, init) => {
      const path = new URL(url).pathname;
      if (path === '/api/mod/import-flow') return fetch('/managed-fixture', init);
      mock.calls.push([path, init.body && JSON.parse(init.body)]);
      let data;
      switch (path) {
        case '/api/mod/contents': data = { files: [{ name: 'Lumina_Sweats.unitypackage', package: true, size: 6291456 }] }; break;
        case '/api/mod/projects': data = { projects: [
          { Name: '其他工程', Path: 'C:/OtherProject', Unity: '2022.3.22f1' },
          { Name: '测试工程', Path: 'C:/TestProject', Unity: '2022.3.22f1' }
        ] }; break;
        case '/api/mod/state': data = { current: { path: 'C:/OtherProject', name: '其他工程' } }; break;
        case '/api/mod/history': data = { imports: [] }; break;
        case '/api/mod/fetch':
          if (mock.holdStart) await new Promise(resolve => { mock.startReply = resolve; });
          data = { job: 'fixture-job' };
          break;
        case '/api/mod/job': data = { job: { id: 'fixture-job', index: 0, phase: mock.downloadError ? 'error' : mock.ready ? 'ready' : 'download',
          done: 2097152, total: 6291456, error: mock.downloadError } }; break;
        case '/api/mod/inspect': data = { assets: 12, uses: [], missing: mock.missing ? [{ name: 'Test shader', from: [] }] : [] }; break;
        case '/api/mod/import': data = await new Promise(resolve => { mock.unityReply = resolve; }); break;
        default: data = {};
      }
      return new Response(JSON.stringify(data));
    };
    let browsed = 0;
    $('browse').onclick = () => { browsed++; };
  </script>
  <script src="/desktop.js"></script></body></html>`;
let active = null;
const managedCalls = [];
const server = createServer(async (req, res) => {
  if (req.url === '/managed-fixture') {
    let data = '';
    for await (const chunk of req) data += chunk;
    const body = data ? JSON.parse(data) : {};
    if (req.method === 'POST') managedCalls.push(body);
    if (body.action === 'start') {
      active = { id: 'persistent-id', title: body.title, path: body.path, project: '测试工程', phase: 'inspect',
        labels: ['Lumina_Sweats.unitypackage'], download: { phase: 'ready' } };
    } else if (body.action === 'continue') active.phase = 'unity';
    else if (body.action === 'dismiss') active = null;
    res.setHeader('Content-Type', 'application/json');
    res.end(JSON.stringify({ flow: active }));
    return;
  }
  const files = { '/styles.css': ['text/css', 'native/static/styles.css'], '/desktop.js': ['text/javascript', 'native/static/js/desktop.js'],
    '/wheel.js': ['text/javascript', 'desktop/wheel.js'] };
  const [type, file] = files[req.url] || ['text/html', 'desktop/flow.html'];
  let body = ['/library', '/managed-library'].includes(req.url) ? fixture + '<script src="/wheel.js"></script>'
    : req.url === '/projects' ? '<h1 id="fixtureProjects">Unity 工程</h1>' : readFileSync(file, 'utf8');
  if (req.url === '/desktop.js') body = body.replace("'http://wails.localhost'", 'location.origin')
    .replaceAll('persistent: true', "persistent: location.pathname === '/managed-library'");
  if (req.url === '/wheel.js') body = body.replace("'http://wails.localhost/'", "location.origin + '/'");
  res.setHeader('Content-Type', type + '; charset=utf-8');
  res.end(body);
});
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

  await page.device({ width: 1100, height: 720 });
  await page.goto('http://127.0.0.1:' + server.address().port + '/library#vrc-desktop&importItem=asset&project=C%3A%2FTestProject');
  await page.eval(`
    window.waitFor = async predicate => {
      for (let i = 0; i < 180; i++) {
        if (predicate()) return;
        await new Promise(resolve => setTimeout(resolve, 20));
      }
      throw Error('Timed out: ' + predicate);
    };
    window.openImport = async (id = 'asset') => {
      await deskOpenFlow('import', { id, title: 'Lumina Sweats · 多模型适配服装' }, deskImportLink.get('project'));
      await waitFor(() => frameDoc()?.getElementById('go')?.disabled === false);
      if (frameDoc().getElementById('go').textContent !== '导入到「测试工程」') throw Error('Selected the wrong Unity project');
      clickFlow('go');
    };
    window.frameDoc = () => desk.flow?.frame.contentDocument;
    window.clickFlow = id => frameDoc().getElementById(id).click();
    window.task = $('deskImportTask');
    window.statusText = () => task.querySelector('small').textContent;
    window.countCalls = path => mock.calls.filter(([name]) => name === '/api/mod/' + path).length;
    await openImport();
    clickFlow('background');
    await waitFor(() => !task.hidden && statusText().includes('2.0 MB / 6.0 MB'));
    const browse = $('browse');
    const rect = browse.getBoundingClientRect();
    document.elementFromPoint(rect.x + 5, rect.y + 5).click();
    if (browsed !== 1 || countCalls('cancel') || document.activeElement !== task.lastElementChild) {
      throw Error('Background import blocked browsing, canceled, or lost focus');
    }
    deskDownloads.set('fixture', { name: '其他下载.zip', done: 4, total: 10 });
    renderDeskDownloads();
    if ($('deskDownloads').children.length !== 2) throw Error('The import tray displaced a normal download');
    deskDownloads.clear();
    renderDeskDownloads();
    mock.ready = true;
    await waitFor(() => statusText() === '待确认依赖');
    if (countCalls('import')) throw Error('Unity handoff ran before dependency confirmation');
    if (!notices.includes('导入需要操作，请在右下角查看')) throw Error('Missing dependency notification');
  `);
  await page.device({ width: 520, height: 640, dark: true });
  await page.eval(`
    const trayBounds = $('deskDownloads').getBoundingClientRect();
    if (trayBounds.left < 0 || trayBounds.right > innerWidth) throw Error('Import tray overflows a narrow window');
    const originalFrame = desk.flow.frame;
    task.lastElementChild.click();
    if (!task.hidden || originalFrame.hidden) throw Error('Could not restore the original import');
    clickFlow('continueDeps');
    await waitFor(() => countCalls('import') === 1);
    clickFlow('close');
    await waitFor(() => !task.hidden && statusText() === '正在等待 Unity 接收…');
    mock.unityReply({ how: 'dialog' });
    await waitFor(() => statusText() === '已交给 Unity');
    if (desk.flow.frame !== originalFrame || countCalls('cancel')) throw Error('The job was replaced or canceled');
    task.lastElementChild.click();
    if (!frameDoc().getElementById('m-unity').textContent.includes('请在 Unity 中')) throw Error('Missing Unity confirmation instructions');
    clickFlow('cancel');
    await waitFor(() => !desk.flow && task.hidden);

    mock.ready = false;
    mock.downloadError = '模拟连接断开';
    await openImport('failure');
    clickFlow('background');
    await waitFor(() => statusText() === '导入失败');
    task.lastElementChild.click();
    if (!frameDoc().getElementById('m-fetch').textContent.includes(mock.downloadError)) throw Error('Missing download error details');
    clickFlow('cancel');
    await waitFor(() => !desk.flow);

    mock.holdStart = true;
    await openImport('cancel');
    frameDoc().defaultView.confirm = () => true;
    clickFlow('cancel');
    await waitFor(() => !desk.flow && mock.startReply);
    mock.startReply();
    await waitFor(() => countCalls('cancel') === 1);
    if (mock.calls.find(([path]) => path === '/api/mod/cancel')[1].job !== 'fixture-job') throw Error('Canceled the wrong download');
  `);
  if (page.errors.length) throw Error(page.errors.join('\n'));
  console.log('PASS: background progress, browsing, dependency confirmation, Unity handoff, failure and cancellation');

  const base = 'http://127.0.0.1:' + server.address().port;
  const library = base + '/managed-library#vrc-desktop';
  const wait = `async predicate => {
    for (let i=0; i<150; i++) {
      if (predicate()) return;
      await new Promise(resolve => setTimeout(resolve, 25));
    }
    throw Error('Timed out: ' + predicate);
  }`;
  const openProjects = `
    window.__vrcWheel.open(-1, -1);
    const host = [...document.documentElement.children].find(node => node.shadowRoot?.querySelector('.wheel'));
    host.shadowRoot.querySelector('[data-i="0"]').dispatchEvent(new MouseEvent('click', { bubbles: true, composed: true }));`;
  await page.goto(library);
  await page.eval(`
    const wait = ${wait};
    await deskOpenFlow('import', { id: 'asset', title: 'Lumina Sweats' }, 'C:/TestProject');
    const frame = desk.flow.frame;
    await wait(() => frame.contentDocument.getElementById('go')?.disabled === false);
    frame.contentDocument.getElementById('go').click();
    await wait(() => frame.contentDocument.getElementById('m-deps')?.textContent.includes('着色器'));
    ${openProjects}`);
  await page.eval(`await (${wait})(() => location.pathname === '/projects'); return true;`).catch(async error => {
    if (!(await page.eval('return location.pathname === "/projects";'))) throw error;
  });
  active.phase = 'deps';
  active.deps = { assets: 12, uses: [], missing: [{ id: 'fixture.shader', name: 'Test shader', from: [] }] };
  await page.goto(library);
  await page.eval(`
    const wait = ${wait};
    await wait(() => !$('deskImportTask').hidden && $('deskImportTask').querySelector('small').textContent === '待确认依赖');
    $('deskImportTask').lastElementChild.click();
    const frame = desk.flow.frame;
    if (!frame.contentDocument.getElementById('dep-0').textContent.includes('Test shader')) throw Error('Missing dependency after returning');
    frame.contentDocument.getElementById('continueDeps').click();
    await wait(() => frame.contentDocument.getElementById('m-unity')?.textContent.includes('正在等待'));
    ${openProjects}`);
  await page.eval(`await (${wait})(() => location.pathname === '/projects'); return true;`).catch(async error => {
    if (!(await page.eval('return location.pathname === "/projects";'))) throw error;
  });
  active.phase = 'done';
  active.result = { how: 'dialog' };
  await page.goto(library);
  await page.eval(`
    const wait = ${wait};
    await wait(() => $('deskImportTask').querySelector('small').textContent === '已交给 Unity');
    $('deskImportTask').lastElementChild.click();
    const frame = desk.flow.frame;
    if (!frame.contentDocument.getElementById('m-unity').textContent.includes('请在 Unity 中')) throw Error('Missing handoff result after returning');
    frame.contentDocument.getElementById('cancel').click();
    await wait(() => !desk.flow);`);
  if (managedCalls.map(call => call.action).join(',') !== 'start,continue,dismiss' || managedCalls[1].id !== 'persistent-id' || page.errors.length) {
    throw Error(JSON.stringify({ managedCalls, errors: page.errors }));
  }
  console.log('PASS: wheel navigation preserves the active import, dependency confirmation and Unity handoff without duplicate requests');
} finally {page?.close();if(browser)await browser.close();server.closeAllConnections();server.close();}
