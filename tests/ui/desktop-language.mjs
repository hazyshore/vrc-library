// Run launcher and library scripts in a real browser. Stub only the two desktop transports and server data.
import assert from 'node:assert/strict';
import { readFileSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

const read = path => readFileSync(new URL('../../' + path, import.meta.url), 'utf8');
const desktop = read('desktop/i18n.js');
const messages = JSON.parse(read('desktop/locales.json'));
const params = text => (text.match(/\{(?:\d+|n)\}|%[sdv]/g) || []).sort();
for (const [key, translations] of Object.entries(messages)) {
  assert.equal(translations.length, 2);
  for (const value of translations) {
    assert(value.trim());
    assert.deepEqual(params(value), params(key), key);
  }
}
const pages = ['home', 'projects', 'ai', 'face', 'modinfo', 'inbox', 'flow', 'shortcuts', 'connection'];
let preference, account, platform;
const server = createServer(async (req, res) => {
  const { pathname } = new URL(req.url, 'http://localhost');
  res.setHeader('Cache-Control', 'no-store');
  let raw = '';
  for await (const chunk of req) raw += chunk;
  const body = raw && JSON.parse(raw);
  if (pathname === '/api/language') {
    if (body) preference = body;
    return res.end(JSON.stringify({ ...preference, resolved: preference.value || 'zh-CN' }));
  }
  if (pathname === '/api/me') {
    if (body) account = body.prefs.language;
    return res.end(JSON.stringify({ name: 'tester', prefs: { language: account } }));
  }
  if (pathname === '/config') return res.end(JSON.stringify({ created: false, version: 'test', servers: [] }));
  if (pathname.endsWith('.js')) {
    res.setHeader('Content-Type', 'text/javascript; charset=utf-8');
    if (pathname === '/js/i18n.js' || pathname === '/js/locales.js') return res.end(read('native/static' + pathname));
    if (pathname === '/ai-drafts.js') return res.end(read('desktop/ai-drafts.js'));
    return res.end('');
  }
  const page = pathname.slice(1) || 'home';
  if (page !== 'library' && !pages.includes(page)) return res.end('{}');
  res.setHeader('Content-Type', 'text/html; charset=utf-8');
  const shell = platform === 'mac' ? `
    const mockLanguage = value => fetch('/api/language', { method:'POST', body: Object.keys(value).length ? JSON.stringify(value) : undefined }).then(r=>r.json());
    window.webkit = {messageHandlers:{
      vrcLanguage:{postMessage:mockLanguage},
      vrcLauncher:{postMessage:({path,body}) => path==='/reload-language' ? location.reload() :
        path==='/config' ? fetch('/config').then(r=>r.json()) : mockLanguage(body)}
    }};` : `
    const original = window.fetch.bind(window);
    window.fetch = (url,opts) => original(url === 'http://wails.localhost/api/language' ? '/api/language' : url, opts);`;
  if (page === 'library') return res.end(`<!doctype html><div id="app"></div>
    <select id="languageSelect"><option value=""></option><option value="en-US">English</option><option value="ja-JP">日本語</option></select>
    <script>${shell}</script><script src="/js/locales.js"></script><script src="/js/i18n.js"></script>
    <script>fetch('/api/me').then(r=>r.json()).then(data=>uiLocale.syncAccount(data)).then(()=>document.body.dataset.ready='yes')</script>`);
  const lang = preference.value || 'zh-CN';
  const words = lang === 'zh-CN' ? {} : Object.fromEntries(Object.entries(messages).map(([k,v])=>[k,v[lang === 'ja-JP' ? 1 : 0]]));
  const script = `<script>${shell}
    window.vrcDesktopLocale=(${desktop})(${JSON.stringify(lang)},${JSON.stringify(preference.value)},${JSON.stringify(words).replaceAll('<','\\u003c')});
    </script>`;
  res.end(read('desktop/' + page + '.html').replace('</head>', () => script + '</head>'));
});
await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
const url = 'http://127.0.0.1:' + server.address().port;
let browser;
try {
  browser = await launchBrowser(9550 + Math.floor(Math.random() * 30));
  const page = await openPage(browser.port);
  const wait = async expression => {
    for (let i = 0; i < 100; i++) {
      try { if (await page.eval('return ' + expression)) return; } catch { /* navigation */ }
      await sleep(50);
    }
    throw Error(expression);
  };
  for (platform of ['windows','mac']) {
    preference = { value: '' };
    account = '';
    await page.goto(url + '/?switch=1');
    await page.eval("localStorage.clear(); sessionStorage.clear(); const s=$('desktopLanguage');s.value='ja-JP';s.dispatchEvent(new Event('change'));return true");
    await wait("document.documentElement.lang==='ja-JP' && $('desktopLanguage').value==='ja-JP'");
    assert.equal(await page.eval("return document.querySelector('h1').textContent"), 'VRC 素材ライブラリ');
    await page.goto(url + '/library' + (platform === 'windows' ? '#vrc-desktop' : ''));
    await wait("document.body.dataset.ready==='yes' && document.documentElement.lang==='ja-JP'");
    assert.equal(account,'ja-JP');
    assert(!preference.pending);
    await page.eval("const s=document.getElementById('languageSelect');s.value='en-US';s.dispatchEvent(new Event('change'));return true");
    await wait("document.body.dataset.ready==='yes' && document.documentElement.lang==='en-US'");
    assert.equal(preference.value,'en-US');
    assert.equal(account,'en-US');
    await page.goto(url + '/?switch=1');
    assert.equal(await page.eval("return document.querySelector('h1').textContent"), 'VRC Library');
    assert.equal(await page.eval("return $('desktopLanguage').value"), 'en-US');
    console.log(platform, 'launcher → account → launcher passed');
  }
  assert.deepEqual(page.errors, []);
  platform = 'windows';
  await page.device({ width: 1080, height: 720 });
  for (const [index, language] of ['en-US', 'ja-JP', 'zh-CN'].entries()) {
    preference = { value: language };
    for (const name of pages) {
      const original = read('desktop/' + name + '.html').match(/<title>(.*?)<\/title>/)[1];
      const expected = index === 2 ? original : messages[original][index];
      await page.goto(url + '/' + name);
      const actual = await page.eval("return [document.documentElement.lang,document.title,document.body.scrollWidth-innerWidth]");
      assert.equal(actual[0], language, name);
      assert.equal(actual[1], expected, name);
      if (process.env.VRC_LANG_SCREENSHOTS && name==='home') {
        await sleep(600);
        writeFileSync(process.env.VRC_LANG_SCREENSHOTS+'/'+language+'.png',Buffer.from((await page.send('Page.captureScreenshot',{format:'png'})).data,'base64'));
      }
    }
  }
  assert.deepEqual(page.errors, []);
  console.log('All desktop pages have localized titles.');
  page.close();
} finally {
  if (browser) await browser.close();
  server.closeAllConnections();
  server.close();
}
