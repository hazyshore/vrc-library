import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdtempSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';
import { setTimeout as sleep } from 'node:timers/promises';
import { makeZip } from './fixture.mjs';

const binary = resolve(process.argv[2]);
const work = mkdtempSync(join(tmpdir(), 'vrc-desktop-stdio-'));
const root = join(work, '衣服;配饰');
const data = join(work, 'data');
const account = { name: '本地管理员', password: 'test-only:本地密码' };
const occupied = createServer();

async function withServer(info, run) {
  const child = spawn(binary, ['-desktop-local', '-desktop-stdio', '-listen', `127.0.0.1:${occupied.address().port}`,
    '-roots', root, '-data', data], { stdio: ['pipe', 'pipe', 'pipe'] });
  const exited = once(child, 'exit');
  let stderr = '';
  child.stderr.setEncoding('utf8');
  child.stderr.on('data', chunk => { stderr += chunk; });
  const lines = createInterface({ input: child.stdout })[Symbol.asyncIterator]();
  const timer = setTimeout(() => child.kill(), 30_000);
  const send = values => child.stdin.write(JSON.stringify(values) + '\n');
  const receive = async () => {
    const line = await lines.next();
    assert.ok(!line.done, `服务未返回进程消息。\n${stderr}`);
    return JSON.parse(line.value);
  };
  try {
    send(info);
    const { url, error } = await receive();
    assert.ifError(error ? new Error(error) : null);
    assert.equal(new URL(url).hostname, '127.0.0.1');
    assert.notEqual(Number(new URL(url).port), occupied.address().port);
    assert.equal(await (await fetch(new URL('healthz', url))).text(), 'vrc-library:ready');
    await run(url, send, receive);
    child.stdin.end();
    assert.deepEqual(await exited, [0, null], stderr);
  } finally {
    clearTimeout(timer);
    if (child.exitCode === null && child.signalCode === null) child.kill();
    await exited;
  }
}

async function login(url) {
  const response = await fetch(new URL('api/login', url), {
    method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' }, body: JSON.stringify(account),
  });
  assert.equal(response.status, 200, await response.text());
  return { Cookie: response.headers.get('Set-Cookie').split(';')[0] };
}

try {
  mkdirSync(root);
  writeFileSync(join(root, 'Test Outfit.zip'), makeZip(['Test Outfit.unitypackage']));
  occupied.listen(0, '127.0.0.1');
  await once(occupied, 'listening');
  await withServer({ admin: account.name, password: account.password }, async (url, send, receive) => {
    const headers = await login(url);
    send({ action: 'list' });
    assert.deepEqual((await receive()).names, [account.name]);
    const deadline = Date.now() + 12_000;
    let items = [];
    while (Date.now() < deadline && !items.length) {
      ({ items } = await (await fetch(new URL('api/items?limit=20', url), { headers })).json());
      if (!items.length) await sleep(100);
    }
    assert.equal(items.length, 1);
    assert.match(JSON.stringify(items[0]), /Test Outfit/);
    assert.ok(!readFileSync(join(data, 'accounts.json'), 'utf8').includes(account.password));
  });
  await withServer({}, async url => {
    const headers = await login(url);
    const { items } = await (await fetch(new URL('api/items?limit=20', url), { headers })).json();
    assert.equal(items.length, 1);
  });
  console.log('通过：桌面本地库的首次建库、扫描、账号保留、端口占用回退及进程退出');
} finally {
  occupied.close();
  rmSync(work, { recursive: true, force: true });
}
