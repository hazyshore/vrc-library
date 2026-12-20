import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createServer } from 'node:http';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

const sessions = new Map();
const sends = [];
let rejectSend = true;
const server = createServer(async (req, res) => {
  const url = new URL(req.url, 'http://localhost');
  if (url.pathname === '/projects') {
    res.setHeader('Content-Type', 'text/html; charset=utf-8');
    res.end('<!doctype html><title>Projects fixture</title>');
    return;
  }
  const files = { '/ai': 'ai.html', '/face': 'face.html', '/ai-drafts.js': 'ai-drafts.js' };
  if (files[url.pathname]) {
    res.setHeader('Content-Type', url.pathname.endsWith('.js') ? 'text/javascript' : 'text/html; charset=utf-8');
    res.end(readFileSync('desktop/' + files[url.pathname]));
    return;
  }
  let raw = '';
  for await (const chunk of req) raw += chunk;
  const body = JSON.parse(raw || '{}');
  const path = body.path || url.searchParams.get('path');
  const current = sessions.get(path) || 'first';
  let data = {};
  switch (url.pathname) {
    case '/api/mod/projects': data.projects = ['A', 'B'].map(Name => ({ Name, Path: 'C:/' + Name })); break;
    case '/api/ai/config': data.providers = { deepseek: { hasKey: true, model: 'fixture' } }; break;
    case '/api/ai/job': data = { status: 'idle', events: [], session: current }; break;
    case '/api/ai/new': sessions.set(path, body.hasDraft ? 'second' : current); break;
    case '/api/ai/sessions/switch': sessions.set(path, body.id); break;
    case '/api/ai/sessions': data = { current, sessions: ['first', 'second'].map(id => ({ id, title: id })) }; break;
    case '/api/ai/chat':
    case '/api/face/ai':
      sends.push(body);
      if (rejectSend) { res.statusCode = 409; data.error = 'fixture'; }
      break;
  }
  res.setHeader('Content-Type', 'application/json');
  res.end(JSON.stringify(data));
});
await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
const base = 'http://127.0.0.1:' + server.address().port;
let browser, page;
async function waitFor(condition) {
  for (let i = 0; i < 100; i++) {
    if (await page.eval('return ' + condition)) return;
    await sleep(40);
  }
  throw new Error('未等到 ' + condition);
}
async function write(id, value) {
  await page.eval(`const input = $(${JSON.stringify(id)}); input.value = ${JSON.stringify(value)}; input.dispatchEvent(new Event('input'));`);
}
const ready = "typeof $ === 'function' && typeof chat !== 'undefined' && !!$('compose') && !$('compose').inert && chat.loaded";
const faceReady = "location.pathname === '/face' && typeof $ === 'function' && !!$('say') && !$('say').disabled";
const instruction = '  眼睛再圆一点\n下巴别动  ';
try {
  browser = await launchBrowser(9600 + Math.floor(Math.random() * 80));
  page = await openPage(browser.port);
  await page.goto(base + '/ai');
  await waitFor(ready);
  await page.eval("$('proj').value = 'C:/B'; $('proj').dispatchEvent(new Event('change'));");
  await waitFor(ready);
  await write('prompt', instruction);
  await page.eval(`
    const canvas = document.createElement('canvas'), dt = new DataTransfer();
    const blob = await new Promise(resolve => canvas.toBlob(resolve));
    dt.items.add(new File([blob], 'reference.png', {type:'image/png'}));
    $('attachFile').files = dt.files; $('attachFile').dispatchEvent(new Event('change'));
  `);
  await waitFor("!!$('attach').querySelector('img')");
  const image = await page.eval("return $('attach').querySelector('img').src");
  await page.eval("await $('newChat').onclick()");
  assert.equal(await page.eval("return $('prompt').value"), '');
  await page.eval(`$('sessionList').querySelector('[data-session="first"]').click();`);
  await waitFor("chat.session === 'first' && " + ready);
  assert.equal(await page.eval("return $('prompt').value"), instruction);
  await page.eval("$('faceBoard').click()");
  await waitFor(faceReady);
  await write('say', '嘴角微微上扬');
  await page.goto(base + '/projects');
  await page.goto(base + '/face');
  await waitFor(faceReady);
  assert.equal(await page.eval("return $('say').value"), '嘴角微微上扬');
  await page.eval("$('proj').value = 'C:/A'; $('proj').dispatchEvent(new Event('change'));");
  assert.equal(await page.eval("return $('say').value"), '');
  await page.eval("$('back').click()");
  await waitFor("location.pathname === '/ai' && !!document.getElementById('compose') && " + ready);
  assert.deepEqual(await page.eval("return [st.path, $('prompt').value, $('attach').querySelector('img')?.src]"), ['C:/B', instruction, image]);
  assert.equal(sends.length, 0);
  await page.eval('await send()');
  await page.goto(base + '/ai');
  await waitFor(ready);
  assert.deepEqual(await page.eval("return [$('prompt').value, attach.list]"), [instruction, [image]]);
  rejectSend = false;
  await page.eval('await send()');
  assert.equal(sends.at(-1).text, instruction.trim());
  assert.deepEqual(sends.at(-1).images, [image]);
  await page.goto(base + '/ai');
  await waitFor(ready);
  assert.deepEqual(await page.eval("return [$('prompt').value, attach.list]"), ['', []]);
  assert.deepEqual(page.errors, []);
  console.log('PASS: chat and face drafts survive navigation, stay scoped, and clear on successful send');
} finally {
  page?.close();
  if (browser) await browser.close();
  server.closeAllConnections();
  server.close();
}
