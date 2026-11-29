import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

// 按旧会话里的原文回放，用独立地址模拟连接的素材库。
const reply = [
  '- [★Sugar Twin Hair★（免费，BOOTH 8715478）](vrclib:704f12ac55edeefb)',
  '- [[Shinano] Frill Bikini](vrclib:item/abc-123)',
  '',
  '| 素材 | BOOTH |', '| --- | --- |',
  '| [Ring Twintail Hair](vrclib:8fead208db4b7066) | 6673957 |',
  '',
  '`[示例](vrclib:example)` 和 [其他路径](vrclib:folder/example)',
].join('\n');
const library = createServer((_req, res) => res.end('fixture'));
await new Promise(resolve => library.listen(0, '127.0.0.1', resolve));
const base = 'http://127.0.0.1:' + library.address().port + '/library/';
const desktop = createServer((req, res) => {
  const url = new URL(req.url, 'http://localhost');
  if (url.pathname === '/ai' || url.pathname === '/ai-drafts.js') {
    const html = url.pathname === '/ai';
    res.setHeader('Content-Type', html ? 'text/html; charset=utf-8' : 'text/javascript');
    res.end(readFileSync(html ? 'desktop/ai.html' : 'desktop/ai-drafts.js'));
    return;
  }
  const data = {
    '/api/mod/projects': { projects: [{ Path: 'C:/Fixture', Name: 'Fixture' }] },
    '/api/ai/sessions': { current: 'old', sessions: [{ id: 'old', title: '旧会话' }] },
    '/api/ai/job': { status: 'idle', session: 'old', events: [{ seq: 1, kind: 'text', text: reply }] },
    '/api/ai/booth-items': url.searchParams.get('ids') ? { items: [] } : { server: base },
  };
  res.setHeader('Content-Type', 'application/json');
  res.end(JSON.stringify(data[url.pathname] || {}));
});
await new Promise(resolve => desktop.listen(0, '127.0.0.1', resolve));
let browser, page;
try {
  browser = await launchBrowser(9400 + Math.floor(Math.random() * 80));
  page = await openPage(browser.port);
  await page.goto('http://127.0.0.1:' + desktop.address().port + '/ai');
  for (let i = 0; i < 100 && !await page.eval("return !!document.querySelector('#chat .md')"); i++) await sleep(40);
  assert.deepEqual(await page.eval("return [...document.querySelectorAll('#chat a')].map(a => [a.textContent, a.dataset.libItem])"), [
    ['★Sugar Twin Hair★（免费，BOOTH 8715478）', '704f12ac55edeefb'],
    ['[Shinano] Frill Bikini', 'abc-123'],
    ['Ring Twintail Hair', '8fead208db4b7066'],
  ]);
  assert.equal(await page.eval("return document.querySelector('#chat code').textContent"), '[示例](vrclib:example)');
  await page.eval("document.querySelector('#chat td a').click()");
  const target = base + '?item=8fead208db4b7066#vrc-desktop';
  for (let i = 0; i < 100 && (await page.send('Page.getFrameTree')).frameTree.frame.url !== target.split('#')[0]; i++) await sleep(40);
  assert.equal(await page.eval('return location.href'), target);
  assert.deepEqual(page.errors, []);
  console.log('PASS: saved replies render short and canonical library links and open the connected library');
} finally {
  page?.close();
  if (browser) await browser.close();
  for (const server of [desktop, library]) { server.closeAllConnections(); server.close(); }
}
