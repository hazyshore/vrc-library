// 用本机页面模拟飞牛内嵌窗口，不需要 NAS、网络或真实账号。
import { strict as assert } from 'node:assert';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { runInNewContext } from 'node:vm';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

const asset = path => readFileSync(new URL('../../native/static/' + path, import.meta.url), 'utf8');
const login = asset('login/index.html');
const translations = asset('login/locales.js');
const runtime = asset('js/i18n.js');
for (const text of [translations, asset('js/locales.js')]) {
  const messages = runInNewContext(text + '\nuiMessages');
  const slots = value => Array.from(value.matchAll(/\{(?:\d+|n)\}/g), match => match[0]).sort();
  for (const [source, pair] of Object.entries(messages)) {
    assert.equal(pair.length, 2, source);
    for (const target of pair) {
      assert.ok(target.trim(), source);
      assert.deepEqual(slots(target), slots(source), source);
    }
  }
}

let hostLanguage = '';
let sdkLoads = 0;
const server = createServer((req, res) => {
  res.setHeader('Cache-Control', 'no-store');
  res.setHeader('Content-Type', 'text/javascript; charset=utf-8');
  if (req.url === '/js/vendor/trim-web-app.js') {
    sdkLoads++;
    return res.end(`export class TrimApp {
      isWeb = true;
      isStandaloneWeb = false;
      getPlatformConfig() { return { language: ${JSON.stringify(hostLanguage)} }; }
      $on(event, fn) { if (event === 'os/language') window.changeLanguage = fn; }
    }`);
  }
  if (req.url === '/login/locales.js') return res.end(translations);
  if (req.url === '/js/i18n.js') return res.end(runtime);
  res.setHeader('Content-Type', 'text/html; charset=utf-8');
  if (req.url === '/') return res.end('<!doctype html><iframe src="/login"></iframe>');
  if (req.url === '/login') return res.end(login.replaceAll('{{appTitle}}', 'VRC 素材库（测试版）')
    .replace('{{fnosLanguage}}', 'zh-CN').replace('{{userCookieName}}', 'vrc_user_test')
    .replace(/<script defer src="login\/(?:form|scene)\.js"><\/script>/g, ''));
  res.end();
});
let browser;
try {
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  const url = 'http://127.0.0.1:' + server.address().port + '/';
  const port = 9400 + Math.floor(Math.random() * 50);
  browser = await launchBrowser(port);
  const page = await openPage(port);
  await page.send('Network.setUserAgentOverride', { userAgent: '', acceptLanguage: 'en-US' });
  const waitFor = async condition => {
    for (let i = 0; i < 80; i++) {
      if (await page.eval('const w = frames[0]; return Boolean(w && w.document.body && (' + condition + '))')) return;
      await sleep(50);
    }
    assert.fail(condition);
  };
  await page.goto(url);
  await waitFor("w.changeLanguage && w.document.documentElement.lang === 'zh-CN'");
  hostLanguage = 'ja-JP';
  await page.eval("frames[0].changeLanguage('ja-JP'); return true");
  await waitFor("w.changeLanguage && w.document.title === 'ログイン · VRC 素材ライブラリ（テスト版）'");
  await page.eval("localStorage.setItem('vrclib-test.language', 'en-US'); return true");
  const loads = sdkLoads;
  await page.goto(url);
  await waitFor("w.document.title === 'Sign in · VRC Library (Test)'");
  assert.equal(sdkLoads, loads);
  await page.eval("localStorage.clear(); sessionStorage.clear(); return true");
  await page.goto(url);
  await waitFor("w.changeLanguage && w.document.documentElement.lang === 'ja-JP'");
  await page.goto(url + 'login');
  assert.equal(await page.eval('return document.documentElement.lang'), 'en-US');
  page.close();
  console.log('语言包参数、旧版回退、宿主语言切换、手动优先及独立浏览器检查通过');
} finally {
  if (browser) await browser.close();
  server.closeAllConnections();
  server.close();
}
