// 最小的 Chrome DevTools Protocol 客户端：不依赖 npm 包，用 Node 自带的 WebSocket 驱动无界面的 Edge / Chrome。
import { spawn } from 'node:child_process';
import { existsSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const BROWSERS = [
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  'C:/Program Files (x86)/Google/Chrome/Application/chrome.exe',
];

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

export async function launchBrowser(port) {
  const exe = process.env.UI_TEST_BROWSER || BROWSERS.find((p) => existsSync(p));
  if (!exe) throw new Error('找不到 Edge 或 Chrome，可以用环境变量 UI_TEST_BROWSER 指定浏览器路径');
  const profile = mkdtempSync(join(tmpdir(), 'vrc-ui-profile-'));
  const proc = spawn(exe, [
    '--headless=new', `--remote-debugging-port=${port}`, `--user-data-dir=${profile}`,
    '--no-first-run', '--no-default-browser-check', '--disable-extensions', '--disable-gpu',
    // Edge 会在测试用的新配置里弹「同步确认」页（edge://sync-confirmation-dialog），打断测试；关掉同步和后台联网
    '--disable-sync', '--disable-background-networking',
    '--hide-scrollbars', '--mute-audio', 'about:blank',
  ], { stdio: 'ignore' });
  let version;
  for (let i = 0; i < 100 && !version; i++) {
    await sleep(100);
    try { version = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json(); } catch { /* 还没起来 */ }
  }
  if (!version) { proc.kill(); throw new Error('浏览器没有启动'); }
  const close = async () => {
    proc.kill();
    await sleep(500);
    try { rmSync(profile, { recursive: true, force: true }); } catch { /* 浏览器还占着文件，留给系统清理 */ }
  };
  return { port, close };
}

// 打开一个新页面并连上它
export async function openPage(port) {
  const target = await (await fetch(`http://127.0.0.1:${port}/json/new?about:blank`, { method: 'PUT' })).json();
  const ws = new WebSocket(target.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
  let seq = 0;
  const pending = new Map();
  const listeners = [];
  const loadedDocuments = new Map();
  const committedDocuments = new Map();
  ws.onmessage = (event) => {
    const msg = JSON.parse(event.data);
    if (msg.method === 'Page.lifecycleEvent' && msg.params.name === 'load') loadedDocuments.set(msg.params.loaderId, Date.now());
    if (msg.method === 'Page.frameNavigated' && !msg.params.frame.parentId) {
      const { loaderId, url } = msg.params.frame;
      committedDocuments.set(loaderId, { url, at: Date.now() });
    }
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject, timer } = pending.get(msg.id);
      clearTimeout(timer);
      pending.delete(msg.id);
      if (msg.error) reject(new Error(msg.error.message)); else resolve(msg.result);
    } else if (msg.method) {
      for (const l of listeners) l(msg);
    }
  };
  ws.onclose = () => {
    for (const { reject, timer } of pending.values()) { clearTimeout(timer); reject(new Error('CDP connection closed')); }
    pending.clear();
  };
  const send = (method, params = {}, timeout = 45000) => new Promise((resolve, reject) => {
    const id = ++seq;
    const timer = setTimeout(() => { pending.delete(id); reject(new Error('CDP request timed out: ' + method)); }, timeout);
    pending.set(id, { resolve, reject, timer });
    ws.send(JSON.stringify({ id, method, params }));
  });
  const page = {
    send,
    errors: [],
    on(fn) { listeners.push(fn); },
    // 在页面里执行一段 async 函数体，返回结果（必须能转成 JSON）
    async eval(body, timeout = 30000) {
      const expr = `(async () => { ${body} })()`;
      const result = await send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }, timeout);
      if (result.exceptionDetails) {
        const d = result.exceptionDetails;
        throw new Error((d.exception && d.exception.description) || d.text);
      }
      return result.result.value;
    },
    async goto(url) {
      const expected = new URL(url);
      const matches = (value) => {
        const actual = new URL(value);
        return actual.origin === expected.origin &&
          ((actual.pathname === expected.pathname && actual.search === expected.search) ||
           (expected.pathname === '/' && actual.pathname === '/login'));
      };
      const frame = async () => (await send('Page.getFrameTree', {}, 3000)).frameTree.frame;
      let observed = await frame();
      let failure = '';
      for (let attempt = 0; attempt < 2; attempt++) {
        const before = observed;
        const started = Date.now();
        let navigation;
        try { navigation = await send('Page.navigate', { url }, 8000); }
        catch (error) {
          if (!error.message.includes('timed out')) throw error;
          failure = error.message;
        }
        if (navigation?.errorText) throw new Error(`页面导航失败：${url} · ${navigation.errorText}`);

        const deadline = Date.now() + (navigation ? 12000 : 4000);
        while (Date.now() < deadline) {
          try {
            observed = await frame();
            const commit = committedDocuments.get(observed.loaderId);
            const wanted = matches(observed.url) || (commit && commit.at >= started && matches(commit.url));
            // Page.navigate also completes without a new loader on same-document navigation.
            const sameDocument = navigation && !navigation.loaderId && observed.loaderId === before.loaderId;
            const freshLoad = observed.loaderId !== before.loaderId && (loadedDocuments.get(observed.loaderId) || 0) >= started;
            if (wanted && (sameDocument || freshLoad)) {
              const { result } = await send('Runtime.evaluate', {
                expression: '({ ready: document.readyState, url: location.href })', returnByValue: true,
              }, 2000);
              if (result.value?.ready === 'complete' && result.value.url.split('#')[0] === observed.url.split('#')[0]) return;
            }
          } catch { /* JS context can disappear during navigation. */ }
          await sleep(100);
        }
        // A loopback fixture GET can be retried once if Chromium never reached
        // its document. An unexpected document cannot satisfy the checks above.
        if (attempt === 0 && expected.hostname === '127.0.0.1') {
          await send('Page.stopLoading', {}, 3000);
        } else {
          break;
        }
      }
      throw new Error(`页面没有加载完：${url}，实际停在 ${observed.url}${failure ? ' · ' + failure : ''}`);
    },
    // 模拟设备：宽、高、是否触屏（触屏时页面里 (hover: none) and (pointer: coarse) 成立）
    // trackpad：能触摸、但主要指针是精确的（如接了妙控键盘 / 触控板的 iPad，或触屏笔记本）
    async device({ width, height, mobile = false, touch = false, dark = false, trackpad = false }) {
      const fine = !touch || trackpad;
      await send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: mobile ? 3 : 1, mobile });
      await send('Emulation.setTouchEmulationEnabled', { enabled: touch, maxTouchPoints: touch ? 5 : 1 });
      const anyCoarse = touch;
      // 开了触摸模拟后浏览器会忽略 hover / pointer 的媒体设置：带触控板时改写页面的 matchMedia，让脚本以为主要指针是精确的
      if (page.trackpadScript) { await send('Page.removeScriptToEvaluateOnNewDocument', { identifier: page.trackpadScript }); page.trackpadScript = null; }
      if (touch && trackpad) {
        const source = `(() => { const real = window.matchMedia.bind(window);
          window.matchMedia = (q) => { const t = String(q).replace(/\s+/g, ' ');
            if (/\(hover: ?none\)|\(pointer: ?coarse\)/.test(t) && !/any-/.test(t)) return real('not all');
            if (/\(hover: ?hover\)|\(pointer: ?fine\)/.test(t) && !/any-/.test(t)) return real('all');
            return real(q); }; })();`;
        page.trackpadScript = (await send('Page.addScriptToEvaluateOnNewDocument', { source })).identifier;
      }
      await send('Emulation.setEmulatedMedia', { features: [
        { name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' },
        { name: 'prefers-reduced-motion', value: 'no-preference' },
        { name: 'hover', value: fine ? 'hover' : 'none' },
        { name: 'any-hover', value: fine ? 'hover' : 'none' },
        { name: 'pointer', value: fine ? 'fine' : 'coarse' },
        { name: 'any-pointer', value: anyCoarse ? 'coarse' : 'fine' },
      ] });
    },
    // 用真实鼠标事件拖放（浏览器自带的拖放）：截住浏览器的拖动，再在目标处放下
    async mouseDrag([x1, y1], [x2, y2]) {
      await send('Input.setInterceptDrags', { enabled: true });
      let data = null;
      const got = new Promise((resolve) => page.on((msg) => { if (msg.method === 'Input.dragIntercepted') { data = msg.params.data; resolve(); } }));
      await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: x1, y: y1 });
      await send('Input.dispatchMouseEvent', { type: 'mousePressed', x: x1, y: y1, button: 'left', clickCount: 1 });
      for (let i = 1; i <= 5; i++) await send('Input.dispatchMouseEvent', { type: 'mouseMoved', x: x1 + (x2 - x1) * i / 5, y: y1 + (y2 - y1) * i / 5, button: 'left', buttons: 1 });
      await Promise.race([got, sleep(1500)]);
      if (data) {
        await send('Input.dispatchDragEvent', { type: 'dragEnter', x: x2, y: y2, data });
        await send('Input.dispatchDragEvent', { type: 'dragOver', x: x2, y: y2, data });
        await send('Input.dispatchDragEvent', { type: 'drop', x: x2, y: y2, data });
      }
      await send('Input.dispatchMouseEvent', { type: 'mouseReleased', x: x2, y: y2, button: 'left', clickCount: 1 });
      await send('Input.setInterceptDrags', { enabled: false });
      return Boolean(data);
    },
    // 每次打开页面时、页面自己的脚本运行之前先执行一段脚本；返回的函数用来取消
    async beforeLoad(source) {
      const { identifier } = await send('Page.addScriptToEvaluateOnNewDocument', { source });
      return () => send('Page.removeScriptToEvaluateOnNewDocument', { identifier });
    },
    close() { ws.close(); },
  };
  await send('Page.enable');
  await send('Page.setLifecycleEventsEnabled', { enabled: true });
  await send('Runtime.enable');
  page.on((msg) => {
    if (msg.method === 'Runtime.exceptionThrown') {
      const d = msg.params.exceptionDetails;
      page.errors.push((d.exception && d.exception.description) || d.text);
    }
    if (msg.method === 'Runtime.consoleAPICalled' && msg.params.type === 'error') {
      page.errors.push(msg.params.args.map((a) => a.value ?? a.description ?? '').join(' '));
    }
  });
  return page;
}
