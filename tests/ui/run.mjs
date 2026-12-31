// 前端回归测试：生成一个测试资源库，启动 Windows 预览程序，用无界面的 Edge / Chrome 按电脑、手机、平板三种设备
// 把主要流程点一遍（含触屏长按拖动）。打包前由 build.ps1 调用；也可以单独运行：
//   node tests/ui/run.mjs [预览程序路径]
// 只写临时目录，不碰真实资源库。失败时退出码为 1。
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, mkdirSync, rmSync, statSync, readFileSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { launchBrowser, openPage, sleep } from './cdp.mjs';
import { buildLibrary, makeZip, makePng } from './fixture.mjs';
import { runShopTests } from './shop.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const exe = resolve(process.argv[2] || join(here, '../../build/vrc-library-preview.exe'));
if (!existsSync(exe)) { console.error('找不到预览程序：' + exe + '（先编译）'); process.exit(1); }

const work = mkdtempSync(join(tmpdir(), 'vrc-ui-test-'));
const libRoot = join(work, 'VRChat Resource Library');
const { FULL, STYLES } = buildLibrary(libRoot);
// 自动搜图回归使用本地 Responses 接口，不把测试图片发到外部。
const searchKey = 'sk-local-ui-test-responses-key';
const searchRequests = [];
const browserToken='ui-browser-private-token-32-characters';
let browserCalls=[],browserPage='https://booth.pm/ja',browserTabs=1;
const mockWorker = createServer(async (req, res) => {
  if(req.url==='/local-chrome-fixture'){res.setHeader('Content-Type','text/html');res.end('<!doctype html><title>Local NAS Chrome fixture</title><h1>Chrome browser fixture</h1>');return;}
  res.setHeader('Content-Type','application/json');
  if(req.headers.authorization === 'Bearer '+browserToken) {
    if(req.url==='/health'){res.end(JSON.stringify({service:'vrc-store-browser',protocol:1}));return;}
    let raw='';for await(const chunk of req)raw+=chunk;
    const input=JSON.parse(raw);browserCalls.push({action:input.action,url:input.url,text:input.text});
    if(input.action==='navigate')browserPage=input.url;
    if(input.action==='new'){browserTabs=2;browserPage=input.url;}
    if(input.action==='close')browserTabs=1;
    res.end(JSON.stringify({tab:'a'.repeat(32),tabs:Array.from({length:browserTabs},(_,i)=>({id:(i?'b':'a').repeat(32),title:i?'新标签':'BOOTH 测试页',url:browserPage})),url:browserPage,width:1280,height:720,hash:'fixture-frame',image:readFileSync(join(libRoot,'未整理/Loose Item 02.png')).toString('base64'),downloads:[]}));return;
  }
  if(req.url!=='/custom/v1/responses'||req.headers.authorization!=='Bearer '+searchKey){res.writeHead(401);res.end('{}');return;}
  let raw='';for await (const chunk of req) raw+=chunk;
  const input=JSON.parse(raw);
  searchRequests.push(input);
  res.end(JSON.stringify({status:'completed',output:[
    {type:'web_search_call',status:'completed',action:{type:'search',sources:[]}},
    {type:'message',content:[{type:'output_text',text:'{"clues":"测试","candidates":[]}'}]},
  ]}));
});
await new Promise(resolve => mockWorker.listen(0,'127.0.0.1',resolve));
const mockWorkerURL='http://127.0.0.1:'+mockWorker.address().port;
const appPort = 18950 + Math.floor(Math.random() * 40);
const cdpPort = 9300 + Math.floor(Math.random() * 40);
const base = `http://127.0.0.1:${appPort}/`;

// 测试用管理员（本机预览程序的 --admin；飞牛上在应用设置里填）
const ADMIN = { name: 'tester', password: 'tester-pass' };
const MEMBER = { name: '家人', password: 'member-pass' };
const server = spawn(exe, ['-listen', `127.0.0.1:${appPort}`, '-data', join(work, 'data'), '-roots', libRoot, '-admin', `${ADMIN.name}:${ADMIN.password}`], { stdio: ['ignore', 'ignore', 'pipe'], env: { ...process.env, VRC_NOTICE_URL: '' } });
let serverLog = '';
server.stderr.on('data', (d) => { serverLog += d; });

// 页面里用的小工具：等待、模拟触摸、等扫描和分析结束
const HELPERS = `
window.__t = {
  wait: (ms) => new Promise((r) => setTimeout(r, ms)),
  async until(fn, ms = 20000, what = String(fn)) {
    const end = Date.now() + ms;
    while (Date.now() < end) { try { const v = await fn(); if (v) return v; } catch {} await __t.wait(100); }
    throw new Error('等待超时：' + what);
  },
  touch(type, el, x, y) {
    const t = new Touch({ identifier: 1, target: el, clientX: x, clientY: y });
    el.dispatchEvent(new TouchEvent(type, { bubbles: true, cancelable: true,
      touches: type === 'touchend' ? [] : [t], targetTouches: type === 'touchend' ? [] : [t], changedTouches: [t] }));
  },
  async idle(ms = 60000) {
    await __t.until(async () => {
      const s = await fetch('api/state').then((r) => r.json());
      return s.ready && !s.scanning && !s.settling && !s.pending && !(s.analysis && s.analysis.running); // pending：移动后延迟几秒的扫描
    }, ms, '扫描和压缩包读取结束');
  },
  card(title) { return [...document.querySelectorAll('.card[data-index]')].find((c) => state.items[Number(c.dataset.index)]?.title === title); },
  center(el) { const r = el.getBoundingClientRect(); return [r.x + r.width / 2, r.y + r.height / 2]; },
};`;

async function load(page, path = '', fresh = false) {
  if (fresh) {
    // 换设备时清掉页面记住的筛选、分类和排序，从全部素材开始
    await page.goto(base + 'diag');
    await page.eval('localStorage.clear(); sessionStorage.clear(); return true');
  }
  await page.goto(base + path);
  await page.eval(HELPERS + ' return true');
  await page.eval(`await __t.until(() => state.tree && document.querySelectorAll('.card[data-index]').length, 20000, '首页素材'); return true`);
}

const results = [];
async function test(name, fn) {
  const started = Date.now();
  try {
    await fn();
    results.push({ name, ok: true });
    console.log(`  ✓ ${name} (${Date.now() - started} ms)`);
  } catch (error) {
    results.push({ name, ok: false, error: error.message });
    console.log(`  ✗ ${name}\n      ${error.message.split('\n')[0]}`);
  }
}
const expect = (cond, msg) => { if (!cond) throw new Error(msg); };
async function fileAppears(path, ms = 8000) {
  for (const end = Date.now() + ms; Date.now() < end; await sleep(100)) if (existsSync(path)) return true;
  return false;
}

let browser;
try {
  // 等服务起来、首轮扫描和压缩包读取结束、整理建议算完
  for (let i = 0; i < 150; i++) {
    try { if ((await fetch(base + 'healthz')).ok) break; } catch { /* 还没起来 */ }
    await sleep(100);
  }
  browser = await launchBrowser(cdpPort);
  const page = await openPage(cdpPort);
  // 原有流程断言中文文案，固定测试浏览器语言，避免跟开发机的区域设置走。
  const browserLanguage = acceptLanguage => page.send('Network.setUserAgentOverride', { userAgent: '', acceptLanguage });
  await browserLanguage('zh-CN');

  // 登录：在登录页里调用登录接口，浏览器记住会话 Cookie
  const login = async (who) => {
    if (!await page.eval(`return location.origin === ${JSON.stringify(new URL(base).origin)}`)) await page.goto(base + 'login');
    const r = await page.eval(`const r = await fetch('api/login', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
      body: JSON.stringify(${JSON.stringify({ name: who.name, password: who.password })}) }); return r.status;`);
    if (r !== 200) throw new Error(`${who.name} 登录失败：${r}`);
  };
  const logout = async () => { await page.eval(`await fetch('api/logout', { method: 'POST', headers: { 'X-VRC-Request': '1' } }); return true`); await page.goto(base + 'login'); };

  console.log('账号与登录');
  await page.device({ width: 1280, height: 800 });
  await test('没登录：打开素材库跳到登录页，接口和缩略图都拿不到', async () => {
    await page.goto(base);
    const r = await page.eval(`return { url: location.pathname, form: !!document.getElementById('form'),
      items: (await fetch('api/items')).status, thumb: (await fetch('thumb?id=x&n=x')).status,
      noHeader: (await fetch('api/login', { method: 'POST', body: '{}' })).status,
      scene: Boolean(window.loginScene) && !!document.querySelector('canvas[data-image^="login/scene.webp?v="]') }`);
    expect(r.url === '/login' && r.form, '应跳到登录页：' + JSON.stringify(r));
    expect(r.items === 401 && r.thumb === 401, '没登录不应拿到数据：' + JSON.stringify(r));
    expect(r.noHeader === 403, '没有防伪请求头的改动请求应被拒绝：' + r.noHeader);
    expect(r.scene, '应加载登录场景和带指纹的角色图：' + JSON.stringify(r));
  });
  await test('登录页跟随浏览器，手动选择优先，未知语言回退英语', async () => {
    for (const [language, expected, label] of [['fr-FR', 'en-US', 'Sign in'], ['ja-JP', 'ja-JP', 'ログイン']]) {
      await browserLanguage(language);
      await page.goto(base + 'login');
      const result = await page.eval("return [document.documentElement.lang, $('submitLabel').textContent]");
      expect(result[0] === expected && result[1] === label, JSON.stringify(result));
    }
    await page.eval("const el = $('languageSelect'); el.value = 'en-US'; el.dispatchEvent(new Event('change')); return true");
    await sleep(350);
    await browserLanguage('zh-CN');
    await page.goto(base + 'login');
    expect(await page.eval("return document.documentElement.lang === 'en-US' && $('languageSelect').value === 'en-US' && uiText('用户名或密码不对') === 'Incorrect username or password.'"), '应保留英语');
    await page.eval("localStorage.removeItem('vrclib.language'); sessionStorage.removeItem('vrclib.language.pending'); return true");
  });
  await test('密码错误不能登录，正确能登录', async () => {
    await page.goto(base + 'login');
    const bad = await page.eval(`
      const wait = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
      const sigil = document.querySelector('.sigil');
      for (let i = 0; i < 60 && sigil.hidden; i++) await wait(50);
      if (sigil.hidden || document.querySelector('.login').inert) throw Error('魔法阵或登录表单未就绪');
      document.getElementById('name').value = ${JSON.stringify(ADMIN.name)};
      document.getElementById('password').value = 'wrong-pass';
      document.getElementById('form').requestSubmit();
      const error = document.getElementById('msg');
      for (let i = 0; i < 60 && !error.textContent; i++) await wait(50);
      return { message: error.textContent, playing: document.querySelector('.login-page').classList.contains('playing') };`);
    expect(bad.message.includes('不对') && !bad.playing, '错误密码应提示并停在登录页：' + JSON.stringify(bad));
    const playing = await page.eval(`
      const flash = document.querySelector('.whiteout');
      new MutationObserver(() => {
        if (flash.style.opacity === '1' && flash.style.background === 'rgb(255, 255, 255)') sessionStorage.setItem('vrc-test-login-whiteout', '1');
      }).observe(flash, { attributes: true, attributeFilter: ['style'] });
      document.getElementById('password').value = ${JSON.stringify(ADMIN.password)};
      document.getElementById('form').requestSubmit();
      const skip = document.querySelector('.skip');
      for (let i = 0; i < 60 && skip.hidden; i++) await new Promise((resolve) => setTimeout(resolve, 25));
      return !skip.hidden;`);
    expect(playing, '校验成功后应启动登录动画');
    for (let i = 0; i < 60; i++) {
      try { if (await page.eval("return location.pathname === '/'")) break; } catch { /* 正在跳转 */ }
      await sleep(100);
    }
    const ok = await page.eval(`for (let i = 0; i < 50 && typeof me === 'undefined'; i++) await new Promise((r) => setTimeout(r, 100));
      for (let i = 0; i < 50 && !me.name; i++) await new Promise((r) => setTimeout(r, 100));
      const whiteout = sessionStorage.getItem('vrc-test-login-whiteout') === '1';
      sessionStorage.removeItem('vrc-test-login-whiteout');
      return { path: location.pathname, name: me.name, role: me.role, whiteout };`);
    expect(ok.path === '/' && ok.name === ADMIN.name && ok.role === 'admin' && ok.whiteout, '登录后应经白场进入素材库：' + JSON.stringify(ok));
  });
  await test('素材库语言、动态内容和用户数据隔离', async () => {
    for (const [language, settings, all, count] of [['en-US', 'Settings', 'All assets', '2 items'], ['ja-JP', '設定', 'すべての素材', '2 件']]) {
      await browserLanguage(language);
      await load(page);
      const r = await page.eval(`
        const sample = '设置 <tag> {0}';
        return [document.documentElement.lang, $('settingsBtn').textContent.trim(), $('tree').textContent,
          uiText\`\${2} 项\`, uiMarkup\`<b>设置</b><span>\${esc(sample)}</span>\`, $('sortSelect').value,
          $('languageSelect').value, $('searchInput').placeholder];
      `);
      expect(r[0] === language && r[1] === settings && r[2].includes(all) && r[3] === count &&
        r[4] === '<b>' + settings + '</b><span>设置 &lt;tag&gt; {0}</span>' && r[5] === 'new' &&
        r[6] === '' && !r[7].includes('搜索素材名'), JSON.stringify(r));
    }
    await browserLanguage('zh-CN');
  });
  await test('分类模板按语言创建子目录，已有上级目录保留原名', async () => {
    await load(page);
    for (const [choice, label, rule] of [
      ['en-US', 'Maid outfits & aprons', 'Maid uniforms, aprons and kitchen wear'],
      ['ja-JP', 'メイド服・エプロン', 'メイド服、エプロン、キッチンウェア'],
      ['', '女仆、围裙', '女仆装、围裙、厨房'],
    ]) {
      await page.eval(`
        await __t.until(() => $('startGuide').open);
        if (!$('guideLanguageTitle').offsetWidth || $('guideLanguages').children.length !== 4) throw Error('选择语言应在第一步');
        $('guideLanguages').querySelector('input[value="${choice}"]').click();
        return true;
      `);
      for (let i = 0; i < 80; i++) {
        try {
          if (await page.eval(`return document.documentElement.lang === '${choice || 'zh-CN'}' && $('startGuide').open`)) break;
        } catch { /* 正在切换语言 */ }
        await sleep(100);
      }
      const preview = await page.eval(HELPERS + `
        if (!$('startGuide').open || !$('guideLanguageTitle').offsetWidth) throw Error('切换语言后应保留引导');
        $('guideNext').click();
        $('guideNext').click();
        await __t.until(() => !$('guideLibraryOptions').disabled);
        $('guideNext').click();
        await __t.until(() => !$('guideCategoryContent').hidden);
        $('guideCategoryContent').querySelector('[value="template"]').click();
        const path = '多模型适配衣服 FullSet/' + ${JSON.stringify(label)};
        const input = [...$('guideCategoryTree').querySelectorAll('input')].find(el => el.value === path);
        input.closest('details').open = true;
        input.click();
        return [input.closest('label').innerText, $('guideFolderPaths').textContent.includes(path),
          selectedGuideCategories(startGuide).includes(path), $('languageSelect').value];
      `);
      expect(preview[0].includes(label) && preview[0].includes(rule) && preview[1] && preview[2] && preview[3] === choice, JSON.stringify(preview));
      await page.eval("for (let i=0;i<3;i++) $('guideBack').click(); return true");
    }
  });
  await test('管理员首次登录：BOOTH 补充与回收站默认开启，能关闭并保存', async () => {
    await load(page);
    const result = await page.eval(`
      await __t.until(() => $('startGuide').open, 5000, '首次使用引导');
      if ($('guideSteps').children.length !== 4 || $('guideLanguageTitle').offsetWidth || $('guidePreviewTitle').textContent !== 'Foxfire Grace') throw Error('已选择语言的账号应跳过语言步骤');
      $('guideCleanTitle').click();
      $('guideShowDir').click();
      $('guideOpenMigration').click();
      await __t.until(() => !$('settings').hidden && !$('sourcePreviewPage').hidden, 5000, '从首次引导直达迁移预览');
      if ($('settingsGroup-backups').getAttribute('aria-selected') !== 'true' ||
          !(await api('api/me')).guidePending) throw Error('预览应打开备份与迁移并保留首次引导');
      $('settingsReturnGuide').click();
      await __t.until(() => $('startGuide').open && $('settings').hidden);
      if ($('guideCleanTitle').checked || $('guideShowDir').checked) throw Error('返回引导应保留未保存的选择');
      const preview = $('guidePreviewTitle').textContent === '⭐発売記念セール開催中⭐ Foxfire Grace 『22アバター対応』' && $('guidePreviewDir').hidden;
      $('guideNext').click();
      await __t.until(() => !$('guideLibraryOptions').disabled, 5000, '素材库设置');
      const defaultsOn = $('guideBooth').checked && $('guideDelete').checked;
      $('guideBooth').click();
      $('guideDelete').click();
      $('guideBack').click();
      const retained = !$('guideCleanTitle').checked && !$('guideShowDir').checked;
      $('guideNext').click();
      if ($('guideBooth').checked || $('guideDelete').checked) throw Error('返回上一步后应保留全库选项');
      $('guideNext').click();
      await __t.until(() => !$('guideCategoryContent').hidden && !$('guideNext').disabled, 5000, '授权目录分类方式');
      const keep = $('guideCategoryContent').querySelector('[name="guideCategoryMode"]:checked')?.value === 'existing';
      if (!keep || !$('guideCategoryPreview').hidden) throw Error('有现有分类的目录应默认沿用');
      $('guideNext').click();
      $('guideNext').click();
      await __t.until(() => !$('startGuide').open, 5000, '保存引导设置');
      const account = await api('api/me'), library = await api('api/settings');
      return { preview, retained, defaultsOn, account, library: { allowDelete: library.allowDelete, boothEnabled: library.boothEnabled },
        hiddenDir: $('app').classList.contains('hide-dir') };
    `);
    expect(result.preview && result.retained && result.defaultsOn && result.hiddenDir && !result.account.guidePending && !result.account.categorySetupPending &&
      result.account.prefs.cleanTitle === false && result.account.prefs.showDir === false &&
      !result.library.allowDelete && !result.library.boothEnabled, JSON.stringify(result));
    await load(page, '?after-guide=1', true);
    const persisted = await page.eval(`
      const closed = !$('startGuide').open && $('app').classList.contains('hide-dir');
      await openSettings(); showSettingsTab('general');
      $('startGuideBtn').click();
      await __t.until(() => $('startGuide').open, 5000, '重新打开引导');
      $('guideNext').click();
      $('guideCleanTitle').click();
      $('guideShowDir').click();
      $('guideNext').click();
      await __t.until(() => !$('guideLibraryOptions').disabled);
      if ($('guideBooth').checked || $('guideDelete').checked) throw Error('重新打开引导应读取已保存的全库选项');
      $('guideNext').click(); $('guideNext').click();
      await __t.until(() => !$('startGuide').open, 5000, '保存重新打开的引导');
      const account = await api('api/me'), library = await api('api/settings');
      return closed && account.prefs.cleanTitle && account.prefs.showDir && !library.allowDelete;
    `);
    expect(persisted, '清空此浏览器存储后仍应记住设置，可回到常规再次打开并修改');
  });
  await test('扫描提示随列表滚走，刷新按钮显示进度，异常保留，完成提示增减数量', async () => {
    const result = await page.eval(`
      await stateRequest;
      clearTimeout(pollTimer);
      const before = lastState, original = api, main = $('main'), bar = $('scanBar'), btn = $('refreshLibraryBtn');
      const idle = {...before, revision:displayedRevision, scanning:false, settling:false, pending:false, error:'', errors:[], fresh:null};
      let next = idle;
      api = (url,options) => url === 'api/state' ? Promise.resolve(next) : original(url,options);
      try {
        main.scrollTop = 0;
        next = {...idle, settling:true, round:7, settleIn:12};
        await readLibraryState();
        const full = !bar.hidden && !$('scanBarAction').hidden && $('scanBarAction').dataset.act === 'rescan' &&
          bar.getBoundingClientRect().bottom > main.getBoundingClientRect().top && btn.dataset.scanTip.includes('第 8 轮');
        main.scrollTop = 900;
        await __t.wait(250);
        const compact = bar.getBoundingClientRect().bottom <= main.getBoundingClientRect().top && btn.dataset.scan === 'settling';
        next = {...idle, scanning:true, round:8, walked:32, elapsed:4};
        await readLibraryState();
        const progress = btn.dataset.scanTip.includes('32 个文件夹') && btn.dataset.scanTip.includes('第 8 轮') && !btn.disabled;
        next = {...idle, lastScan:{added:3,removed:2,at:new Date().toISOString()}};
        await readLibraryState();
        const finished = bar.hidden && !btn.dataset.scan && btn.title === '刷新当前页面' && $('toast').textContent.includes('新增 3 个、移走 2 个');
        next = {...next, error:'索引保存失败',errors:['无法读取测试目录']};
        await readLibraryState();
        await __t.wait(250);
        const warning = !$('notice').hidden && $('notice').textContent.includes('索引保存失败') &&
          $('notice').getBoundingClientRect().top >= main.getBoundingClientRect().top && $('notice').getBoundingClientRect().bottom < innerHeight;
        return {full,compact,progress,finished,warning};
      } finally {
        api=original; main.scrollTop=0; lastState=before; hideToast();
        await refreshState();
      }
    `);
    expect(Object.values(result).every(Boolean),JSON.stringify(result));
  });

  await test('绑定 BOOTH 的素材也按精简标题开关显示，详情保留本地原名和原始商品名', async () => {
    const result = await page.eval(`
      const raw = '⭐発売記念セール開催中⭐ Foxfire Grace 『22アバター対応』';
      const item = { ...state.items[0], title: 'FoxfireGrace_v1.0', display: '本地精简名', customName: '',
        booth: '9101675', boothName: raw, boothDisplay: 'Foxfire Grace' };
      const cardTitle = () => {
        const card = document.createElement('template');
        card.innerHTML = cardHTML(item, 0);
        return card.content.querySelector('.card-title').textContent;
      };
      const previous = { cleanTitle: prefs.cleanTitle, item: state.detail, index: state.imageIndex };
      try {
        prefs.cleanTitle = true;
        state.detail = item;
        state.imageIndex = 0;
        renderDetail(item, { booth: { name: raw } });
        const concise = cardTitle() === 'Foxfire Grace' && $('detailTitle').textContent === 'Foxfire Grace';
        const keepsOriginals = $('detailRaw').textContent === item.title && $('boothName').textContent.includes(raw);
        prefs.cleanTitle = false;
        const full = cardTitle() === raw && renderDetailTitle(item) === raw;
        item.customName = '我的自定义名称';
        prefs.cleanTitle = true;
        return concise && keepsOriginals && full && cardTitle() === item.customName;
      } finally {
        prefs.cleanTitle = previous.cleanTitle;
        state.detail = previous.item;
        state.imageIndex = previous.index;
      }
    `);
    expect(result, '卡片和详情应接受精简设置，且手动名称优先');
  });
  await test('桌面版：地址带 #vrc-desktop 才显示「切换素材库」和半透明底色，浏览器里不显示', async () => {
    const plain = await page.eval(`return { btn: document.getElementById('desktopSwitchBtn').hidden, cls: document.documentElement.classList.contains('desktop') }`);
    await logout(); // A signed-in login page redirects home; exercise the actual signed-out page.
    await logout(); // 登录页对已登录的账号会直接跳回首页
    // 带个查询参数：退出登录后页面可能已经在 /login 上，只改 # 不会重新载入页面，登录页的脚本就不会处理这个标记
    await page.goto(base + 'login?from=test#vrc-desktop');
    const lp = await page.eval(`return { btn: !document.getElementById('deskSwitch').hidden, hash: location.hash, href: document.getElementById('deskSwitch').getAttribute('href') }`);
    await login(ADMIN);
    await page.goto(base);
    const main = await page.eval(`return { btn: !document.getElementById('desktopSwitchBtn').hidden, cls: document.documentElement.classList.contains('desktop') }`);
    await page.eval(`sessionStorage.removeItem('vrc-desktop'); return true`);
    await page.goto(base);
    const after = await page.eval(`return document.getElementById('desktopSwitchBtn').hidden`);
    expect(plain.btn && !plain.cls, '浏览器里不应显示：' + JSON.stringify(plain));
    expect(lp.btn && lp.hash === '' && lp.href === 'http://wails.localhost/?switch=1', '登录页应显示「切换素材库」并去掉地址里的标记：' + JSON.stringify(lp));
    expect(main.btn && main.cls, '登录后的首页也应认出桌面窗口：' + JSON.stringify(main));
    expect(after, '清掉标记后应恢复成浏览器的样子');
  });
  await test('桌面手动下载在后台显示进度，详情仍能操作，取消只针对当前任务', async () => {
    await page.eval("sessionStorage.setItem('vrc-desktop', '1'); return true");
    try {
      await load(page, '?desktop-download-test=1');
      const r = await page.eval(`
        const saved = deskFetch;
        const calls = [];
        let canceled = false, completed = false;
        deskFetch = async (path, body) => {
          if (path === deskDownloadPath && !body) return { supported: true };
          if (path === deskDownloadPath) {
            calls.push(body);
            return { id: 'test-job', name: body.file, phase: 'running', done: 2048, total: 8192 };
          }
          if (path === deskDownloadPath + '?id=test-job') {
            if (body) { canceled = true; return { ok: true }; }
            return { id: 'test-job', phase: completed ? 'done' : canceled ? 'canceled' : 'running', done: 2048, total: 8192 };
          }
          return saved(path, body);
        };
        const item = state.items.find((i) => i.files?.length);
        await openDetail(item);
        const link = $('detailFiles').querySelector('a[download]');
        const pathname = location.pathname;
        link.click();
        await __t.until(() => $('deskDownloads').textContent.includes(formatSize(2048) + ' / ' + formatSize(8192)) &&
          !$('deskDownloads').querySelector(':scope > div:not([hidden]) > button').disabled, 5000, '后台下载进度');
        closeDetail();
        await __t.until(() => $('detail').hidden);
        const stillRunning = !$('deskDownloads').hidden && location.pathname === pathname;
        $('deskDownloads').querySelector(':scope > div:not([hidden]) > button').click();
        await __t.until(() => $('deskDownloads').hidden, 5000, '取消后台下载');
        await openDetail(item);
        $('detailFiles').querySelector('a[download]').click();
        await __t.until(() => calls.length === 2);
        completed = true;
        await __t.until(() => $('deskDownloads').hidden && $('toast').textContent.includes('已保存到下载文件夹'),
          5000, '后台下载完成');
        closeDetail();
        return { calls, stillRunning, canceled, closed: $('detail').hidden, expected: new URL(link.href).searchParams.get('n') };
      `);
      expect(r.stillRunning && r.canceled && r.closed && r.calls.length === 2 &&
        r.calls.every((call) => call.file === r.expected && call.ticket.startsWith('vd_')), JSON.stringify(r));
    } finally {
      await page.eval("sessionStorage.removeItem('vrc-desktop'); return true");
      await load(page);
    }
  });
  await test('离开素材库再回来（桌面版切到 AI 改模等页面）：搜索词、开着的详情都还在；按 F5 刷新不恢复', async () => {
    const before = await page.eval(`for (let i = 0; i < 80 && !(typeof state !== 'undefined' && state.started && state.items.length); i++) await new Promise((r) => setTimeout(r, 100));
      const item = state.items[0];
      const q = [...String(item.title)].slice(0, 3).join('');
      $('searchInput').value = q; state.q = q; await reload();
      await openDetail(state.items.find((i) => i.id === item.id) || state.items[0]);
      return { q, id: state.detail.id }`);
    await page.goto(base);
    const back = await page.eval(`for (let i = 0; i < 80 && !(typeof state !== 'undefined' && state.started && state.detail); i++) await new Promise((r) => setTimeout(r, 100));
      return { q: state.q, input: $('searchInput').value, open: !$('detail').hidden, id: state.detail && state.detail.id }`);
    // 刷新：等新页面加载完再读（旧页面做个记号，免得读到还没换掉的旧页面）
    await page.eval(`window.__oldPage = true; return true`);
    await page.send('Page.reload', {});
    for (let i = 0; i < 100; i++) {
      await new Promise((r) => setTimeout(r, 100));
      try { if (await page.eval(`return !window.__oldPage && document.readyState === 'complete' && typeof state !== 'undefined' && !!state.started`)) break; } catch { /* 正在刷新 */ }
    }
    const fresh = await page.eval(`for (let i = 0; i < 80 && !(typeof state !== 'undefined' && state.started); i++) await new Promise((r) => setTimeout(r, 100));
      await new Promise((r) => setTimeout(r, 300));
      const r = { q: state.q, open: !$('detail').hidden };
      sessionStorage.removeItem('vrc-view'); return r`);
    expect(back.q === before.q && back.input === before.q && back.open && back.id === before.id, '回来应恢复：' + JSON.stringify({ before, back }));
    expect(fresh.q === '' && !fresh.open, '刷新不恢复：' + JSON.stringify(fresh));
  });
  // 新建一个成员账号，后面用
  await page.eval(`const r = await fetch('api/accounts', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
    body: JSON.stringify({ action: 'create', name: ${JSON.stringify(MEMBER.name)}, password: ${JSON.stringify(MEMBER.password)}, role: 'member' }) });
    if (!r.ok) throw new Error('新建成员失败 ' + r.status); return true`);
  await test('成员引导：没有全库开关，跳过会丢弃草稿并记住选择', async () => {
    await login(MEMBER);
    await page.device({ width: 390, height: 720, mobile: true });
    try {
      await load(page, '?member-guide=1', true);
      const result = await page.eval(`
        await __t.until(() => $('startGuide').open, 5000, '成员引导');
        const steps = [...$('guideSteps').children].map(el => el.textContent);
        $('guideNext').click();
        const preview = $('guidePreviewTitle').textContent;
        const fits = $('startGuide').getBoundingClientRect().width < innerWidth;
        $('guideCleanTitle').click();
        const changed = preview !== $('guidePreviewTitle').textContent;
        $('guideSkip').click();
        await __t.until(() => !$('startGuide').open);
        return { steps, fits, changed, account: await api('api/me') };
      `);
      expect(result.fits && result.changed && result.steps.length === 3 && result.steps[0].includes('界面语言') && !result.steps.some(step => step.includes('素材库设置')) &&
        !result.account.guidePending && result.account.prefs.cleanTitle === undefined, JSON.stringify(result));
      await load(page, '?member-guide=2', true);
      expect(await page.eval("return !$('startGuide').open"), '清空浏览器存储后仍应记得已跳过');
    } finally {
      await login(ADMIN);
    }
  });

  console.log('电脑（1280×800，鼠标）');
  await page.device({ width: 1280, height: 800 });
  await load(page, '', true);
  await page.eval(`await __t.idle(); await __t.until(async () => (await fetch('api/state').then((r) => r.json())).suggestStats?.at, 20000, '整理建议'); return true`);
  await load(page);

  await test('页面打开没有脚本错误，卡片可以拖放', async () => {
    const r = await page.eval(`return { n: document.querySelectorAll('.card[data-index]').length, total: state.total, drag: document.querySelector('.card').getAttribute('draggable') }`);
    expect(r.n > 0 && r.total > 30, '素材太少：' + JSON.stringify(r));
    expect(r.drag === 'true', '电脑上卡片应可拖放');
    expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | '));
  });

  for (const kind of ['merge', 'booth', 'file', 'unzip']) {
    await test('重复浮窗 ' + kind + '：多份素材可滚动，打开、定位和合并入口正确', async () => {
      const result = await page.eval(`
        const card = document.querySelector('.card[data-index]');
        const index = Number(card.dataset.index), source = state.items[index];
        const pop = $('dupPop'), calls = [];
        const others = Array.from({ length: 12 }, (_, i) => ({ id: 'merge-other-' + i, title: '测试款式 ' + i, path: '0/未整理', size: 600 * 1024 * 1024 }));
        const item = { ...source, booth: ${JSON.stringify(['merge', 'booth'].includes(kind) ? '1234567' : '')}, dup: { kind: ${JSON.stringify(kind)}, count: others.length + 1, others } };
        const original = { openItemById, locateItem, openMergeDialog };
        const template = document.createElement('template');
        template.innerHTML = cardHTML(item, index);
        const replacement = template.content.firstElementChild;
        const badge = replacement.querySelector('[data-dup-pop]');
        try {
          state.items[index] = item;
          card.replaceWith(replacement);
          openItemById = id => calls.push(['open', id]);
          locateItem = (id, path) => calls.push(['locate', id, path]);
          openMergeDialog = selected => calls.push(['plan', selected.id]);
          badge.click();
          const list = pop.querySelector('.dup-pop-list');
          const shown = !pop.hidden && document.activeElement === pop && badge.getAttribute('aria-expanded') === 'true' &&
            $(pop.getAttribute('aria-labelledby')).textContent === ${JSON.stringify(kind === 'merge' ? '合并补全' : '疑似重复')} && list.children.length === others.length;
          list.scrollTop = list.scrollHeight;
          await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)));
          const scrolls = list.scrollTop > 0 && !pop.hidden;
          document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
          const restored = pop.hidden && document.activeElement === badge && badge.getAttribute('aria-expanded') === 'false';
          badge.click(); pop.querySelector('[data-dup-open="2"]').click();
          badge.click(); pop.querySelector('[data-dup-locate="4"]').click();
          badge.click();
          const mergeButton = pop.querySelector('[data-dup-merge]');
          const hasPlan = Boolean(mergeButton) === Boolean(item.booth);
          if (mergeButton) mergeButton.click();
          else pop.querySelector('[data-close-dup-pop]').click();
          return { shown, scrolls, restored, hasPlan, actions: pop.hidden && JSON.stringify(calls) ===
            JSON.stringify([['open', others[2].id], ['locate', others[4].id, others[4].path], ...(item.booth ? [['plan', source.id]] : [])]) };
        } finally {
          hideDupPop();
          ({ openItemById, locateItem, openMergeDialog } = original);
          state.items[index] = source;
          replacement.replaceWith(card);
        }
      `);
      expect(Object.values(result).every(Boolean), JSON.stringify(result));
    });
  }

  await test('导出诊断文件附上问题描述和故障记录，过滤请求中的私密内容', async () => {
    const ok = await page.eval(`
      await openSettings();
      showSettingsTab('about');
      const click = HTMLAnchorElement.prototype.click;
      let file;
      try {
        HTMLAnchorElement.prototype.click = function () { file = fetch(this.href).then(r => r.text()); };
        recordSupportRequest('api/upload/private-file?token=private-key', 503, performance.now());
        $('aboutProblem').value = '上传卡住了';
        $('aboutExportSupport').click();
        await __t.until(() => Boolean(file));
        const text = await file;
        return text.includes('上传卡住了') && text.includes('最近服务端事件') &&
          text.includes('upload · HTTP 503') && !text.includes('private-file') && !text.includes('private-key');
      } finally {
        HTMLAnchorElement.prototype.click = click;
        $('aboutProblem').value = '';
        closeSettings();
      }
    `);
    expect(ok, '导出的日志内容不正确');
  });

  await test('关于页显示本版更新、扫描和备份，并可复制脱敏报告', async () => {
    const checked = await page.eval(`
      await openSettings();
      showSettingsTab('about');
      const original = copyText;
      let report = '';
      try {
        const settings = await api('api/settings');
        $('aboutReleases').open = true;
        await __t.until(() => $('aboutReleaseList').querySelector('h4')?.textContent.includes(settings.version));
        await __t.until(() => !$('aboutCopySupport').disabled);
        copyText = async (text) => { report = text; return true; };
        $('aboutCopySupport').click();
        await __t.until(() => !!report);
        const state = $('aboutInfo').textContent;
        return $('aboutVersions').textContent.includes(settings.version) &&
          state.includes('最近扫描') && state.includes('扫描耗时') && state.includes('最近应用数据备份') &&
          report.includes('运行环境') && report.includes('最近错误摘要') &&
          !report.includes(settings.dataDir) && settings.roots.every(path => !report.includes(path));
      } finally {
        copyText = original;
        $('aboutReleases').open = false;
        showSettingsTab('general');
        closeSettings();
      }
    `);
    expect(checked, '关于页的字段、发布记录或可分享诊断有误');
  });

  await test('关于页反馈：预填 GitHub Issue，只携带描述与运行信息，长反馈可完整复制', async () => {
    const result = await page.eval(`
      await openSettings();
      showSettingsTab('about');
      const dialog = $('feedbackDialog'), field = $('feedbackDescription');
      const opened = [], anchorClick = HTMLAnchorElement.prototype.click, originalCopy = copyText;
      let copied = '';
      HTMLAnchorElement.prototype.click = function () {
        if (this.id === 'feedbackGitHub') { opened.push(new URL(this.href)); return; }
        return anchorClick.call(this);
      };
      copyText = async text => { copied = text; return true; };
      try {
        $('aboutFeedback').click();
        $('feedbackSubmit').click();
        const initial = dialog.open && document.activeElement === field && !opened.length;
        field.value = '点击 A&角色 #1？\\n结果没有更新';
        $('feedbackSubmit').click();
        const url = opened[0];
        const body = url.searchParams.get('body');
        const valid = url.origin === 'https://github.com' && url.pathname === '/hazyshore/vrc-library/issues/new' &&
          url.searchParams.get('title') === '[Bug] 点击 A&角色 #1？' && body.includes(field.value) &&
          body.includes(settingsData.version) && !body.includes(settingsData.dataDir) &&
          settingsData.roots.every(root => !body.includes(root)) && !body.includes(me.name);
        const trigger = $('feedbackTypeBox').querySelector('.fsel-btn');
        trigger.click();
        const list = $('feedbackTypeBox').querySelector('[role="listbox"]');
        const menu = !list.hidden && list.querySelector('[aria-selected="true"]').textContent.includes('报告 Bug');
        [...list.querySelectorAll('[role="option"]')].find(option => option.textContent.includes('改进建议')).click();
        const selected = list.hidden && $('feedbackType').value === 'idea' && trigger.textContent.includes('改进建议');
        field.value = '建议保留搜索状态。'.repeat(180);
        $('feedbackSubmit').click();
        const manual = new URL($('feedbackGitHub').href);
        const fallback = opened.length === 1 && !$('feedbackGitHub').hidden && !manual.searchParams.has('body') &&
          manual.searchParams.get('title').startsWith('[建议]');
        $('feedbackCopy').click();
        const complete = copied.includes(field.value);
        $('feedbackClose').click();
        $('aboutFeedback').click();
        return initial && valid && menu && selected && fallback && complete && field.value.length > 1000;
      } finally {
        HTMLAnchorElement.prototype.click = anchorClick;
        copyText = originalCopy;
        dialog.close();
        $('feedbackForm').reset();
        closeSettings();
      }
    `);
    expect(result, 'GitHub 预填、脱敏范围或长反馈回退有误');
  });

  await test('应用更新：升级前展示改动，自动提示一次，关于页可以再次检查', async () => {
    const result = await page.eval(`
      const original = window.fetch, previous = store.get('seenAppUpdates', {});
      let version = '0.159.10';
      const changes = ['改进飞牛素材扫描', '保留 <em>自定义</em> 分类名称'];
      const dialog = $('appUpdateDialog');
      store.set('seenAppUpdates', {}, true);
      window.fetch = (url, opts) => String(url) === 'api/about/update'
        ? Promise.resolve(new Response(JSON.stringify({configured:true, channel:'fnos', current:'0.159.9',
          feed:{fnos:{version, url:'https://example.com/releases', changes}}}))) : original(url, opts);
      try {
        await checkAppUpdate();
        const first = dialog.open && dialog.textContent.includes('飞牛服务端') && dialog.textContent.includes('0.159.9 → 0.159.10') &&
          dialog.querySelector('a')?.href === 'https://example.com/releases';
        const notes = () => JSON.stringify([...dialog.querySelectorAll('li')].map(item => item.textContent)) === JSON.stringify(changes) &&
          !dialog.querySelector('.app-update-changes em');
        const automaticNotes = notes();
        if (dialog.open) dialog.close();
        await checkAppUpdate();
        const once = !dialog.open;
        await openSettings();
        showSettingsTab('about');
        $('appUpdateCheck').click();
        await __t.until(() => dialog.open && !$('appUpdateCheck').disabled, 3000, '手动检查更新');
        const manualNotes = notes();
        dialog.close();
        version = '0.159.8';
        await checkAppUpdate(true);
        return {first, once, automaticNotes, manualNotes, current: !dialog.open && $('appUpdateStatus').textContent.includes('均为最新版本')};
      } finally {
        window.fetch = original;
        store.set('seenAppUpdates', previous, true);
        if (dialog.open) dialog.close();
        showSettingsTab('general');
        closeSettings();
      }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('Docker 更新：有可安装的新版时弹窗可发起更新，并显示回退结果', async () => {
    const result = await page.eval(`
      const original = window.fetch, previous = store.get('seenAppUpdates', {});
      const dialog = $('appUpdateDialog');
      let started = '';
      store.set('seenAppUpdates', {}, true);
      window.fetch = (url, opts) => {
        const method = opts?.method || 'GET';
        if (String(url) === 'api/about/update') return Promise.resolve(new Response(JSON.stringify({configured:true,
          channel:'docker', current:'0.160.0', dockerInstall:true, feed:{docker:{version:'0.160.1'}}})));
        if (String(url) === 'api/about/docker-update' && method === 'POST') {
          started = JSON.parse(opts.body).version;
          return Promise.resolve(new Response('{}', {status:202}));
        }
        if (String(url) === 'api/about/docker-update') return Promise.resolve(new Response(JSON.stringify({current:'0.160.0',
          version:'0.160.1', phase:'failed', message:'新版启动未通过检查，已切回上一版。'})));
        return original(url, opts);
      };
      try {
        await checkAppUpdate();
        const action = $('appUpdateDockerInstall');
        if (!dialog.open || !action || action.textContent !== '更新并重启' ||
          !dialog.textContent.includes('版本源暂未提供更新内容')) return false;
        action.click();
        await __t.until(() => $('appUpdateInstallStatus').textContent.includes('已切回上一版') && !action.disabled, 7000, 'Docker 更新结果');
        return started === '0.160.1';
      } finally {
        window.fetch = original;
        store.set('seenAppUpdates', previous, true);
        if (dialog.open) dialog.close();
        $('appUpdateInstallStatus').textContent = '';
      }
    `);
    expect(result, 'Docker 更新按钮、请求或回退状态有误');
  });

  await test('素材圆盘：卡片上按住右键拖动弹出圆盘，松开执行（收藏），之后不弹右键菜单；只是右键单击照旧弹菜单', async () => {
    const r = await page.eval(`
      const card = document.querySelector('.card[data-index]');
      const item = state.items[Number(card.dataset.index)];
      const was = Boolean(item.fav);
      const b = card.getBoundingClientRect(), x = b.left + b.width / 2, y = b.top + b.height / 2;
      const ev = (type, init) => (type === 'contextmenu' ? new MouseEvent(type, init) : new PointerEvent(type, init));
      const fire = (target, type, init) => target.dispatchEvent(ev(type, { bubbles: true, cancelable: true, pointerType: 'mouse', clientX: x, clientY: y, ...init }));
      fire(card, 'pointerdown', { button: 2, buttons: 2 });
      fire(window, 'pointermove', { buttons: 2, clientX: x + 4, clientY: y });
      const early = Boolean(document.querySelector('.rw.on'));
      fire(window, 'pointermove', { buttons: 2, clientX: x, clientY: y - 90 }); // 往上：第一格「收藏」
      const wheel = document.querySelector('.rw.on');
      const cells = wheel ? wheel.querySelectorAll('.rw-cell').length : 0;
      const hot = wheel && wheel.querySelector('.rw-cell.hot text')?.textContent;
      // 动效：被拖的卡片描边、其余变暗；小三角露出来；选中格时中心换成图标、封面隐去
      const spot = document.body.classList.contains('rw-dim') && card.classList.contains('rw-focus');
      const needle = wheel && wheel.querySelector('.rw-needle.show') !== null;
      const hub = wheel && wheel.classList.contains('picking') && wheel.querySelector('.rw-hub-ico').getAttribute('d') !== '';
      fire(window, 'pointerup', { button: 2, buttons: 0, clientX: x, clientY: y - 90 });
      const unspot = !document.body.classList.contains('rw-dim') && !document.querySelector('.card.rw-focus');
      const flew = document.querySelector('.rw-fx-star') !== null; // 收藏：星星飞到卡片上
      fire(card, 'contextmenu', { button: 2 });
      const menuAfterWheel = !document.getElementById('ctxMenu').hidden;
      await __t.until(() => Boolean(item.fav) !== was, 3000, '收藏');
      const fav = Boolean(item.fav) !== was;
      await new Promise((r) => setTimeout(r, 450));
      // 只是右键单击：照旧弹右键菜单（收藏后卡片重画过，重新取）
      const card2 = document.querySelector('.card[data-index]');
      fire(card2, 'pointerdown', { button: 2, buttons: 2 });
      fire(window, 'pointerup', { button: 2, buttons: 0 });
      fire(card2, 'contextmenu', { button: 2 });
      const menuOnClick = !document.getElementById('ctxMenu').hidden;
      hideMenu();
      if (Boolean(item.fav) !== was) await setFavorite(item, was); // 还原
      return { early, cells, hot, menuAfterWheel, fav, menuOnClick, spot, needle, hub, unspot, flew };`);
    expect(!r.early, '只动一点点（没到拖动距离）不该弹圆盘');
    expect(r.cells === 5 && /收藏/.test(r.hot || ''), '圆盘应有 5 格，往上是收藏：' + JSON.stringify(r));
    expect(r.fav, '松开右键应执行收藏');
    expect(!r.menuAfterWheel, '用了圆盘后不该再弹右键菜单');
    expect(r.menuOnClick, '只是右键单击应照旧弹右键菜单');
    expect(r.spot && r.needle && r.hub && r.unspot && r.flew, '圆盘动效（聚光、小三角、中心图标、松开后恢复、收藏星星）：' + JSON.stringify(r));
  });

  await test('素材圆盘：未关联、BOOTH 和其他商店都从同一格关联商品，保留权限限制', async () => {
    const result = await page.eval(`
      const {items} = await api('api/items?q=Loose%20Item%2002');
      const original = items.find(i => i.title === 'Loose Item 02');
      const data = await api('api/item?passive=1&id=' + original.id);
      const oldAPI = api, role = me.role, perms = me.perms;
      try {
        for (const binding of [{}, {booth:'123456'}, {source:{platform:'gumroad',id:'demo',url:'https://demo.gumroad.com/l/demo',details:{bodyVersion:1,fetched:123}}}]) {
          const item = {...original,...binding};
          api = (path,...args) => path.startsWith('api/item?') ? Promise.resolve({...data,item:{...data.item,...binding}}) : oldAPI(path,...args);
          const row = radialItems(item)[3];
          if (row.label !== '关联商品' || row.why) return '入口有误 ' + JSON.stringify(row);
          await row.run();
          if ($('boothFindDialog').hidden || findState.item !== item || $('findOtherForm').hidden) return '未打开当前素材的关联窗口';
          const expected = item.booth || item.source ? '替换来源' : '保存来源';
          if ($('findOtherForm').querySelector('button').textContent !== expected) return '关联操作应为' + expected;
          closeBoothFind();
          closeDetail();
        }
        me.role = 'member'; me.perms = {};
        if (!radialItems({booth:'123456'})[3].why) return '缺少权限仍可换绑';
        me.role = 'guest'; me.perms = {booth:true};
        if (!radialItems(original)[3].why) return '访客仍可关联';
        return 'ok';
      } finally {
        api = oldAPI; me.role = role; me.perms = perms;
        if (findState.item) closeBoothFind();
        if (state.detail) closeDetail();
      }
    `);
    expect(result === 'ok', result);
  });

  await test('扩展名称查询返回疑似匹配，详情链接能跨筛选打开素材', async () => {
    const found = await page.eval(`
      const r = await fetch('api/extension/lookup?' + new URLSearchParams({ name: 'Loose Item 02' }));
      if (!r.ok) throw new Error('查询失败 ' + r.status);
      const d = await r.json();
      const m = d.matches.find(m => m.name === 'Loose Item 02');
      if (!m || d.status !== 'name_match' || m.matchKind !== 'name') throw new Error('名称不能直接标记为已入库');
      store.set('kind', 'image'); return m;`);
    await load(page, found.libraryUrl);
    const opened = await page.eval(`await __t.until(() => !$('detail').hidden && state.detail?.id === ${JSON.stringify(found.itemId)}, 10000, '扩展详情链接'); return $('detailTitle').textContent;`);
    expect(opened.includes('Loose Item 02'), '详情应显示匹配素材：' + opened);
    await load(page, '', true);
  });

  await test('设置 → 浏览器扩展：关掉名称匹配后扩展只看商品链接，最近使用列出查询', async () => {
    const r = await page.eval(`
      await fetch('api/extension/lookup?' + new URLSearchParams({ name: 'Loose Item 02' }));
      openSettings(); showSettingsTab('extension');
      await __t.until(() => $('extUsage').querySelector('td'), 5000, '最近使用');
      $('extNameMatch').value = 'off'; $('extNameMatch').dispatchEvent(new Event('change'));
      await __t.until(async () => (await api('api/extension-settings')).nameMatch === 'off', 5000, '保存设置');
      const off = await (await fetch('api/extension/lookup?' + new URLSearchParams({ name: 'Loose Item 02' }))).json();
      $('extNameMatch').value = 'normal'; $('extNameMatch').dispatchEvent(new Event('change'));
      await __t.until(async () => (await api('api/extension-settings')).nameMatch === 'normal', 5000, '恢复设置');
      const usage = $('extUsage').textContent;
      closeSettings();
      return { off: off.status, usage, base: $('extBase').value };`);
    expect(r.off === 'no_visible_match' && r.usage.includes('今天查询') && r.base.startsWith('http'), JSON.stringify(r));
  });

  await test('设置 → 贡献：管理员看到账号维持规则（默认每天扣 1、送 7、7 天未登录删除），能保存', async () => {
    const r = await page.eval(`
      openSettings(); showSettingsTab('contrib');
      await __t.until(() => $('upkeepDaily').value !== '', 5000, '账号维持');
      const shown = [$('upkeepDaily').value, $('upkeepWelcome').value, $('upkeepExpire').value].join();
      $('upkeepDaily').value = '2'; $('upkeepSave').click();
      await __t.until(async () => (await api('api/contrib')).upkeep.daily === 2, 5000, '保存');
      $('upkeepDaily').value = '1'; $('upkeepSave').click();
      await __t.until(async () => (await api('api/contrib')).upkeep.daily === 1, 5000, '恢复');
      const adminNote = $('contribUpkeepNote').hidden; // 管理员不扣分，不显示提醒
      const heads = [...$('contribBoard').querySelectorAll('thead th')].map((th) => th.textContent);
      const cells = $('contribBoard').querySelector('tbody tr').children.length;
      closeSettings();
      return { shown, adminNote, heads, cells };`);
    expect(r.shown === '1,7,7' && r.adminNote && r.heads[5] === '可用积分' && r.cells === r.heads.length, JSON.stringify(r));
  });

  await test('积分赠送：管理员与成员互赠，回复丢失后刷新重试只扣一次', async () => {
    try {
      const before = await page.eval(`
        await api('api/contrib', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({action:'adjust', user:me.name, points:100, reason:'赠送回归测试'})});
        await openSettings(); showSettingsTab('contrib'); await loadContrib();
        const before = contribView.data.me.balance;
        const oldFetch = window.fetch;
        window.fetch = async (url, options) => {
          const response = await oldFetch(url, options);
          if (String(url).includes('api/contrib') && options?.method === 'POST' && JSON.parse(options.body).action === 'gift') {
            window.fetch = oldFetch;
            if (!response.ok) throw new Error('赠送被拒绝');
            throw new Error('测试响应丢失');
          }
          return response;
        };
        $('contribGiftUser').value = ${JSON.stringify(MEMBER.name)};
        $('contribGiftPoints').value = '5';
        $('contribGiftBtn').click();
        await __t.until(() => $('contribGiftStatus').textContent.includes('测试响应丢失'));
        return before;
      `);
      await load(page);
      const retried = await page.eval(`
        await openSettings(); showSettingsTab('contrib'); await loadContrib();
        const restored = $('contribGiftUser').value === ${JSON.stringify(MEMBER.name)} && $('contribGiftPoints').value === '5';
        $('contribGiftBtn').click();
        await __t.until(() => $('contribGiftStatus').textContent.startsWith('已赠送'));
        return {restored, balance:contribView.data.me.balance, pending:store.get('contribGiftPending', null)};
      `);
      expect(retried.restored && retried.balance === before - 5 && retried.pending === null, JSON.stringify(retried));
      await login(MEMBER);
      await load(page);
      const member = await page.eval(`
        await openSettings(); showSettingsTab('contrib'); await loadContrib();
        const before = contribView.data.me.balance;
        const received = contribView.data.recent.some(e => e.kind === 'gift_in' && e.peer === ${JSON.stringify(ADMIN.name)} && e.points === 5);
        const canGift = !!$('contribGiftBtn').getBoundingClientRect().height;
        $('contribGiftUser').value = ${JSON.stringify(ADMIN.name)};
        $('contribGiftPoints').value = '2';
        $('contribGiftBtn').click();
        await __t.until(() => $('contribGiftStatus').textContent.startsWith('已赠送'));
        return {received,canGift,spent:contribView.data.me.balance === before - 2};
      `);
      expect(Object.values(member).every(Boolean), JSON.stringify(member));
    } finally {
      await login(ADMIN);
      await load(page);
    }
  });

  await test('卡片左上角显示补图权限提示，和文件数量角标分行', async () => {
    const result = await page.eval(`
      const item = {...state.items[0], kind:'folder', files:[{n:'a.zip',e:'zip',s:2},{n:'b.zip',e:'zip',s:3}], previewWriteDenied:true};
      const sample = document.createElement('div');
      sample.style.cssText = 'position:fixed;width:180px;left:0;top:0';
      document.body.appendChild(sample);
      try {
        sample.innerHTML = cardHTML(item, 0);
        const badge = sample.querySelector('.preview-write-badge');
        const cover = sample.querySelector('.cover').getBoundingClientRect();
        const box = badge.getBoundingClientRect();
        const shown = badge.textContent === '补图无权限' && box.width > 0 && box.left-cover.left < 32 && box.top-cover.top < 12;
        const separated = box.bottom <= sample.querySelector('.badge').getBoundingClientRect().top;
        delete item.previewWriteDenied;
        sample.innerHTML = cardHTML(item, 0);
        return shown && separated && !sample.querySelector('.preview-write-badge');
      } finally { sample.remove(); }
    `);
    expect(result,'权限标记应只在受影响的卡片左上角显示');
  });

  await test('已购与成员已购标在卡片左上角，和新入库点及其他角标错开', async () => {
    const result = await page.eval(`
      const item = {...state.items[0], kind:'folder', files:Array.from({length:29}, (_, n) => ({n:n+'.zip',e:'zip',s:2})),
        boothPurchase:'member', previewWriteDenied:true, fav:true, dup:{kind:'file',count:2,others:[]}};
      const sample = document.createElement('div');
      sample.style.cssText = 'position:fixed;width:140px;left:0;top:0';
      document.body.appendChild(sample);
      try {
        sample.innerHTML = cardHTML(item, 0);
        const cover = sample.querySelector('.cover');
        if (!cover.querySelector('.new-dot')) cover.insertAdjacentHTML('afterbegin', '<span class="new-dot"></span>');
        const status = cover.querySelector('.purchase-badge');
        const rect = status.getBoundingClientRect();
        const aligned = rect.top-cover.getBoundingClientRect().top < 12 &&
          cover.querySelector('.new-dot').getBoundingClientRect().right <= rect.left &&
          rect.bottom <= cover.querySelector('.preview-write-badge').getBoundingClientRect().top &&
          rect.right <= cover.getBoundingClientRect().right;
        sample.classList.add('selecting');
        const check = getComputedStyle(cover, '::after');
        const bounds = cover.getBoundingClientRect();
        const right = bounds.left + parseFloat(check.left) + parseFloat(check.width) + 2 * parseFloat(check.borderLeftWidth);
        const bottom = bounds.top + parseFloat(check.top) + parseFloat(check.height) + 2 * parseFloat(check.borderTopWidth);
        const box = selector => cover.querySelector(selector).getBoundingClientRect();
        const separate = parseFloat(check.left) === 8 && right <= box('.fav-btn').left &&
          bottom <= box('.new-dot').top && bottom <= box('.purchase-badge').top &&
          box('.badge').bottom <= box('.dup-badge').top;
        sample.classList.remove('selecting');
        if (!separate || box('.purchase-badge').top !== rect.top) throw Error('多选框应在左上角，避开收藏、新入库圆点和角标，退出时恢复');
        const member = status.textContent === '成员已购' && sample.querySelector('.card').getAttribute('aria-label').includes('，成员已购，补图无权限');
        item.boothPurchase = 'self';
        sample.innerHTML = cardHTML(item, 0);
        const own = sample.querySelectorAll('.purchase-badge').length === 1 &&
          sample.querySelector('.purchase-badge').textContent === '已购';
        delete item.boothPurchase;
        sample.innerHTML = cardHTML(item, 0);
        return aligned && member && own && !sample.querySelector('.purchase-badge');
      } finally { sample.remove(); }
    `);
    expect(result,'购买者和其他成员应各看到相应的角标');
  });

  await test('图片商品的详情提供原件下载，展示图仍只用于预览', async () => {
    const ok = await page.eval(`
      const source = state.items.find(i => i.cover);
      const item = {...source, kind:'pack', count:3, images:[source.cover],
        files:[{n:'Face.png',e:'png',s:10},{n:'Mask.psd',e:'psd',s:20}]};
      const before = state.detail;
      try {
        state.detail = item;
        renderDetail(item, null);
        const links = [...$('detailFiles').querySelectorAll('a[download]')].map(a => new URL(a.href));
        return links.length === 2 && links.every((url, i) =>
          url.searchParams.get('dl') === '1' && url.searchParams.get('n') === item.files[i].n)
          && !$('filesTitle').textContent.includes('不提供下载');
      } finally { state.detail = before; }
    `);
    expect(ok, '图片原件应有独立的下载链接');
  });

  await test('缩略图加载动画只在可见区域运行，滚动后重新开启，标志眨眼采用单次动画', async () => {
    const r = await page.eval(`
      const grid = $('grid'), main = $('main');
      const saved = grid.innerHTML, top = main.scrollTop, done = state.done;
      state.done = true;
      try {
        grid.innerHTML = skeleton(80);
        main.scrollTop = 0;
        const covers = [...grid.querySelectorAll('.cover')];
        await __t.until(() => covers[0].classList.contains('thumbnail-visible'));
        const offscreen = covers.find(el => el.getBoundingClientRect().top > main.getBoundingClientRect().bottom + 100);
        const stopped = getComputedStyle(offscreen).animationName === 'none';
        offscreen.scrollIntoView({block:'center'});
        await __t.until(() => offscreen.classList.contains('thumbnail-visible') && !covers[0].classList.contains('thumbnail-visible'));
        const changed = getComputedStyle(offscreen).animationName === 'shimmer' && getComputedStyle(covers[0]).animationName === 'none';
        const blink = getComputedStyle($('brandMascot').querySelector('.pupil')).animationIterationCount !== 'infinite';
        return {stopped,changed,blink};
      } finally {
        grid.innerHTML = saved;
        main.scrollTop = top;
        state.done = done;
      }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
  });

  await test('封面加载完成或最终失败后解除动画监听，已加载卡片滚动不再改写状态', async () => {
    const r = await page.eval(`
      const grid = $('grid'), main = $('main');
      const saved = grid.innerHTML, top = main.scrollTop, done = state.done;
      state.done = true;
      let observer;
      try {
        grid.innerHTML = '<div class="card"><div class="cover"><img></div></div>';
        main.scrollTop = 0;
        const cover = grid.querySelector('.cover'), img = cover.querySelector('img');
        await __t.until(() => cover.classList.contains('thumbnail-visible'));
        img.onload = () => img.classList.add('loaded');
        img.src = 'data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7';
        await __t.until(() => img.complete && img.naturalWidth && !cover.classList.contains('thumbnail-visible'));
        const released = !cover.classList.contains('thumbnail-visible');

        grid.innerHTML = '<div class="card"><div class="cover"><img></div></div>';
        const failedCover = grid.querySelector('.cover'), failedImg = failedCover.querySelector('img');
        await __t.until(() => failedCover.classList.contains('thumbnail-visible'));
        failedImg.onerror = () => failedImg.replaceWith(document.createElement('div'));
        failedImg.dispatchEvent(new Event('error'));
        await __t.until(() => !failedCover.classList.contains('thumbnail-visible'));

        grid.innerHTML = Array.from({length:80}, () => '<div class="card"><div class="cover"><img class="loaded"></div></div>').join('');
        await __t.wait(150);
        let changes = 0;
        observer = new MutationObserver(records => { changes += records.length; });
        observer.observe(grid, {subtree:true,attributes:true,attributeFilter:['class']});
        main.scrollTop = main.scrollHeight;
        await __t.wait(150);
        main.scrollTop = 0;
        await __t.wait(150);
        return {released,failed:!failedCover.classList.contains('thumbnail-visible'),quiet:changes===0};
      } finally {
        observer?.disconnect();
        grid.innerHTML = saved;
        main.scrollTop = top;
        state.done = done;
      }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
  });

  await test('毛玻璃主题：浅色与深色可切换、保存并恢复，普通主题清除材质', async () => {
    const r = await page.eval(`
      const previous = prefs.theme;
      const wasDesktop = document.documentElement.classList.contains('desktop');
      document.documentElement.classList.add('desktop');
      try {
        await openSettings();
        showSettingsTab('general');
        const select = $('themeSelect');
        const change = value => { select.value=value; select.dispatchEvent(new Event('change',{bubbles:true})); };
        change('glass-light');
        const light = document.documentElement.dataset.theme==='light' && document.documentElement.dataset.material==='glass';
        change('glass-dark');
        const dark = document.documentElement.dataset.theme==='dark' && document.documentElement.dataset.material==='glass';
        await __t.until(async () => (await api('api/me')).prefs.theme==='glass-dark');
        await loadMe();
        applyPrefs();
        const restored = prefs.theme==='glass-dark' && document.documentElement.dataset.material==='glass';
        change('light');
        const plain = document.documentElement.dataset.theme==='light' && !document.documentElement.dataset.material;
        const opaque = () => [document.body, $('main'), $('sidebar'), document.querySelector('.topbar')].every(el => {
          const color = getComputedStyle(el).backgroundColor;
          return color !== 'transparent' && !color.startsWith('rgba(') && !color.includes(' / ');
        });
        const solidLight = opaque();
        change('dark');
        const solidDark = opaque();
        change('glass-light');
        const glass = getComputedStyle(document.body).backgroundColor === 'rgba(0, 0, 0, 0)';
        return {light,dark,restored,plain,solidLight,solidDark,glass};
      } finally {
        document.documentElement.classList.toggle('desktop', wasDesktop);
        setPref('theme', previous);
        closeSettings();
      }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
  });

  await test('空的子分类标签和其他标签一样大（不套用「没有素材」提示框的样式）', async () => {
    const r = await page.eval(`
      const saved = state.lastSubdirs;
      renderLocation([{ name: 'Has Items', path: '0/zz-a', count: 3 }, { name: 'Empty One', path: '0/zz-b', count: 0 }]);
      const full = document.querySelector('#subdirs [data-dir="0/zz-a"]').getBoundingClientRect();
      const empty = document.querySelector('#subdirs [data-dir="0/zz-b"]');
      const box = empty.getBoundingClientRect();
      const res = { full: Math.round(full.height), empty: Math.round(box.height), dashed: getComputedStyle(empty).borderStyle };
      renderLocation(saved);
      return res;`);
    expect(Math.abs(r.empty - r.full) <= 2 && r.dashed.includes('dashed'), JSON.stringify(r));
  });

  await test('设置 → 机器人接入：创建 Token 只显示一次，机器人能用它查询，撤销后立即失效', async () => {
    const r = await page.eval(`
      openSettings(); showSettingsTab('bot');
      await __t.until(() => $('botUser').options.length > 0 && $('botScopes').querySelector('input'), 5000, '机器人设置');
      $('botName').value = '测试机器人';
      $('botCreate').requestSubmit();
      await __t.until(() => !$('botSecret').hidden && $('botSecretValue').value.startsWith('vrcb_'), 5000, '新 Token');
      const token = $('botSecretValue').value;
      const info = await (await fetch('api/coopanion/v1/info', { headers: { Authorization: 'Bearer ' + token } })).json();
      const search = await (await fetch('api/coopanion/v1/search?limit=2', { headers: { Authorization: 'Bearer ' + token } })).json();
      const listed = $('botTokens').textContent.includes('测试机器人');
      $('botSecretHide').click();
      const revokeBtn = document.querySelector('[data-bot-revoke]');
      const realConfirm = window.confirm; window.confirm = () => true;
      revokeBtn.click();
      window.confirm = realConfirm;
      await __t.until(() => $('botTokens').textContent.includes('已撤销'), 5000, '撤销');
      // 用原生 fetch：页面包过的 fetch 遇到 401 会跳登录页（core.js），机器人接口的 401 不该影响页面
      const after = (await nativeFetch('api/coopanion/v1/info', { headers: { Authorization: 'Bearer ' + token } })).status;
      const cookieOnly = (await nativeFetch('api/coopanion/v1/info')).status; // 网页登录的 Cookie 不能当机器人凭据
      // 最近记录：三种标签宽度一致、文字不溢出（「免费鸡蛋」曾撞上鸡蛋图标的 .egg 被压成 22px）
      renderBotAdmin({ ...bot.data, jobs: [{ id: 'job_1', tokenName: 't', booth: '1234', title: 'Egg', files: 1, created: 1, ready: 2 }],
        shares: [{ id: 'share_1', tokenName: 't', title: 'File', name: 'a.zip', size: 1, created: 1, status: 'done', uses: 1 }],
        spells: [{ id: 'spell_1', tokenName: 't', title: 'Spell', created: 1, expires: 2 }] });
      const kinds = [...$('botRecords').querySelectorAll('.bot-rec-kind')];
      const chips = { n: kinds.length, overflow: kinds.some((k) => k.scrollWidth > k.clientWidth + 1), widths: [...new Set(kinds.map((k) => Math.round(k.getBoundingClientRect().width)))].length };
      closeSettings();
      return { caps: info.capabilities, items: (search.items || []).length, listed, hidden: $('botSecret').hidden, after, cookieOnly, lan: $('botLanMore').textContent, chips };`);
    expect(r.caps.includes('search') && r.items === 2 && r.listed && r.hidden && r.after === 401 && r.cookieOnly === 401 && r.lan.includes('只监听本机') && r.chips.n === 3 && !r.chips.overflow && r.chips.widths === 1, JSON.stringify(r)); // 测试服务只监听 127.0.0.1
  });

  await test('彻底删除：点两下（位置不同），手快连点不算', async () => {
    const r = await page.eval(`
      let result = null;
      confirmDelete({ title: 't', intro: 'i', lines: [{ name: 'a.zip', size: 1024 }], total: 1024, permanent: true }).then((ok) => { result = ok; });
      const armHiddenBefore = $('deleteArm').hidden;
      $('deleteConfirm').click();
      const armShown = !$('deleteArm').hidden;
      const moved = $('deleteArmBtn').getBoundingClientRect().top < $('deleteConfirm').getBoundingClientRect().top;
      $('deleteArmBtn').click(); // 紧接着连点：不算
      await __t.wait(50);
      const tooFast = result;
      await __t.wait(450);
      $('deleteArmBtn').click();
      await __t.until(() => result !== null, 2000, '确认');
      return { armHiddenBefore, armShown, moved, tooFast, result, closed: $('deleteDialog').hidden };`);
    expect(r.armHiddenBefore && r.armShown && r.moved && r.tooFast === null && r.result === true && r.closed, JSON.stringify(r));
  });

  await test('BOOTH 已购：没连账号时显示连接步骤，Cookie 格式不对会提示', async () => {
    const r = await page.eval(`
      $('ownedBtn').click();
      await __t.until(() => !$('ownedDialog').hidden && !$('ownedSetup').hidden, 5000, '连接步骤');
      const headHidden = $('ownedHead').hidden;
      $('ownedCookie').value = 'bad value';
      $('ownedCookieSave').click();
      await __t.until(() => !$('toast').hidden && $('toast').textContent.includes('Cookie'), 5000, '格式提示');
      const msg = $('toast').textContent;
      closeOwned();
      return { headHidden, msg, closed: $('ownedDialog').hidden };`);
    expect(r.headHidden && r.closed && r.msg.includes('认不出'), JSON.stringify(r));
  });

  await test('下拉框：BOOTH 分类、商店和设置统一箭头留白，Esc 只关闭选项菜单', async () => {
    const r = await page.eval(`
      const ids = ['ownedBrowseCat', 'ownedBrowseMode', 'ownedBrowseSort', 'ownedDailyDate', 'catalogCategory', 'catalogSort', 'sourceEngine', 'newAccountRole', 'pfLensPool'];
      const inset = getComputedStyle(document.documentElement).getPropertyValue('--select-inset').trim();
      const bad = ids.filter(id => {
        const css = getComputedStyle($(id));
        return css.paddingLeft !== inset || parseFloat(css.paddingRight) < parseFloat(inset) + 18 ||
          css.backgroundImage === 'none' || !css.backgroundPositionX.includes(inset);
      });
      const trigger = getComputedStyle($('sortSelectBox').querySelector('.fsel-btn'));
      const cat = $('ownedBrowseCat');
      const old = Array.from(cat.options);
      try {
        $('ownedDialog').hidden = false;
        cat.add(new Option('3Dモーション・アニメーション', 'long'));
        cat.lastElementChild.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
        const picker = !CSS.supports('appearance: base-select') || !CSS.supports('selector(select::picker(select))') ||
          (getComputedStyle(cat).appearance === 'base-select' && getComputedStyle(cat, '::picker(select)').borderRadius === '12px');
        return { bad, picker, kept: !$('ownedDialog').hidden, aligned: trigger.paddingRight === inset && trigger.paddingLeft === inset };
      } finally {
        cat.replaceChildren(...old);
        closeOwned();
      }
    `);
    expect(!r.bad.length && r.picker && r.kept && r.aligned, JSON.stringify(r));
  });

  await test('BOOTH 免费商品：读到的文件按库里有 / 下载中 / 可下载显示，链接不对会提示', async () => {
    const r = await page.eval(`
      $('ownedBtn').click();
      await __t.until(() => !$('ownedDialog').hidden && !$('ownedSetup').hidden, 5000, '已购窗口');
      const real = owned.data;
      renderOwned({ ...real, hasCookie: true, items: [], target: '0/x', canDownload: true,
        downloads: [{ booth: '777', file: '8002', name: 'b.zip', status: 'queued' }],
        free: { price: '¥ 0', paid: 1, variations: [{ name: 'Free', price: 0, files: ['8001', '8002', '8003'] }, { name: 'Support', price: 500 }], item: { id: '777', title: 'Free Suit', shop: 'Shop', files: [
          { id: '8001', name: 'a.zip', size: '1 MB' }, { id: '8002', name: 'b.zip' }, { id: '8003', name: 'c.zip', have: true }] } } });
      const box = $('ownedFree');
      const shown = !box.hidden && box.textContent.includes('Free Suit') && box.textContent.includes('1 MB');
      const buttons = [...box.querySelectorAll('[data-free-download]')].map((b) => b.dataset.freeDownload);
      const text = box.textContent;
      const eggQueued = !!box.querySelector('.egg.queued');
      // 点「下载」先选位置：弹出选择器、写明下哪个文件，还没开始下
      box.querySelector('[data-free-download="8001"]').click();
      await __t.until(() => !$('ownedPicker').hidden && $('ownedPickNote').textContent.includes('a.zip'), 3000, '选位置');
      const picker = { pending: owned.pending && owned.pending.action === 'free-download' && owned.pending.files.join() === '8001' };
      $('ownedPickCancel').click();
      picker.cancelled = $('ownedPicker').hidden && !owned.pending;
      box.querySelector('[data-free-close]').click();
      const closed = box.hidden;
      $('ownedFreeURL').value = 'abc';
      $('ownedFreeGo').click();
      await __t.until(() => !$('toast').hidden && $('toast').textContent.includes('商品号'), 5000, '链接提示');
      renderOwned(real);
      closeOwned();
      return { shown, buttons, paidNote: text.includes('1 个收费档位') && text.includes('¥ 500'), busy: text.includes('排队中') && eggQueued, picker, have: text.includes('已入库'), closed };`);
    expect(r.shown && r.buttons.join() === '8001' && r.paidNote && r.busy && r.have && r.closed && r.picker.pending && r.picker.cancelled, JSON.stringify(r));
  });

  await test('免费鸡蛋图片复用代理地址，刷新下载进度不重新加载图集', async () => {
    const result = await page.eval(`
      await openOwned();
      const saved = owned.data, originalAPI = api;
      const thumb = 'icon.svg', full = 'icon.svg?full';
      const media = { [thumb]:'pic1', [full]:'pic2' };
      try {
        const item = {id:'7654321', title:'Demo', files:[], thumb};
        const data = {...saved, hasCookie:true, synced:1, items:[item], media, downloads:[]};
        renderOwned(data);
        const proxied = (img, token) => img?.getAttribute('src') === 'api/booth-owned?image=' + token;
        const list = proxied($('ownedList').querySelector('.owned-thumb img'), 'pic1');
        api = (url,...args) => url==='api/booth-owned' ? Promise.resolve({browse:{cards:[item],total:1,pages:1},media}) : originalAPI(url,...args);
        owned.browse = {cat:'', q:'', sort:'new', mode:'', page:1};
        await loadBrowse();
        const cover = $('ownedBrowseGrid').querySelector('img');
        const grid = proxied(cover,'pic1');
        renderOwned({...data,free:{item,images:[{thumb,full},{thumb,full:thumb}],media,variations:[]}});
        const main = $('ownedFree').querySelector('.free-main img');
        const thumbs = $('ownedFree').querySelectorAll('.free-thumbs img');
        const gallery = proxied(main,'pic2') && main.fetchPriority==='high' && proxied(thumbs[0],'pic1');
        renderOwned({...data,downloads:[{file:'123',booth:item.id,status:'running',route:'direct',routeReason:'cooldown'}]});
        const stable = main.isConnected && cover.isConnected && thumbs[0].isConnected;
        const reason = $('ownedDownloads').textContent.includes('文件直连（该域名代理冷却中）');
        thumbs[1].parentElement.click();
        const swapped = proxied($('ownedFree').querySelector('.free-main img'),'pic1') && thumbs[1].isConnected;
        return {list,grid,gallery,stable,reason,swapped};
      } finally {
        api = originalAPI;
        owned.browse = owned.free = null; owned.freeImg = 0;
        renderOwned(saved); closeOwned();
      }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('补下缺失文件：已购和免费鸡蛋沿用原商品目录，未确认目录仍选位置', async () => {
    const r = await page.eval(`
      await openOwned();
      const real = owned.data, realFetch = window.fetch;
      const sent = [];
      const it = { id: '777', title: 'MiluMoco', status: 'bound', downloadDir: '0/Clothes/Renamed MiluMoco', local: [],
        files: [{ id: '8001', name: 'Manuka.zip', have: true }, { id: '8002', name: 'Fuyett.zip' }, { id: '8003', name: 'FullSet.zip' }] };
      window.fetch = async (url, opts) => {
        if (String(url).endsWith('api/booth-owned') && opts?.method === 'POST') {
          sent.push(JSON.parse(opts.body));
          return new Response(JSON.stringify({ ...real, synced: 1, hasCookie: true, canDownload: true, items: [it], queued: sent.length }), { status: 200, headers: { 'Content-Type': 'application/json' } });
        }
        return realFetch(url, opts);
      };
      try {
        renderOwned({ ...real, synced: 1, hasCookie: true, canDownload: true, items: [it] });
        document.querySelector('[data-owned-download="8002"]').click();
        await __t.until(() => sent.length === 1 && owned.data.queued === 1, 3000, '直接补下已购文件');
        const ownedDirect = $('ownedPicker').hidden && sent[0].existing === true && !sent[0].target && sent[0].files.join() === '8002';
        owned.free = { item: it }; renderOwnedFree();
        document.querySelector('[data-free-download="8003"]').click();
        await __t.until(() => sent.length === 2 && owned.data.queued === 2, 3000, '直接补下免费文件');
        const freeDirect = $('ownedPicker').hidden && sent[1].existing === true && !sent[1].target && sent[1].action === 'free-download';
        owned.free = null;
        renderOwned({ ...real, synced: 1, hasCookie: true, canDownload: true, items: [{ ...it, downloadDir: '' }] });
        document.querySelector('[data-owned-download="8002"]').click();
        const fallback = !$('ownedPicker').hidden && sent.slice(2).every((b) => b.action === 'suggest-dir') && !owned.pending.existing; // 只多一个预选分类的查询，没有下载
        $('ownedPickCancel').click();
        return { ownedDirect, freeDirect, fallback };
      } finally {
        window.fetch = realFetch; owned.free = null; renderOwned(real); closeOwned();
      }`);
    expect(r.ownedDirect && r.freeDirect && r.fallback, JSON.stringify(r));
  });

  await test('免费鸡蛋长文件名：桌面侧栏和窄屏中省略名称，大小、排队状态与重试按钮不溢出', async () => {
    await page.eval(`
      await openOwned();
      await __t.until(() => !$('ownedDialog').hidden && owned.data, 5000, '已购窗口');
      window.__longFileReal = owned.data;
      const name = 'MiluMoco_FullSet_Manuka_Fuyett_' + 'LongFileName_'.repeat(12) + 'v1.0.1.zip';
      const files = [0,1,2,3].map(i => ({ id: String(i), name, size: '202 MB' }));
      owned.browse = { cat: '', q: '', sort: 'new', page: 1, loading: false,
        data: { total: 0, pages: 1, cards: [] } };
      renderOwned({ ...owned.data, hasCookie: true, items: [], canDownload: true,
        downloads: [{ booth: '777', file: '0', status: 'queued' },
          { booth: '777', file: '1', status: 'running', size: 100, got: 9 },
          { booth: '777', file: '2', status: 'failed', error: '测试断线' }],
        free: { item: { id: '777', title: '长文件名测试', files },
          variations: [{ name: 'Full Set', price: 0, files: files.map(x => x.id) }] } });
      clearTimeout(owned.timer); return true;`);
    try {
      for (const width of [1280, 834, 402, 320]) {
        await page.device({ width, height: 900 });
        const r = await page.eval(`
          const box = document.querySelector('#ownedFree .free-var');
          const rect = box.getBoundingClientRect();
          const rows = [...box.querySelectorAll('.owned-files li')];
          const pane = $('ownedBrowseSide');
          return { count: rows.length, noOverflow: box.scrollWidth <= box.clientWidth + 1 && pane.scrollWidth <= pane.clientWidth + 1,
            names: rows.every(row => { const e=row.firstElementChild; return e.clientWidth > 0 && e.scrollWidth > e.clientWidth && e.title === e.textContent; }),
            states: rows.every(row => [...row.children].slice(1).every(e => {
              const b=e.getBoundingClientRect(); return b.left >= rect.left && b.right <= rect.right;
            })) };`);
        expect(r.count === 4 && r.noOverflow && r.names && r.states, width + 'px：' + JSON.stringify(r));
        const aligned = await page.eval(`
          const controls = [$('ownedCookieChange'), $('ownedCookieClear'), $('ownedAutoSync'), $('ownedSync')];
          const centers = controls.map(el => {
            const r = el.getBoundingClientRect();
            return r.top + r.height / 2;
          });
          return Math.max(...centers) - Math.min(...centers) < 0.5 && $('ownedSync').getBoundingClientRect().right <= innerWidth;
        `);
        expect(aligned, width + 'px：已购账号操作和同步复选框应在同一水平线上');
      }
    } finally {
      await page.device({ width: 1280, height: 800 });
      await page.eval(`owned.free = null; owned.browse = null; renderOwned(window.__longFileReal); closeOwned(); delete window.__longFileReal; return true;`);
    }
  });

  await test('BOOTH 下载断线重试：汇总与展开记录显示保留进度和续传提示', async () => {
    const r = await page.eval(`
      await openOwned();
      await __t.until(() => !$('ownedDialog').hidden && owned.data, 5000, '已购窗口');
      const real = owned.data;
      owned.dlOpen = true;
      renderOwned({ ...real, hasCookie: true, items: [], downloading: true, speed: 0,
        downloads: [{ booth: '777', file: '8001', name: 'Suit.zip', title: 'Suit', status: 'running', size: 10485760, got: 3145728,
          route: 'direct', message: '正在从 3.0 MB 继续下载' }] });
      const result = { summary: $('ownedDownloads').querySelector('.owned-dl-sum').textContent,
        row: $('ownedDownloads').querySelector('li').textContent };
      renderOwned(real); closeOwned(); return result;`);
    expect(r.summary.includes('文件直连') && r.summary.includes('继续下载') && r.row.includes('文件直连') && r.row.includes('3.0 MB / 10.0 MB') && r.row.includes('继续下载'), JSON.stringify(r));
  });

  await test('互动效果：搜不到时吉祥物歪头、新入库圆点看过消失、复制按钮变 ✓、免费鸡蛋下完才破壳', async () => {
    const r = await page.eval(`
      const res = {};
      // 空状态吉祥物
      state.q = 'zzz-不存在的素材-zzz'; await reload(); await __t.idle();
      res.mascot = !!document.querySelector('#grid .empty .mascot-big.m-search');
      state.q = ''; await reload(); await __t.idle();
      await __t.until(() => !document.querySelector('.card.enter'), 3000, '卡片浮现');
      // 新入库圆点：把「上次来过」设到最早一个素材之前，重画后有圆点；打开详情后消失
      const oldSince = newMarks.since;
      newMarks.since = Math.min(...state.items.map((x) => x.added || 0)) - 1;
      newMarks.seen.clear();
      await reload(); await __t.idle();
      const first = state.items[0];
      res.dots = document.querySelectorAll('#grid .new-dot').length;
      markItemSeen(first);
      await __t.wait(400);
      res.firstGone = !document.querySelector('.card[data-index="0"] .new-dot');
      res.stillNew = isNewItem(state.items[1]) && !isNewItem(first);
      newMarks.since = oldSince; newMarks.seen.clear(); newMarks.save();
      await reload(); await __t.idle();
      // 复制成功：刚点的按钮变成「已复制」，1.2 秒后变回
      const btn = document.createElement('button');
      btn.className = 'text-btn'; btn.textContent = '复制';
      document.body.appendChild(btn);
      btn.click();
      copiedFx();
      res.copied = btn.classList.contains('copied') && btn.textContent.includes('已复制');
      await __t.wait(1400);
      res.restored = btn.textContent === '复制' && !btn.classList.contains('copied');
      btn.remove();
      // 鸡蛋：第一次看到已完成的不播破壳；从下载中变成完成才播
      res.eggStatic = eggHTML('e1', 'done', 100).includes('hatched');
      res.eggCrack = eggHTML('e2', 'running', 40).includes('stroke-dashoffset:0.6');
      res.eggHatch = eggHTML('e2', 'done', 100).includes(' hatch"');
      res.eggOnce = eggHTML('e2', 'done', 100).includes('hatched');
      return res;`);
    expect(r.mascot && r.dots > 1 && r.firstGone && r.stillNew && r.copied && r.restored && r.eggStatic && r.eggCrack && r.eggHatch && r.eggOnce, JSON.stringify(r));
  });

  await test('搭配图：默认列收藏、可切全部、按分类树筛、认 BOOTH 链接 / 商品号；滚轮缩放和平移；风格预设、编号清单样式、指着高亮、动效、二维码；拖进照片（不触发上传）、点搜索结果加卡片、拖线头和卡片、导出原尺寸 PNG，草稿记在本机；保存、新建、从我的搭配打开、删除', async () => {
    const r = await page.eval(`
      localStorage.removeItem('vrc-board');
      // 添加素材默认只列收藏；切到「全部」列所有素材
      const favItem = state.items.find((i) => i.cover);
      await api('api/favorite', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: favItem.id, on: true }) });
      $('boardBtn').click();
      await __t.until(() => !$('boardDialog').hidden && document.querySelector('.board-pick'), 8000, '搭配图搜索结果');
      const favs = { tab: board.tab, ids: board.results.map((i) => i.id) };
      document.querySelector('[data-board-tab="all"]').click();
      await __t.until(() => board.results.length > 1, 5000, '全部素材');
      // BOOTH 链接 / 商品号能认出来；不是链接的给出提示
      const refs = [boardBoothRef('https://booth.pm/en/items/6739092'), boardBoothRef('8607168'), boardBoothRef('Room Me')];
      let badRef = '';
      try { await api('api/board-booth?ref=abc'); } catch (e) { badRef = e.message; }
      await api('api/favorite', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: favItem.id, on: false }) });
      // 拖一张照片进画布
      const c = document.createElement('canvas'); c.width = 600; c.height = 800;
      const x = c.getContext('2d'); x.fillStyle = '#abcdef'; x.fillRect(0, 0, 600, 800);
      const blob = await new Promise((r) => c.toBlob(r, 'image/png'));
      const dt = new DataTransfer(); dt.items.add(new File([blob], 'photo.png', { type: 'image/png' }));
      $('boardStage').dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: dt }));
      await __t.until(() => board.photo, 5000, '照片');
      const res = { upload: $('uploadDialog').hidden, empty: $('boardEmpty').hidden,
        fav: favs.tab === 'fav' && favs.ids.length === 1 && favs.ids[0] === favItem.id, all: board.tab === 'all',
        refs: refs.join(',') === '6739092,8607168,', badRef: badRef.includes('不是 BOOTH') };
      document.querySelector('.board-pick').click();
      res.cards = board.cards.length;
      res.row = document.querySelectorAll('.board-row').length;
      // 滚轮放大：以指针处为中心，指针下的那一点不动；放大后照样能拖线头
      const cv = $('boardCanvas'); const rc = cv.getBoundingClientRect(); const card = board.cards[0];
      const at = (fx, fy) => { const v = boardView(); return [rc.left + v.x + fx * v.w, rc.top + v.y + fy * v.h]; };
      const [zx, zy] = at(0.5, 0.4);
      cv.dispatchEvent(new WheelEvent('wheel', { bubbles: true, cancelable: true, clientX: zx, clientY: zy, deltaY: -600 }));
      const [zx2, zy2] = at(0.5, 0.4);
      res.zoom = board.view && board.view.zoom > 2 && Math.abs(zx2 - zx) < 3 && Math.abs(zy2 - zy) < 3 && !$('boardZoom').hidden;
      res.zoomInfo = [board.view?.zoom, zx2 - zx, zy2 - zy];
      const fire = (t, px, py) => cv.dispatchEvent(new PointerEvent(t, { bubbles: true, clientX: px, clientY: py, pointerId: 1, pointerType: 'mouse', isPrimary: true }));
      // 拖线头到画面正中（放大状态下）
      let [sx, sy] = at(card.px, card.py);
      let [ex, ey] = at(0.5, 0.5);
      fire('pointerdown', sx, sy); fire('pointermove', ex, ey); fire('pointerup', ex, ey);
      res.pin = Math.abs(card.px - 0.5) < 0.02 && Math.abs(card.py - 0.5) < 0.02;
      // 拖空白处平移
      const before = board.view.x;
      fire('pointerdown', rc.left + 5, rc.top + rc.height - 5); fire('pointermove', rc.left + 45, rc.top + rc.height - 5); fire('pointerup', rc.left + 45, rc.top + rc.height - 5);
      res.pan = Math.abs(board.view.x - before - 40) < 1;
      $('boardZoom').click();
      res.reset = !board.view && $('boardZoom').hidden;
      // 拖卡片：不出画面
      [sx, sy] = at(card.x, card.y);
      fire('pointerdown', sx, sy);
      fire('pointermove', rc.left - 200, rc.top + rc.height * 2);
      fire('pointerup', rc.left - 200, rc.top + rc.height * 2);
      res.inside = card.x >= board.size / 2 - 0.001 && card.y <= 1;
      // 左边分类树：点分类只列这个分类里的素材
      const node = document.querySelector('#boardTree [data-board-dir]:not([data-board-dir=""])');
      node.click();
      const dir = node.dataset.boardDir;
      const inDir = () => board.results.length > 0 && board.results.every((i) => i.path === dir || i.path.startsWith(dir + '/'));
      res.tree = await __t.until(() => board.dir === dir && inDir() && document.querySelector('#boardTree .current[data-board-dir="' + CSS.escape(dir) + '"]'), 5000, '按分类筛').catch(() => false);
      document.querySelector('#boardTree [data-board-dir=""]').click();
      const label = document.querySelector('[data-board-label="0"]');
      label.value = '前髪'; label.dispatchEvent(new Event('input', { bubbles: true }));
      const png = await createImageBitmap(await boardBlob());
      res.size = png.width + 'x' + png.height;
      res.saved = JSON.parse(localStorage.getItem('vrc-board')).cards[0].label;
      // 编号清单样式：导出图右边多出清单（宽 = 高 × 0.36）；鼠标指着右边的素材行，预览里高亮那一件；播放动效
      // 风格预设：每个都能画出来；带清单的两种导出图更宽，其余和照片一样大；换风格时主题色跟着换
      const themeSizes = {};
      for (const key of Object.keys(BOARD_THEMES)) {
        document.querySelector('[data-board-theme="' + key + '"]').click();
        const bmp = await createImageBitmap(await boardBlob());
        themeSizes[key] = bmp.width + 'x' + bmp.height + (board.color === BOARD_THEMES[key].color ? '' : '!color');
      }
      res.themes = Object.entries(themeSizes).every(([k, v]) => v === (BOARD_THEMES[k].layout === 'list' ? '888x800' : BOARD_THEMES[k].layout === 'film' ? '600x1004' : '600x800')) || JSON.stringify(themeSizes);
      document.querySelector('[data-board-theme="magazine"]').click();
      // 「风格」「我的搭配」可以折叠，折叠时标题旁写当前风格名；再点展开
      document.querySelector('[data-board-fold="themes"]').click();
      document.querySelector('[data-board-fold="saves"]').click();
      const folded = $('boardThemes').hidden && $('boardSaves').hidden && $('boardThemeName').textContent.includes('杂志清单') && JSON.parse(localStorage.getItem('vrc-board-fold')).themes === true;
      document.querySelector('[data-board-fold="themes"]').click();
      document.querySelector('[data-board-fold="saves"]').click();
      res.fold = folded && !$('boardThemes').hidden && !$('boardSaves').hidden && $('boardThemeName').textContent === '';
      const listPng = await createImageBitmap(await boardBlob());
      document.querySelector('[data-board-row="0"]').dispatchEvent(new MouseEvent('mouseover', { bubbles: true }));
      // 高亮是渐变过去的：刚指上时还没完全变暗，约 0.2 秒后到位
      const easing = board.fx.dim < 1;
      await __t.until(() => board.fx.dim === 1 && board.fx.focus[0] === 1 && !board.fx.raf, 3000, '高亮过渡到位');
      const hovered = board.hover === 0 && easing;
      $('boardCards').dispatchEvent(new MouseEvent('mouseleave'));
      await __t.until(() => board.fx.dim === 0 && !board.fx.raf, 3000, '取消高亮过渡到位');
      playBoardAnim();
      const playing = !!board.anim;
      await __t.until(() => !board.anim, 8000, '动效播完');
      res.list = listPng.width === 600 + 288 && listPng.height === 800 && hovered && board.hover === -1 && playing;
      // 二维码：打开开关、填链接，清单那行右边印出二维码（那块有黑有白）
      document.querySelector('[data-board-qr="each"]').click();
      const link = document.querySelector('[data-board-link="0"]');
      link.value = 'https://booth.pm/ja/items/7914719'; link.dispatchEvent(new Event('input', { bubbles: true }));
      const qrCanvas = document.createElement('canvas'); qrCanvas.width = 600 + 288; qrCanvas.height = 800;
      const qctx = qrCanvas.getContext('2d');
      drawBoard(qctx, 600, 800, false);
      const P = 288, rows = boardPanelRows(P, 800), q = Math.min(rows.rowH * 0.8, P * 0.2);
      const px = qctx.getImageData(600 + P - rows.pad - q, rows.top + (rows.rowH - q) / 2, q, q).data;
      let darkPx = 0; for (let i = 0; i < px.length; i += 4) if (px[i] < 60) darkPx++;
      const qr = qrMatrix('https://booth.pm/ja/items/7914719');
      res.qr = board.qr === 'each' && board.cards[0].link.endsWith('7914719') && qr.version === 3 && darkPx > px.length / 4 * 0.25 && darkPx < px.length / 4 * 0.7;
      // 整张一个：填链接、透明背景，印在照片右下角，能拖动；背景透明时那块不是整片白
      document.querySelector('[data-board-qr="one"]').click();
      // 默认扫出来是整份清单：部位、素材名、BOOTH 链接
      const listText = boardOneQRText();
      res.listQR = board.qrOne.content === 'list' && listText.includes('01 前髪｜') && listText.includes('https://booth.pm/ja/items/7914719') && !$('boardQRInfo').hidden && qrVersionFor(listText) > 0;
      document.querySelector('[data-board-qrc="link"]').click();
      document.querySelector('[data-board-qrbg="none"]').click();
      $('boardQRLink').value = 'https://x.com/example/status/1'; $('boardQRLink').dispatchEvent(new Event('input', { bubbles: true }));
      qctx.clearRect(0, 0, 888, 800);
      drawBoard(qctx, 600, 800, false);
      const one = boardOneQRRect(600, 800);
      const op = qctx.getImageData(one.x, one.y, one.side, one.side).data;
      let oDark = 0, oPhoto = 0;
      for (let i = 0; i < op.length; i += 4) { if (op[i] < 60) oDark++; else if (op[i] === 0xab && op[i + 2] === 0xef) oPhoto++; }
      const before1 = board.qrOne.x;
      const [qx, qy] = at(board.qrOne.x, board.qrOne.y);
      fire('pointerdown', qx, qy); fire('pointermove', qx - 60, qy); fire('pointerup', qx - 60, qy);
      res.one = !$('boardQROne').hidden && !$('boardQRHint').hidden && oDark > 0 && oPhoto > 0 && board.qrOne.x < before1;
      document.querySelector('[data-board-qr="each"]').click();
      document.querySelector('[data-board-qrbg="white"]').click();
      // 显示 BOOTH 号：商品号从链接里取
      $('boardShowId').click();
      const cap0 = board.cards[0].caption;
      board.cards[0].caption = '7914719 Lady Half twin'; // 名字开头已经带着商品号：不再写两遍
      res.showId = board.showId && boardBoothId(board.cards[0]) === '7914719' && cardTitle(board.cards[0]) === '#7914719 Lady Half twin';
      board.cards[0].caption = cap0;
      // 0.85.4 的错：补链接时把详情接口的整个返回当成素材，存成「items/[object Object]」。现在按 data.item 取，存坏的会重新补
      const goodLink = board.cards[0].link;
      board.cards[0].link = 'https://booth.pm/ja/items/%5Bobject%20Object%5D';
      await boardFillLinks();
      res.repair = !/object/i.test(board.cards[0].link) && boardItemLink({ booth: { status: 'ok' } }) === '' && boardItemLink({ booth: '1234567' }).endsWith('/1234567');
      board.cards[0].link = goodLink;
      // 保存到素材库 → 新建（清空）→ 从「我的搭配」打开，照片和卡片回来 → 删除
      const confirm0 = window.confirm; window.confirm = () => true;
      $('boardName').value = '测试搭配';
      await saveBoard(false);
      const savedId = board.savedId;
      await __t.until(() => document.querySelector('[data-board-open="' + savedId + '"]'), 5000, '我的搭配列表');
      res.state = $('boardState').textContent;
      newBoard();
      res.cleared = !board.photo && board.cards.length === 0 && !board.savedId;
      document.querySelector('[data-board-open="' + savedId + '"]').click();
      await __t.until(() => board.photo && board.cards.length === 1, 5000, '打开保存的搭配');
      res.reopened = board.cards[0].label === '前髪' && board.photo.naturalWidth === 600 && $('boardName').value === '测试搭配' && !board.dirty && board.style === 'list' && board.theme === 'magazine' && board.qr === 'each' && board.qrOne.link === 'https://x.com/example/status/1' && board.qrOne.content === 'link' && board.showId && board.cards[0].link.endsWith('7914719');
      await deleteSavedBoard(savedId);
      await __t.until(() => !document.querySelector('[data-board-open]'), 5000, '删除后列表为空');
      window.confirm = confirm0;
      closeBoard();
      res.closed = $('boardDialog').hidden;
      localStorage.removeItem('vrc-board');
      return res;`);
    expect(r.upload && r.empty && r.fav && r.all && r.refs && r.badRef && r.cards === 1 && r.row === 1 && r.zoom && r.pin && r.pan && r.reset && r.tree && r.inside && r.size === '600x800' && r.saved === '前髪' && r.themes === true && r.fold && r.list && r.qr && r.listQR && r.one && r.showId && r.repair && r.state === '已保存' && r.cleared && r.reopened && r.closed, JSON.stringify(r));
  });

  await test('桌面版素材清单发来的素材放进搭配图，地址清掉，刷新不重复加', async () => {
    const id = await page.eval(`return (await api('api/items?limit=1')).items[0].id`);
    await page.goto(base + '?board=' + encodeURIComponent(id) + '&board=nope');
    let r;
    for (let n = 0; n < 80; n++) {
      r = await page.eval(`return { open: !document.getElementById('boardDialog').hidden, cards: typeof board === 'object' ? board.cards.length : 0, search: location.search }`).catch(() => null);
      if (r && r.cards) break;
      await new Promise((done) => setTimeout(done, 100));
    }
    await page.eval(`localStorage.removeItem('vrc-board'); return true`);
    await load(page);
    expect(r && r.open && r.cards === 1 && r.search === '', JSON.stringify(r));
  });

  await test('上传新版本：详情里有入口，确认后进上传队列，传完旧文件进回收站、新文件顶替，配对的预览图跟着改名', async () => {
    const r = await page.eval(`
      const set = (allow) => api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ allowDelete: allow }) });
      await set(true);
      await refreshState();
      const all = (await api('api/items?limit=500')).items;
      const item = all.find((i) => i.kind === 'pair' && i.files.length === 1 && i.cover && i.cover.startsWith(i.title));
      await openDetail(item);
      await __t.until(() => document.querySelector('#detailActions [data-upload-version]'), 5000, '上传新版本按钮');
      const pick = $('replaceInput'), realClick = pick.click;
      let picked = false;
      pick.click = () => { picked = upload.replacing?.name === item.files[0].n; };
      document.querySelector('#detailActions [data-upload-version]').click();
      [...$('ctxMenu').querySelectorAll('button')].find(b => b.textContent === '替换旧文件…').click();
      pick.click = realClick;
      pick.dispatchEvent(new Event('cancel'));
      const res = { btn: picked && upload.replacing === null && !$('detail').hidden };
      const toasts = [], realToast = window.toast; window.toast = (t) => toasts.push(t);
      startReplace(item, item.files[0].n, new File(['x'], 'bad.png'));
      res.refused = toasts.some((t) => t.includes('压缩包'));
      window.toast = realToast;
      const confirm0 = window.confirm; let asked = ''; window.confirm = (t) => { asked = t; return true; };
      startReplace(item, item.files[0].n, new File(['new version'], 'ReplaceTest v2.0.zip'));
      window.confirm = confirm0;
      res.asked = asked.includes('回收站') && asked.includes('ReplaceTest v2.0.zip');
      res.closed = $('detail').hidden;
      await __t.until(() => upload.files.some((f) => f.item && f.status !== 'wait' && f.status !== 'run'), 15000, '替换完成');
      const f = upload.files.find((x) => x.item);
      res.status = f.status; res.error = f.error; res.label = groupStateLabel(f.group);
      await __t.until(async () => (await api('api/items?q=' + encodeURIComponent('ReplaceTest v2.0'))).items.length, 15000, '新版本出现在列表里');
      const now = (await api('api/items?q=' + encodeURIComponent('ReplaceTest v2.0'))).items[0];
      res.cover = now.cover?.startsWith('ReplaceTest v2.0');
      res.same = (await api('api/item?id=' + encodeURIComponent(item.id))).item.id === now.id;
      res.trash = (await api('api/trash')).batches.some((b) => b.items.some((i) => i.title.includes('旧版本')));
      closeUpload();
      upload.files = upload.files.filter((x) => !x.item); upload.groups = upload.groups.filter((g) => !g.replace);
      await set(false);
      await refreshState();
      return res;`);
    expect(r.btn && r.refused && r.asked && r.closed && r.status === 'done' && r.label.includes('回收站') && r.cover && r.same && r.trash, JSON.stringify(r));
  });

  await test('上传新版本：拖入和选择文件补传到同一素材，支持移除、取消，保留原包和封面', async () => {
    const r = await page.eval(`
      const item = (await api('api/items?q=ReplaceTest')).items[0];
      await openDetail(item);
      const button = await __t.until(() => document.querySelector('#detailActions [data-upload-version]'), 5000, '上传新版本菜单');
      button.click();
      const choices = [...$('ctxMenu').querySelectorAll('button')];
      const pick = $('appendUploadInput'), realClick = pick.click;
      const dialog = $('appendUploadDialog'), zone = $('appendUploadZone');
      const drop = (...files) => {
        const dt = new DataTransfer();
        files.forEach(file => dt.items.add(file));
        for (const type of ['dragover', 'drop']) {
          const e = new DragEvent(type, { bubbles:true, cancelable:true, dataTransfer:dt });
          zone.dispatchEvent(e);
          if (!e.defaultPrevented) throw Error('文件拖放未被接收');
        }
      };
      let picked = false;
      pick.click = () => { picked = true; };
      try {
        choices.find(b => b.textContent === '添加文件…').click();
        if (!dialog.open || picked || !$('appendUploadStart').disabled || $('appendUploadTarget').textContent !== shownTitle(item)) throw Error('应先显示当前素材的补传窗口');
        drop(new File(['remove'], 'Remove.zip'), new File([], 'Empty.zip'));
        if (!$('appendUploadStatus').textContent.includes('跳过')) throw Error('空文件应提示跳过');
        $('appendUploadList').querySelector('[data-append-remove]').click();
        if (!$('appendUploadStart').disabled) throw Error('移除全部文件后不能上传');
        drop(new File(['cancel'], 'Cancel.zip'));
        dialog.querySelector('[data-close-append]').click();
        if (dialog.open || $('detail').hidden || !$('uploadDialog').hidden || upload.files.some(f=>f.item===item.id)) throw Error('取消不应改变上传队列');
        button.click();
        [...$('ctxMenu').querySelectorAll('button')].find(b => b.textContent === '添加文件…').click();
        drop(new File(['extra archive'], 'Different Archive.zip'), new File(['extra preview'], 'Different Preview.png'));
        zone.click();
        pick.dispatchEvent(new Event('cancel'));
        if (!dialog.open || $('appendUploadList').children.length !== 2) throw Error('取消文件选择不应清空拖入的文件');
        const chosen = new DataTransfer();
        chosen.items.add(new File(['guide'], 'Guide.pdf'));
        pick.files = chosen.files;
        pick.dispatchEvent(new Event('change'));
        if ($('appendUploadList').children.length !== 3 || !$('uploadDialog').hidden) throw Error('文件应一起待确认');
        $('appendUploadStart').click();
      } finally { pick.click = realClick; }
      const group = upload.groups.find(g => g.append);
      const queued = !dialog.open && group?.files.length === 3 && group.files.every(f => f.item === item.id) && $('uploadTargetPath').textContent === group.title;
      await __t.until(() => !upload.running, 15000, '补传完成');
      const next = (await api('api/item?id=' + encodeURIComponent(item.id))).item;
      await __t.idle();
      const afterScan = (await api('api/item?id=' + encodeURIComponent(item.id))).item;
      const search = (await api('api/items?q=Different%20Archive')).items;
      closeUpload();
      return { picked, modes: choices.length, queued, state: groupStateLabel(group), immediate: next.files.length,
        kept: afterScan.files.some(f => f.n === item.files[0].n) && afterScan.images.includes(item.cover),
        added: afterScan.files.some(f => f.n === 'Different Archive.zip') && afterScan.images.includes('Different Preview.png') && afterScan.documents.includes('Guide.pdf'),
        separate: search.some(i => i.id !== afterScan.id) };
    `);
    expect(r.picked && r.modes === 1 && r.queued && r.state === '已添加' && r.immediate === 2 && r.kept && r.added && !r.separate, JSON.stringify(r));
  });

  await test('公告板：管理员发布、修改、删除；页面开着时有红点和提示；打开页面时没看过的弹出一次，修改后也提醒', async () => {
    const r = await page.eval(`
      const res = {};
      $('noticeBtn').click();
      await __t.until(() => !$('noticeDialog').hidden && $('noticeList').textContent.includes('还没有公告'), 5000, '空的公告板');
      res.admin = !$('noticeNew').hidden;
      $('noticeNew').click();
      $('noticeTitleInput').value = '维护通知';
      $('noticeBodyInput').value = '周六停机 https://example.com/a <b>不是标签</b>';
      $('noticePinned').checked = true;
      $('noticeSave').click();
      await __t.until(() => $('noticeList').querySelector('.notice-item'), 5000, '发布后的公告');
      const li = $('noticeList').querySelector('.notice-item');
      res.safe = !li.querySelector('b') && li.textContent.includes('<b>') && li.querySelector('a').href === 'https://example.com/a';
      res.pinned = li.classList.contains('pinned');
      closeNotices();
      await refreshState();
      res.selfQuiet = $('noticeBar').hidden && $('noticeDot').hidden;
      const seen = store.get('noticeSeen', 0);
      store.set('noticeSeen', seen - 1, true);
      await refreshState();
      await __t.until(() => !$('noticeBar').hidden, 5000, '新公告提示');
      res.bar = $('noticeBarText').textContent.includes('维护通知') && !$('noticeDot').hidden;
      $('noticeBarBtn').click();
      await __t.until(() => !$('noticeDialog').hidden && $('noticeList').querySelector('.notice-new'), 5000, '打开后标「新」');
      res.read = $('noticeBar').hidden && $('noticeDot').hidden && store.get('noticeSeen', 0) === seen;
      $('noticeList').querySelector('[data-notice-edit]').click();
      res.filled = $('noticeTitleInput').value === '维护通知' && $('noticePinned').checked;
      $('noticeTitleInput').value = '维护通知（改）';
      $('noticeSave').click();
      await __t.until(() => $('noticeList').textContent.includes('维护通知（改）'), 5000, '修改后的公告');
      await refreshState();
      res.editQuiet = $('noticeBar').hidden;
      closeNotices();
      const at = store.get('noticeSeen', 0);
      store.set('noticeSeen', at - 1, true);
      await refreshState();
      await __t.until(() => !$('noticeBar').hidden, 5000, '修改后的提示');
      res.editBar = $('noticeBarText').textContent.includes('公告有更新') && $('noticeDialog').hidden;
      await fetch('api/me', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ prefs: { noticeSeen: at - 1 } }) });
      return res;`);
    await load(page);
    const popup = await page.eval(`await __t.until(() => !$('noticeDialog').hidden && $('noticeList').querySelector('.notice-new'), 5000, '打开页面时弹出');
      return { label: $('noticeList').querySelector('.notice-new').textContent, read: store.get('noticeSeen', 0) };`);
    await page.eval(`await __t.wait(300); return true`);
    await load(page);
    const again = await page.eval(`await __t.wait(500);
      const res = { shut: $('noticeDialog').hidden };
      $('noticeBtn').click();
      await __t.until(() => $('noticeList').querySelector('.notice-item'), 5000, '公告列表');
      const confirm0 = window.confirm; window.confirm = () => true;
      $('noticeList').querySelector('[data-notice-delete]').click();
      await __t.until(() => !$('noticeList').querySelector('.notice-item'), 5000, '删除后为空');
      window.confirm = confirm0;
      closeNotices();
      return res;`);
    expect(Object.keys(r).length === 9 && Object.values(r).every(Boolean) && popup.label === '有更新' && again.shut, JSON.stringify({ r, popup, again }));
  });

  await test('公告板：GitHub 公告能提醒并标记已读，管理按钮只用于本地公告', async () => {
    const result = await page.eval(`
      const original = window.fetch, stateBefore = { ...noticeBoard }, seen = noticeSeen();
      const at = Math.max(Math.floor(Date.now()/1000), seen + 2);
      const remote = { id:'github-remote', remote:true, created:at-1, updated:at, title:'远程维护通知', body:'<b>文本</b> https://example.com/status' };
      const local = { id:'local', created:at-1, title:'本地公告' };
      let saved = 0;
      window.fetch = (url, init) => {
        if (String(url) === 'api/notices') return Promise.resolve(new Response(JSON.stringify({ notices:[remote, local] })));
        if (String(url) === 'api/me' && init?.method === 'POST') {
          saved = JSON.parse(init.body).prefs.noticeSeen;
          return Promise.resolve(new Response('{}'));
        }
        return original(url, init);
      };
      try {
        noticeBoard.ticked = true;
        await noticeTick({ noticeAt:at });
        const unread = !$('noticeDot').hidden && !$('noticeBar').hidden && $('noticeBarText').textContent.includes(remote.title);
        await openNotices();
        const [row, localRow] = $('noticeList').querySelectorAll('.notice-item');
        const rendered = row.textContent.includes('GitHub 公告') && row.textContent.includes('<b>文本</b>') &&
          !row.querySelector('b') && row.querySelector('a')?.href === 'https://example.com/status';
        const permissions = !row.querySelector('.notice-acts') && !!localRow.querySelector('[data-notice-edit]');
        const read = noticeSeen() === at && saved === at && $('noticeDot').hidden && $('noticeBar').hidden;
        return { unread, rendered, permissions, read };
      } finally {
        window.fetch = original;
        Object.assign(noticeBoard, stateBefore);
        store.set('noticeSeen', seen, true);
        closeNotices();
      }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('共通素体：管理员能看和改表，同素体的素材排在正式适配后面，能关掉', async () => {
    const r = await page.eval(`
      const res = {};
      const data = await api('api/settings');
      const group = (id) => data.bodyTable.find((g) => g.id === id);
      res.table = group('milfy').on && group('milfy').source === 'author' && !group('bodyset2').on && group('bodyset2').source === 'third';
      renderBodyTable(data.bodyTable);
      res.table = res.table && $('bodyTable').querySelectorAll('.body-scale table').length === 2 && $('bodyTable').textContent.includes('不用改') && $('bodyTable').textContent.includes('作者写明') && $('bodyTable').textContent.includes('第三方整理') && !!$('bodyTable').querySelector('[data-body-group="bodyset2"]:not(:checked)');
      res.chipHidden = $('sameBodyChip').hidden;
      renderSameBody(3);
      res.noAvatar = $('sameBodyChip').hidden;
      state.avatar = 'Plum';
      renderSameBody(3);
      res.chip = !$('sameBodyChip').hidden && $('sameBodyChip').textContent === '同素体 3 件';
      const card = document.createElement('div');
      card.innerHTML = fitBadge({ avatars: [{ name: 'Salt' }], sameBody: { from: 'Salt', scale: '×1.061', group: 'G', note: '<b>注意</b>' } });
      res.badge = card.textContent === '同素体 Salt ×1.061' && !card.querySelector('b');
      state.avatar = '';
      renderSameBody(0);
      const params = new URLSearchParams(); state.avatar = 'Plum'; addFilterParams(params); state.avatar = '';
      res.param = params.get('family') === '1';
      return res;`);
    expect(Object.keys(r).length === 6 && Object.values(r).every(Boolean), JSON.stringify(r));
  });

  await test('下载免费鸡蛋前预选分类：按商品名推荐到「泳装」并写明理由，可以改回上次的位置', async () => {
    const r = await page.eval(`
      $('ownedBtn').click();
      await __t.until(() => !$('ownedDialog').hidden && owned.data, 5000, '已购窗口');
      const real = owned.data;
      renderOwned({ ...real, hasCookie: true, items: [], target: '', canDownload: true, downloads: [],
        free: { price: '¥ 0', paid: 0, variations: [{ name: 'Free', price: 0, files: ['9001'] }], item: { id: '99999991', title: '【無料】競泳水着【3Avatars】', shop: 'Shop', files: [{ id: '9001', name: 'swim.zip' }] } } });
      $('ownedFree').querySelector('[data-free-download="9001"]').click();
      await __t.until(() => $('ownedPickNote').textContent.includes('已预选') && $('ownedCrumbs').textContent.includes('泳装'), 5000, '预选');
      const res = { note: $('ownedPickNote').textContent, here: $('ownedCrumbs').querySelector('.here')?.textContent };
      $('ownedPickCancel').click();
      owned.free = null;
      renderOwned(real);
      closeOwned();
      return res;`);
    expect(r.here === '泳装' && r.note.includes('水着'), JSON.stringify(r));
  });

  await test('浏览免费鸡蛋：网格卡片标出已入库（含刚下完的）/ 已领 / 部分免费，翻页按钮按页码禁用，返回已购恢复列表', async () => {
    const r = await page.eval(`
      $('ownedBtn').click();
      await __t.until(() => !$('ownedDialog').hidden && owned.data, 5000, '已购窗口');
      const real = owned.data;
      owned.data = { ...real, hasCookie: true, items: [], downloads: [{ booth: '3', file: 'x', status: 'done' }] };
      owned.browse = { cat: '', q: '', sort: 'new', page: 1, loading: false, error: '',
        data: { total: 23245, pages: 388, cards: [{ id: '1', name: 'Free A', shop: 'S', have: true }, { id: '2', name: 'Free B', shop: 'S', owned: true }, { id: '3', name: 'Free C', shop: 'S' }, { id: '4', name: 'Part D', shop: 'S', price: '¥ 300~' }] } };
      renderBrowse();
      const cards = [...document.querySelectorAll('#ownedBrowseGrid [data-browse-id]')];
      const res = {
        shown: !$('ownedBrowse').hidden && $('ownedList').hidden && $('ownedFilterRow').hidden,
        count: cards.length, badges: cards.map((c) => c.querySelector('.chip')?.textContent || '').join(','),
        prevDisabled: document.querySelector('[data-browse-page="0"]').disabled, nextEnabled: !document.querySelector('[data-browse-page="2"]').disabled,
        total: $('ownedBrowseTotal').textContent,
      };
      $('ownedBrowseBack').click();
      res.back = $('ownedBrowse').hidden && !$('ownedList').hidden && !$('ownedFilterRow').hidden;
      owned.data = real;
      closeOwned();
      return res;`);
    expect(r.shown && r.count === 4 && r.badges === '✓ 已入库,已领,✓ 已入库,部分免费？¥ 300~' && r.prevDisabled && r.nextEnabled && r.total.includes('23,245') && r.back, JSON.stringify(r));
  });

  await test('每日鸡蛋：标注日报来源，免费商品一键入库，付费商品仅跳转 BOOTH', async () => {
    const result = await page.eval(`
      await openOwned();
      const real = owned.data, realFetch = window.fetch;
      const connected = { ...real, hasCookie: true, canDownload: true, items: [], target: '0/Clothes', downloads: [] };
      const downloads = [];
      window.fetch = async (url, opts) => {
        if (!String(url).endsWith('api/booth-owned') || opts?.method !== 'POST') return realFetch(url, opts);
        const body = JSON.parse(opts.body);
        if (body.action === 'free-download') {
          downloads.push(body);
          return Response.json({ ...connected, queued: 1, downloads: [
            { booth: '12345', file: '1', name: 'A.zip', status: 'done' },
            { booth: '12345', file: '1', name: 'A.zip', status: 'failed' }
          ] });
        }
        const cards = [{ id: '12345', name: 'Free' }, { id: '54321', name: 'Paid', price: '500 JPY' }];
        return Response.json({ daily: { date: '2026-12-21', dates: ['2026-12-20'], counts: { free: 1, hot: 2 } },
          browse: { cards: body.mode === 'hot' ? cards : cards.slice(0, 1), total: 2, pages: 1 } });
      };
      try {
        renderOwned(connected);
        $('ownedBrowseBtn').click();
        document.querySelector('[data-browse-source="daily"]').click();
        await __t.until(() => !owned.browse.loading, 3000, '日报');
        document.querySelector('[data-daily-group="hot"]').click();
        await __t.until(() => !owned.browse.loading, 3000, '热门');
        const link = $('ownedDailyLink');
        const credit = link.parentElement.textContent === '数据来源By焦糖可可：https://loliice.github.io/booth-daily' && link.href === 'https://loliice.github.io/booth-daily/';
        const paid = document.querySelector('.owned-daily-card a.btn')?.href.includes('/items/54321') && !document.querySelector('[data-daily-add="54321"]');
        document.querySelector('[data-daily-add="12345"]').click();
        await __t.until(() => document.querySelector('[data-daily-add="12345"]').textContent.includes('已入库'), 3000, '一键入库');
        const added = downloads.length === 1 && downloads[0].url === '12345' && !downloads[0].files.length && $('ownedPicker').hidden;
        return { credit, paid, added };
      } finally {
        window.fetch = realFetch;
        $('ownedBrowseBack').click();
        renderOwned(real);
        closeOwned();
      }`);
    expect(result.credit && result.paid && result.added, JSON.stringify(result));
  });

  await test('左侧分类按 A–Z 排序（中文拼音与英文混排）', async () => {
    const top = await page.eval(`return [...document.querySelectorAll('#tree > ul > li > .node [data-dir], #tree .node-link')].map((e) => e.textContent.trim())`);
    const at = (s) => top.findIndex((t) => t.startsWith(s));
    expect(at('Blender') >= 0 && at('Blender') < at('单模型') && at('单模型') < at('多模型') && at('多模型') < at('饰品') && at('饰品') < at('未整理'),
      '顶层顺序不对：' + top.slice(0, 8).join(' / '));
    await page.eval(`await go(${JSON.stringify('0/' + FULL)}); return true`);
    const subs = await page.eval(`return [...document.querySelectorAll('#subdirs [data-dir]')].map((e) => e.textContent.trim())`);
    const i = (s) => subs.findIndex((t) => t.startsWith(s));
    expect(i('常服') < i('地雷系') && i('地雷系') < i('冬装') && i('冬装') < i('哥特') && i('哥特') < i('和服') && i('学院制服') < i('异域风情'),
      '子分类顺序不对：' + subs.join(' / '));
    const ja = await page.eval(`return [...document.querySelectorAll('#tree [data-dir]')].map((e) => e.textContent.trim()).filter((t) => /^(Blender|单模型|多模型|饰品|未整理|めいど)/.test(t))`);
    expect(i('女仆服') < i('偶像') && i('泳装') > i('学院制服'), '子分类顺序不对：' + subs.join(' / '));
    void ja;
  });

  await test('整理建议：按标题和包内文件名推荐；商品文件夹和单模型适配里不推荐', async () => {
    const r = await page.eval(`
      const items = await fetch('api/items?limit=500').then((r) => r.json());
      const by = Object.fromEntries(items.items.map((i) => [i.title, (i.suggest || []).map((s) => s.name)]));
      return by;`);
    expect((r['Elegant メイド服'] || [])[0] === '女仆服', 'Elegant メイド服 应推荐女仆服：' + JSON.stringify(r['Elegant メイド服']));
    expect((r['Lure Me'] || [])[0] === '女仆服', 'Lure Me 应靠包内文件名推荐女仆服：' + JSON.stringify(r['Lure Me']));
    const all = Object.values(r).flat();
    expect(!all.includes('めいどばにー Fullset'), '商品文件夹不应当推荐目标');
    expect(!(r['Airi Dress Unsorted'] || []).length, '单模型适配里不应有推荐');
    const chip = await page.eval(`await go(${JSON.stringify('0/' + FULL)}); return !!__t.card('Elegant メイド服')?.querySelector('.suggest-chip')`);
    expect(chip, '卡片上应显示「→ 女仆服」');
  });

  await test('整理建议：在设置排除一个子分类，建议立即避开，取消后恢复', async () => {
    const result = await page.eval(`
      const folder = state.dir, target = folder + '/女仆服';
      const title = 'Elegant メイド服';
      const card = () => __t.card(title);
      const chooser = async () => {
        $('noSuggestDirsPick').click();
        await __t.until(() => !$('dirPickDialog').hidden);
      };
      const box = () => $('dirPickList').querySelector('[data-dir-pick="' + CSS.escape(target) + '"]');
      const rows = () => api('api/suggestions?dir=' + encodeURIComponent(folder));
      await openSettings();
      showSettingsTab('general');
      const previous = settingsData.noSuggestDirs || [];
      try {
        await chooser();
        if (!box()) $('dirPickList').querySelector('[data-dir-toggle="' + CSS.escape(folder) + '"]').click();
        box().click();
        $('dirPickSave').click();
        await __t.until(() => settingsData.noSuggestDirs.includes(target));
        const saved = await api('api/settings');
        const filtered = (await rows()).items.every(row => !row.target.path.startsWith(target + '/') && row.target.path !== target);
        await chooser();
        const checked = box()?.checked && !$('dirPickList').querySelector('[data-dir-pick="' + CSS.escape(folder) + '"]').checked;
        box().click();
        $('dirPickSave').click();
        await __t.until(() => !settingsData.noSuggestDirs.includes(target));
        await __t.until(async () => (await rows()).items.some(row => row.title === title && row.target.path === target));
        await softReload();
        return saved.noSuggestDirs.includes(target) && filtered && checked &&
          !!card()?.querySelector('[data-suggest]');
      } finally {
        if (!$('dirPickDialog').hidden) $('dirPickDialog').querySelector('[data-close-dirpick]').click();
        if (JSON.stringify(previous) !== JSON.stringify(settingsData.noSuggestDirs)) await saveSettings({noSuggestDirs:previous});
        closeSettings();
      }
    `, 40000);
    expect(result, '保存子分类排除后只跳过所选分支，放开后应重新推荐');
  });

  await test('筛选：仅图片、检查…里的「文件名不一致」', async () => {
    const r = await page.eval(`
      await go('');
      document.querySelector('#kindGroup [data-kind="image"]').click();
      await __t.until(() => !state.loading && state.kind === 'image' && state.items.length, 5000, '仅图片');
      const kinds = [...new Set(state.items.map((i) => i.kind))];
      const sel = $('checkSelect'); sel.value = 'rename'; sel.dispatchEvent(new Event('change'));
      await __t.until(() => !state.loading && state.kind === 'rename', 5000, '文件名不一致');
      await __t.wait(300);
      const titles = state.items.map((i) => i.title);
      document.querySelector('#kindGroup [data-kind=""]').click();
      await __t.until(() => !state.loading && state.kind === '', 5000, '全部');
      return { kinds, titles };`);
    expect(r.kinds.every((k) => k === 'image' || k === 'pack'), '仅图片里混进了：' + r.kinds);
    expect(r.titles.includes('Zettai Yakanai Full'), '应列出 Zettai Yakanai Full：' + r.titles);
  });

  await test('质量检查里每一项选中后，下拉框都显示它（不会看起来像没筛选）', async () => {
    const r = await page.eval(`
      const sel = $('checkSelect');
      const bad = [];
      for (const o of [...sel.options].filter((o) => o.value)) {
        state.kind = o.value; syncKindControls();
        if (sel.value !== o.value || !sel.classList.contains('active')) bad.push(o.value);
      }
      state.kind = 'bogus-old-value'; syncKindControls();
      const reset = state.kind;
      state.kind = ''; syncKindControls();
      return { bad, reset };`);
    expect(!r.bad.length, '这些筛选选中后下拉框没显示：' + r.bad);
    expect(r.reset === '', '不认识的旧筛选值应回到「全部」：' + r.reset);
  });

  await test('设置：推荐力度可以保存', async () => {
    const r = await page.eval(`
      $('settingsBtn').click();
      await __t.until(() => !$('settings').hidden && settingsData, 5000, '设置');
      const sel = $('suggestLevelSelect');
      sel.value = 'balanced'; sel.dispatchEvent(new Event('change'));
      await __t.until(async () => (await fetch('api/settings').then((r) => r.json())).suggestLevel === 'balanced', 5000, '保存');
      await fetch('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ suggestLevel: '' }) });
      return true;`);
    expect(r, '推荐力度没有保存');
  });

  await test('悬停效果只在有鼠标时生效（触屏不会卡住）', async () => {
    const bad = await page.eval(`
      const out = [];
      const walk = (rules, inHover) => { for (const r of rules) {
        if (r.cssRules && r.media) walk(r.cssRules, inHover || r.media.mediaText.includes('hover: hover'));
        else if (r.selectorText && r.selectorText.includes(':hover') && !inHover) out.push(r.selectorText);
      } };
      for (const s of document.styleSheets) walk(s.cssRules, false);
      return out;`);
    expect(bad.length === 0, '没包进 @media (hover: hover) 的悬停样式：' + bad.join(' ; '));
  });

  // 鼠标拖放卡片到左侧分类（浏览器自带的拖放）
  const mouseDragToTree = async (title, folder) => {
    await load(page); // 前面的测试可能留着设置窗口等，重新打开页面
    // 不是纯触屏的设备上，页面平时不能带 touch 样式（卡片的触屏样式会让 Chrome / Edge 里真实鼠标拖动一开始就被取消；
    // 模拟的拖放测不出这一点，0.34.1 就是这样坏的）
    const cls = await page.eval(`return { TOUCH, touch: document.body.classList.contains('touch'), pressing: document.body.classList.contains('touch-pressing') }`);
    expect(cls.TOUCH || (!cls.touch && !cls.pressing), '有鼠标的设备上页面带着触屏样式，真实鼠标拖动会被取消：' + JSON.stringify(cls));
    await page.eval(`await __t.idle(); await __t.wait(1000); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(500); return true`);
    const pos = await page.eval(`
      await __t.until(() => !document.querySelector('.card.enter'), 3000, '卡片浮现播完'); // 动画中量位置会偏
      const card = __t.card(${JSON.stringify(title)});
      if (!card) throw new Error('找不到卡片');
      card.scrollIntoView({ block: 'center' }); await __t.wait(200);
      const node = document.querySelector('#tree [data-dir$=${JSON.stringify('/' + folder)}]');
      node.scrollIntoView({ block: 'center' }); await __t.wait(200);
      const c = card.querySelector('.cover').getBoundingClientRect(), n = node.getBoundingClientRect();
      return [[c.x + c.width / 2, c.y + c.height / 2], [n.x + 30, n.y + n.height / 2]];`);
    const started = await page.mouseDrag(pos[0], pos[1]);
    expect(started, '浏览器没有开始拖动（拖动一开始就被取消了）');
    expect(await fileAppears(join(libRoot, FULL, folder, title + '.zip')), '文件没有移进' + folder);
  };
  await test('鼠标拖放卡片到左侧分类', () => mouseDragToTree('Mouse Drag Test', '天使、魔女'));
  await test('拖卡片时不会误打开上传（Chrome 会把封面图当成「文件」放进拖动数据）', async () => {
    await page.eval(`await __t.idle(); await __t.wait(1000); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(500); return true`);
    const r = await page.eval(`
      const card = __t.card('Drag Edge Test') || __t.card('iPad Drag Test');
      const img = card.querySelector('.cover img') || card.querySelector('.cover');
      const node = document.querySelector('#tree [data-dir$="/修女、巫女"]');
      const dt = new DataTransfer();
      dt.items.add(new File([new Uint8Array(10)], 'thumb.jpg', { type: 'image/jpeg' })); // 浏览器自动放进去的封面图
      const fire = (type, el) => el.dispatchEvent(new DragEvent(type, { bubbles: true, cancelable: true, dataTransfer: dt }));
      fire('dragstart', img);
      fire('dragenter', node); fire('dragover', node); fire('drop', node);
      fire('dragend', img);
      await __t.wait(400);
      return { uploadOpen: !$('uploadDialog').hidden, files: upload.files.length };`);
    expect(!r.uploadOpen && r.files === 0, '拖卡片不应打开上传：' + JSON.stringify(r));
  });

  await test('移动先动界面后发请求：卡片立刻变成已移走，请求失败时放回原样', async () => {
    await page.eval(`await __t.idle(); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(500); return true`);
    const r = await page.eval(`
      const card = document.querySelector('.card[data-index]:not(.moved)');
      const item = state.items[Number(card.dataset.index)];
      const f = window.fetch;
      let release;
      window.fetch = (u, o) => String(u).startsWith('api/move')
        ? new Promise((ok) => { release = () => ok(new Response(JSON.stringify({ error: '测试：故意失败' }), { status: 409 })); })
        : f(u, o);
      try {
        const done = moveItemsTo([item.id], '0');
        const instant = card.classList.contains('moved') && pendingMoves.has(item.id);
        await __t.until(() => release, 2000, '请求没有发出');
        release();
        const ok = await done;
        return { instant, ok, restored: !card.classList.contains('moved') && !pendingMoves.has(item.id), toast: $('toast').textContent };
      } finally { window.fetch = f; }`);
    expect(r.instant, '卡片应在请求回来之前就标成已移走：' + JSON.stringify(r));
    expect(r.ok === false && r.restored && r.toast.includes('故意失败'), '失败后应放回卡片并提示：' + JSON.stringify(r));
  });

  await test('刚打开时列表只加载、只画一次（不会在前几秒把卡片换掉）', async () => {
    await page.eval('await __t.idle(); return true'); // 前面测试移动后延迟的扫描先跑完，免得在这里中途刷新列表
    const remove = await page.beforeLoad(`
      window.__startup = { items: 0, tree: 0, removed: 0 };
      const f = window.fetch; window.fetch = (u, o) => {
        const p = String(u).split('?')[0];
        if (p === 'api/items') __startup.items++; if (p === 'api/tree') __startup.tree++;
        // 模拟 NAS 上较慢的状态接口：本机太快时测不出启动时抢跑的那次加载
        if (p === 'api/state' && !__startup.slowed) { __startup.slowed = true; return new Promise((r) => setTimeout(r, 1500)).then(() => f(u, o)); }
        return f(u, o); };
      document.addEventListener('DOMContentLoaded', () => new MutationObserver((ms) => { for (const m of ms) for (const n of m.removedNodes) if (n.classList && n.classList.contains('card') && n.dataset.index) __startup.removed++; }).observe(document.getElementById('grid'), { childList: true }));`);
    try {
      await load(page);
      await page.eval('await __t.wait(3000); return true');
      const r = await page.eval('const { slowed, ...r } = __startup; return r');
      expect(r.items === 1 && r.tree === 1 && r.removed === 0, '启动时重复加载：' + JSON.stringify(r));
    } finally { await remove(); }
  });

  await test('诊断页能打开，值都打码', async () => {
    await page.goto(base + 'diag');
    const r = await page.eval(`
      await new Promise((ok) => { const t = setInterval(() => { if (!document.getElementById('current').textContent.includes('读取中')) { clearInterval(t); ok(); } }, 100); });
      const d = await fetch('api/diag').then((r) => r.json());
      return { text: document.body.textContent.includes('这次请求'), ua: d.current.headers.some((h) => h.name === 'User-Agent'), recent: d.recent.length };`);
    expect(r.text && r.ua && r.recent > 0, '诊断页内容不对：' + JSON.stringify(r));
  });

  await test('来源候选：保存不绑定、核对确认、重新打开与撤销', async () => {
    await load(page, '', true);
    const result = await page.eval(`
      const data = await api('api/items?q=Loose%20Item%2001');
      const item = data.items.find(i => i.title === 'Loose Item 01');
      if (!item) throw new Error('缺少核对测试素材');
      await openSources(item);
      $('sourceURL').value = 'https://artist.gumroad.com/l/review-test';
      $('sourceName').value = '核对测试商品';
      $('sourceShop').value = '测试作者';
      $('sourceAddForm').requestSubmit();
      await __t.until(() => !sourceState.busy && sourceState.row.review.candidates.length === 1);
      const pending = !sourceState.row.item.source && !sourceState.row.item.booth && $('sourceConfirm').disabled;
      $('sourceReviewed').checked = true; $('sourceReviewed').dispatchEvent(new Event('change'));
      $('sourceConfirm').click();
      await __t.until(() => !sourceState.busy && sourceState.row.item.source?.platform === 'gumroad');
      const confirmed = sourceState.row.review.confirmed;
      const current = sourceState.row.item;
      closeSources(); await openSources(current);
      const retained = sourceState.row.review.confirmed === confirmed;
      const wrongBooth = !!sourceState.row.item.booth;
      $('sourceUnconfirm').click();
      await __t.until(() => !sourceState.busy && !sourceState.row.item.source);
      $('sourceReject').click();
      await __t.until(() => !sourceState.busy && sourceState.candidate.rejected);
      const rejected = $('sourceConfirm').disabled;
      $('sourceReject').click();
      await __t.until(() => !sourceState.busy && !sourceState.candidate.rejected);
      closeSources();
      return { pending, retained, wrongBooth, rejected };
    `);
    expect(result.pending && result.retained && !result.wrongBooth && result.rejected, JSON.stringify(result));
  });

  await test('完整商店浏览器：独立连接、素材 BOOTH 搜索、可编辑关键词、标签和文字输入', async()=>{
    const r=await page.eval(`
      const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      await openDetail(item);const buttons=document.querySelectorAll('#detailActions [data-shop-search]').length;
      await openLegacyStoreBrowser({...item,booth:'5070785'});
      const first=$('shopSetup').open && $('shopQuery').value===shopMaterialQuery(item);
      $('shopWorkerURL').value=${JSON.stringify(mockWorkerURL)};$('shopToken').value=${JSON.stringify(browserToken)};$('shopSave').click();
      await __t.until(()=>!shopView.pending && !$('shopImage').hidden && $('shopAddress').value.includes('items/5070785'),8000,'连接浏览器');
      const cfg=await api('api/store-browser-config');const hidden=!$('shopToken').value && cfg.hasToken && !JSON.stringify(cfg).includes('ui-browser-private');
      $('shopQuery').value='桔梗 Lace Garter';$('shopSearch').requestSubmit();
      await __t.until(()=>!shopView.pending && $('shopAddress').value.includes('booth.pm/ja/search'),5000,'BOOTH 搜索');
      const search=$('shopAddress').value===shopSearchURL('桔梗 Lace Garter');
      $('shopText').value='本地测试输入';$('shopTextSend').requestSubmit();await shopView.queue;
      const cleared=!$('shopText').value;
      $('shop-new').click();await shopView.queue;const tabs=$('shopTabs').children.length===2;
      $('shop-close').click();await shopView.queue;
      return {buttons,first,hidden,search,cleared,tabs};
    `);
    expect(r.buttons===0&&r.first&&r.hidden&&r.search&&r.cleared&&r.tabs,JSON.stringify(r));
    expect(browserCalls.some(c=>c.action==='text'&&c.text==='本地测试输入'),'网页文字输入没有发给浏览器');
    writeFileSync(join(here,'../../build/store-browser-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeStoreBrowser();closeDetail();');
  });

  await test('飞牛 Chrome 接入：完整界面、BOOTH 关键词、设置切换、关闭断开画面，不轮询截图',async()=>{
    const result=await page.eval(`
      const originalAPI=api;const calls=[];let saved=false;
      const viewURL=${JSON.stringify(mockWorkerURL+'/local-chrome-fixture')};
      api=async(path,options)=>{
        if(path==='api/store-browser-config'){
          if(options?.method==='POST'){const b=JSON.parse(options.body);saved=b.mode==='fnos'&&b.cdpURL==='http://127.0.0.1:16002';}
          return {mode:'fnos',cdpURL:'http://127.0.0.1:16002',viewURL};
        }
        if(path==='api/store-browser'){
          if(!options)return {mode:'fnos',configured:true,viewURL};
          const b=JSON.parse(options.body);calls.push(b);return {mode:'fnos',viewURL,url:b.url,notice:'NAS Chrome fixture'};
        }
        return originalAPI(path,options);
      };
      try{
        await openLegacyStoreBrowser({title:'Material Hair',booth:'5070785'});
        const full=shopView.mode==='fnos'&&!$('shopFnosView').hidden&&$('shopFnosFrame').getAttribute('src')===viewURL&&$('shopNavigation').hidden&&$('shopViewport').hidden;
        $('shopMode').value='fnos';renderShopSetup();const fields=!$('shopFnosFields').hidden&&$('shopWorkerFields').hidden;
        $('shopSave').click();await __t.until(()=>saved&&!shopView.pending,5000,'保存飞牛 Chrome 设置');
        $('shopQuery').value='桔梗 Hair';$('shopSearch').requestSubmit();await shopView.queue;
        const searches=calls.some(c=>c.url===boothURL('5070785'))&&calls.some(c=>c.url===shopSearchURL('桔梗 Hair'));
        const noPoll=!shopView.timer;closeStoreBrowser();const disconnected=!$('shopFnosFrame').hasAttribute('src');
        return {full,fields,searches,noPoll,disconnected,saved};
      }finally{api=originalAPI;closeStoreBrowser();}
    `);
    expect(Object.values(result).every(Boolean),JSON.stringify(result));
  });

  await test('原生商店搜索：BOOTH 卡片、详情、查库标记、翻页与旧请求隔离，无画面连接',async()=>{
    const r=await page.eval(`
      const original=window.fetch;let pending=null;let calls=[];
      const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      const pic=new URL(thumbURL(item,item.cover,480),location.href).href;
      const card=(p,n)=>({id:'1234567',name:n||'Kikyo · Soft Knit / 桔梗针织服',shop:'Material Studio',price:'¥ 1,200',url:'https://booth.pm/ja/items/1234567',thumb:pic,images:[pic],desc:'适配桔梗的针织服。请核对作者、适配模型及版本。',variants:[{name:'Kikyo',price:1200}],library:{status:p==='booth'?'confirmed_match':'name_match',matches:[{name:'Loose Item 02',libraryUrl:'?id='+item.id}]}});
      window.fetch=async(input,options)=>{
        if(!String(input).startsWith('api/store-catalog?'))return original(input,options);
        const q=new URL(String(input),location.href).searchParams;calls.push(Object.fromEntries(q));
        if(q.get('q')==='slow')return new Promise(resolve=>{pending=resolve});
        const p=q.get('platform');const body={status:'ok',cards:q.has('url')?[card(p)]:[card(p),card(p,'Moonlit Hair / 月光发型'),card(p,'Lace Garter / 蕾丝腿环'),card(p,'Soft Knit · 色彩扩展'),card(p,'Eye Texture / 眼睛贴图'),card(p,'Kikyo Accessories')],more:!q.has('url'),notice:''};
        return new Response(JSON.stringify(body),{status:200,headers:{'Content-Type':'application/json'}});
      };
      try{
        await openStoreBrowser(item);
        const cards=$('catalogResults').querySelectorAll('[data-catalog-card]').length===6;
        // 商品卡片按宽度自动排，每张约 180–280 像素（0.93.1 缩小一半，原来 4 列每张 300 多像素）
        const widths=[...$('catalogResults').querySelectorAll('[data-catalog-card]')].map(c=>c.getBoundingClientRect().width);const small=widths.every(w=>w>=150&&w<=280);
        await selectCatalogCard(0);const detail=$('catalogDetail').textContent.includes('Kikyo')&&$('catalogDetail').textContent.includes('来源一致');
        $('catalogNext').click();await __t.until(()=>catalog.page===2&&$('catalogBusy').hidden);
        const paging=calls.some(c=>c.page==='2');
        $('catalogQuery').value='slow';const slow=searchCatalog();await __t.until(()=>pending);
        $('catalogQuery').value='Hair';await searchCatalog();
        pending(new Response(JSON.stringify({status:'ok',cards:[card('booth','过期结果')]})));await slow;
        const stale=!$('catalogResults').textContent.includes('过期结果')&&catalog.query==='Hair';
        const native=!$('shopFnosFrame').hasAttribute('src')&&!shopView.timer&&$('storeBrowserDialog').hidden;
        await selectCatalogCard(0);
        return {cards,small,detail,paging,stale,native};
      }finally{window.fetch=original;}
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
    await page.eval('await __t.wait(350);return true;');
    writeFileSync(join(here,'../../build/store-catalog-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeCatalog();');
  });

  await test('BOOTH 商城：组合筛选提交全站、价格校验、条件翻页和清空',async()=>{
    const r=await page.eval(`
      const old=window.fetch,calls=[];
      const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      const pic=new URL(thumbURL(item,item.cover,480),location.href).href;
      window.fetch=async(input,options)=>{
        if(!String(input).startsWith('api/store-catalog?'))return old(input,options);
        const q=Object.fromEntries(new URL(String(input),location.href).searchParams);calls.push(q);
        return new Response(JSON.stringify({status:'ok',total:1234,more:true,url:'https://booth.pm/ja/search/Kikyo?sort=price_asc&max_price=1500',cards:Array.from({length:12},(_,i)=>({id:String(1234567+i),name:['桔梗 · Soft Knit','Moonlit Hair','Lace Garter','Kikyo Eye Texture'][i%4],shop:'Material Studio',price:'¥ '+(i*100),thumb:pic,url:'https://booth.pm/ja/items/'+(1234567+i),library:{status:i%3===0?'confirmed_match':'no_visible_match',matches:[]}}))}));
      };
      try{
        await openStoreBrowser();const defaultTag=calls.at(-1).vrchat==='1';
        $('catalogQuery').value='Kikyo';$('catalogCategory').value='3D衣装';$('catalogTag').value='桔梗';$('catalogSort').value='price_asc';$('catalogMin').value='100';$('catalogMax').value='1500';$('catalogType').value='digital';$('catalogStock').checked=true;$('catalogAdult').checked=true;
        $('catalogFilters').requestSubmit();await __t.until(()=>$('catalogBusy').hidden);
        const f=calls.at(-1);const filters=f.category==='3D衣装'&&f.tag==='桔梗'&&f.min_price==='100'&&f.max_price==='1500'&&f.sort==='price_asc'&&f.type==='digital'&&f.in_stock==='true'&&f.adult==='include'&&f.page==='1';
        const count=$('catalogCount').textContent.includes('1,234')&&$('catalogResults').children.length===12&&$('catalogActiveFilters').textContent.includes('Kikyo');
        $('catalogTag').value='未应用的标签';$('catalogNext').click();await __t.until(()=>catalog.page===2&&$('catalogBusy').hidden);
        const paging=calls.at(-1).tag==='桔梗'&&calls.at(-1).page==='2'&&calls.at(-1).max_price==='1500';
        $('catalogMin').value='2000';const before=calls.length;await searchCatalog();const invalid=calls.length===before;
        $('catalogMin').value='100';$('catalogSort').value='new';$('catalogSort').dispatchEvent(new Event('change'));await __t.until(()=>catalog.page===1&&$('catalogBusy').hidden);
        const sort=calls.at(-1).sort==='new'&&calls.at(-1).page==='1';
        $('catalogFree').click();await __t.until(()=>$('catalogBusy').hidden);const free=calls.at(-1).max_price==='0'&&!calls.at(-1).min_price;
        $('catalogReset').click();await __t.until(()=>$('catalogBusy').hidden);const reset=!calls.at(-1).category&&!calls.at(-1).vrchat&&!calls.at(-1).tag&&!calls.at(-1).max_price&&catalog.page===1;
        return {defaultTag,filters,count,paging,invalid,sort,free,reset};
      }finally{window.fetch=old;}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
    await page.eval('await __t.wait(350);return true;');
    writeFileSync(join(here,'../../build/booth-marketplace-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeCatalog();');
  });

  await test('BOOTH 商城：左边按模型 / 部件 / 风格分组的标签可以组合，已购的商品标「已购」，能从左边读取已购',async()=>{
    const r=await page.eval(`
      const old=window.fetch,calls=[],posts=[];let syncing=false,count=3;
      const avatars=state.avatars;
      const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      const pic=new URL(thumbURL(item,item.cover,480),location.href).href;
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(u.startsWith('api/booth-owned')){posts.push(options&&options.body);syncing=true;setTimeout(()=>{syncing=false;count=4;},400);return new Response('{}');}
        if(!u.startsWith('api/store-catalog?'))return old(input,options);
        const sp=new URL(u,location.href).searchParams;
        if(sp.get('owned')==='status')return new Response(JSON.stringify({hasCookie:true,synced:Math.floor(Date.now()/1000),count,syncing}));
        calls.push(sp.getAll('tag'));
        return new Response(JSON.stringify({status:'ok',total:24,owned:{hasCookie:true,synced:Math.floor(Date.now()/1000)-7200,count,syncing:false},cards:Array.from({length:12},(_,i)=>({id:String(7000+i),name:['Fluffy Hair','Ribbon Shoes','Star Earring','Makeup Set'][i%4],shop:'Material Studio',price:'¥ '+(i*100),thumb:pic,url:'https://booth.pm/ja/items/'+(7000+i),owned:i%5===0?['purchase']:i===3?['free']:undefined,library:{status:'no_visible_match',matches:[]}}))}));
      };
      try{
        state.avatars=[...avatars,{name:'Manuka',ja:'まぬか'},{name:'Fixture Model',ja:'フィクスチャ'},{name:'English Fixture'}];
        await openStoreBrowser();
        const groups=[...$('catalogTagGroups').querySelectorAll('.catalog-tag-group summary')].map(s=>s.firstChild.textContent).join('|')==='适配模型|部件类型|风格';
        const modelSearch=$('catalogModelSearch'), models=$('catalogModelOptions');
        modelSearch.value='フィクスチャ';modelSearch.dispatchEvent(new Event('input'));
        const extra=models.querySelector('[data-catalog-chip="フィクスチャ"]');
        const fallback=models.querySelector('[data-catalog-chip="English Fixture"]');
        const localModels=extra?.textContent==='Fixture Model'&&!extra.hidden&&fallback?.hidden&&
          models.querySelectorAll('button:not([hidden])').length===1&&
          [...models.querySelectorAll('button')].filter(b=>b.textContent==='Manuka').length===1;
        extra.click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).includes('フィクスチャ'));
        refreshCatalogModels();
        const kept=models.querySelector('[data-catalog-chip="フィクスチャ"]')?.getAttribute('aria-pressed')==='true';
        const localLabel=$('catalogActiveFilters').textContent.includes('#Fixture Model');
        $('catalogReset').click();await __t.until(()=>$('catalogBusy').hidden);
        const localReset=!modelSearch.value&&!models.querySelector('[aria-pressed="true"]');
        const hair=document.querySelector('[data-catalog-chip="髪型"]');hair.click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).includes('髪型'));
        document.querySelector('[data-catalog-chip="桔梗"]').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).length===2);
        const combo=calls.at(-1).join('|')==='桔梗|髪型'&&$('catalogActiveFilters').textContent.includes('#头发');
        document.querySelector('[data-catalog-chip="靴"]').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).includes('靴'));
        const oneEach=!calls.at(-1).includes('髪型')&&hair.getAttribute('aria-pressed')==='false'&&$('catalogTagGroups').querySelector('.catalog-tag-group[data-group="part"] .catalog-tag-picked').textContent==='鞋子';
        const badges=[...document.querySelectorAll('.catalog-owned-tag')].map(b=>b.textContent);
        const owned=badges.filter(b=>b==='已购').length===3&&badges.includes('免费鸡蛋')&&$('catalogOwnedBox').textContent.includes('已购 3 件');
        document.querySelector('[data-catalog-owned-sync]').click();await __t.until(()=>$('catalogOwnedBox').textContent.includes('已购 4 件'),6000,'读完已购');
        const sync=posts.some(b=>String(b).includes('sync'));
        await __t.until(()=>$('catalogBusy').hidden);
        await selectCatalogCard(0);const detail=$('catalogDetail').querySelector('.cd-owned')?.textContent.includes('已购');
        $('catalogReset').click();await __t.until(()=>$('catalogBusy').hidden);const reset=calls.at(-1).length===0&&!document.querySelector('[data-catalog-chip][aria-pressed="true"]');
        document.querySelector('[data-catalog-chip="桔梗"]').click();document.querySelector('[data-catalog-chip="メイク"]').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).length===2);
        return {groups,localModels,kept,localLabel,localReset,combo,oneEach,owned,sync,detail,reset};
      }finally{window.fetch=old;state.avatars=avatars;refreshCatalogModels();}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
    await page.eval('await __t.wait(350);return true;');
    writeFileSync(join(here,'../../build/booth-tags-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeCatalog();');
  });

  await test('BOOTH 商城：卡片标出适配的素体；「愿望单」列出 BOOTH 上点过スキ的商品，降价的标原价，能重新读取',async()=>{
    const r=await page.eval(`
      const old=window.fetch,calls=[];
      const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      const pic=new URL(thumbURL(item,item.cover,480),location.href).href;
      const owned={hasCookie:true,synced:Math.floor(Date.now()/1000)-60,count:3,syncing:false,wishDrops:1};
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(!u.startsWith('api/store-catalog?'))return old(input,options);
        const q=Object.fromEntries(new URL(u,location.href).searchParams);calls.push(q);
        if(q.url)return new Response(JSON.stringify({status:'ok',owned,cards:[{id:q.url.split('/').pop(),name:'Fluffy Hair',shop:'Shop',price:'¥ 1,200~',thumb:pic,url:q.url,fits:['Manuka'],tags:['マヌカ']}]}));
        if(q.feed==='wish')return new Response(JSON.stringify({status:'ok',total:2,owned,wish:{synced:Math.floor(Date.now()/1000)-3600,drops:1},url:'https://accounts.booth.pm/wish_lists',cards:[
          {id:'8000001',name:'Fluffy Hair',shop:'Shop',price:'¥ 1,200~',thumb:pic,url:'https://booth.pm/ja/items/8000001',fits:['Manuka'],drop:{from:1500,to:1200,at:Math.floor(Date.now()/1000)}},
          {id:'8000002',name:'Ribbon',shop:'Shop',price:'¥ 300',thumb:pic,url:'https://booth.pm/ja/items/8000002'}]}));
        return new Response(JSON.stringify({status:'ok',total:2,owned,cards:[
          {id:'8000003',name:'Knit for Manuka Kikyo',shop:'Shop',price:'¥ 800',thumb:pic,url:'https://booth.pm/ja/items/8000003',fits:['Kikyo','Manuka','Rusk']},
          {id:'8000004',name:'Plain Hat',shop:'Shop',price:'¥ 500',thumb:pic,url:'https://booth.pm/ja/items/8000004'}]}));
      };
      try{
        await openStoreBrowser();
        const fit=$('catalogResults').querySelectorAll('.catalog-fit-tag').length===0; // 适配标记 0.148.11 删了（不准）
        const badge=$('catalogWishBadge').textContent==='1 降价'&&!$('catalogWishBadge').hidden&&$('catalogOwnedBox').textContent.includes('愿望单有 1 件降价');
        document.querySelector('.catalog-feeds [data-catalog-feed="wish"]').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).feed==='wish');
        const wish=$('catalogResultTitle').textContent==='愿望单'&&$('catalogResults').querySelector('.catalog-drop-tag')?.textContent==='降 ¥ 300'&&$('catalogResults').querySelector('.catalog-price s')?.textContent==='¥ 1,500'&&!$('catalogWishRefresh').hidden&&$('catalogStatus').textContent.includes('1 件降价');
        await selectCatalogCard(0);const detail=$('catalogDetail').querySelector('.cd-drop')?.textContent.includes('¥ 1,500')&&!$('catalogDetail').querySelector('.cd-fits');
        $('catalogWishRefresh').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).refresh==='1');
        const refresh=calls.at(-1).feed==='wish';
        document.querySelector('.catalog-feeds [data-catalog-feed=""]').click();await __t.until(()=>$('catalogBusy').hidden&&!calls.at(-1).feed);
        const back=$('catalogWishRefresh').hidden;
        document.querySelector('.catalog-feeds [data-catalog-feed="wish"]').click();await __t.until(()=>$('catalogBusy').hidden&&calls.at(-1).feed==='wish');await selectCatalogCard(0);
        return {fit,badge,wish,detail,refresh,back};
      }finally{window.fetch=old;}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
    await page.eval('await __t.wait(350);return true;');
    writeFileSync(join(here,'../../build/booth-wish-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeCatalog();');
  });

  await test('整理建议的 AI 兜底：有没建议的素材时出现「让 AI 分剩下的」，点了显示进度；AI 的建议在「按建议整理」里标 AI，把握低的默认不勾',async()=>{
    const r=await page.eval(`
      const old=window.fetch,posts=[];let running=false;
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(u.startsWith('api/suggest-ai')){
          if(options&&options.method==='POST'){posts.push(options.body);running=true;return new Response(JSON.stringify({job:{dir:state.dir,running:true,total:5,done:0}}));}
          return new Response(JSON.stringify({job:{dir:state.dir,running,total:5,done:running?2:5,given:2}}));
        }
        if(u.startsWith('api/suggestions?'))return new Response(JSON.stringify({pending:running?0:5,ai:{ready:true,job:running?{dir:state.dir,running:true,total:5,done:2}:null},items:[
          {id:'x1',title:'Pony Hair',root:0,base:'a',target:{path:'0/发型/单马尾',name:'单马尾',score:0.9,ai:true,why:['AI：标题有 Pony']}},
          {id:'x2',title:'Maybe Hair',root:0,base:'b',target:{path:'0/发型/短发',name:'短发',score:0.6,ai:true,why:['AI：看着像短发']}}]}));
        return old(input,options);
      };
      try{
        const saved={dir:state.dir,q:state.q,avatar:state.avatar};
        state.dir='0/发型';state.q='';state.avatar='';
        await refreshSuggestAll();
        const shown=!$('suggestAiBtn').hidden&&$('suggestAiBtn').textContent.includes('5 个');
        $('suggestAiBtn').click();await __t.until(()=>posts.length===1&&$('suggestAiBtn').textContent.includes('AI 正在看'),3000,'开始');
        const started=JSON.parse(posts[0]).dir==='0/发型'&&$('suggestAiBtn').textContent.includes('AI 正在看');
        openSuggestDialog();
        const boxes=[...document.querySelectorAll('#suggestGroups input[type=checkbox]')];
        const tagged=document.querySelectorAll('#suggestGroups .ai-tag').length===2&&boxes.find(b=>b.dataset.suggestId==='x1').checked&&!boxes.find(b=>b.dataset.suggestId==='x2').checked;
        closeSuggestDialog();clearTimeout(pollSuggestAi.t);
        Object.assign(state,saved);
        return {shown,started,tagged};
      }finally{window.fetch=old;}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('搭配图「极简署名」：只有字（部位、店铺、素材名、链接）和细线箭头；「＋ 线头」一件素材指向好几处，线头能拖，「－ 线头」去掉', async () => {
    const r = await page.eval(`
      const saved = { cards: board.cards, theme: board.theme, color: board.color, photo: board.photo, sel: board.sel };
      try {
        openBoard();
        const c = document.createElement('canvas'); c.width = 600; c.height = 800;
        const g = c.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, 600, 800); g.fillStyle = '#222'; g.beginPath(); g.ellipse(300, 420, 90, 300, 0, 0, 7); g.fill();
        board.photo = await new Promise((ok) => { const im = new Image(); im.onload = () => ok(im); im.src = c.toDataURL(); });
        document.querySelector('[data-board-theme="credit"]').click();
        board.cards = [
          { id: 'x1', cover: '', title: 'P♡P.Hair 04', caption: 'P♡P.Hair 04', label: '', shop: 'P♡P.Hair', link: 'https://booth.pm/ja/items/5810905', x: 0.78, y: 0.12, px: 0.55, py: 0.2 },
          { id: 'x2', cover: '', title: 'シュガーハイ・デビル', caption: 'シュガーハイ・デビル', label: '', shop: 'Pirouette', link: 'https://pipi18.booth.pm/items/5517771', x: 0.2, y: 0.62, px: 0.45, py: 0.45 },
          { id: 'x3', cover: '', title: '『シフォン』-Chiffon-', caption: '『シフォン』-Chiffon-', label: 'Body:', shop: 'あまとうさぎ', link: 'https://komado.booth.pm/items/5354471', x: 0.2, y: 0.92, px: 0.5, py: 0.8 },
        ];
        board.sel = 1;
        renderBoardSide(); drawBoardPreview();
        document.querySelector('[data-board-addpin="1"]').click();
        document.querySelector('[data-board-addpin="1"]').click();
        const added = (board.cards[1].more || []).length === 2 && document.querySelector('[data-board-delpin="1"]')?.textContent.includes('3 条');
        // 拖第二个线头（more[1]）
        const W = 600, H = 800, pins = boardPins(board.cards[1], boardGeom(board.cards[1], W, H), W, H);
        const moved = pins.length === 3;
        board.cards[1].more[1] = { px: 0.6, py: 0.75 };
        document.querySelector('[data-board-delpin="1"]').click();
        const removed = board.cards[1].more.length === 1;
        // 文字大小：极简署名的字区跟着变高；别的风格统一放大字号；滑条有
        const h1 = boardCardSize(600).h;
        board.text = 1.5;
        const h2 = boardCardSize(600).h;
        const tc = document.createElement('canvas').getContext('2d'), undo = boardScaleFonts(tc, 1.5);
        tc.font = '600 10px sans-serif';
        const scaled = tc.font.includes('15px');
        undo(); tc.font = '600 10px sans-serif';
        const restored = tc.font.includes('10px');
        const slider = $('boardText') && $('boardText').min === '60' && $('boardText').max === '160';
        board.text = 1.25;
        drawBoardPreview();
        await __t.wait(300);
        return { theme: board.theme === 'credit' && board.color === '#16181d', added, moved, removed, textH: Math.abs(h2 / h1 - 1.5) < 0.01, scaled, restored, slider };
      } finally { /* 留着截图，下面再还原 */ window.__boardSaved = saved; }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
    writeFileSync(join(here, '../../build/board-credit.png'), Buffer.from((await page.send('Page.captureScreenshot', { format: 'png' })).data, 'base64'));
    await page.eval(`const s = window.__boardSaved; Object.assign(board, { cards: s.cards, theme: s.theme, color: s.color, photo: s.photo, sel: s.sel, text: 1 }); closeBoard(); saveBoardDraft(true); return true`);
  });

  await test('搭配图：左边「添加素材」能整栏收起（画布变宽）；填了署名就在照片底部中间印一行字，字体 / 位置 / 颜色可换', async () => {
    const r = await page.eval(`
      const saved = { cards: board.cards, theme: board.theme, photo: board.photo, sign: { ...board.sign }, fold: board.fold.finder };
      try {
        openBoard();
        const c = document.createElement('canvas'); c.width = 800; c.height = 600;
        const g = c.getContext('2d'); g.fillStyle = '#5a6a8a'; g.fillRect(0, 0, 800, 600);
        board.photo = await new Promise((ok) => { const im = new Image(); im.onload = () => ok(im); im.src = c.toDataURL(); });
        board.cards = [];
        document.querySelector('[data-board-theme="sweet"]').click();
        await __t.wait(100);
        const w1 = $('boardStage').clientWidth;
        board.fold.finder = false; renderBoardFold();
        $('boardFinderFold').click();
        await __t.wait(150);
        const w2 = $('boardStage').clientWidth;
        const folded = board.fold.finder && $('boardFinderBody').offsetParent === null && w2 > w1 + 150;
        board.sign = { text: '', pos: 'bc', font: 'kai', deco: 'plain', size: 1, color: '#ffffff', x: null, y: null }; renderBoardSide(); // 不受上次留下的草稿影响
        const optsHidden = $('boardSignOpts').hidden;
        const input = $('boardSignText');
        input.value = '📷 Photo by 小明'; input.dispatchEvent(new Event('input', { bubbles: true }));
        renderBoardSide();
        // 字体按钮用各自的字体写出署名
        const fontsShowName = [...$('boardSignFont').querySelectorAll('b')].every((b) => b.textContent === '📷 Phot') && $('boardSignFont').children.length === 7;
        const shown = !$('boardSignOpts').hidden && board.sign.text === '📷 Photo by 小明' && board.sign.pos === 'bc';
        // 底部中间画了白字：比较有 / 没有署名时导出画面底部中间那一块
        const shot = (on) => { board.sign.text = on ? '📷 Photo by 小明' : ''; const k = document.createElement('canvas'); k.width = 800; k.height = 600; drawBoard(k.getContext('2d'), 800, 600, false); const d = k.getContext('2d').getImageData(300, 540, 200, 50).data; let s = 0; for (let i = 0; i < d.length; i += 4) s += d[i]; return s; };
        const drawn = shot(true) > shot(false) * 1.02; // 白字（楷体笔画细，变化不大）
        document.querySelector('[data-board-sign-pos="br"]').click();
        document.querySelector('[data-board-sign-font="song"]').click();
        document.querySelector('[data-board-sign-deco="seal"]').click();
        const sealRed = board.sign.color === '#c4262e'; // 白字换成印章：自动改成红色印泥
        document.querySelector('[data-board-sign-color="#16181d"]').click();
        const changed = sealRed && board.sign.pos === 'br' && board.sign.font === 'song' && board.sign.deco === 'seal' && board.sign.color === '#16181d' && document.querySelector('[data-board-sign-pos="br"]').getAttribute('aria-pressed') === 'true';
        document.querySelector('[data-board-sign-pos="bc"]').click();
        // 字体按钮用各自的字体写出署名；每种样式都画得出来（照片底部那块有变化）
        const decosDrawn = ['plain', 'outline', 'seal', 'dash', 'vert'].every((d) => { board.sign.deco = d; return shot(true) !== shot(false); });
        document.querySelector('[data-board-sign-font="kai"]').click();
        document.querySelector('[data-board-sign-deco="seal"]').click();
        document.querySelector('[data-board-sign-color="#c4262e"]').click();
        board.sign.text = '洛洛'; renderBoardSide(); drawBoardPreview();
        await __t.wait(200);
        return { folded, optsHidden, shown, drawn, changed, fontsShowName, decosDrawn };
      } finally { window.__boardSaved2 = saved; }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
    // 在图上用鼠标把署名从底部中间拖到左上方：位置记下来，「下中」按钮不再亮；点「下中」放回底部
    const at = await page.eval(`const c = $('boardCanvas').getBoundingClientRect(), v = boardView(), b = board.signBox;
      return { x: c.left + v.x + (b.x + b.w / 2) * v.w, y: c.top + v.y + (b.y + b.h / 2) * v.h, tx: c.left + v.x + 0.25 * v.w, ty: c.top + v.y + 0.3 * v.h }`);
    await page.mouseDrag([at.x, at.y], [at.tx, at.ty]);
    const dragged = await page.eval(`await __t.wait(100);
      const r = { x: board.sign.x, y: board.sign.y, saved: (JSON.parse(localStorage.getItem('vrc-board')).sign || {}).x, bcOff: document.querySelector('[data-board-sign-pos="bc"]').getAttribute('aria-pressed') !== 'true' };
      renderBoardSide(); r.bcOff = document.querySelector('[data-board-sign-pos="bc"]').getAttribute('aria-pressed') !== 'true'; return r`);
    expect(Math.abs(dragged.x - 0.25) < 0.03 && Math.abs(dragged.y - 0.3) < 0.03 && dragged.saved === dragged.x && dragged.bcOff, '署名应能拖动：' + JSON.stringify(dragged));
    writeFileSync(join(here, '../../build/board-sign.png'), Buffer.from((await page.send('Page.captureScreenshot', { format: 'png' })).data, 'base64'));
    await page.eval(`const s = window.__boardSaved2; Object.assign(board, { cards: s.cards, theme: s.theme, photo: s.photo, sign: s.sign }); board.fold.finder = s.fold; renderBoardFold(); closeBoard(); saveBoardDraft(true); return true`);
  });

  await test('照图找件：拖入参考图只更新预览，拖到弹窗其他位置也不触发素材上传', async () => {
    const result = await page.eval(`
      const count = upload.files.length;
      const canvas = document.createElement('canvas');
      canvas.width = 48;
      canvas.height = 36;
      const blob = await new Promise(resolve => canvas.toBlob(resolve));
      const dt = new DataTransfer();
      dt.items.add(new File([blob], 'reference.png', { type: 'image/png' }));
      const fire = (target, type) => target.dispatchEvent(new DragEvent(type, { dataTransfer: dt, bubbles: true, cancelable: true }));
      const untouched = () => $('uploadDialog').hidden && upload.files.length === count && !document.body.classList.contains('upload-dragging');
      openPartFind();
      try {
        fire($('pfDropTip'), 'dragover');
        const hover = $('pfDrop').classList.contains('over') && untouched();
        fire($('pfDropTip'), 'drop');
        await __t.until(() => !$('pfRef').hidden && $('pfRef').naturalWidth === 48, 3000, '拖入的图片成为参考图');
        const preview = untouched() && !$('pfGo').disabled && !$('pfDrop').classList.contains('over');
        fire($('partFindTitle'), 'dragover');
        const outside = untouched();
        fire($('partFindTitle'), 'drop');
        await __t.wait(0);
        return { hover, preview, outside, noUpload: untouched() };
      } finally { closePartFind(); }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('穿搭拆解：先显示默认候选，按部位补充 Lens 结果，共享三次用完可改用个人 Key，支持选件、展开、隐藏和换图', async () => {
    const r = await page.eval(`
      const old=window.fetch, posts=[];
      let personal=false;
      const lensAccess=()=>Response.json({configured:true,shared:true,personal,dailyLimit:3,remaining:Math.max(0,3-posts.length)});
      const hits=Array.from({length:6}, (_,i)=>({title:'Lens '+i,booth:String(7100000+i),url:'https://booth.pm/ja/items/'+(7100000+i),score:0.7,hearts:128}));
      const items=Array.from({length:5}, (_,i)=>({id:'item'+i,title:'默认款 '+i,score:0.8}));
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(u==='api/booth-lens-settings'){
          const body=JSON.parse(options.body);
          if(!body.personal)throw Error('不应写入共享 Key');
          personal=!body.clear&&body.key==='bl_live_test_personal';
          return lensAccess();
        }
        if(u==='api/booth-lens'){
          if(!options?.body)return lensAccess();
          posts.push(JSON.parse(options.body));
          if(posts.at(-1).pool)return Response.json({hits});
          return Response.json({instances:[
            {group:'upper',pool:'clothing',box:[0.2,0.3,0.8,0.5],hits},
            {group:'shoes',pool:'clothing',box:[0.2,0.9,0.4,1],hits},
            {group:'shoes',pool:'clothing',box:[0.7,0.9,0.9,1],hits}
          ]});
        }
        if(!u.startsWith('api/part-find'))return old(input,options);
        if(u.includes('profiles=1'))return Response.json({total:0,done:0});
        if(options?.method==='POST')return Response.json({id:'outfit'});
        await __t.wait(250);
        return Response.json({status:'done',results:[{part:'上衣',items},{part:'下装',point:[0.5,0.7],items}]});
      };
      try {
        openPartFind();
        const canvas=document.createElement('canvas');
        canvas.width=360;canvas.height=640;
        const file=await new Promise(resolve=>canvas.toBlob(resolve));
        await setPartFindImage(file);
        $('pfScope').firstElementChild.click();
        $('pfLens').open=true;
        await __t.until(()=>pfLens.configured&&!pfLens.settingsBusy&&$('pfRef').naturalWidth===360);
        const guarded=$('pfLensGo').disabled&&posts.length===0&&$('pfLensQuota').textContent.includes('3/3');
        $('pfLensConsent').click();
        $('pfGo').click();
        await __t.until(()=>posts.length===1&&!pfLens.request);
        const waits=!$('pfResults').querySelector('.pf-supplement');
        await __t.until(()=>pf.job?.status==='done'&&$('pfLines').children.length===4);
        const sent=posts[0].consent&&posts[0].decompose&&posts[0].image===pf.image;
        const section=()=>$('pfLeft').firstElementChild;
        const ordered=section().querySelector('.pf-default + .pf-supplement')&&
          section().querySelectorAll('.pf-default .pf-card').length===4&&
          section().querySelectorAll('.pf-supplement .pf-card').length===2&&
          section().textContent.includes('128')&&$('pfPins').children.length===4&&
          new Set(pf.rows.map(row=>row.part)).size===4;
        section().querySelector('.pf-supplement .pf-more').click();
        const expanded=section().querySelectorAll('.pf-supplement .pf-card').length===6;
        section().querySelector('.pf-supplement summary').click();
        const score=section().querySelector('.pf-supplement details[open] p').textContent.includes('0.70');
        section().querySelector('.pf-supplement .pf-pick').click();
        const picked=partPlanText().includes('Lens 0')&&partPlanText().includes('7100000');
        $('pfParts').firstElementChild.click();
        const hidden=$('pfPins').children.length===3&&!$('pfResults').querySelector('[data-part="上衣"]');
        $('pfParts').firstElementChild.click();
        const restored=!!section().querySelector('.pf-supplement .picked');
        $('pfParts').querySelector('[data-all="primary"]').click();
        const primary=$('pfPins').children.length===2;
        $('pfParts').querySelector('[data-all="show"]').click();
        $('pfLensPool').value='accessories';
        $('pfLensPool').dispatchEvent(new Event('change'));
        pfLens.crop={x:0.1,y:0.2,w:0.3,h:0.4};
        $('pfLensConsent').click();
        $('pfLensGo').click();
        await __t.until(()=>posts.length===2&&!pfLens.request);
        const cropped=posts[1].pool==='accessories'&&posts[1].image!==pf.image&&pf.rows.length===5&&
          pf.rows.at(-1).point[0]===0.25&&!!section().querySelector('.pf-supplement .picked');
        $('pfLensPool').value='outfit';
        const remaining=$('pfLensQuota').textContent.includes('1/3');
        $('pfLensConsent').click();
        $('pfLensGo').click();
        await __t.until(()=>posts.length===3&&!pfLens.request);
        $('pfLensConsent').click();
        $('pfLensGo').click();
        const exhausted=posts.length===3&&$('pfLensGo').disabled&&!$('pfGo').disabled&&
          !$('pfLensExhausted').hidden&&$('pfLensExhausted').querySelector('a').href==='https://booth.catlee.fun/keys';
        $('pfLensUsePersonal').click();
        await __t.wait(100);
        await __t.until(()=>!pfLens.settingsBusy);
        $('pfLensPersonal').value='bl_live_test_personal';
        $('pfLensSavePersonal').click();
        await __t.until(()=>pfLens.personal&&!pfLens.settingsBusy);
        $('pfLensConsent').click();
        const unlocked=$('pfLensExhausted').hidden&&!$('pfLensGo').disabled&&!$('pfLensPersonal').value;
        $('pfLensClearPersonal').click();
        await __t.until(()=>!pfLens.personal&&!pfLens.settingsBusy);
        const lockedAgain=!$('pfLensExhausted').hidden&&$('pfLensGo').disabled;
        $('pfLens').open=false;
        await setPartFindImage(file);
        const reset=!pf.rows.length&&$('pfPlan').hidden&&!$('pfLensConsent').checked&&$('pfLensGo').disabled;
        return {guarded,waits,sent,ordered,expanded,score,picked,hidden,restored,primary,cropped,remaining,exhausted,unlocked,lockedAgain,reset};
      }finally{window.fetch=old;pfLens.configured=false;closePartFind();}
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('照图找件：选图后开始找，按部位显示库里和 BOOTH 的候选、分件标记；点加号加入拼装清单，能复制成文字',async()=>{
    const r=await page.eval(`
      const old=window.fetch,posts=[];let polls=0;
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(!u.startsWith('api/part-find'))return old(input,options);
        if(u.includes('profiles=1'))return new Response(JSON.stringify({total:10,done:4,job:null}));
        if(options&&options.method==='POST'){posts.push(JSON.parse(options.body));return new Response(JSON.stringify({id:'j1',status:'describe',step:'AI 正在看参考图'}));}
        polls++;
        const parts=[{part:'马尾',tags:['双马尾','高马尾'],desc:'高双马尾',search:'ツインテール ヘア'},{part:'上衣',tags:['水手服'],desc:'水手服'}];
        if(polls<2)return new Response(JSON.stringify({id:'j1',status:'search',step:'正在找',summary:'银发双马尾',results:parts}));
        return new Response(JSON.stringify({id:'j1',status:'done',summary:'银发双马尾',colors:['银'],profiles:4,results:[
          {...parts[0],items:[{id:'h1',title:'Twin A',score:0.86,reason:'也是高双马尾',split:true,matched:['双马尾']},{id:'h2',title:'Twin B',score:0.4,whole:true}],store:[{title:'Twin Shop',url:'https://booth.pm/ja/items/1234567',booth:'1234567',score:0.7,price:'¥ 800',owned:true}]},
          {...parts[1],items:[]}]}));
      };
      try{
        openPartFind();
        await __t.until(()=>$('pfProfile').textContent.includes('4/10'),3000,'档案');
        const prof=$('pfProfileBtn').textContent==='继续建档案'&&!$('pfProfileBtn').hidden;
        pf.image='data:image/jpeg;base64,AAAA';$('pfGo').disabled=false;
        $('pfScope').querySelector('[data-pf-scope=hair]').click();
        $('pfNote').value='要高的';
        $('pfGo').click();
        await __t.until(()=>pf.job&&pf.job.status==='done',6000,'找完');
        const sent=posts[0].scope==='hair'&&posts[0].note==='要高的'&&posts[0].image.startsWith('data:image/jpeg');
        const secs=[...document.querySelectorAll('#pfResults .pf-part')];
        const shown=secs.length===2&&secs[0].querySelectorAll('.pf-default .pf-card[data-source=items]').length===2&&secs[0].textContent.includes('马尾可单独用')&&secs[0].textContent.includes('可能不分件')&&secs[0].querySelector('[data-source=store]').textContent.includes('已购')&&secs[1].textContent.includes('库里没找到');
        secs[0].querySelector('.pf-card .pf-pick').click();
        const planned=!$('pfPlan').hidden&&$('pfPlanList').textContent.includes('Twin A')&&document.querySelector('#pfResults .pf-card.picked')!==null;
        const text=partPlanText();
        const copy=text.includes('马尾：素材库「Twin A」')&&text.includes('银发双马尾');
        $('pfPlanList').querySelector('[data-pf-unpick]').click();
        const unpicked=$('pfPlan').hidden;
        const esc=(document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape'})),$('partFindDialog').hidden);
        return {prof,sent,shown,planned,copy,unpicked,esc};
      }finally{window.fetch=old;closePartFind();}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
    // 截一张图看排版（build/partfind-desktop.png）
    await page.eval(`
      const old=window.fetch;window.fetch=async(i,o)=>String(i).startsWith('api/part-find')?new Response(JSON.stringify({total:10,done:4})):old(i,o);
      openPartFind();window.fetch=old;
      const c=document.createElement('canvas');c.width=600;c.height=800;const g=c.getContext('2d');g.fillStyle='#c9d8ef';g.fillRect(0,0,600,800);g.fillStyle='#e8e8f4';g.beginPath();g.arc(300,260,170,0,7);g.fill();
      pf.image=c.toDataURL('image/jpeg');$('pfRef').src=pf.image;$('pfRef').hidden=false;$('pfDropTip').hidden=true;
      const it=(id,title,score,extra)=>({id,title,score,...extra});
      pf.job={status:'done',summary:'银发高双马尾、水手服',colors:['银','蓝'],style:['可爱'],profiles:4,results:[
        {part:'马尾',point:[0.45,0.25],tags:['双马尾','高马尾'],desc:'高位双马尾，过腰',search:'ツインテール ヘア',items:[it('a','Twin Tail Hair A',0.88,{reason:'也是高双马尾，长度接近',split:true,matched:['双马尾','高马尾'],fits:['Manuka']}),it('b','Long Twin B',0.62,{reason:'双马尾但位置偏低',whole:true}),it('c','Kururi Pony',0.3,{noProfile:true,matched:['ツインテール']})],store:[it('','Twin Shop Hair',0.7,{url:'https://booth.pm/ja/items/1234567',booth:'1234567',price:'¥ 800',shop:'Shop',owned:true})]},
        {part:'上衣',point:[0.55,0.6],tags:['水手服'],desc:'蓝领水手服',search:'セーラー服',items:[it('d','Sailor Set',0.8,{reason:'同样是蓝领水手服'})]}]};
      $('pfStep').textContent=pfDoneText(pf.job);renderPartSummary(pf.job);renderPartResults();
      $('pfResults').querySelector('.pf-pick').click();
      await __t.wait(600);return true`);
    writeFileSync(join(here,'../../build/partfind-desktop.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closePartFind(); pf.job=null; pf.picks={}; return true');
  });

  await test('BOOTH 商城：「关注新品」带 feed=follow、没登录时引导去「BOOTH 已购」；看过的商品进「最近浏览」，点它能再打开详情',async()=>{
    const r=await page.eval(`
      const old=window.fetch,calls=[];
      try{localStorage.removeItem('vrc-catalog-recent');}catch{}
      window.fetch=async(input,options)=>{
        if(!String(input).startsWith('api/store-catalog?'))return old(input,options);
        const q=Object.fromEntries(new URL(String(input),location.href).searchParams);calls.push(q);
        if(q.feed==='follow')return new Response(JSON.stringify({status:'need_login',notice:'先登录 BOOTH',url:'https://accounts.booth.pm/dashboard',cards:[]}));
        if(q.url)return new Response(JSON.stringify({status:'ok',cards:[{id:q.url.split('/').pop(),name:'详情 '+q.url.split('/').pop(),url:q.url,desc:'介绍'}]}));
        return new Response(JSON.stringify({status:'ok',cards:[1,2,3].map(i=>({id:'90000'+i,name:'商品 '+i,url:'https://booth.pm/ja/items/90000'+i,price:'¥ 100'}))}));
      };
      try{
        await openStoreBrowser();await __t.until(()=>$('catalogBusy').hidden);
        const hiddenAtFirst=$('catalogRecent').hidden;
        await selectCatalogCard(1);await selectCatalogCard(2);
        const ids=catalogRecent().map(x=>x.id).join(',');
        const strip=!$('catalogRecent').hidden&&$('catalogRecentRow').children.length===2&&ids==='900003,900002';
        document.querySelector('[data-catalog-feed=follow]').click();await __t.until(()=>calls.at(-1).feed==='follow'&&$('catalogBusy').hidden);
        const follow=$('catalogResultTitle').textContent==='关注店铺新品'&&!!$('catalogResults').querySelector('[data-catalog-owned]')&&document.querySelector('[data-catalog-feed=follow]').getAttribute('aria-pressed')==='true'&&!calls.at(-1).q&&!calls.at(-1).vrchat;
        $('catalogRecentRow').children[1].click();await __t.until(()=>$('catalogDetail').textContent.includes('详情 900002'));
        const reopen=catalog.selected===-1&&catalogRecent()[0].id==='900002';
        document.querySelector('[data-catalog-feed=""]').click();await __t.until(()=>!calls.at(-1).feed&&$('catalogBusy').hidden);
        const back=calls.at(-1).vrchat==='1'&&$('catalogResults').children.length===3;
        $('catalogRecentClear').click();const cleared=$('catalogRecent').hidden&&!catalogRecent().length;
        return {hiddenAtFirst,strip,follow,reopen,back,cleared};
      }finally{window.fetch=old;closeCatalog();}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('聚光灯搜索：Ctrl+K 呼出、列出分类 / 素材 / 动作，↑↓ 选择、Enter 跳转，Esc 关闭；切换分类有滑动过渡但照样到位',async()=>{
    const r=await page.eval(`
      go('');await __t.until(()=>state.items.length>0);
      const cat=state.tree.children[0].children.find(n=>n.count>0);
      document.dispatchEvent(new KeyboardEvent('keydown',{key:'k',ctrlKey:true,bubbles:true}));
      const opened=!$('spotlight').hidden&&document.activeElement===$('spotInput')&&$('spotList').textContent.includes('全部素材');
      $('spotInput').value=cat.name;$('spotInput').dispatchEvent(new Event('input'));
      await __t.until(()=>!$('spotList').textContent.includes('正在找'));
      const listed=$('spotList').textContent.includes('在素材库里搜')&&[...$('spotList').querySelectorAll('[data-spot]')].some(el=>el.textContent.includes(cat.name));
      const idx=spot.rows.findIndex(x=>x.kind==='dir'&&x.label===cat.name);
      moveSpot(idx-spot.active);
      const picked=$('spotList').querySelector('.spot-row.on')?.textContent.includes(cat.name);
      $('spotInput').dispatchEvent(new KeyboardEvent('keydown',{key:'Enter',bubbles:true}));
      await __t.until(()=>state.dir===cat.path&&!state.loading&&state.items.length>0);
      const jumped=$('spotlight').hidden&&state.dir===cat.path;
      openSpotlight();$('spotInput').dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}));
      const closed=$('spotlight').hidden;
      await go('');await __t.until(()=>state.dir===''&&!state.loading);
      return {opened,listed,picked,jumped,closed,back:state.dir===''};
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('BOOTH 商店动效与键盘：打开有入场动画、新结果卡片依次进场；看详情时 ← → 换商品、Esc 先收起详情再关商店；换选中不重画网格',async()=>{
    const r=await page.eval(`
      const old=window.fetch;
      window.fetch=async(input,options)=>{
        if(!String(input).startsWith('api/store-catalog?'))return old(input,options);
        const q=Object.fromEntries(new URL(String(input),location.href).searchParams);
        if(q.url)return new Response(JSON.stringify({status:'ok',cards:[{id:q.url.split('/').pop(),name:'详情 '+q.url.split('/').pop(),url:q.url}]}));
        return new Response(JSON.stringify({status:'ok',cards:[1,2,3].map(i=>({id:'80000'+i,name:'商品 '+i,url:'https://booth.pm/ja/items/80000'+i}))}));
      };
      try{
        const opening=(openStoreBrowser(),$('storeCatalogDialog').classList.contains('is-opening'));
        await __t.until(()=>$('catalogBusy').hidden&&$('catalogResults').querySelectorAll('[data-catalog-card]').length===3);
        const staggered=$('catalogResults').querySelectorAll('.catalog-card.enter').length===3;
        await selectCatalogCard(0);
        const first=$('catalogResults').querySelector('[data-catalog-card="0"]');
        document.dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true}));
        await __t.until(()=>$('catalogDetail').textContent.includes('详情 800002'));
        const moved=catalog.selected===1&&first.isConnected&&!first.classList.contains('selected');
        document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}));
        const detailClosed=catalog.selected===null&&!$('storeCatalogDialog').hidden;
        document.dispatchEvent(new KeyboardEvent('keydown',{key:'Escape',bubbles:true}));
        return {opening,staggered,moved,detailClosed,closed:$('storeCatalogDialog').hidden};
      }finally{window.fetch=old;if(!$('storeCatalogDialog').hidden)closeCatalog();}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('分类文件夹：「分类」旁的 ＋ 新建子分类马上出现在树里，右键空分类能删，有素材的分类不给删',async()=>{
    const r=await page.eval(`
      const oldPrompt=window.prompt,oldConfirm=window.confirm;
      try{
        const parent=state.tree.children[0].children.find(n=>n.count>0);
        go(parent.path);await __t.wait(300);
        window.prompt=()=>'界面新建分类';window.confirm=()=>true;
        $('newCategoryBtn').click();
        const made=parent.path+'/界面新建分类';
        await __t.until(()=>!!findNode(made));
        const node=findNode(made);
        const created=node.count===0&&!!document.querySelector('#tree [data-dir="'+CSS.escape(made)+'"]');
        const emptyMenu=categoryMenu(made).some(r=>r.label==='删除这个空分类');
        const fullMenu=!categoryMenu(parent.path).some(r=>r.label==='删除这个空分类')&&categoryMenu(parent.path).some(r=>r.label==='新建子分类…');
        go(made);await __t.wait(300);
        await deleteCategory(made);
        await __t.until(()=>!findNode(made));
        const deleted=state.dir===parent.path;
        const refused=(await fetch('api/rmdir',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({path:parent.path})})).status===409;
        return {created,emptyMenu,fullMenu,deleted,refused};
      }finally{window.prompt=oldPrompt;window.confirm=oldConfirm;go('');}
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('模型子分类：右键选择预设，侧栏 ＋ 可输入自定义名称', async () => {
    const parent = '0/单模型适配 Single/Airi';
    const r = await page.eval(`
      const parent = ${JSON.stringify(parent)};
      await go(parent);
      const model = [...$('tree').querySelectorAll('[data-dir]')].find((el) => el.dataset.dir === parent);
      model.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true, clientX: 100, clientY: 120 }));
      $('ctxMenu').querySelector('[data-ctx]').click();
      const presets = $('modelCategoryPresets');
      const preset = (name) => [...presets.children].find((el) => el.dataset.presetName === name);
      await __t.until(() => preset('本体 Base'));
      const showsExisting = preset('衣服 Clothes')?.disabled && preset('衣服 Clothes').textContent.includes('已存在');
      preset('衣服 Clothes').click();
      const ignoresExisting = !$('modelCategoryName').value;
      preset('本体 Base').click();
      const name = $('modelCategoryName');
      const filled = name.value === '本体 Base';
      const create = $('modelCategoryForm').querySelector('[value="create"]');
      create.click();
      await __t.until(() => !!findNode(parent + '/本体 Base'));

      $('newCategoryBtn').click();
      await __t.until(() => preset('发型 Hair'));
      const resets = preset('本体 Base')?.disabled && !name.value;
      name.value = '测试自定义分类';
      create.click();
      await __t.until(() => !!findNode(parent + '/测试自定义分类'));
      return { showsExisting, ignoresExisting, filled, resets };
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
    expect(['本体 Base', '测试自定义分类'].every((name) => statSync(join(libRoot, parent.slice(2), name)).isDirectory()), '应在模型下建立文件夹');
    await page.eval(`await go(''); return true;`);
  });

  await test('商品资料：共用检查入口和更新提示，其他平台跳转至原商品', async () => {
    const r = await page.eval(`
      await openSettings('booth');
      const panel = $('settingsTab-booth').textContent === '商品资料' && $('productCheckAll').getClientRects().length > 0 &&
        $('productRetry').getClientRects().length > 0 && $('coverFillToggle') && $('recheckToggle');
      closeSettings();
      const item = {source:{platform:'payhip',url:'https://payhip.com/b/Test'},update:{note:'价格变化',sig:'c3'},files:[]};
      renderUpdate(item);
      const link = $('updateOpen').href === item.source.url && $('updateTitle').textContent.includes('Payhip') && !$('updateIgnore').hidden;
      renderUpdate({...item,gone:true,update:null});
      const gone = $('updateTitle').textContent.includes('Payhip') && $('updateIgnore').hidden;
      renderUpdate({booth:'1234567',update:{remote:'2.0',note:'Changed'},files:[]});
      const booth = $('updateOpen').href.includes('booth.pm') && $('updateTitle').textContent.includes('BOOTH');
      renderUpdate({});
      return { panel:Boolean(panel),link,gone,booth };
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('其他商店离线资料：可设置自动保存与缓存上限，手动清理不影响素材', async () => {
    const r = await page.eval(`
      await openSettings('booth');
      const before = await api('api/settings');
      try {
        const shown = $('storeOfflinePanel').getClientRects().length > 0 && $('storeCacheMiB').valueAsNumber === before.storeCacheMiB;
        await saveSettings({ storeOffline:false, storeCacheMiB:256 });
        const disabled = !$('storeOffline').checked && $('storeOfflineFill').disabled;
        const saved = await api('api/settings');
        const cleared = await sourcePost('api/product-archive', {action:'clean'});
        return { shown,disabled,limit:saved.storeCacheMiB===256 && !saved.storeOffline, cleared:cleared.bytes===0 };
      } finally {
        await saveSettings({ storeOffline:before.storeOffline,storeCacheMiB:before.storeCacheMiB });
        closeSettings();
      }
    `);
    expect(Object.values(r).every(Boolean), JSON.stringify(r));
  });

  await test('商店代理：分别显示五站测速，图集与正文使用商品图片票据', async () => {
    const result = await page.eval(`
      const original = await api('api/network');
      try {
        const success = { ok: true, ms: 38 };
        renderNetwork({itemDirect:success, itemProxy:success, gumroadDirect:{status:403}, gumroadProxy:success, payhipProxy:{status:302,redirect:true}, itchProxy:success, jinxxyProxy:success});
        const routes = !$('boothLatency').hidden && $('gumroadDirect').textContent.includes('403') &&
          $('gumroadProxy').textContent==='38 ms' && $('payhipProxy').textContent.includes('302') &&
          $('itchProxy').textContent==='38 ms' && $('jinxxyProxy').textContent==='38 ms';
        const url = 'https://images.payhip.com/cover';
        const box = document.createElement('div');
        const media = {[url]:'test-token'};
        box.innerHTML = catalogImageHTML(url, 'demo', media);
        const img = box.querySelector('img');
        const gallery = img.getAttribute('src')==='api/store-media?id=test-token' && img.dataset.original===url;
        renderProductBody(box,{images:[url],nodes:[{kind:'img',image:0}]},null,media);
        const body = box.querySelector('img').dataset.media==='api/store-media?id=test-token';
        clearProductBody(box);
        return { routes, gallery, body };
      } finally { renderNetwork(original); }
    `);
    expect(Object.values(result).every(Boolean),JSON.stringify(result));
  });

  await test('商店图文保留字号、嵌套格式、链接和内嵌图片位置', async () => {
    const r = await page.eval(`
      const box = document.createElement('div');
      const body = {images:['https://public-files.gumroad.com/demo'],nodes:[
        {kind:'h1',children:[{kind:'text',text:'Test'}]},
        {kind:'p',size:22,align:'center',children:[{kind:'strong',children:[{kind:'em',children:[{kind:'u',children:[{kind:'text',text:'details'}]}]}]}]},
        {kind:'ul',children:[{kind:'li',children:[{kind:'a',link:'https://example.org/item',children:[{kind:'text',text:'Read'}]},{kind:'img'}]}]},
        {kind:'iframe',link:'https://example.org/frame'},{kind:'a',link:'javascript:alert(1)'},{kind:'youtube',link:'abcdefghijk'}
      ]};
      renderProductBody(box,body);
      const p=box.querySelector('p'), a=box.querySelector('li a');
      const style=p.style.fontSize==='22px' && p.style.textAlign==='center' && p.querySelector('strong em u').textContent==='details';
      const link=a.textContent==='Read' && a.rel.includes('noopener') && a.target==='_blank' && !box.querySelector('a[href^="javascript"]');
      const media=!!box.querySelector('ul li a + img[data-media]:not([src])') && !box.querySelector('iframe');
      box.querySelector('.product-video button').click();
      const video=box.querySelector('iframe').src.includes('youtube-nocookie.com/embed/abcdefghijk');
      clearProductBody(box);
      return {style,link,media,video,cleared:!box.querySelector('iframe')};
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('商品详情：后台刷新保留阅读位置、选中图和正在播放的视频，切换介绍时卸载', async () => {
    const result = await page.eval(`
      const {items} = await api('api/items?q=Loose%20Item%2002');
      const original = items.find(i => i.title === 'Loose Item 02');
      const data = await api('api/item?id=' + original.id);
      const nodes = [{kind:'youtube',link:'abcdefghijk'}, ...Array.from({length:120},(_,i)=>({kind:'p',children:[{kind:'text',text:'paragraph '+i}]}))];
      data.item.source = {id:'test-source',platform:'gumroad',name:'Video',url:'https://example.org/demo',
        details:{bodyVersion:1,fetched:100,price:'USD 4',body:{nodes},images:['/one','/two']}};
      data.intros = [{source:'note',text:'说明'}];
      const oldAPI = api, at = state.items.findIndex(row => row.id === original.id), oldItem = state.items[at];
      api = (path,...args) => path.startsWith('api/item?') ? Promise.resolve(structuredClone(data)) : oldAPI(path,...args);
      try {
        state.detail = data.item;
        state.imageIndex = data.item.images.length + 1;
        $('detail').hidden = false;
        renderDetail(data.item, data);
        const scroller = $('productScroll'), article = $('introBody').querySelector('article');
        const frame = document.createElement('iframe');
        frame.srcdoc = '<p>playing</p>';
        article.querySelector('.product-video button').replaceWith(frame);
        scroller.scrollTop = 2200;
        const top = scroller.scrollTop;
        data.item.source.details.price = 'USD 5';
        for (let n=0;n<3;n++) await refreshOpenDetail();
        await openDetail(state.detail,1);
        const kept = top > 1500 && Math.abs(scroller.scrollTop-top) < 2 && frame.isConnected && article.isConnected;
        const updates = $('productSources').textContent.includes('USD 5') && state.imageIndex===data.item.images.length+1;
        $('introTabs').querySelector('[data-intro-view="1"]').click();
        const removed = !frame.isConnected && $('introBody').textContent.includes('说明');
        $('introTabs').querySelector('[data-intro-view="0"]').click();
        nodes[1].children[0].text = 'changed paragraph';
        await refreshOpenDetail();
        return {kept,updates,removed,changed:$('introBody').textContent.includes('changed paragraph')};
      } finally {
        api = oldAPI;
        if(at>=0) state.items[at]=oldItem;
        closeDetail();
      }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('本地商品页：仅显示当前绑定，替换后切换图集、价格与介绍', async () => {
    const r = await page.eval(`
      const response = await api('api/items?q=Loose%20Item%2002');
      const original = response.items.find(i=>i.title==='Loose Item 02');
      const data = await api('api/item?id='+original.id);
      const local = data.item.images.slice();
      const source = (platform,name,price) => ({id:platform, platform,name,url:'https://example.org/'+platform,shop:'Artist',details:{price,bodyVersion:1,desc:name+' full description',images:['/one','/two'],fetched:Math.floor(Date.now()/1000)}});
      data.item.source = source('gumroad','Test Coat','USD 4.00');
      data.linked = [{...source('payhip','Other Coat','EUR 6'),linked:true}];
      data.intros = [{source:'note',text:'Local instructions'}];
      const item = data.item;
      state.detail=item;
      state.imageIndex=0;
      $('detail').hidden=false;
      try {
        renderDetail(item,data);
        const first = $('productSources').innerText.includes('USD 4.00') && $('introBody').textContent.includes('Test Coat full description');
        const images = $('strip').querySelectorAll('button').length === local.length+2;
        $('introTabs').querySelector('[data-intro-view="1"]').click();
        const note = $('introBody').textContent.includes('Local instructions');
        const single = !$('productSources').querySelector('[data-product-choose]') && !$('productSources').innerText.includes('Other Coat');
        item.source = source('payhip','Other Coat','EUR 6');
        renderDetail(item,data);
        const second = $('productSources').innerText.includes('EUR 6') && $('introBody').textContent.includes('Other Coat full description');
        $('productSources').querySelector('[data-product-gallery]').click();
        const linked = $('stageImg').src.includes('candidate=payhip') && state.imageIndex===local.length;
        const intact = item.title === original.title && JSON.stringify(item.images)===JSON.stringify(local);
        return {first,images,note,single,second,linked,intact};
      } finally { closeDetail(); }
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('素材商店切换平台、查看详情、保存个人愿望单并回到 BOOTH', async () => {
    const result = await page.eval(`
      const original = window.fetch;
      window.fetch = async (input, options) => {
        if (!String(input).startsWith('api/store-catalog?')) return original(input, options);
        const query = new URL(input, location.href).searchParams;
        if (query.get('feed')) return original(input, options);
        const platform = query.get('platform');
        const card = { id: 'dress', name: platform + ' dress', url: 'https://artist.gumroad.com/l/dress', price: 'USD 12' };
        return new Response(JSON.stringify({ status: 'ok', cards: [card] }));
      };
      try {
        await openStoreBrowser();
        for (const platform of ['payhip', 'jinxxy', 'itch.io', 'gumroad']) {
          document.querySelector('[data-store="' + platform + '"]').click();
          await __t.until(() => $('catalogBusy').hidden && catalog.rows[0]?.name === platform + ' dress');
          if (!$('catalogFilters').hidden || !$('catalogRecent').hidden) return false;
        }
        await selectCatalogCard(0);
        $('catalogDetail').querySelector('[data-shelf="wish"]').click();
        await __t.until(() => catalog.detailRow.wished);
        document.querySelector('[data-catalog-feed="wish"]').click();
        await __t.until(() => $('catalogBusy').hidden && catalog.rows.some(row => row.wished));
        document.querySelector('[data-store="booth"]').click();
        await __t.until(() => $('catalogBusy').hidden);
        return !$('catalogFilters').hidden && catalog.feed === '' && catalog.platform === 'booth';
      } finally { window.fetch = original; closeCatalog(); }
    `);
    expect(result, '平台切换和愿望单记录');
  });

  await test('Payhip 离线导入核对店铺、提取介绍和内嵌封面，不上传网页或订单', async () => {
    const result = await page.eval(`
      const ref = 'https://novapies.com/b/63Hfh';
      const saved = '<meta property="og:title" content="Winter"><meta property="og:image" content="https://images.payhip.com/cover">' +
        '<div class="product-description">Intro<form>private</form><script>window.payhipRan=true</script></div>';
      const file = new File([['Snapshot-Content-Location: ' + ref + '?layout=mp&marketplace=search',
        'Content-Type: multipart/related; boundary="abc"', '', '--abc', 'Content-Type: text/html', '', saved,
        '--abc','Content-Type: image/png','Content-Location: https://images.payhip.com/cover',
        'Content-Transfer-Encoding: base64','','YWJj','--abc--'].join('\\r\\n')], 'winter.mhtml');
      const parsed = await payhipSavedPage(file);
      const card = payhipPageCard(parsed, ref);
      let mismatch = false, blocked = false;
      try { payhipPageCard(parsed, 'https://payhip.com/b/63Hfh'); } catch { mismatch = true; }
      try { await payhipSavedPage(new File(['<title>Just a moment...</title>'], 'error.html')); } catch { blocked = true; }
      const directory = await payhipSavedPage(new File(['<article><a href="' + ref + '?layout=mp&token=private">Winter</a></article>' +
        '<a href="/b-account/order">private</a>'], 'catalog.html'));
      const rows = payhipDirectoryCards(directory.root);
      const data = await sourcePost('api/store-catalog?platform=payhip&import=catalog', { cards: rows });
      return { mismatch, blocked, safe: !window.payhipRan && !JSON.stringify([card,rows]).includes('private'),
        read:card.name === 'Winter' && card.desc === 'Intro' && card.cover === 'data:image/png;base64,YWJj',
        catalog:data.cards.length === 1 && data.cards[0].url === ref };
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('Payhip 按店铺同步、愿望单和队列恢复入口', async () => {
    const result = await page.eval(`
      const original = window.fetch;
      const calls = [];
      window.fetch = async (input, options) => {
        const url = String(input);
        if (!['api/payhip-owned','api/gumroad-owned'].includes(url)) return original(input, options);
        if (options?.body) calls.push(JSON.parse(options.body));
        return new Response(JSON.stringify({configured:true, shops:['Fox'], pending:2, task:{running:false,message:'同步完成'}}));
      };
      try {
        $('storeCatalogDialog').hidden = false;
        setCatalogPlatform('payhip');
        setCatalogFeed('owned');
        await __t.until(() => $('payhipShops').value === 'Fox');
        $('payhipShops').value = 'https://payhip.com/Fox/b-account，Bird, Fox';
        $('payhipSync').requestSubmit();
        await __t.until(() => calls.length === 1 && !$('payhipRead').disabled && $('catalogBusy').hidden);
        const shops = calls[0].shops.join() === 'Fox,Bird' && calls[0].action === 'check';
        setCatalogFeed('wish');
        const wish = !$('payhipAccount').hidden && $('storeImport').hidden;
        setCatalogPlatform('gumroad');
        setCatalogFeed('owned');
        await __t.until(() => !$('storeResume').hidden);
        $('storeResume').click();
        await __t.until(() => calls.length === 2 && !$('gumroadCheck').disabled && $('catalogBusy').hidden);
        return {shops,wish,resume:calls[1].action === 'resume',isolation:$('payhipAccount').hidden};
      } finally { window.fetch = original; closeCatalog(); }
    `);
    expect(Object.values(result).every(Boolean),JSON.stringify(result));
  });

  await test('Gumroad 登录窗口返回购买库、增量队列和平台切换', async () => {
    const result = await page.eval(`
      const original = window.fetch;
      let login = false;
      const calls = [];
      window.fetch = async (input, options) => {
        const path = String(input);
        let reply;
        if (path === 'api/store-browser?platform=gumroad') {
          if (options?.body) {
            const action = JSON.parse(options.body);
            if (action.action === 'navigate') login = action.url === 'https://gumroad.com/library';
            reply = { url: action.url, width:1280, height:720, tabs:[] };
          } else reply = { configured:true, mode:'worker' };
        } else if (path === 'api/store-browser-config') reply = {mode:'worker',hasToken:true};
        else if (path === 'api/gumroad-owned') {
          if (options?.body) calls.push(JSON.parse(options.body));
          reply = { configured:true, auto:false, task:{ running:false, message:'同步完成',
            queue: calls.length > 1 ? [{state:'done',product:'Fox',name:'Assets/Dress.zip',size:100,received:100}] : [],
            changes: calls.length ? [{key:'test-file',product:'Fox',name:'Assets/Dress.zip',kind:'new',size:100}] : [] }};
        } else return original(input,options);
        return new Response(JSON.stringify(reply),{headers:{'Content-Type':'application/json'}});
      };
      try {
        $('storeCatalogDialog').hidden = false;
        setCatalogPlatform('gumroad');
        setCatalogFeed('owned');
        await __t.until(() => !$('gumroadLogin').disabled);
        $('gumroadLogin').click();
        await __t.until(() => login && !shopView.pending);
        const windowReady = !$('storeBrowserDialog').hidden && !$('gumroadFinish').hidden && $('shopSearch').hidden;
        $('gumroadFinish').click();
        await __t.until(() => !$('itchChanges').hidden && $('catalogBusy').hidden);
        const synced = calls[0]?.action === 'check' && $('itchFiles').textContent.includes('Assets/Dress.zip') && !$('storeCatalogDialog').hidden;
        $('itchSelectAll').click();
        $('itchChoose').click();
        await __t.until(() => !$('itchDownload').disabled);
        $('itchDownload').click();
        await __t.until(() => calls.length === 2 && !$('storeTransferQueue').hidden && $('catalogBusy').hidden);
        const queued = calls[1].action === 'download' && calls[1].files[0] === 'test-file' && !('token' in calls[1])
          && !$('storeTransferQueue').hidden && $('storeTransferRows').textContent.includes('已下载');
        setCatalogPlatform('booth');
        return {windowReady,synced,queued,closed:$('itchOwned').hidden && !shopView.buyer};
      } finally { window.fetch = original; closeStoreBrowser(); closeCatalog(); }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('已购同步：BOOTH 只选变化文件，itch.io 选分类下载并清理密钥输入', async () => {
    const result = await page.eval(`
      const oldFetch = window.fetch;
      const requests = [];
      const task = { running:false, message:'同步完成', changes:[
        {key:'one',name:'Hair.zip',product:'Hair',kind:'updated',size:245},
        {key:'two',name:'Ears.zip',product:'Ears',kind:'new',size:380}
      ]};
      window.fetch = async (input, options) => {
        if (String(input) !== 'api/itch-owned') return oldFetch(input, options);
        if (options?.body) requests.push(JSON.parse(options.body));
        return new Response(JSON.stringify({auto:true,task}),{headers:{'content-type':'application/json'}});
      };
      const prior = owned.filter;
      try {
        owned.filter = 'changes';
        const files = ownedIncrement([{status:'bound',files:[
          {id:'changed',change:'updated'}, {id:'existing',change:'new',have:true}, {id:'irrelevant'}
        ]}]);
        $('storeCatalogDialog').hidden = false;
        setCatalogPlatform('itch.io');
        setCatalogFeed('owned');
        await __t.until(() => !$('itchChanges').hidden);
        const updated = $('itchFiles').textContent.includes('新版') && $('itchAuto').textContent.includes('清除');
        $('itchFiles').querySelector('input').click();
        $('itchChoose').click();
        await __t.until(() => !$('itchDownload').disabled);
        const target = storeFiles.target;
        $('itchDownload').click();
        await __t.until(() => requests.length && $('catalogBusy').hidden && !$('itchCheck').disabled);
        const download = requests[0].action === 'download' && requests[0].target === target && requests[0].files.join() === 'one';
        $('itchSync').querySelector('input').value = 'test-key';
        setCatalogPlatform('booth');
        const cleared = !$('itchSync').querySelector('input').value && $('itchOwned').hidden;
        return {updated,download,cleared,booth:files.length === 1 && files[0].id === 'changed'};
      } finally { owned.filter = prior; window.fetch = oldFetch; closeCatalog(); }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('购买页导入：本地提取、跨页去重、只提交核对过的商品和名称', async () => {
    const result = await page.eval(`
      const payhip = '<div class="grid-item"><a class="product-name" href="https://payhip.com/maker/b-account/digital/Hair01?token=private">Hair Set</a></div>';
      const gumroad = '<script data-page="app" type="application/json">' + JSON.stringify({props:{results:[{product:{name:'Coat',permalink:'coat',creator:{profile_url:'https://creator.gumroad.com'}},purchase:{download_url:'https://gumroad.com/d/private'}}]}}) + '</script>';
      const itch = '<div class="game_cell" data-game_id="45"><a class="title game_link" href="https://artist.itch.io/hat">Hat</a><a class="download_btn" href="https://artist.itch.io/hat/download/private"></a></div>';
      const archive = ['Content-Type: multipart/related; boundary="abc"', '', '--abc', 'Content-Type: text/html', 'Content-Transfer-Encoding: quoted-printable', '', payhip.replaceAll('=', '=3D').replace('Hair Set','=E5=8F=91=E5=9E=8B'), '--abc--'].join('\\r\\n');
      const rows = [];
      for (const [platform, html] of [['gumroad',gumroad],['itch.io',itch],['payhip',archive]]) {
        readLibraryPage(html, platform, (url, name) => rows.push([url,name]));
      }
      const formats = JSON.stringify(rows) === JSON.stringify([['https://creator.gumroad.com/l/coat','Coat'],['https://artist.itch.io/hat','Hat'],['https://payhip.com/b/Hair01','发型']]);
      const original = window.fetch;
      let payload;
      window.fetch = async (input, options) => {
        if (String(input) === 'api/store-shelf') payload = JSON.parse(options.body);
        return original(input, options);
      };
      try {
        $('storeCatalogDialog').hidden = false;
        setCatalogPlatform('payhip');
        setCatalogFeed('owned');
        $('storeImport').open = true;
        const input = $('libraryPages');
        const files = new DataTransfer();
        files.items.add(new File([payhip + '<script>window.ranStorePage=true</script>'], 'one.html'));
        files.items.add(new File([payhip + payhip.replace('Hair01','Removed')], 'two.html'));
        input.files = files.files;
        input.dispatchEvent(new Event('change'));
        await __t.until(() => !$('chooseLibraryPages').disabled);
        const form = $('storeImport').querySelector('form');
        const field = form.querySelector('textarea');
        const preview = !payload && !window.ranStorePage && field.value === 'https://payhip.com/b/Hair01\\nhttps://payhip.com/b/Removed';
        field.value = field.value.split('\\n')[0];
        form.requestSubmit();
        await __t.until(() => !$('storeImport').open && $('catalogBusy').hidden);
        const saved = catalog.rows.length === 1 && catalog.rows[0].name === 'Hair Set' && catalog.rows[0].owned.length === 1;
        const privacy = payload.links.length === 1 && !/private|Removed|b-account|script/.test(JSON.stringify(payload));
        setCatalogPlatform('jinxxy');
        setCatalogFeed('owned');
        return { formats, preview, saved, privacy, reset: !field.value && $('savedLibrary').hidden };
      } finally { window.fetch = original; closeCatalog(); }
    `);
    expect(Object.values(result).every(Boolean), JSON.stringify(result));
  });

  await test('已删除 RipperStore / 闲鱼：保留单个关联入口，商店页拒绝已移除的平台',async()=>{
    const r=await page.eval(`
      const data=await api('api/items?q=Loose%20Item%2002'),item=data.items.find(i=>i.title==='Loose Item 02');
      await openDetail(item);await __t.wait(300);
      const actions=$('detailActions');
      const detail=!actions.querySelector('[data-shop-search]')&&actions.querySelectorAll('[data-booth-find]').length===1&&!actions.querySelector('[data-xianyu-similar]')&&!document.getElementById('viewerScanGuide');
      const dialog=!document.getElementById('catalogPlatform')&&!document.getElementById('shopPlatform')&&!document.getElementById('catalogLogin');
      const codes=[];
      for(const q of ['platform=xianyu&q=Hair','platform=ripper&q=Hair'])codes.push((await fetch('api/store-catalog?'+q)).status);
      closeDetail();
      return {detail,dialog,api:codes.every(c=>c===400),urls:shopSearchURL('Hair')==='https://booth.pm/ja/search/Hair'};
    `);expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('AI 搜源设置：地址和模型手填、密钥不回显，清除后禁止开始', async () => {
    const r=await page.eval(`
      const data=await api('api/items?q=Loose%20Item%2002');
      await openSources(data.items.find(i=>i.title==='Loose Item 02'));
      $('sourceEngine').value='gpt'; $('sourceEngine').dispatchEvent(new Event('change'));
      const setup=!$('sourceGPTSetup').hidden && $('sourceVisionSetup').hidden && $('sourceAutoOne').disabled &&
        !$('sourceGPTBase').value && !$('sourceGPTModel').value && !$('sourceGPTPreset') && !$('sourceWorkerSetup') && !$('sourceVerifyOpen');
      $('sourceGPTBase').value='https://service.example.com/v1/';
      $('sourceGPTModel').value='gpt-6.1-sol'; $('sourceGPTKey').value='sk-local-ui-test-no-paid-calls';
      $('sourceGPTSave').click();
      await __t.until(()=>!sourceState.busy && sourceAuto.job?.gptReady,5000,'保存 AI 搜源设置');
      const cfg=await api('api/source-gpt');
      const oldJob=sourceAuto.job;
      sourceAuto.job={...oldJob,engine:'gpt',running:true,stage:'核对 3 张候选图片',elapsedMs:12345};renderSourceAuto();
      const phase=$('sourceJobStatus').textContent.includes('核对 3 张候选图片') && $('sourceJobStatus').textContent.includes('12.3 秒') && $('sourceAutoOne').disabled;
      sourceAuto.job=oldJob;renderSourceAuto();
      if(!phase) throw new Error('GPT 运行阶段、用时或运行中禁用未显示');
      const saved=!$('sourceAutoOne').disabled && !$('sourceGPTKey').value && cfg.baseURL==='https://service.example.com/v1' && cfg.model==='gpt-6.1-sol' && cfg.hasKey && !JSON.stringify(cfg).includes('sk-local-ui');
      $('sourceGPTMode').value='codex'; $('sourceGPTModel').value='gpt-6.1-sol-custom'; $('sourceGPTSave').click();
      await __t.until(async()=>!sourceState.busy && (await api('api/source-gpt')).model==='gpt-6.1-sol-custom',5000,'保留密钥只改模型');
      const compat=await api('api/source-gpt');
      const retained=compat.hasKey && compat.mode==='codex';
      await openSourceAuto();
      if($('sourceGPTMode').value!=='codex') throw new Error('重新打开应保留请求模式');
      await sourcePost('api/source-gpt',{clear:true,model:'gpt-6.1-sol'});
      await pollSourceAuto();
      const cleared=$('sourceAutoOne').disabled && !(await api('api/source-gpt')).hasKey;
      closeSources(); return {setup,saved,retained,cleared};
    `);
    expect(r.setup&&r.saved&&r.retained&&r.cleared,JSON.stringify(r));
  });

  await test('以图搜源：弹窗里 Ctrl+V 粘贴截图就用这张图搜当前素材（带上图片和素材编号），显示缩略图；换素材后清掉；粘贴文字不受影响', async () => {
    const r=await page.eval(`
      const data=await api('api/items?q=Loose%20Item%2002');
      await openSources(data.items.find(i=>i.title==='Loose Item 02'));
      const old=window.fetch, posts=[];
      window.fetch=async(input,options)=>{
        const u=String(input);
        if(u.startsWith('api/source-search')){
          if(options&&options.method==='POST'){posts.push(JSON.parse(options.body));return new Response(JSON.stringify({engine:'gpt',gptReady:true,running:false,total:1,counts:{candidates:0}}));}
          return new Response(JSON.stringify({engine:'gpt',gptReady:true,running:false,total:0,counts:{}}));
        }
        return old(input,options);
      };
      try{
        $('sourceEngine').value='gpt'; sourceAuto.job={engine:'gpt',gptReady:true,running:false,total:0,counts:{}};
        const c=document.createElement('canvas'); c.width=40; c.height=30;
        const blob=await new Promise((ok)=>c.toBlob(ok,'image/png'));
        const dt=new DataTransfer(); dt.items.add(new File([blob],'shot.png',{type:'image/png'}));
        document.dispatchEvent(new ClipboardEvent('paste',{bubbles:true,cancelable:true,clipboardData:dt}));
        await __t.until(()=>posts.length===1,5000,'粘贴后开始搜');
        const sent=posts[0].action==='start'&&posts[0].engine==='gpt'&&posts[0].id===sourceState.row.item.id&&posts[0].image.startsWith('data:image/jpeg;base64,');
        const shown=!$('sourcePasteImg').hidden&&$('sourcePaste').textContent.includes('搜');
        // 粘贴文字：不触发
        const td=new DataTransfer(); td.setData('text/plain','abc');
        document.dispatchEvent(new ClipboardEvent('paste',{bubbles:true,cancelable:true,clipboardData:td}));
        await __t.wait(200);
        const textOnly=posts.length===1;
        const count = upload.files.length;
        for (const type of ['dragover', 'drop']) {
          $('sourcePasteImg').dispatchEvent(new DragEvent(type, { dataTransfer: dt, bubbles: true, cancelable: true }));
          if (document.body.classList.contains('upload-dragging')) throw Error('搜图时不应高亮上传区域');
        }
        await __t.until(() => posts.length === 2 && !sourceState.busy, 5000, '拖入图片后再次搜源');
        if (!$('uploadDialog').hidden || upload.files.length !== count) throw Error('搜图时不应加入素材上传队列');
        const other=sourceState.rows.find(x=>x.item.id!==sourceState.row.item.id);
        if(other) selectSourceRow(other);
        const reset=!other||$('sourcePasteImg').hidden;
        return {sent,shown,textOnly,reset};
      }finally{window.fetch=old;closeSources();}
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('以图搜源：Google Lens / Bing 外链换成「标记为无公开来源…」，选原因后标好并跳到下一个', async () => {
    const r=await page.eval(`
      await openSources();
      await __t.until(()=>sourceState.rows.length>1&&sourceState.row,5000,'清单');
      const links=!document.querySelector('#sourceDialog a[href*="lens.google"]')&&!document.querySelector('#sourceDialog a[href*="bing.com"]');
      const first=sourceState.row.item.id, second=sourceState.rows[1].item.id;
      const old=window.fetch, posts=[];
      window.fetch=async(input,options)=>{
        if(String(input).startsWith('api/no-source')){posts.push(JSON.parse(options.body));return new Response(JSON.stringify({changed:1,skipped:0}));}
        return old(input,options);
      };
      try{
        const shown=!$('sourceNoSource').hidden;
        $('sourceNoSource').click();
        await __t.until(()=>!$('ctxMenu').hidden,3000,'原因菜单');
        // 菜单要在窗口上面看得见（0.148.18 时被以图搜源窗口挡住了）
        const mb=$('ctxMenu').getBoundingClientRect();
        const onTop=$('ctxMenu').contains(document.elementFromPoint(mb.left+mb.width/2, mb.top+mb.height/2));
        const opts=[...$('ctxMenu').querySelectorAll('button')].map(b=>b.textContent);
        [...$('ctxMenu').querySelectorAll('button')].find(b=>b.textContent.includes('商店已下架')).click();
        await __t.until(()=>posts.length===1,3000,'标记');
        const sent=posts[0].reason==='delisted'&&posts[0].ids.length===1&&posts[0].ids[0]===first;
        await __t.until(()=>sourceState.row&&sourceState.row.item.id!==first,5000,'跳到下一个');
        const moved=sourceState.row.item.id===second||sourceState.row.item.id!==first;
        return {links,shown,onTop,menu:opts.length===4,sent,moved};
      }finally{window.fetch=old;hideMenu();closeSources();}
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('以图搜源：只提供 AI 搜源和 Google 识图 API，批量开始前确认数量和费用', async () => {
    const r=await page.eval(`
      await openSources();
      const vis=(engine)=>{ $('sourceEngine').value=engine; $('sourceEngine').dispatchEvent(new Event('change')); return !$('sourceAutoStart').hidden&&!$('sourceAutoRetry').hidden; };
      const gpt=vis('gpt'), vision=vis('vision'), engines=[...$('sourceEngine').options].map(o=>o.value).join(',')==='gpt,vision';
      vis('vision');
      const oldConfirm=window.confirm; let asked='';
      window.confirm=(m)=>{asked=m;return false;};
      try{ await sourceAutoAction('start'); }finally{ window.confirm=oldConfirm; }
      const confirmText=asked.includes('没有封面的自动跳过')&&asked.includes('Google 识图 API')&&asked.includes(String(sourceState.total));
      closeSources();
      return {gpt,vision,engines,confirmText};
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('AI 搜源：手填地址可走代理，换地址要重填密钥', async () => {
    const r=await page.eval(`
      await openSources();
      $('sourceEngine').value='gpt'; $('sourceEngine').dispatchEvent(new Event('change'));
      $('sourceGPTBase').value='https://custom.example.com/v1/';
      $('sourceGPTProxy').checked=true; $('sourceGPTKey').value='sk-local-ui-test-key-0001'; $('sourceGPTModel').value='vision-model';
      $('sourceGPTSave').click();
      await __t.until(()=>!sourceState.busy&&sourceAuto.job?.gptReady,5000,'保存自定义地址');
      const cfg=await api('api/source-gpt');
      const saved=cfg.baseURL==='https://custom.example.com/v1'&&cfg.proxy&&cfg.hasKey&&$('sourceStatus').textContent.includes('设置已保存');
      $('sourceGPTBase').value='https://other.example.com/v1';
      $('sourceGPTSave').click();
      await __t.until(()=>!sourceState.busy,5000,'拒绝换地址');
      const refused=(await api('api/source-gpt')).baseURL===cfg.baseURL&&$('sourceStatus').textContent.includes('API Key');
      closeSources();
      return {saved,refused};
    `);
    expect(Object.values(r).every(Boolean),JSON.stringify(r));
  });

  await test('自动搜图：请求只发到填写的 Responses 地址，关掉弹窗后后台仍完成', async () => {
    const r=await page.eval(`
      const data=await api('api/items?q=Loose%20Item%2002');
      const item=data.items.find(i=>i.title==='Loose Item 02');
      await openSources(item);
      const shown=!$('sourceAutoPanel').hidden;
      $('sourceEngine').value='gpt'; $('sourceEngine').dispatchEvent(new Event('change'));
      await sourcePost('api/source-gpt',{base:${JSON.stringify(mockWorkerURL + '/custom/v1')},key:${JSON.stringify(searchKey)},model:'vision-model',proxy:false,mode:'standard',tool:'auto'});
      await openSourceAuto();
      await sourceAutoAction('start',true);
      closeSources();
      const job=await __t.until(async()=>{const j=await api('api/source-search');return !j.running&&j;},12000,'后台自动搜索完成');
      await openSources(item);
      const result=sourceState.row.item;
      closeSources();
      return {shown,empty:job.counts.empty===1,pending:!result.source&&!result.booth,counts:job.counts,failures:job.failures};
    `);
    const sent=searchRequests[0];
    expect(r.shown&&r.empty&&r.pending&&searchRequests.length===1&&sent.model==='vision-model'&&
      sent.input[0].content.some(part=>part.image_url?.startsWith('data:image/jpeg;base64,')),JSON.stringify({...r,requests:searchRequests.length}));
  });

  console.log('成员账号、收藏、偏好跟着账号走');
  await test('收藏：卡片星标、★ 收藏筛选，每人一份', async () => {
    await load(page, '', true);
    const r = await page.eval(`
      const card = __t.card('Ring') || document.querySelector('.card[data-index]');
      const title = state.items[Number(card.dataset.index)].title;
      card.querySelector('.fav-btn').click();
      await __t.until(() => state.items.find((i) => i.title === title)?.fav, 5000, '收藏');
      document.querySelector('#kindGroup [data-kind="fav"]').click();
      await __t.until(() => !state.loading && state.kind === 'fav', 5000, '收藏筛选');
      await __t.wait(300);
      const titles = state.items.map((i) => i.title);
      document.querySelector('#kindGroup [data-kind=""]').click();
      return { title, titles };`);
    expect(r.titles.length === 1 && r.titles[0] === r.title, '「★ 收藏」应只列出收藏的那个：' + JSON.stringify(r));
  });
  await test('显示偏好跟着账号走（换设备 / 清掉本地记录后照样是自己的设置）', async () => {
    await page.eval(`setPref('cleanTitle', false); await __t.wait(1500); return true`);
    await load(page, '', true); // 清掉本地记录
    const v = await page.eval(`return prefs.cleanTitle`);
    expect(v === false, '偏好应从服务器读回：' + v);
    await page.eval(`setPref('cleanTitle', true); await __t.wait(1500); return true`);
  });
  await test('上传：选两个文件（分多块）传到「未整理」，同名的压缩包和图片配成一个素材', async () => {
    await load(page, '', true);
    const r = await page.eval(`
      const zipBytes = new Uint8Array(30000).map((_, i) => i % 251);
      const png = await (await fetch('icon.svg')).blob(); // 不需要真图片，扫描按扩展名配对
      upload.chunk = 7000; // 测试里切小块，走多块和最后一块不满的情况
      openUpload([new File([zipBytes], 'Uploaded Test.zip'), new File([png], 'Uploaded Test.png')]);
      // 用「更改」选：打开时显示当前位置（未整理）所在的那一层，点「未整理」再「传到这里」
      $('uploadTargetChange').click();
      await __t.until(() => document.querySelector('#uploadDirList [data-upload-dir]'), 5000, '文件夹列表');
      const top = [...document.querySelectorAll('#uploadDirList [data-upload-dir]')].map((b) => b.textContent.trim());
      const current = document.querySelector('#uploadDirList .current')?.textContent.trim();
      document.querySelector('#uploadDirList [data-upload-dir="0/未整理"]').click();
      await __t.until(() => upload.picking === '0/未整理', 5000, '进入未整理');
      $('uploadPickHere').click();
      const shown = $('uploadTargetPath').textContent;
      await startUpload();
      const states = upload.files.map((f) => f.status + ':' + (f.error || ''));
      closeUpload(); upload.chunk = 8 << 20;
      await __t.idle(); await __t.wait(4000); await __t.idle();
      const items = await fetch('api/items?limit=500&q=' + encodeURIComponent('Uploaded Test')).then((r) => r.json());
      return { states, top, shown, current, items: items.items.map((i) => i.title + '|' + i.kind + '|' + i.path) };`, 60000);
    expect(r.top.some((t) => t.startsWith('未整理')) && r.shown === '未整理', '上传位置应能逐层选，显示成路径：' + JSON.stringify({ top: r.top, shown: r.shown }));
    expect(r.current && r.current.startsWith('未整理'), '打开选择时应从当前位置那一层开始，并高亮当前位置：' + r.current);
    expect(r.states.every((s) => s.startsWith('done')), '应全部传完：' + r.states.join(' / '));
    const zip = join(libRoot, '未整理', 'Uploaded Test.zip');
    expect(existsSync(zip) && statSync(zip).size === 30000, '文件应完整传到「未整理」');
    expect(r.items.length === 1 && r.items[0].includes('|pair|'), '压缩包和图片应配成一个素材：' + r.items.join(' / '));
  });
  await test('一起拖入压缩包和商品号封面，在已有素材的分类只新增一张卡', async () => {
    const title = '【複数アバター対応】もにゃもにゃビキニ';
    const zip = makeZip(['Model/Manuka.prefab']), png = makePng(50, 100, 150);
    const result = await page.eval(`
      const zip = new File([Uint8Array.from(atob(${JSON.stringify(zip.toString('base64'))}), c => c.charCodeAt(0))], ${JSON.stringify(title + '.zip')});
      const cover = new File([Uint8Array.from(atob(${JSON.stringify(png.toString('base64'))}), c => c.charCodeAt(0))], '7163499.png');
      const dt = new DataTransfer(); dt.items.add(cover); dt.items.add(zip);
      document.dispatchEvent(new DragEvent('drop', { bubbles:true, cancelable:true, dataTransfer:dt }));
      await __t.until(() => !$('uploadDialog').hidden && upload.files.length === 2);
      const groups = upload.groups.length, dir = upload.files[0].dir;
      const valid = numberedCoverUploadDir([zip, cover]) === dir && !numberedCoverUploadDir([zip, cover, zip]) &&
        !numberedCoverUploadDir([new File(['a'], '8888888 Other.zip'), cover]) &&
        !numberedCoverUploadDir([zip, new File(['a'], '20261124.png')]);
      upload.target = '0/未整理';
      await startUpload();
      const done = upload.files.every(f => f.status === 'done');
      closeUpload();
      const item = await __t.until(async () => {
        const {items} = await api('api/items?q=7163499');
        return items.length === 1 && items[0].cover === cover.name && items[0].files.some(f => f.n === zip.name) && items[0];
      }, 30000, '一张带商品号封面的素材卡');
      await __t.idle();
      return {groups, valid, done, dir, booth:item.booth, name:item.files[0]?.n};
    `, 60000);
    expect(result.groups === 1 && result.valid && result.done && result.booth === '7163499' && result.name === title + '.zip', JSON.stringify(result));
    const dir = join(libRoot, '未整理', result.dir);
    expect(readFileSync(join(dir, title + '.zip')).equals(zip) && readFileSync(join(dir, '7163499.png')).equals(png), '两个原文件应完整保留');
  });
  await test('上传：单独取消卡住的当前文件，同素材的其余文件和后续素材继续上传', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realOpen = XMLHttpRequest.prototype.open, realSend = XMLHttpRequest.prototype.send, realAbort = XMLHttpRequest.prototype.abort;
      let blocked = null, aborted = 0;
      XMLHttpRequest.prototype.open = function(method, url, ...args) { this.__fixtureURL = String(url); return realOpen.call(this, method, url, ...args); };
      XMLHttpRequest.prototype.send = function(body) {
        if (this.__fixtureURL?.startsWith('api/upload/chunk') && upload.files.find(f => f.status === 'run')?.file.name === 'Stuck.zip') { blocked = this; return; }
        return realSend.call(this, body);
      };
      XMLHttpRequest.prototype.abort = function() { if (this === blocked) aborted++; return realAbort.call(this); };
      try {
        openUpload([
          { file: new File(['blocked'], 'Stuck.zip'), rel: 'Cancel Folder/Stuck.zip' },
          { file: new File(['remaining'], 'Remaining.zip'), rel: 'Cancel Folder/Remaining.zip' },
          new File(['following'], 'Following.zip')
        ], '0/未整理');
        upload.groups[0].open = true;
        const run = startUpload();
        await __t.until(() => blocked && upload.files[0].id, 5000, '卡住的上传请求');
        const button = document.querySelector('[data-upload-cancel-file="0"]');
        const singleButton = !!button;
        const started = performance.now(); button.click();
        await __t.until(() => upload.files[1].status === 'done', 4000, '下一文件继续');
        const elapsed = performance.now() - started;
        await run;
        await __t.until(() => !upload.files[0].cancelPending, 4000, '当前文件取消确认');
        const states = upload.files.map(f => f.status), canceled = document.querySelector('[data-file-state="0"]')?.textContent;
        const signal = upload.files[0].controller.signal.aborted;
        closeUpload(); return { states, singleButton, canceled, aborted, signal, elapsed, running: upload.running };
      } finally { XMLHttpRequest.prototype.open = realOpen; XMLHttpRequest.prototype.send = realSend; XMLHttpRequest.prototype.abort = realAbort; }
    `, 20000);
    expect(result.singleButton && result.signal && result.aborted > 0 && result.states.join(',') === 'cancel,done,done' && result.canceled === '已取消' && !result.running && result.elapsed < 4000, JSON.stringify(result));
    expect(!existsSync(join(libRoot, '未整理/Cancel Folder/Stuck.zip')), '取消文件不应成为已上传素材');
    expect(readFileSync(join(libRoot, '未整理/Cancel Folder/Remaining.zip'), 'utf8') === 'remaining' && readFileSync(join(libRoot, '未整理/Following.zip'), 'utf8') === 'following', '剩余队列应正常保存');
  });
  await test('上传：开始请求没有响应时可取消当前素材，后续队列继续', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realFetch = window.fetch; let pendingSignal = null;
      window.fetch = (url, init) => {
        if (String(url) === 'api/upload/start' && JSON.parse(init.body).name === 'StartStuck.zip') {
          pendingSignal = init.signal;
          return new Promise((_, reject) => init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')), { once: true }));
        }
        return realFetch(url, init);
      };
      try {
        openUpload([new File(['first'], 'StartStuck.zip'), new File(['next'], 'AfterStartCancel.zip')], '0/未整理');
        const run = startUpload();
        await __t.until(() => pendingSignal, 4000, '开始请求');
        document.querySelector('[data-upload-cancel-group="0"]').click();
        await run;
        const result = { aborted: pendingSignal.aborted, states: upload.files.map(f => f.status), running: upload.running };
        closeUpload(); return result;
      } finally { window.fetch = realFetch; }
    `, 15000);
    expect(result.aborted && result.states.join(',') === 'cancel,done' && !result.running, JSON.stringify(result));
  });
  await test('上传：重试等待中取消一个素材，只取消该组并立即继续后续素材', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realOpen = XMLHttpRequest.prototype.open, realSend = XMLHttpRequest.prototype.send;
      let failures = 0;
      XMLHttpRequest.prototype.open = function(method, url, ...args) { this.__fixtureURL = String(url); return realOpen.call(this, method, url, ...args); };
      XMLHttpRequest.prototype.send = function(body) {
        if (this.__fixtureURL?.startsWith('api/upload/chunk') && upload.files.find(f => f.status === 'run')?.file.name === 'Backoff.zip') { failures++; setTimeout(() => this.onerror?.(new Event('error')), 0); return; }
        return realSend.call(this, body);
      };
      try {
        openUpload([
          { file: new File(['broken'], 'Backoff.zip'), rel: 'Cancel Group/Backoff.zip' },
          { file: new File(['skip'], 'Skipped.zip'), rel: 'Cancel Group/Skipped.zip' },
          new File(['continue'], 'AfterGroupCancel.zip')
        ], '0/未整理');
        const run = startUpload();
        await __t.until(() => failures === 1, 4000, '第一次网络失败'); await __t.wait(30);
        const started = performance.now(); document.querySelector('[data-upload-cancel-group="0"]').click();
        await __t.until(() => ['run', 'done'].includes(upload.files[2]?.status), 4000, '后续素材开始上传');
        const elapsed = performance.now() - started;
        await run;
        const result = { states: upload.files.map(f => f.status), failures, elapsed };
        closeUpload(); return result;
      } finally { XMLHttpRequest.prototype.open = realOpen; XMLHttpRequest.prototype.send = realSend; }
    `, 15000);
    expect(result.states.join(',') === 'cancel,cancel,done' && result.failures === 1 && result.elapsed < 1000, JSON.stringify(result));
  });
  await test('上传：已提交但完成回复卡住时，取消不会删掉成品或误报为失败', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realFetch = window.fetch; let committed = false;
      window.fetch = async (url, init) => {
        if (String(url) === 'api/upload/finish' && JSON.parse(init.body).id === upload.files[0]?.id) {
          const response = await realFetch(url, init); await response.clone().json(); committed = true;
          return new Promise((_, reject) => {
            if (init.signal.aborted) reject(new DOMException('aborted', 'AbortError'));
            else init.signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')), { once: true });
          });
        }
        return realFetch(url, init);
      };
      try {
        openUpload([new File(['committed'], 'CommittedCancel.zip'), new File(['after'], 'AfterFinishCancel.zip')], '0/未整理');
        const run = startUpload(); await __t.until(() => committed, 5000, '服务端已完成');
        document.querySelector('[data-upload-cancel-group="0"]').click(); await run;
        await __t.until(() => !upload.files[0].cancelPending, 5000, '完成回执');
        const result = { states: upload.files.map(f => f.status), late: upload.files[0].cancelTooLate, label: fileStateLabel(upload.files[0]) };
        closeUpload(); return result;
      } finally { window.fetch = realFetch; }
    `, 20000);
    expect(result.states.join(',') === 'done,done' && result.late && result.label.includes('取消前已上传'), JSON.stringify(result));
    expect(readFileSync(join(libRoot, '未整理/CommittedCancel.zip'), 'utf8') === 'committed' && !existsSync(join(libRoot, '未整理/CommittedCancel (2).zip')), '成品必须保留且不能重复提交');
  });
  await test('上传：末块和保存回执都丢失时核对服务器进度，只提交一次并继续下一项', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const oldSend = XMLHttpRequest.prototype.send, oldFetch = window.fetch, oldAck = upload.ackTimeout;
      let chunks = 0, finishes = 0, queries = 0, saving = false, awaiting = false;
      const first = () => upload.files[0]?.status === 'run';
      XMLHttpRequest.prototype.send = function(body) {
        if (first()) {
          chunks++;
          this.onload = () => { awaiting = groupStateLabel(upload.groups[0]) === '等待服务器确认接收' && groupProgress(upload.groups[0]).pct < 100; };
        }
        return oldSend.call(this, body);
      };
      window.fetch = async (u, options) => {
        if (first() && String(u) === 'api/upload/status') queries++;
        const res = await oldFetch(u, options);
        if (first() && String(u) === 'api/upload/finish') {
          finishes++; await res.clone().json(); saving = groupStateLabel(upload.groups[0]) === '正在保存到素材库';
          return new Promise(() => {}); // 服务器已落盘，客户端收不到回执
        }
        return res;
      };
      upload.ackTimeout = 700;
      try {
        openUpload([new File(['original'], 'LostReceipt.zip'), new File(['next'], 'AfterLostReceipt.zip')], '0/未整理');
        await startUpload();
        const states = upload.files.map(f => f.status);
        closeUpload();
        return { states, chunks, finishes, queries, awaiting, saving };
      } finally { XMLHttpRequest.prototype.send = oldSend; window.fetch = oldFetch; upload.ackTimeout = oldAck; }
    `, 20000);
    expect(result.states.join() === 'done,done' && result.chunks === 1 && result.finishes === 1 && result.queries === 2 && result.awaiting && result.saving, JSON.stringify(result));
    expect(readFileSync(join(libRoot, '未整理/LostReceipt.zip'), 'utf8') === 'original' && !existsSync(join(libRoot, '未整理/LostReceipt (2).zip')), '原件必须完整且只有一份');
  });
  await test('上传：全部取消会中断当前请求和等待项，并解除离开页面提示', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realSend = XMLHttpRequest.prototype.send; let blocked = false;
      XMLHttpRequest.prototype.send = function(body) { blocked = true; };
      try {
        openUpload([new File(['stop'], 'AllStop.zip'), new File(['waiting'], 'AllWait.zip')], '0/未整理');
        const run = startUpload(); await __t.until(() => blocked, 4000, '当前块');
        $('uploadCancel').click(); await run;
        const leave = new Event('beforeunload', { cancelable: true }); window.dispatchEvent(leave);
        const result = { states: upload.files.map(f => f.status), aborted: upload.files[0].controller.signal.aborted, running: upload.running, leaveBlocked: leave.defaultPrevented };
        closeUpload(); return result;
      } finally { XMLHttpRequest.prototype.send = realSend; }
    `, 10000);
    expect(result.states.join(',') === 'cancel,cancel' && result.aborted && !result.running && !result.leaveBlocked, JSON.stringify(result));
  });
  await test('上传：长时间无进展自动重试，达到次数后保留失败项并继续下一个', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realSend = XMLHttpRequest.prototype.send, timeout = upload.stallTimeout; let attempts = 0;
      XMLHttpRequest.prototype.send = function(body) {
        if (upload.files.find(f => f.status === 'run')?.file.name === 'AutoTimeout.zip') { attempts++; return; }
        return realSend.call(this, body);
      };
      upload.stallTimeout = 30;
      try {
        openUpload([new File(['timeout'], 'AutoTimeout.zip'), new File(['next'], 'AfterTimeout.zip')], '0/未整理');
        await startUpload();
        const result = { states: upload.files.map(f => f.status), attempts, error: upload.files[0].error };
        cancelUploadFile(upload.files[0]); closeUpload(); return result;
      } finally { XMLHttpRequest.prototype.send = realSend; upload.stallTimeout = timeout; }
    `, 30000);
    expect(result.states.join(',') === 'error,done' && result.attempts === 6 && result.error.includes('没有进展'), JSON.stringify(result));
  });
  await test('账号最近在线：应用重启后只有 lastSeen 时也显示相对时间', async () => {
    const result = await page.eval(`
      const now = Date.now() / 1000;
      return [{ lastSeen: now - 5 * 3600 }, { active: now - 600, lastSeen: now - 86400 }, { lastSeen: now - 1.4 * 86400 }, { lastSeen: now - 3 * 86400 }, { lastSeen: now - 40 * 86400 }, {}].map(onlineText);
    `);
    expect(result[0] === '离线 · 最近 5 小时前' && result[1] === '离线 · 最近 10 分钟前' && result[2] === '离线 · 最近 1 天前' && result[3] === '离线 · 最近 3 天前' && !result[4].includes('天前') && result[5] === '从未登录', JSON.stringify(result));
  });
  await test('上传：空间不够不重试，直接显示失败并继续下一个', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realFetch = window.fetch; let starts = 0;
      window.fetch = (url, init) => {
        if (String(url) === 'api/upload/start' && init.body.includes('NoSpace.zip')) { starts++; return Promise.resolve(new Response(JSON.stringify({ error: '存储空间不够' }), { status: 507 })); }
        return realFetch(url, init);
      };
      try {
        openUpload([new File(['full'], 'NoSpace.zip'), new File(['next'], 'AfterFull.zip')], '0/未整理');
        const begun = Date.now();
        await startUpload();
        const state = { states: upload.files.map(f => f.status), starts, ms: Date.now() - begun, error: upload.files[0].error };
        cancelUploadFile(upload.files[0]); closeUpload(); return state;
      } finally { window.fetch = realFetch; }
    `, 15000);
    expect(result.states.join(',') === 'error,done' && result.starts === 1 && result.ms < 900 && result.error.includes('空间'), JSON.stringify(result));
  });
  await test('上传：取消确认接口卡住也不阻塞队列，提示待确认并可单独重试取消', async () => {
    const result = await page.eval(`
      upload.files = []; upload.groups = [];
      const realSend = XMLHttpRequest.prototype.send, realFetch = window.fetch, timeout = upload.cancelTimeout;
      let blocked = false;
      XMLHttpRequest.prototype.send = function(body) {
        if (upload.files.find(f => f.status === 'run')?.file.name === 'CancelAckStuck.zip') { blocked = true; return; }
        return realSend.call(this, body);
      };
      window.fetch = (url, init) => String(url) === 'api/upload/cancel' ? new Promise(() => {}) : realFetch(url, init);
      upload.cancelTimeout = 250;
      try {
        openUpload([new File(['cancel'], 'CancelAckStuck.zip'), new File(['after'], 'AfterCancelAck.zip')], '0/未整理');
        const run = startUpload(); await __t.until(() => blocked, 4000, '当前上传');
        document.querySelector('[data-upload-cancel-group="0"]').click(); await run;
        const continued = upload.files[1].status === 'done';
        await __t.until(() => upload.files[0].cancelError, 2000, '取消待确认提示');
        const button = document.querySelector('[data-upload-cancel-group="0"]'); const retry = button?.textContent === '重试取消';
        window.fetch = realFetch; button.click(); await __t.until(() => !upload.files[0].cancelPending, 2000, '取消重试');
        const result = { continued, retry, states: upload.files.map(f => f.status), error: upload.files[0].cancelError }; closeUpload(); return result;
      } finally { XMLHttpRequest.prototype.send = realSend; window.fetch = realFetch; upload.cancelTimeout = timeout; }
    `, 15000);
    expect(result.continued && result.retry && result.states.join(',') === 'cancel,done' && !result.error, JSON.stringify(result));
  });
  await test('成员：看不到删除和管理员设置，调删除接口也被拒绝；收藏和管理员分开', async () => {
    await logout();
    await login(MEMBER);
    await load(page, '', true);
    const r = await page.eval(`
      $('settingsBtn').click(); await __t.until(() => !$('settings').hidden, 3000, '设置');
      $('settingsGroup-people').click();
      const tab = (t) => { const b = document.querySelector('#settings [data-tab="' + t + '"]'); return b && b.offsetParent !== null; };
      const out = { role: me.role, booth: tab('booth'), trash: tab('trash'), account: tab('account'), deleteOn: deleteOn(),
        del: (await fetch('api/delete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"ids":[]}' })).status,
        settings: (await fetch('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' })).status,
        favs: (await fetch('api/items?kind=fav').then((r) => r.json())).total,
        uploadBtn: !!$('uploadBtn').offsetParent, upload: (await fetch('api/upload/start', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"target":"0","name":"x.zip","size":1}' })).status };
      showSettingsTab('about'); await __t.wait(200);
      const about = document.querySelector('.set-page[data-page="about"]').innerText;
      const settings = await fetch('api/settings').then((r) => r.json());
      out.about = { paths: /授权目录|应用数据目录/.test(about), can: about.includes('我能做什么'), dataDir: 'dataDir' in settings || 'roots' in settings };
      closeSettings();
      return out;`);
    expect(r.role === 'member', '应是成员：' + r.role);
    expect(!r.booth && !r.trash && r.account, '成员不应看到管理员设置页：' + JSON.stringify(r));
    expect(!r.deleteOn, '成员不应有删除');
    expect(r.del === 403 && r.settings === 403, '成员调删除 / 改设置应被拒绝：' + JSON.stringify(r));
    expect(r.favs === 0, '收藏应每人一份，成员不应看到管理员的收藏');
    expect(!r.uploadBtn && r.upload === 403, '成员默认没有上传权限：' + JSON.stringify({ btn: r.uploadBtn, api: r.upload }));
    expect(!r.about.paths && r.about.can && !r.about.dataDir, '成员的「关于」页不应显示 NAS 路径，应列出能做什么：' + JSON.stringify(r.about));
    await logout();
    await login(ADMIN);
  });
  await test('管理员关掉成员的「整理」和「下载原文件」：成员看不到移动 / 下载，拖不动，接口也被拒绝', async () => {
    await load(page, '', true);
    await page.eval(`
      $('settingsBtn').click(); await __t.until(() => !$('settings').hidden, 3000, '设置');
      showSettingsTab('account');
      await __t.until(() => document.querySelector('[data-perm="organize"][data-name=${JSON.stringify(MEMBER.name)}]'), 3000, '权限勾选框');
      for (const p of ['organize', 'download']) {
        const box = document.querySelector('[data-perm="' + p + '"][data-name=${JSON.stringify(MEMBER.name)}]');
        box.checked = false; box.dispatchEvent(new Event('change', { bubbles: true }));
        await __t.wait(400);
      }
      closeSettings(); return true;`);
    await logout();
    await login(MEMBER);
    await load(page, '', true);
    const r = await page.eval(`
      const item = state.items.find((i) => i.files && i.files.length);
      await openDetail(item); await __t.wait(500);
      const shown = (sel) => { const e = document.querySelector(sel); return !!(e && e.offsetParent !== null); };
      const out = { organize: me.perms.organize, move: shown('#detailActions [data-move-one]'), download: shown('#detailFiles .file a'), fix: !$('fixBlock').hidden,
        moveApi: (await fetch('api/move', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{"ids":[],"target":"0"}' })).status,
        raw: (await fetch(rawURL(item, item.files[0].n))).status };
      closeDetail(); await __t.wait(300);
      out.draggable = document.querySelector('.card[draggable]') !== null;
      const ev = new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer: new DataTransfer() });
      document.querySelector('.card[data-index]').dispatchEvent(ev);
      out.dragBlocked = ev.defaultPrevented && !drag.ids;
      return out;`);
    expect(r.organize === false && !r.move && !r.download, '成员不应看到移动 / 下载：' + JSON.stringify(r));
    expect(!r.fix, '「识别不对？」只给管理员看：' + JSON.stringify(r));
    expect(r.moveApi === 403 && r.raw === 403, '接口应拒绝：' + JSON.stringify(r));
    expect(r.dragBlocked, '没有「整理」权限不应能拖动：' + JSON.stringify(r));
    await logout();
    await login(ADMIN);
  });

  console.log('能触摸的电脑（1280×800，触屏笔记本：主要用鼠标，也报告支持触摸）');
  await page.device({ width: 1280, height: 800, touch: true, trackpad: true });
  await load(page, '', true);
  await test('鼠标拖放照样能用', () => mouseDragToTree('Touch Laptop Test', '兽娘、玩偶'));

  console.log('手机（402×874，触屏）');
  page.errors.length = 0;
  await page.device({ width: 402, height: 874, mobile: true, touch: true, dark: true });
  await load(page, '', true);

  await test('顶栏两行放得下，没有横向溢出；卡片不用浏览器自带拖放', async () => {
    const r = await page.eval(`
      const tools = [...document.querySelectorAll('.topbar button, .topbar select, .topbar .search')].filter((e) => e.offsetParent);
      return { h: document.querySelector('.topbar').offsetHeight, sw: document.documentElement.scrollWidth, w: innerWidth,
        out: tools.filter((e) => e.getBoundingClientRect().right > innerWidth + 1).map((e) => e.id || e.className),
        filter: !!$('filterSelect').offsetParent, seg: !!$('kindGroup').offsetParent, touch: TOUCH,
        drag: document.querySelector('.card').getAttribute('draggable'),
        tap: getComputedStyle(document.documentElement).webkitTapHighlightColor };`);
    const nativePicker = await page.eval(`
      const s = getComputedStyle($('filterSelect'));
      return s.appearance === 'none' && s.backgroundImage !== 'none' && s.backgroundPositionX.includes(s.paddingLeft);
    `);
    expect(nativePicker, '触屏下拉保留系统菜单，箭头和文字边距一致');
    expect(r.touch, '页面没认成触屏');
    expect(r.h <= 110, '顶栏太高：' + r.h);
    expect(r.sw <= r.w, '页面横向溢出：' + r.sw);
    expect(r.out.length === 0, '顶栏有控件超出屏幕：' + r.out);
    expect(r.filter && !r.seg, '手机上应显示合并的「筛选」下拉');
    expect(r.drag === null, '触屏上卡片不应设 draggable');
    expect(r.tap === 'rgba(0, 0, 0, 0)', '点按高亮应透明：' + r.tap);
  });

  await test('往下滚动收起顶栏，往上滚动出现', async () => {
    const r = await page.eval(`
      const m = document.querySelector('.main');
      m.scrollTop = 0; await __t.wait(100);
      m.scrollTop = 400; await __t.wait(150); m.scrollTop = 800; await __t.wait(250);
      const down = $('app').classList.contains('tucked');
      m.scrollTop = 600; await __t.wait(250);
      const up = $('app').classList.contains('tucked');
      m.scrollTop = 0; await __t.wait(250);
      return { down, up };`);
    expect(r.down && !r.up, '顶栏收起 / 出现不对：' + JSON.stringify(r));
  });

  await test('短按打开详情；长按不拖弹出菜单；滑动不会浮起', async () => {
    const r = await page.eval(`
      const card = document.querySelector('.card[data-index]');
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(80); __t.touch('touchend', card, x, y);
      card.click();
      await __t.until(() => !$('detail').hidden, 5000, '详情');
      closeDetail(); await __t.until(() => $('detail').hidden, 3000, '关闭详情'); await __t.wait(300);
      __t.touch('touchstart', card, x, y); await __t.wait(600); __t.touch('touchend', card, x, y); await __t.wait(200);
      const menu = !$('ctxMenu').hidden; hideMenu();
      __t.touch('touchstart', card, x, y); __t.touch('touchmove', card, x, y - 40); await __t.wait(600);
      const lifted = !!drag.ids; __t.touch('touchend', card, x, y - 40);
      return { menu, lifted };`);
    expect(r.menu, '长按不拖应弹出菜单');
    expect(!r.lifted, '滑动时不应浮起卡片');
  });

  await test('手机上长按不拖动，直接弹出菜单', async () => {
    const r = await page.eval(`
      await __t.idle(); await __t.wait(800);
      await go(${JSON.stringify('0/' + FULL)});
      const card = __t.card('Drag Chip Test');
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(600);
      const menu = !$('ctxMenu').hidden;
      __t.touch('touchmove', card, x + 80, y + 80); await __t.wait(100);
      const r = { menu, ids: !!drag.ids, ghost: !$('dragGhost').hidden, bar: !$('dragEdge').hidden };
      __t.touch('touchend', card, x + 80, y + 80); await __t.wait(200);
      r.detail = !$('detail').hidden; hideMenu();
      return r;`);
    expect(r.menu, '长按应弹出菜单');
    expect(!r.ids && !r.ghost && !r.bar, '手机上不应浮起拖动：' + JSON.stringify(r));
    expect(!r.detail, '松手不应打开详情');
  });

  await test('筛选下拉切换类型', async () => {
    const r = await page.eval(`
      await __t.idle();
      await go('');
      const f = $('filterSelect'); f.value = 'image'; f.dispatchEvent(new Event('change'));
      await __t.until(() => !state.loading && state.kind === 'image', 5000, '仅图片');
      const kinds = [...new Set(state.items.map((i) => i.kind))];
      f.value = ''; f.dispatchEvent(new Event('change'));
      return { kinds, active: f.classList.contains('active') };`);
    expect(r.kinds.length > 0 && r.kinds.every((k) => k === 'image' || k === 'pack'), '「仅图片」里混进了别的：' + r.kinds.join(','));
  });

  await test('手机上没有脚本错误', async () => {
    expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | '));
  });

  await test('手机商店浏览器：工具栏与原站画面无横向溢出',async()=>{
    const r=await page.eval(`await openLegacyStoreBrowser();await shopView.queue;
      const ok=$('storeBrowserDialog').scrollWidth<=innerWidth+1 && $('storeBrowserDialog').querySelector('.store-panel').scrollWidth<=innerWidth+1;
      return ok;`);
    expect(r,'浏览器面板横向溢出');
    writeFileSync(join(here,'../../build/store-browser-mobile.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    await page.eval('closeStoreBrowser();');
  });

  await test('手机飞牛 Chrome 完整界面：宽度不溢出，保留新窗口入口',async()=>{
    const r=await page.eval(`
      await openLegacyStoreBrowser();await shopView.queue;
      renderShopFrame({mode:'fnos',viewURL:${JSON.stringify(mockWorkerURL+'/local-chrome-fixture')},url:'https://booth.pm/ja',notice:'Local test'});
      const frame=$('shopFnosFrame').getBoundingClientRect();const ok=frame.width<=innerWidth&&frame.width>innerWidth-40&&!$('shopFnosView').hidden&&$('shopFnosExternal').target==='_blank';
      closeStoreBrowser();return ok;
    `);expect(r,'飞牛 Chrome 画面应适配手机');
  });

  await test('手机原生商店：双列卡片、详情和长名称无横向溢出，关闭取消读取',async()=>{
    const r=await page.eval(`
      const old=window.fetch;const data=await api('api/items?q=Loose%20Item%2002');const item=data.items.find(i=>i.title==='Loose Item 02');
      const pic=new URL(thumbURL(item,item.cover,480),location.href).href;
      window.fetch=async(input,options)=>String(input).startsWith('api/store-catalog?')?new Response(JSON.stringify({status:'ok',cards:[{name:'很长的商品名称 Hair_for_Kikyo_Maya_Shinano_with_many_versions',url:'https://booth.pm/ja/items/1234567',thumb:pic,images:[pic],desc:'商品介绍',library:{status:'name_match',matches:[]}}]})):old(input,options);
      try{await openStoreBrowser();
        const collapsed=$('catalogFilters').getBoundingClientRect().height===0;
        $('catalogFilterToggle').click();const expanded=$('catalogFilterToggle').getAttribute('aria-expanded')==='true'&&$('catalogFilters').getBoundingClientRect().height>0&&$('storeCatalogDialog').scrollWidth<=innerWidth+1;
        $('catalogFilterToggle').click();if(!collapsed||!expanded)throw new Error('手机筛选展开/收起或宽度异常');
        await selectCatalogCard(0);return $('storeCatalogDialog').scrollWidth<=innerWidth+1&&$('catalogResults').scrollWidth<=innerWidth+1&&$('catalogDetail').scrollWidth<innerWidth+1&&!$('shopFnosFrame').hasAttribute('src');}finally{window.fetch=old;}
    `);expect(r,'原生商店手机布局溢出或仍连接远程画面');
    await page.eval('await __t.wait(350);return true;');
    writeFileSync(join(here,'../../build/store-catalog-mobile.png'),Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
    const closed=await page.eval('closeCatalog();return catalog.controller.signal.aborted&&$("storeCatalogDialog").hidden;');expect(closed,'关闭应取消请求');
  });

  await test('手机来源核对：封面并排、无横向溢出、可关闭', async () => {
    const r = await page.eval(`
      const data = await api('api/items?q=Loose%20Item%2001');
      await openSources(data.items.find(i => i.title === 'Loose Item 01'));
      const panel = document.querySelector('.source-panel').getBoundingClientRect();
      const pics = [...document.querySelectorAll('.source-compare figure')].map(e => e.getBoundingClientRect());
      const overflow = $('sourceEditor').scrollWidth > $('sourceEditor').clientWidth + 2;
      const result = { width: panel.width, screen: innerWidth, aligned: Math.abs(pics[0].top - pics[1].top) < 2, overflow };
      closeSources(); return result;
    `);
    expect(r.width <= r.screen + 2 && r.aligned && !r.overflow, JSON.stringify(r));
  });

  console.log('平板竖屏（834×1194，触屏；分类菜单收起，靠左边投放条拉出）');
  await page.device({ width: 834, height: 1194, mobile: true, touch: true });
  await load(page, '', true);
  await test('顶栏不超过两行，没有横向溢出', async () => {
    const r = await page.eval(`return { h: document.querySelector('.topbar').offsetHeight, sw: document.documentElement.scrollWidth, w: innerWidth }`);
    expect(r.h <= 110, '顶栏太高：' + r.h);
    expect(r.sw <= r.w, '页面横向溢出：' + r.sw);
    expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | '));
  });

  // iPad 横屏：左侧分类一直显示着，长按卡片直接拖到左侧分类上
  await test('长按浮起时卡片不跳（上面的子分类标签展开有补偿）', async () => {
    const r = await page.eval(`
      await go(${JSON.stringify('0/' + FULL)});
      const m = document.querySelector('.main'); m.scrollTop = 120; await __t.wait(200);
      await __t.until(() => !document.querySelector('.card.enter'), 3000, '卡片浮现播完'); // 浮现动画还在动时量位置会不准
      const card = __t.card('Drag Chip Test');
      const before = card.getBoundingClientRect().top;
      const tuckedBefore = $('app').classList.contains('tucked');
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(600);
      const lifted = card.getBoundingClientRect().top;
      const tucked = $('app').classList.contains('tucked') !== tuckedBefore;
      __t.touch('touchend', card, x, y); await __t.wait(200); hideMenu();
      return { before, lifted, after: card.getBoundingClientRect().top, collapsed: $('subdirs').classList.contains('collapsed'), tucked };`);
    expect(r.collapsed, '测试前提：子分类标签应是折叠的');
    expect(Math.abs(r.lifted - r.before) < 2 && Math.abs(r.after - r.before) < 2, '卡片跳了：' + JSON.stringify(r));
    expect(!r.tucked, '浮起时顶栏不应跟着收起或出现');
  });

  await test('长按拖到子分类标签上移动', async () => {
    const r = await page.eval(`
      await __t.idle(); await __t.wait(800); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(300);
      const m = document.querySelector('.main'); m.scrollTop = 0; await __t.wait(200);
      const card = __t.card('Drag Chip Test');
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(600);
      const chip = document.querySelector('#subdirs [data-dir$="/泳装"]');
      const [cx, cy] = __t.center(chip);
      for (let i = 1; i <= 5; i++) { __t.touch('touchmove', card, x + (cx - x) * i / 5, y + (cy - y) * i / 5); await __t.wait(60); }
      const over = drag.over && drag.over.dataset.dir;
      __t.touch('touchend', card, cx, cy);
      return { over };`);
    expect(r.over && r.over.endsWith('/泳装'), '没有停在「泳装」标签上：' + r.over);
    expect(await fileAppears(join(libRoot, FULL, '泳装', 'Drag Chip Test.zip')), '文件没有移进泳装');
  });

  await test('拖到左边投放条拉出分类菜单，放进子分类', async () => {
    // 上一项刚移动过文件：等重新扫描和列表自动刷新都结束，再拿卡片（否则拿到的是刷新前、已被换掉的卡片）
    await page.eval(`await __t.idle(); await __t.wait(1500); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(500); return true`);
    const r = await page.eval(`
      const card = __t.card('Drag Edge Test');
      if (!card || !card.isConnected) throw new Error('找不到卡片 Drag Edge Test');
      card.scrollIntoView({ block: 'center' }); await __t.wait(300);
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(600);
      const bar = !$('dragEdge').hidden;
      const br = $('dragEdge').getBoundingClientRect(); const by = br.y + br.height / 2;
      __t.touch('touchmove', card, 200, by); await __t.wait(60);
      __t.touch('touchmove', card, 30, by); await __t.wait(100);
      const active = $('dragEdge').classList.contains('active');
      try { await __t.until(() => $('sidebar').getBoundingClientRect().x > -2, 3000, '分类菜单滑出'); } catch (e) {
        const br = $('dragEdge').getBoundingClientRect();
        throw new Error(e.message + ' ' + JSON.stringify({ at: document.elementFromPoint(40, 450)?.className, bar, active, open: $('sidebar').classList.contains('open'), ids: !!drag.ids, over: drag.over?.dataset.dir, br: [br.x, br.y, br.width, br.height].map(Math.round), y, scroll: document.querySelector('.main').scrollTop }));
      }
      const node = document.querySelector('#tree [data-dir$="/地雷系"]');
      const [nx, ny] = __t.center(node);
      __t.touch('touchmove', card, nx, ny); await __t.wait(100);
      const over = drag.over && drag.over.dataset.dir;
      __t.touch('touchend', card, nx, ny);
      await __t.wait(300);
      return { bar, active, over, sidebarClosed: !$('sidebar').classList.contains('open') };`);
    expect(r.bar && r.active, '投放条没有出现或没有高亮：' + JSON.stringify(r));
    expect(r.over && r.over.endsWith('/地雷系'), '没有停在「地雷系」上：' + r.over);
    expect(r.sidebarClosed, '放下后分类菜单应收回');
    expect(await fileAppears(join(libRoot, FULL, '地雷系', 'Drag Edge Test.zip')), '文件没有移进地雷系');
  });

  const dragToTree = async (title, folder) => {
    await page.eval(`await __t.idle(); await __t.wait(1500); await go(${JSON.stringify('0/' + FULL)}); await __t.wait(500); return true`);
    const r = await page.eval(`
      await __t.until(() => !document.querySelector('.card.enter'), 3000, '卡片浮现播完'); // 动画中量位置会偏
      const card = __t.card(${JSON.stringify(title)});
      if (!card) throw new Error('找不到卡片');
      // 左侧分类栏比屏幕高时（矮屏平板），目标分类要先滚到看得见的地方，用户也是这样操作
      const target = document.querySelector('#tree [data-dir$=${JSON.stringify('/' + folder)}]');
      if (target) target.scrollIntoView({ block: 'center' });
      card.scrollIntoView({ block: 'center' }); await __t.wait(300);
      const [x, y] = __t.center(card);
      __t.touch('touchstart', card, x, y); await __t.wait(600);
      const lifted = !!drag.ids;
      const node = document.querySelector('#tree [data-dir$=${JSON.stringify('/' + folder)}]');
      if (!node) throw new Error('左侧分类里找不到 ${folder}');
      const [nx, ny] = __t.center(node);
      for (let i = 1; i <= 6; i++) { __t.touch('touchmove', card, x + (nx - x) * i / 6, y + (ny - y) * i / 6); await __t.wait(60); }
      const over = drag.over && drag.over.dataset.dir;
      __t.touch('touchend', card, nx, ny); await __t.wait(300);
      const draggableBack = card.getAttribute('draggable') === (TOUCH ? null : 'true');
      return { lifted, over, touchClass: document.body.classList.contains('touch'), draggableBack };`);
    expect(r.draggableBack, '松手后卡片的鼠标拖放应恢复原样');
    expect(r.lifted, '长按没有浮起卡片：' + JSON.stringify(r));
    expect(r.over && r.over.endsWith('/' + folder), '没有停在左侧「' + folder + '」上：' + JSON.stringify(r));
    expect(await fileAppears(join(libRoot, FULL, folder, title + '.zip')), '文件没有移进' + folder);
  };

  console.log('平板横屏（1194×834，触屏）');
  await page.device({ width: 1194, height: 834, mobile: true, touch: true });
  await load(page, '', true);
  await test('长按拖到左侧分类上移动', () => dragToTree('iPad Drag Test', '冬装、毛衣'));

  console.log('平板横屏接触控板 / 键盘（能触摸，但报告为精确指针）');
  await page.device({ width: 1194, height: 834, mobile: true, touch: true, trackpad: true });
  await load(page, '', true);
  await test('触摸长按照样能拖到左侧分类', () => dragToTree('iPad Trackpad Test', '夏装'));
  await test('平板上没有脚本错误', async () => { expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | ')); });

  await test('BOOTH 号文件夹自动成为单个素材：按文件夹号搜索只有一张卡，详情保留多个版本文件', async () => {
    await login(ADMIN);
    await page.device({ width: 1440, height: 1000, mobile: false, touch: false });
    await load(page, '', true);
    await page.eval(`await fetch('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' }, body: JSON.stringify({ boothEnabled: false }) }); return true`);
    const single = join(libRoot, '8568028 光る蝶のタトゥー');
    const multi = join(libRoot, '9048449 黒装のエクソシスト');
    mkdirSync(single); mkdirSync(multi);
    writeFileSync(join(single, 'KAGE_GUIDE_.pdf'), 'guide fixture');
    writeFileSync(join(single, 'MAT_KAGE.unitypackage'), 'package fixture');
    writeFileSync(join(multi, 'Kokusou_For_Airi_v1.01.zip'), makeZip(['Airi/outfit.prefab']));
    writeFileSync(join(multi, 'Kokusou_For_Airi_v1.01(1).zip'), makeZip(['Airi/outfit.prefab']));
    const result = await page.eval(`
      await fetch('api/rescan', { method: 'POST', headers: { 'X-VRC-Request': '1' } });
      await __t.idle(60000);
      Object.assign(state, { dir: '', q: '9048449', kind: '', avatar: '', tag: '', shop: '' });
      await reload(); await __t.idle();
      const item = state.items[0];
      const grouped = { total: state.total, cards: document.querySelectorAll('.card[data-index]').length, title: item?.title, booth: item?.booth, files: item?.files.length };
      await openDetail(item); await __t.until(() => document.querySelectorAll('#detailFiles .file').length === 2, 5000, '同一素材的两个文件');
      const detail = $('detailFiles').textContent;
      closeDetail();
      state.q = '8568028'; await reload(); await __t.idle();
      return { grouped, detail, single: { total: state.total, booth: state.items[0]?.booth, files: state.items[0]?.files.length } };`);
    expect(result.grouped.total === 1 && result.grouped.cards === 1 && result.grouped.booth === '9048449' && result.grouped.files === 2, JSON.stringify(result));
    expect(result.detail.includes('Kokusou_For_Airi_v1.01.zip') && result.detail.includes('Kokusou_For_Airi_v1.01(1).zip'), JSON.stringify(result));
    expect(result.single.total === 1 && result.single.booth === '8568028' && result.single.files === 1, JSON.stringify(result));
  });

  await test('重复整理：跨页选择、文件差异、跳过与保留标记、批量回收和恢复', async () => {
    const payload = makeZip(Array.from({length:800}, (_,i) => 'content/file-' + i + '.bin'));
    for (const [copy, color] of [['副本A',80],['副本B',150],['副本C',220]]) {
      const dir = join(libRoot, '重复整理测试', copy);
      mkdirSync(dir, {recursive:true});
      for (let i=0;i<22;i++) {
        writeFileSync(join(dir, 'Review ' + i + '.zip'), payload);
        writeFileSync(join(dir, 'Review ' + i + '.png'), makePng(color,80+i*7,170));
      }
      if (copy==='副本A') writeFileSync(join(dir, 'Review 0-下载说明.txt'), 'https://booth.pm/ja/items/9062661');
    }
    await page.device({width:1440,height:1000});
    await load(page);
    const chosen = await page.eval(`
      await api('api/settings',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({allowDelete:true,boothEnabled:false})});
      await api('api/rescan',{method:'POST'});await __t.idle();
      Object.assign(state,{dir:'',q:'',avatar:'',tag:'',shop:'',cat:'',ctags:[]});
      $('checkSelect').value='dup';$('checkSelect').dispatchEvent(new Event('change',{bubbles:true}));
      await __t.until(() => !state.loading && !$('dupReviewBtn').hidden);
      $('dupReviewBtn').click();
      await __t.until(() => !dupReview.loading && dupReview.groups.length>=8);
      $('dupReviewSearch').value='Review';$('dupReviewSearch').dispatchEvent(new Event('input'));await __t.until(()=>!dupReview.searchTimer);
      const queue=$('dupReviewQueue');
      if(queue.querySelectorAll('[data-review-pick]').length!==20 || $('dupReviewGroups').querySelectorAll('[data-review-group]').length!==1)throw Error('默认应显示 20 组摘要，右侧只渲染一组');
      for(const size of [50,100,20]) {
        $('dupReviewPageSize').value=String(size);$('dupReviewPageSize').dispatchEvent(new Event('change'));
        if(queue.querySelectorAll('[data-review-pick]').length!==Math.min(size,22))throw Error('每页组数没有生效');
      }
      const first = $('dupReviewGroups').querySelector('[data-review-group]');
      first.querySelector('[data-review-retain]').click();
      if (dupReview.selected.size!==2) throw Error('保留一份应勾选其余两份');
      if(queue.querySelector('[aria-current="true"] [data-review-mark]').textContent!=='待删 2')throw Error('摘要应更新组内勾选数');
      queue.querySelectorAll('[data-review-pick]')[1].click();
      if($('dupReviewGroups').querySelector('[data-review-group]').dataset.reviewGroup===first.dataset.reviewGroup || dupReview.selected.size!==2)throw Error('切组应更新详情并保留选择');
      $('dupReviewPageInput').value=2;$('dupReviewPagination').requestSubmit();
      if (dupReview.page!==1 || queue.querySelectorAll('[data-review-pick]').length!==2) throw Error('跳页应显示剩余两组摘要');
      $('dupReviewGroups').querySelector('[data-review-select]').click();
      if (dupReview.selected.size!==3) throw Error('跨页应累计选择');
      $('dupReviewPrev').click();
      if ($('dupReviewGroups').querySelectorAll('input:checked').length!==2) throw Error('上一页选择应保留');
      closeDupReview();$('dupReviewBtn').click();
      await __t.until(() => !dupReview.loading);
      if (dupReview.selected.size!==3) throw Error('关闭再打开应保留选择');
      $('dupReviewClear').click();
      $('dupReviewSearch').value='#9062661';$('dupReviewSearch').dispatchEvent(new Event('input'));await __t.until(()=>!dupReview.searchTimer);
      let section = $('dupReviewGroups').querySelector('[data-review-group]');
      if (!section?.textContent.includes('BOOTH #9062661')) throw Error('应能搜索并看到 BOOTH 号');
      const key = section.dataset.reviewGroup;
      const path=section.querySelector('[data-review-path]');
      path.querySelector('summary').click();
      if(!path.open || !path.querySelector('p').textContent.includes('重复整理测试'))throw Error('点击短路径应展开完整位置');
      section.querySelector('[data-review-files]').open=true;
      await __t.until(() => {
        section = $('dupReviewGroups').querySelector('[data-review-group]');
        return section?.dataset.reviewGroup === key &&
          section.querySelectorAll('[data-review-inventory] li').length === 3 &&
          !section.querySelector('[data-review-only-differences]').disabled;
      });
      const inventory = section.querySelector('[data-review-inventory]');
      if ([...inventory.querySelectorAll('li')].some(row => !row.textContent.includes('Review 0.zip'))) throw Error('清单只应显示这组的三个素材包');
      if (!section.querySelector('.dup-review-filename')?.textContent.includes('Review 0.zip')) throw Error('副本行应先显示素材文件名');
      const onlyDiff=section.querySelector('[data-review-only-differences]');
      onlyDiff.click();
      if(!inventory.textContent.includes('未发现文件名或大小差异') || inventory.textContent.includes('Review 0.zip'))throw Error('只看差异应隐藏同名同大小条目');
      onlyDiff.click();
      section.querySelector('[data-review-retain]').click();
      section.querySelector('input:not(:checked)').click();
      if (section.querySelector('[data-review-warning]').hidden) throw Error('整组勾选应提示');
      section.querySelector('[data-review-action="skip"]').click();
      if (dupReview.selected.size || $('dupReviewGroups').querySelector('[data-review-group]')) throw Error('跳过应取消本组选择并隐藏');
      $('dupReviewView').value='skipped';$('dupReviewView').dispatchEvent(new Event('change'));
      $('dupReviewGroups').querySelector('[data-review-action="unskip"]').click();
      $('dupReviewView').value='pending';$('dupReviewView').dispatchEvent(new Event('change'));
      // 固定后台列表响应的顺序，复现旧列表分别在两次操作的响应前后抵达。
      const markWithStaleList = async (action, beforeWriteResponse) => {
        const originalApi = api;
        let firstRead = true, readReady = false, writeReady = false;
        let releaseRead, releaseWrite;
        const readGate = new Promise(resolve => { releaseRead = resolve; });
        const writeGate = new Promise(resolve => { releaseWrite = resolve; });
        api = async (path, options) => {
          if (path !== 'api/dup-review') return originalApi(path, options);
          const staleRead = !options?.method && firstRead;
          if (staleRead) firstRead = false;
          const result = await originalApi(path, options);
          if (staleRead) {
            readReady = true;
            await readGate;
          } else if (beforeWriteResponse && options?.method === 'POST' && JSON.parse(options.body).action === action) {
            writeReady = true;
            await writeGate;
          }
          return result;
        };
        try {
          const refresh = loadDupReview();
          await __t.until(() => readReady, 5000, '收到操作前的重复组列表');
          const button = $('dupReviewGroups').querySelector('[data-review-action="' + action + '"]');
          if (!button) throw Error('应显示重复组操作按钮 ' + action);
          button.click();
          if (beforeWriteResponse) {
            await __t.until(() => writeReady || !dupReview.busy, 5000, '保留请求返回');
            if (!writeReady) throw Error('保留请求失败 ' + $('dupReviewStatus').textContent);
          } else {
            await __t.until(() => !dupReview.busy, 5000, '撤销保留操作完成');
          }
          releaseRead();
          await refresh;
          releaseWrite();
          await __t.until(() => !dupReview.busy && !dupReview.loading, 5000, '重复组操作和刷新完成');
          if (dupReview.groups.find(g => g.key === key)?.kept !== (action === 'keep')) {
            throw Error('旧列表覆盖了重复组操作 ' + action + '，' + $('dupReviewStatus').textContent);
          }
        } finally {
          releaseRead();
          releaseWrite();
          api = originalApi;
        }
      };
      await markWithStaleList('keep', true);
      const kept = dupReview.groups.find(g=>g.key===key);
      const list = await api('api/items?kind=dup&limit=500');
      if(list.items.some(item=>kept.members.some(m=>m.id===item.id)))throw Error('保留组应退出普通重复提示');
      $('dupReviewView').value='kept';$('dupReviewView').dispatchEvent(new Event('change'));
      await markWithStaleList('unkeep', false);
      $('dupReviewView').value='pending';$('dupReviewView').dispatchEvent(new Event('change'));
      const checkbox=$('dupReviewGroups').querySelector('[data-review-select]');
      checkbox.click();
      const selected=dupReview.selected.get(checkbox.dataset.reviewSelect);
      return {id:selected.id,base:selected.base,title:selected.title};
    `);
    const original = join(libRoot, chosen.base.split('/').slice(1).join('/'), chosen.title + '.zip');
    const preview = join(dirname(original), chosen.title + '.png');
    expect(existsSync(original), '待删除文件应存在');
    expect(existsSync(preview), '隐藏的预览图应存在');
    await page.eval(`
      $('dupReviewDelete').click();
      await __t.until(() => !$('deleteDialog').hidden);
      $('deleteConfirm').click();
      await __t.until(() => !dupReview.busy && dupReview.undo.length>0);
      await __t.idle();await refreshState();await loadDupReview();
      return true;
    `);
    expect(!existsSync(original), '副本应进入回收站');
    expect(!existsSync(preview), '隐藏的预览图应随副本进入回收站');
    await page.eval(`
      $('dupReviewUndo').click();
      await __t.until(() => !dupReview.busy && !dupReview.undo.length);
      await __t.idle();await refreshState();await loadDupReview();
      return true;
    `);
    expect(existsSync(original), '应能恢复整批删除');
    expect(existsSync(preview), '隐藏的预览图应从回收站恢复');
    await page.device({width:402,height:874,mobile:true,touch:true});
    const fit = await page.eval(`
      const row = await __t.until(() => {
        if (dupReview.loading) return null;
        const group = dupReviewFiltered().find(g => g.members.some(m => m.id === ${JSON.stringify(chosen.id)}));
        return group && [...$('dupReviewQueue').querySelectorAll('[data-review-pick]')].find(button => button.dataset.reviewPick === group.key);
      }, 10000, '恢复后的重复组出现在手机列表');
      const panel=$('dupReviewDialog').querySelector('.dup-review-panel');
      const sidebar=panel.querySelector('.dup-review-sidebar'),detail=panel.querySelector('.dup-review-detail');
      const initial=getComputedStyle(detail).display==='none';
      row.click();
      const opened=getComputedStyle(sidebar).display==='none'&&getComputedStyle(detail).display!=='none';
      $('dupReviewBack').click();
      return initial&&opened&&getComputedStyle(detail).display==='none'&&panel.getBoundingClientRect().right<=innerWidth&&panel.scrollWidth<=panel.clientWidth+1;
    `);
    expect(fit, '重复整理窗口在手机上不应横向溢出');
    await page.eval('closeDupReview(); return true;');
  });

  await test('重复整理大组分批显示，隐藏副本的选择保留，文件清单可继续展开', async () => {
    const result=await page.eval(`
      $('dupReviewSearch').value='';
      openDupReview();await __t.until(()=>!dupReview.loading&&dupReviewFiltered().length);
      const saved=dupReview.groups, selected=new Map(dupReview.selected);
      const sample=dupReviewFiltered()[0].members[0];
      const group={key:'ui-large',kind:'file',kept:false,size:sample.size*30,members:Array.from({length:30},(_,i)=>({...sample,id:'ui-large-'+i,cover:'',location:'/test/copy-'+i}))};
      try {
        dupReview.groups=[group];dupReview.selected.clear();
        dupReview.files.set(group.key,{complete:true,members:group.members.map((m,copy)=>({id:m.id,files:Array.from({length:copy<2?250:249},(_,i)=>({name:'file-'+i+'.zip',size:1024,unique:false,different:false,partial:i===249}))}))});
        renderDupReview();
        const bounded=$('dupReviewGroups').querySelectorAll('[data-review-select]').length===6;
        $('dupReviewGroups').querySelector('[data-review-retain]').click();
        const whole=dupReview.selected.size===29;
        $('dupReviewGroups').querySelector('[data-review-more]').click();
        const more=$('dupReviewGroups').querySelectorAll('[data-review-select]').length===12&&dupReview.selected.size===29;
        $('dupReviewGroups').querySelector('[data-review-files]').open=true;
        await __t.until(()=>!!$('dupReviewGroups').querySelector('[data-review-file-more]'));
        const checkbox=$('dupReviewGroups').querySelector('[data-review-only-differences]');
        const prioritized=$('dupReviewGroups').querySelector('.dup-review-file-columns li').textContent.includes('部分副本缺少此文件');
        checkbox.click();
        const partial=$('dupReviewGroups').querySelector('.dup-review-file-columns ul').children.length===1;
        checkbox.click();
        const list=$('dupReviewGroups').querySelector('.dup-review-file-columns ul');
        const limited=list.children.length===100;
        $('dupReviewGroups').querySelector('[data-review-file-more]').click();
        const expanded=list.children.length===200;
        $('dupReviewGroups').querySelector('[data-review-file-more]').click();
        return {bounded,whole,more,prioritized,partial,limited,expanded,allFiles:list.children.length===250};
      } finally {
        dupReview.groups=saved;dupReview.selected=selected;dupReview.files.delete(group.key);
        renderDupReview();closeDupReview();
      }
    `);
    expect(Object.values(result).every(Boolean),JSON.stringify(result));
  });

  await test('贡献趋势默认看得分，可切换可用积分，成员查看别人时保持贡献口径', async () => {
    try {
      let result=await page.eval(`
        await openSettings();showSettingsTab('contrib');await loadContrib();
        const earned=contribView.data.kline==='earned'&&$('contribTrendTitle').textContent==='贡献趋势';
        $('contribMetric').value='balance';$('contribMetric').dispatchEvent(new Event('change'));
        await __t.until(()=>contribView.data.kline==='balance');
        return earned&&$('contribTrendTitle').textContent==='可用积分趋势';
      `);
      expect(result,'应能明确切换贡献和余额口径');
      await login(MEMBER);await load(page);
      result=await page.eval(`
        await openSettings();showSettingsTab('contrib');await loadContrib();
        $('contribMetric').value='balance';$('contribMetric').dispatchEvent(new Event('change'));
        await __t.until(()=>contribView.data.kline==='balance');
        await pickContribTrend(${JSON.stringify(ADMIN.name)});
        return contribView.data.kline==='earned'&&$('contribMetric').value==='earned'&&$('contribMetric').querySelector('[value="balance"]').disabled;
      `);
      expect(result,'查看其他成员的趋势应使用贡献口径');
    } finally { await login(ADMIN);await load(page); }
  });

  await runShopTests({ page, test, expect, login, load, ADMIN, MEMBER });

  await test('停在筛选页能看到另一账号上传和修改，手动刷新不启动扫描', async () => {
    const title = 'Cross Session Refresh';
    const headers = {'Content-Type':'application/json', 'X-VRC-Request':'1'};
    const auth = await fetch(base + 'api/login', {method:'POST', headers, body:JSON.stringify(ADMIN)});
    expect(auth.ok, '第二个账号无法登录');
    const cookie = auth.headers.getSetCookie().map(value => value.split(';')[0]).join('; ');
    const post = async (path, body) => {
      const response = await fetch(base + path, {method:'POST', headers:{...headers, cookie}, body:JSON.stringify(body)});
      expect(response.ok, path + ' ' + response.status);
      return response.json();
    };
    await login(MEMBER);
    await load(page, '', true);
    await page.eval(`await __t.idle(); state.q = $('searchInput').value = ${JSON.stringify(title)}; await reload(); return true`, 65000);
    const data = makeZip(['Model.prefab']);
    const {id} = await post('api/upload/start', {target:'0/未整理', name:title+'.zip', size:data.length});
    const chunk = await fetch(base+'api/upload/chunk?id='+id+'&offset=0', {method:'PUT', headers:{cookie,'X-VRC-Request':'1'}, body:data});
    expect(chunk.ok, '远端上传块失败');
    await post('api/upload/finish', {id});
    const itemId = await page.eval(`
      await __t.until(() => state.items.length === 1 && __t.card(${JSON.stringify(title)}), 40000, '自动出现远端上传的素材');
      await openDetail(state.items[0]); return state.detail.id;`, 50000);
    await post('api/adult', {ids:[itemId], mark:'adult'});
    const updated = await page.eval(`
      await __t.until(() => state.detail?.adult && state.items[0]?.adult, 30000, '列表和已打开的详情同步');
      closeDetail();
      const original = window.fetch, urls = [];
      window.fetch = (u, o) => { urls.push(String(u)); return original(u, o); };
      try {
        $('refreshLibraryBtn').click();
        await __t.until(() => !$('refreshLibraryBtn').disabled);
        return state.q === ${JSON.stringify(title)} && urls.some(u=>u.startsWith('api/items?')) &&
          urls.includes('api/tree') && !urls.some(u=>u.startsWith('api/rescan') || u.startsWith('api/check'));
      } finally { window.fetch = original; }`, 40000);
    expect(updated, '手动刷新应保留筛选并仅读取服务端数据');
  });

  await test('分类选择器：多选和单选都可折叠，展开不改变目标', async () => {
    await login(ADMIN);
    await load(page, '', true);
    const ok = await page.eval(`
      const parent = '0/单模型适配 Single', model = parent+'/Airi', leaf = model+'/衣服 Clothes';
      const click = (list, attr, value) => list.querySelector('['+attr+'="'+CSS.escape(value)+'"]').click();
      for (const open of [editAdultDirs, () => editBlocked('visitor', [])]) {
        const done = open();
        const list = $('dirPickList');
        if (list.querySelector('[data-dir-pick="'+leaf+'"]')) return false;
        click(list, 'data-dir-toggle', parent); click(list, 'data-dir-toggle', model);
        click(list, 'data-dir-pick', leaf); $('dirPickCollapseAll').click();
        if (!$('dirPickCount').textContent.includes('1')) return false;
        $('dirPickDialog').querySelector('[data-close-dirpick]').click(); await done;
      }
      for (const [open, listId, attr, path, confirm, text] of [
        [loadUploadDir,'uploadDirList','data-upload-dir',()=>upload.picking,'uploadPickHere','确认上传位置'],
        [loadOwnedDir,'ownedDirList','data-owned-dir',()=>owned.picking,'ownedPickHere','下载到这里'],
        [loadMoveDir,'moveList','data-move-dir',()=>mover.path,'moveHere','移动到这里']]) {
        mover.all = false;
        await open(leaf);
        const list = $(listId);
        if (path() !== leaf || !list.querySelector('.current['+attr+'="'+leaf+'"] .dirpick-mark') || $(confirm).textContent !== text) return false;
        click(list,'data-dir-toggle',parent);
        if (path() !== leaf || list.querySelector('['+attr+'="'+leaf+'"]')) return false;
        click(list,'data-dir-toggle',parent); click(list,attr,model);
        if (path() !== model) return false;
      }
      await openSettings(); showSettingsTab('booth');
      const previous = settingsData.noBoothFolderPaths;
      const text = $('noBoothDirs').textContent;
      $('noBoothDirs').textContent = 'Unity素材、Blender、VRCA、VRCW、星穹铁道、福瑞模型 FurryAvatars、'.repeat(8);
      const button = $('noBoothPick'), range = document.createRange();
      range.selectNodeContents(button);
      const singleLine = getComputedStyle(button).whiteSpace === 'nowrap' &&
        [...range.getClientRects()].filter(rect => rect.height > 0).length === 1;
      try {
        button.click();
        await __t.until(() => !$('dirPickDialog').hidden);
        const list = $('dirPickList'), fold = $('dirPickFold');
        if (fold.hidden || $('dirPickClear').textContent !== '清空选择') return false;
        click(list, 'data-dir-toggle', parent); click(list, 'data-dir-toggle', model);
        click(list, 'data-dir-pick', leaf);
        $('dirPickCollapseAll').click();
        if (list.querySelector('[data-dir-pick="'+leaf+'"]')) return false;
        $('dirPickSave').click();
        await __t.until(() => settingsData.noBoothFolderPaths.includes(leaf));
        button.click();
        await __t.until(() => !$('dirPickDialog').hidden);
        return singleLine && list.querySelector('[data-dir-pick="'+leaf+'"]')?.checked &&
          !list.querySelector('[data-dir-pick="'+parent+'"]')?.checked;
      } finally {
        if (!$('dirPickDialog').hidden) $('dirPickDialog').querySelector('[data-close-dirpick]').click();
        if (JSON.stringify(previous) !== JSON.stringify(settingsData.noBoothFolderPaths)) await saveSettings({noBoothFolderPaths:previous});
        $('noBoothDirs').textContent = text;
        closeSettings();
      }
    `);
    expect(ok,'分类选择器应区分折叠、勾选和选择目标');
  });

  await test('直播模式：屏蔽子树和成人素材，重开后仍生效，关闭后恢复', async () => {
    await login(ADMIN);
    await load(page, '', true);
    const ids = await page.eval(`
      const ring = (await api('api/items?q=Ring')).items.find(i=>i.title==='Ring');
      const coat = (await api('api/items?q=Airi%20Coat')).items.find(i=>i.title==='Airi Coat');
      await api('api/adult', {method:'POST',body:JSON.stringify({ids:[ring.id],mark:'adult'})});
      await openDetail(coat);
      await openSettings(); showSettingsTab('general'); $('streamDirsBtn').click();
      await __t.until(()=>!$('dirPickDialog').hidden);
      const list = $('dirPickList'), path = '0/单模型适配 Single/Airi';
      const folder = () => list.querySelector('[data-dir-pick="' + path + '"]');
      const toggle = p => list.querySelector('[data-dir-toggle="' + p + '"]');
      const parent = '0/单模型适配 Single';
      if (folder() || toggle(parent)?.getAttribute('aria-expanded') !== 'false') throw Error('首次打开应只显示顶层');
      toggle(parent).click();
      folder().click();
      toggle(path).click();
      const child = list.querySelector('[data-dir-pick="' + path + '/衣服 Clothes"]');
      if (!child?.checked || !child.disabled) throw Error('子分类应继承父分类勾选');
      $('dirPickCollapseAll').click();
      if (folder() || !$('dirPickCount').textContent.includes('1')) throw Error('收起时应保留勾选');
      $('dirPickExpandAll').click();
      if (!folder()?.checked || !list.querySelector('[data-dir-pick="' + path + '/衣服 Clothes"]')) throw Error('全部展开应恢复深层分类');
      toggle(parent).click();
      $('dirPickSave').click();
      await __t.until(()=>me.streamDirs.length===1);
      $('streamerToggle').click();
      return [ring.id,coat.id];
    `);
    const waitMode = async enabled => {
      for (let i=0; i<120; i++) {
        if (await page.eval(`return typeof state !== 'undefined' && state.started && me.streamer === ${enabled} && !document.documentElement.classList.contains('streamer-transition')`).catch(()=>false)) return;
        await sleep(100);
      }
      throw Error('切换直播模式超时');
    };
    await waitMode(true);
    await page.eval(HELPERS + ' return true');
    const hidden = await page.eval(`
      const ids=${JSON.stringify(ids)};
      return $('libraryBrandText').textContent==='直播模式' && $('detail').hidden && !findNode('0/单模型适配 Single/Airi') &&
        (await Promise.all(ids.map(id=>fetch('api/item?id='+id).then(r=>r.status)))).every(s=>s===404)
        && !(await api('api/items?q=Ring')).items.some(i=>ids.includes(i.id));
    `);
    expect(hidden, '旧详情、分类或素材仍然可见');
    const progressive = await page.eval(`
      const item = (await api('api/items')).items.find(i => i.cover && !i.customName);
      const original = api;
      let release;
      const gate = new Promise(resolve => { release = resolve; });
      api = async (path, opts) => {
        if (path.startsWith('api/item?id=')) await gate;
        return original(path, opts);
      };
      try {
        const pending = openDetail({ ...item, title: '不应显示的旧标题' });
        const immediate = !$('detail').hidden && $('detailPanel').hidden &&
          !$('detailPending').hidden && $('detailPendingTitle').textContent === '正在读取素材…';
        await __t.until(() => $('detailPendingTitle').textContent === item.title);
        const denied = await fetch('api/item?preview=1&id=' + ${JSON.stringify(ids[0])});
        closeDetail();
        release();
        await pending;
        return immediate && denied.status === 404 && $('detail').hidden;
      } finally { release(); api = original; closeDetail(); }
    `);
    expect(progressive, '应立即打开加载界面，只预览可见素材，迟到的回复不能重开详情');
    const tools = await page.eval(`
      const visible = el => el && el.getClientRects().length > 0;
      const entries = ['noticeBtn', 'tagPageBtn', 'sourceQueueBtn', 'partFindBtn', 'boardBtn', 'ownedBtn'];
      if (!entries.every(id => visible($(id)))) return false;
      $('sourceQueueBtn').click();
      await __t.until(() => !$('sourceDialog').hidden, 5000, '直播模式来源工具');
      closeSources();
      $('boardBtn').click();
      await __t.until(() => !$('boardDialog').hidden, 5000, '直播模式搭配图');
      closeBoard();
      await openSettings();
      if (!['recognition', 'history', 'backups', 'people', 'connections'].every(group => visible($('settingsGroup-' + group)))) return false;
      $('settingsGroup-recognition').click();
      if (!['booth', 'merge', 'plan'].every(tab => visible($('settingsTab-' + tab)))) return false;
      showSettingsTab('plan');
      const options = !document.querySelector('[data-page="plan"]').hidden;
      closeSettings();
      return options;
    `);
    expect(tools, '直播模式应保留侧栏工具和常规设置');

    await load(page);
    await page.eval(`await openSettings(); showSettingsTab('general'); $('streamDirsBtn').click(); await __t.until(()=>!$('dirPickDialog').hidden);
      if (!$('dirPickList').querySelector('[data-dir-pick="0/单模型适配 Single/Airi"]').checked) throw Error('已屏蔽的分类应可修改');
      $('dirPickDialog').querySelector('[data-close-dirpick]').click(); $('streamerToggle').click(); return true;`);
    await waitMode(false);
    const restored = await page.eval(`return (await Promise.all(${JSON.stringify(ids)}.map(id=>fetch('api/item?id='+id).then(r=>r.status)))).every(s=>s===200) && me.streamDirs.length===1`);
    expect(restored, '关闭后应恢复完整素材并保留分类选择');
  });

  page.close();
} catch (error) {
  results.push({ name: '测试环境', ok: false, error: error.message });
  console.log('  ✗ 测试环境出错：' + error.message);
} finally {
  mockWorker.closeAllConnections();mockWorker.close();
  if (browser) await browser.close();
  server.kill();
  await sleep(300);
  try { rmSync(work, { recursive: true, force: true }); } catch { /* 程序还占着文件，留给系统清理 */ }
}

const failed = results.filter((r) => !r.ok);
console.log(`\n前端测试：${results.length - failed.length} 项通过，${failed.length} 项失败`);
if (failed.length) {
  if (serverLog) console.log('\n预览程序日志（最后 20 行）：\n' + serverLog.trim().split('\n').slice(-20).join('\n'));
  process.exit(1);
}
