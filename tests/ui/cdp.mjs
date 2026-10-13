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
  ws.onmessage = (event) => {
    const msg = JSON.parse(event.data);
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      if (msg.error) reject(new Error(msg.error.message)); else resolve(msg.result);
    } else if (msg.method) {
      for (const l of listeners) l(msg);
    }
  };
  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = ++seq;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });
  const page = {
    send,
    errors: [],
    on(fn) { listeners.push(fn); },
    // 在页面里执行一段 async 函数体，返回结果（必须能转成 JSON）
    async eval(body, timeout = 30000) {
      const expr = `(async () => { ${body} })()`;
      const result = await Promise.race([
        send('Runtime.evaluate', { expression: expr, awaitPromise: true, returnByValue: true }),
        sleep(timeout).then(() => { throw new Error('页面脚本超时'); }),
      ]);
      if (result.exceptionDetails) {
        const d = result.exceptionDetails;
        throw new Error((d.exception && d.exception.description) || d.text);
      }
      return result.result.value;
    },
    async goto(url) {
      await send('Page.navigate', { url });
      for (let i = 0; i < 100; i++) {
        await sleep(100);
        try {
          if (await page.eval('return document.readyState') === 'complete') return;
        } catch { /* 正在跳转 */ }
      }
      throw new Error('页面没有加载完：' + url);
    },
    // 模拟设备：宽、高、是否触屏（触屏时页面里 (hover: none) and (pointer: coarse) 成立）
    async device({ width, height, mobile = false, touch = false, dark = false }) {
      await send('Emulation.setDeviceMetricsOverride', { width, height, deviceScaleFactor: mobile ? 3 : 1, mobile });
      await send('Emulation.setTouchEmulationEnabled', { enabled: touch, maxTouchPoints: touch ? 5 : 1 });
      await send('Emulation.setEmulatedMedia', { features: [
        { name: 'prefers-color-scheme', value: dark ? 'dark' : 'light' },
        { name: 'hover', value: touch ? 'none' : 'hover' },
        { name: 'any-hover', value: touch ? 'none' : 'hover' },
        { name: 'pointer', value: touch ? 'coarse' : 'fine' },
        { name: 'any-pointer', value: touch ? 'coarse' : 'fine' },
      ] });
    },
    close() { ws.close(); },
  };
  await send('Page.enable');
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
