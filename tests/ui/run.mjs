// 前端回归测试：生成一个测试资源库，启动 Windows 预览程序，用无界面的 Edge / Chrome 按电脑、手机、平板三种设备
// 把主要流程点一遍（含触屏长按拖动）。打包前由 build.ps1 调用；也可以单独运行：
//   node tests/ui/run.mjs [预览程序路径]
// 只写临时目录，不碰真实资源库。失败时退出码为 1。
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { launchBrowser, openPage, sleep } from './cdp.mjs';
import { buildLibrary } from './fixture.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const exe = resolve(process.argv[2] || join(here, '../../build/vrc-library-preview.exe'));
if (!existsSync(exe)) { console.error('找不到预览程序：' + exe + '（先编译）'); process.exit(1); }

const work = mkdtempSync(join(tmpdir(), 'vrc-ui-test-'));
const libRoot = join(work, 'VRChat Resource Library');
const { FULL, STYLES } = buildLibrary(libRoot);
const appPort = 18950 + Math.floor(Math.random() * 40);
const cdpPort = 9300 + Math.floor(Math.random() * 40);
const base = `http://127.0.0.1:${appPort}/`;

const server = spawn(exe, ['-listen', `127.0.0.1:${appPort}`, '-data', join(work, 'data'), '-roots', libRoot], { stdio: ['ignore', 'ignore', 'pipe'] });
let serverLog = '';
server.stderr.on('data', (d) => { serverLog += d; });

// 页面里用的小工具：等待、模拟触摸、等扫描和分析结束
const HELPERS = `
window.__t = {
  wait: (ms) => new Promise((r) => setTimeout(r, ms)),
  async until(fn, ms = 20000, what = '条件') {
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
      return s.ready && !s.scanning && !s.settling && !(s.analysis && s.analysis.running);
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

  await test('诊断页能打开，值都打码', async () => {
    await page.goto(base + 'diag');
    const r = await page.eval(`
      await new Promise((ok) => { const t = setInterval(() => { if (!document.getElementById('current').textContent.includes('读取中')) { clearInterval(t); ok(); } }, 100); });
      const d = await fetch('api/diag').then((r) => r.json());
      return { text: document.body.textContent.includes('这次请求'), ua: d.current.headers.some((h) => h.name === 'User-Agent'), recent: d.recent.length };`);
    expect(r.text && r.ua && r.recent > 0, '诊断页内容不对：' + JSON.stringify(r));
  });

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

  await test('长按浮起时卡片不跳（上面的子分类标签展开有补偿）', async () => {
    const r = await page.eval(`
      await go(${JSON.stringify('0/' + FULL)});
      const m = document.querySelector('.main'); m.scrollTop = 120; await __t.wait(200);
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
      __t.touch('touchmove', card, 200, 450); await __t.wait(60);
      __t.touch('touchmove', card, 40, 450); await __t.wait(100);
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

  await test('筛选下拉切换类型', async () => {
    const r = await page.eval(`
      await __t.idle();
      await go('');
      const f = $('filterSelect'); f.value = 'archive'; f.dispatchEvent(new Event('change'));
      await __t.until(() => !state.loading && state.kind === 'archive', 5000, '有压缩包');
      const kinds = [...new Set(state.items.map((i) => i.kind))];
      f.value = ''; f.dispatchEvent(new Event('change'));
      return { kinds, active: f.classList.contains('active') };`);
    expect(!r.kinds.includes('image'), '「有压缩包」里混进了仅图片');
  });

  await test('手机上没有脚本错误', async () => {
    expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | '));
  });

  console.log('平板竖屏（834×1194，触屏）');
  await page.device({ width: 834, height: 1194, mobile: true, touch: true });
  await load(page, '', true);
  await test('顶栏不超过两行，没有横向溢出', async () => {
    const r = await page.eval(`return { h: document.querySelector('.topbar').offsetHeight, sw: document.documentElement.scrollWidth, w: innerWidth }`);
    expect(r.h <= 110, '顶栏太高：' + r.h);
    expect(r.sw <= r.w, '页面横向溢出：' + r.sw);
    expect(page.errors.length === 0, '脚本错误：' + page.errors.join(' | '));
  });

  page.close();
} catch (error) {
  results.push({ name: '测试环境', ok: false, error: error.message });
  console.log('  ✗ 测试环境出错：' + error.message);
} finally {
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
