import {loadQQWorld} from './fixtures.ts';
import test from 'node:test';
import assert from 'node:assert/strict';
import { rm } from 'node:fs/promises';
import { setTimeout as delay } from 'node:timers/promises';
import { MockOneBot } from '@host/cortico-tests/helpers/mock-onebot.ts';
import { JsonlEventStore } from 'cortico/core/event-store.ts';
import { nullLogger } from 'cortico/core/util.ts';
import { LibraryWorld } from '../src/world.ts';
import { ctx, INFO, ITEM, NOW } from './fixtures.ts';

test('group image search uses a direct or same-group quoted original filename via the packaged QQ adapter', async () => {
  const config = ctx();
  const mock = new MockOneBot({ port: 0, selfId: 70001 });
  const port = await mock.start();
  const def = (await loadQQWorld('paced')).default;
  const qq = def.create({
    cfg: { ...def.defaults(), enabled: true, wsUrl: `ws://127.0.0.1:${port}`,
      groups: [{ id: 10001, enabled: true }, { id: 10003, enabled: true }] },
    dataDir: config.dataDir, timezone: 'UTC', secret: () => '', persist: () => {},
  });
  const store = new JsonlEventStore({ dataDir: config.dataDir, run: 'test', timezone: 'UTC' });
  const queries: unknown[] = [];
  const covers: string[] = [];
  const lib = new LibraryWorld(config, async url => {
    if (url.pathname.endsWith('/info')) return INFO;
    assert.ok(url.pathname.endsWith('/search'));
    queries.push(url.searchParams.get('query'));
    if (url.searchParams.get('query') === 'KUMA LUNCH') {
      return { items: [{ ...ITEM, title: 'KUMA LUNCH' }], total: 1, nextCursor: null, asOf: NOW(), scanning: false };
    }
    return { items: [
      { ...ITEM, title: 'BunnyTre 完整版', sourceUrl: 'https://booth.pm/ja/items/9055074' },
      { ...ITEM, id: 'asset_002', title: 'BunnyTre 旧版', sourceUrl: 'https://booth.pm/ja/items/9055074' },
    ], total: 2, nextCursor: null, asOf: NOW(), scanning: false };
  }, undefined, async url => { covers.push(url); return ['KUMA LUNCH']; });
  const emit = (id: number, text: string, segments: { type: string; data: Record<string, unknown> }[], group = 10001) => {
    mock.emitGroupMessage({ group_id: group, user_id: 50001, message_id: id, segments: [
      { type: 'at', data: { qq: '70001' } }, { type: 'text', data: { text } }, ...segments,
    ] });
  };
  const reply = async (count: number) => {
    const end = Date.now() + 5000;
    while (mock.outbox.length < count) {
      if (Date.now() > end) assert.fail('QQ image search timed out');
      await delay(10);
    }
    assert.equal(mock.outbox[count - 1].params.group_id, 10001);
    return JSON.stringify(mock.outbox[count - 1].params.message);
  };
  try {
    await qq.start({ log: nullLogger(), store, blob: () => null, modelFacts: { accepts: () => false },
      drainPendingEvents: async () => [], pushEvent: async (event: any) => store.append(event) });
    await qq.waitReady(3000);
    await lib.start();
    mock.setMockMsg('22221', { group_id: 10001, message_id: 22221, user_id: 50002,
      message: [{ type: 'file', data: { file: '9055074.png', file_id: 'qq-file' } }] });
    mock.setMockMsg('22222', { group_id: 99999, message_id: 22222, user_id: 50002,
      message: [{ type: 'image', data: { file: '9055074.png' } }] });
    const image = { type: 'image', data: { file: '9055074.png', url: 'https://fixture.invalid/never-download' } };
    emit(11111, '搜素材', [image]);
    assert.match(await reply(1), /9055074.*BunnyTre 完整版.*BunnyTre 旧版/);
    emit(11112, '搜这个', [{ type: 'reply', data: { id: '22221' } }]);
    assert.match(await reply(2), /9055074.*asset_001.*asset_002/);
    emit(11113, '搜这个', [{ type: 'reply', data: { id: '22222' } }]);
    assert.match(await reply(3), /请附上商品图/);
    emit(11114, '搜素材', [{ type: 'image', data: { url: 'https://gchat.qpic.cn/cover-fixture' } }]);
    assert.match(await reply(4), /按封面标题「KUMA LUNCH」.*候选.*asset_001/);
    assert.equal(lib.selections.get({ conversation: 'group:10001', userId: '50001' })?.items.length, 0);
    mock.setMockMsg('22223', { group_id: 10001, message_id: 22223, user_id: 50002,
      message: [{ type: 'file', data: { file: 'art.png', file_id: 'cover-original' } }] });
    mock.setActionHandler('get_group_file_url', args => {
      assert.equal(args.group_id, 10001);
      assert.equal(args.file_id, 'cover-original');
      return { data: { url: 'https://gchat.qpic.cn/original-fixture' } };
    });
    emit(11117, '搜这个', [{ type: 'reply', data: { id: '22223' } }]);
    assert.match(await reply(5), /按封面标题「KUMA LUNCH」.*候选/);
    emit(11115, '搜素材', [image], 10003);
    mock.emitGroupMessage({ group_id: 10001, message_id: 11116, user_id: 50001,
      segments: [{ type: 'text', data: { text: '搜素材' } }, image] });
    await delay(60);
    assert.equal(mock.outbox.length, 5);
    assert.deepEqual(covers, ['https://gchat.qpic.cn/cover-fixture', 'https://gchat.qpic.cn/original-fixture']);
    assert.deepEqual(queries, ['https://booth.pm/ja/items/9055074', 'KUMA LUNCH']);
    assert.equal(store.latestCursor(), 0);
  } finally {
    await lib.stop();
    await qq.stop();
    await mock.close();
    await rm(config.dataDir, { recursive: true, force: true });
  }
});
