import {loadQQWorld} from './fixtures.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { MaterialInbox, type GroupMaterial } from '../src/material-inbox.ts';
import { qqMediaUrl, type Transfer } from '../src/inbox-transfer.ts';
import { MockOneBot } from '@host/cortico-tests/helpers/mock-onebot.ts';
import { JsonlEventStore } from 'cortico/core/event-store.ts';
import { nullLogger } from 'cortico/core/util.ts';
import { ctx } from './fixtures.ts';
import { bridge } from '../src/sharing.ts';

const wait = async (ready: () => boolean) => {
  const end = Date.now() + 2500;
  while (!ready()) {
    if (Date.now() > end) throw Error('收件测试超时');
    await sleep(10);
  }
};
const mockTransfer = (calls: string[]): Transfer => async (url, path, _limit, _size, ext) => {
  calls.push(new URL(url).pathname);
  const bytes = Buffer.from(ext ? '504b0304' : '89504e470d0a1a0a', 'hex');
  await writeFile(path, bytes, { flag: 'wx' });
  return { bytes: bytes.length, mime: ext ? undefined : 'image/png' };
};

test('packaged QQ groups a PNG file and later ZIP by sender, despite another sender’s intervening image', async () => {
  const c = ctx({ inboxEnabled: true, inboxGroups: '10001', inboxWindowMinutes: 1 });
  const calls: string[] = [], events: unknown[] = [];
  let now = Math.floor(Date.now() / 1000) * 1000;
  const checked: string[] = [];
  const inbox = new MaterialInbox(c.cfg, c.dataDir, mockTransfer(calls), () => now, {
    checkBooth: async id => { checked.push(id); return true; },
    ready: () => bridge()?.status?.().connected === true,
    notify: async (account, group, message) => await bridge()?.notifyLibraryInbox?.(account, group, message) ?? false,
  });
  const mock = new MockOneBot({ port: 0, selfId: 70001 });
  const port = await mock.start();
  const def = (await loadQQWorld('paced')).default;
  const qq = def.create({ cfg: { ...def.defaults(), enabled: true, wsUrl: `ws://127.0.0.1:${port}`,
    groups: [{ id: 10001, enabled: true }] }, dataDir: c.dataDir, timezone: 'UTC', secret: () => '', persist: () => {} });
  const store = new JsonlEventStore({ dataDir: c.dataDir, run: 'test', timezone: 'UTC' });
  mock.setActionHandler('get_group_file_url', p => ({ data: { url: `https://gchat.qpic.cn/${p.file_id}` } }));
  const group = { self_id: 70001, group_id: 10001 };
  const notice = (sender: number, id: string, name: string, size: number) => mock.emitRaw({ ...group,
    post_type: 'notice', notice_type: 'group_upload', time: now / 1000, user_id: sender, file: { id, name, size, busid: 102 } });
  try {
    await inbox.start();
    await qq.start({ log: nullLogger(), store, blob: () => null, modelFacts: { accepts: () => false },
      drainPendingEvents: async () => [], pushEvent: async (e: unknown) => { events.push(e); return e; } });
    await qq.waitReady(3000);
    notice(50001, 'original-cover', '8829058.png', 8);
    mock.emitRaw({ ...group, post_type: 'message', message_type: 'group', user_id: 50001, time: now / 1000, message_id: 22221,
      message: [{ type: 'file', data: { file_id: 'same-cover-message', name: '8829058.png', file_size: 8 } }] });
    mock.emitRaw({ ...group, post_type: 'message', message_type: 'group', user_id: 50002, time: now / 1000, message_id: 22222,
      message: [{ type: 'image', data: { url: 'https://gchat.qpic.cn/walrus' } }] });
    notice(50001, 'archive-id', 'Scaled Maid.zip', 4);
    notice(50001, 'archive-id', 'Scaled Maid.zip', 4);
    await wait(() => inbox.state().entries.some(e => e.state === 'queued'));
    assert.deepEqual(calls, []);
    now += 61_000;
    await inbox.drain();
    const [saved] = inbox.state().entries;
    assert.equal(inbox.state().entries.length, 1);
    assert.equal(saved?.state, 'saved');
    assert.equal(saved?.covers, 1);
    assert.deepEqual(calls, ['/archive-id', '/original-cover', '/same-cover-message']);
    assert.equal(saved?.boothId, '8829058');
    assert.deepEqual((await readdir(join(inbox.directory, saved!.folder!))).sort(), ['BOOTH-8829058.png', 'Scaled Maid.zip']);
    assert.deepEqual(checked, ['8829058']);
    assert.equal(mock.outbox.length, 0);
    assert.deepEqual(events, []);
    const metadata = await readFile(join(c.dataDir, 'vrc-library', 'qq-inbox-receipts.json'), 'utf8');
    assert.doesNotMatch(metadata, /https?:|original-cover/);
    const published = join(inbox.directory, '.qq-published');
    await mkdir(published);
    await writeFile(join(published, saved!.folder!.slice(3, 27)), '');
    await inbox.drain();
    await inbox.drain();
    assert.equal(mock.outbox.length, 1);
    assert.equal(mock.outbox[0]?.params.group_id, 10001);
    assert.match(JSON.stringify(mock.outbox[0]?.params.message), /已入库.*8829058.*已有同号/);
    assert.equal(inbox.state().entries[0]?.notice, 'sent');
  } finally {
    await inbox.stop();
    await qq.stop();
    await mock.close();
    await rm(c.dataDir, { recursive: true, force: true });
  }
});

for (const order of ['images then archive', 'archive then images', 'images, archive, archive, images', 'archive, images, images, archive']) {
  test(`consecutive uploads pair in order (${order}) across separate drains`, async () => {
    const c = ctx({ inboxEnabled: true, inboxGroups: '10001', inboxWindowMinutes: 3 });
    const calls: string[] = [], checked: string[] = [];
    const started = Date.now();
    let now = started;
    const window = 180_000;
    const inbox = new MaterialInbox(c.cfg, c.dataDir, mockTransfer(calls), () => now, {
      checkBooth: async code => { checked.push(code); return code === '8956245'; },
    });
    const emit = (key: string, name: string, seconds: number, source: GroupMaterial['source'] = 'notice') => {
      now = started + seconds * 1000;
      inbox.accept({ account: '70001', group: '10001', sender: '50001', key, name, time: now, source,
        messageId: source === 'message' ? key : '', image: false, size: name.endsWith('.zip') ? 4 : 8,
        allowed: () => true, getUrl: async () => `https://gchat.qpic.cn/${key}` });
    };
    const mixed = order.includes(',');
    const items = mixed ? [
      { item: 'BunnyTre', key: 'bunny-tre', code: '9055074', at: 0 },
      // The second ID is a fixture, independent of what was posted to QQ.
      { item: 'Mochi Sailor', key: 'mochi-sailor', code: '9001234', at: 10 },
    ] : [
      { item: 'Opaline', key: 'opaline', code: '9012345', at: 0 },
      { item: 'P.E DAYS📣', key: 'pe-days', code: '9064775', at: 14 },
      { item: 'DRIFTER (FULLSET)', key: 'drifter', code: '8956245', at: 64 },
    ];
    try {
      await inbox.start();
      for (const [i, { item, key, code, at }] of items.entries()) {
        const archiveFirst = mixed ? (order.startsWith('archive') === (i === 0)) : order.startsWith('archive');
        const archive = () => emit(key, item + '.zip', at + (archiveFirst ? 0 : 3));
        if (archiveFirst) archive();
        emit(key + '-cover', code + '.png', at + (archiveFirst ? 3 : 0));
        emit(key + '-same-picture', code + '.png', at + (archiveFirst ? 4 : 1), 'message');
        if (!archiveFirst) archive();
      }
      for (const { item, key, code, at } of items) {
        now = started + at * 1000 + window + 5000;
        await inbox.drain();
        const receipt = inbox.state().entries.find(row => row.name === item + '.zip');
        assert.equal(receipt?.state, 'saved');
        assert.equal(receipt.boothId, code);
        assert.equal(receipt.covers, 1);
        assert.equal(receipt.ambiguous, 0);
        assert.equal(receipt.existed, code === '8956245');
        assert.deepEqual((await readdir(join(inbox.directory, receipt.folder!))).sort(), [`BOOTH-${code}.png`, `${item}.zip`]);
        assert.deepEqual(calls.slice(-3), [`/${key}`, `/${key}-cover`, `/${key}-same-picture`]);
      }
      assert.deepEqual(checked, items.map(item => item.code));
    } finally { await inbox.stop(); await rm(c.dataDir, { recursive: true, force: true }); }
  });
}

test('conflicting original picture numbers do not set a BOOTH number for the archive', async () => {
  const c = ctx({ inboxEnabled: true, inboxGroups: '10001', inboxWindowMinutes: 1 });
  const calls: string[] = [];
  let now = Date.now();
  const inbox = new MaterialInbox(c.cfg, c.dataDir, mockTransfer(calls), () => now, {
    checkBooth: async () => { assert.fail('No BOOTH lookup is expected'); },
  });
  try {
    await inbox.start();
    for (const [key, name] of [['a', '8956245.png'], ['b', '9064775.png'], ['archive', 'Asset.zip']]) {
      inbox.accept({ account: '70001', group: '10001', sender: '50001', key, name, time: now,
        source: 'notice', messageId: '', image: false, size: name.endsWith('.zip') ? 4 : 8,
        allowed: () => true, getUrl: async () => `https://gchat.qpic.cn/${key}` });
      now += 1000;
    }
    now += 61_000;
    await inbox.drain();
    const [receipt] = inbox.state().entries;
    assert.equal(receipt?.boothId, undefined);
    assert.equal(receipt?.covers, 1);
    assert.match(receipt?.detail ?? '', /多个不同的 BOOTH 号/);
    assert.deepEqual((await readdir(join(inbox.directory, receipt!.folder!))).sort(), ['Asset.png', 'Asset.zip']);
  } finally { await inbox.stop(); await rm(c.dataDir, { recursive: true, force: true }); }
});

test('different archives stay separate and an ambiguous cover is never downloaded', async () => {
  const c = ctx({ inboxEnabled: true, inboxGroups: '10001', inboxWindowMinutes: 1 });
  const calls: string[] = [];
  let now = Date.now(), allowed = true;
  const inbox = new MaterialInbox(c.cfg, c.dataDir, mockTransfer(calls), () => now);
  const event = (key: string, name: string, patch: Partial<GroupMaterial> = {}): GroupMaterial => ({
    account: '70001', group: '10001', sender: '50001', key, name, time: now, source: 'message', messageId: key,
    image: false, size: 4, allowed: () => allowed, getUrl: async () => `https://gchat.qpic.cn/${key}`, ...patch,
  });
  try {
    await inbox.start();
    inbox.accept(event('cover', 'cover.png'));
    inbox.accept(event('a', '第一包.zip'));
    inbox.accept(event('b', '第二包.zip'));
    inbox.accept(event('other-group', '其他.zip', { group: '10002' }));
    inbox.accept(event('too-large', '超限.zip', { size: 3 * 1024 ** 3 }));
    now += 61_000;
    await inbox.drain();
    assert.deepEqual(calls, ['/a', '/b']);
    assert.equal(inbox.state().entries.filter(e => e.state === 'saved' && e.covers === 0 && e.ambiguous === 1).length, 2);
    assert.equal(inbox.state().entries.find(e => e.name === '超限.zip')?.state, 'failed');
    inbox.accept(event('blocked', '撤回权限.zip'));
    now += 61_000;
    allowed = false;
    await inbox.drain();
    assert.deepEqual(calls, ['/a', '/b']);
    assert.equal(inbox.state().entries.find(e => e.name === '撤回权限.zip')?.state, 'failed');
  } finally { await inbox.stop(); await rm(c.dataDir, { recursive: true, force: true }); }
});

test('only HTTPS QQ media endpoints can receive downloader requests', () => {
  assert.equal(qqMediaUrl('http://multimedia.nt.qq.com.cn/download').protocol, 'https:');
  for (const input of ['file:///etc/passwd', 'https://qq.com.evil.test/', 'https://127.0.0.1/', 'https://gchat.qpic.cn:444/', 'https://user@gchat.qpic.cn/']) {
    assert.throws(() => qqMediaUrl(input));
  }
});
