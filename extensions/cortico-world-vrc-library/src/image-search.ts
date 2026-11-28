import { list, type LibraryConfig } from './config.ts';
import type { LibraryClient } from './client.ts';
import { boothFromName } from './material-inbox.ts';
import { boothReference, page } from './protocol.ts';
import type { Selections } from './selections.ts';
import { CoverReadError, type ReadCover } from './cover-reader.ts';

interface Attachment { name: string; getUrl?: () => Promise<string | undefined> }

interface CommandRequest {
  messageId: string;
  account: string;
  conversation: string;
  userId: string;
  text: string;
  segments: { type: string; data: Record<string, unknown> }[];
}

interface CommandBridge {
  register(handler: {
    id: string;
    accepts: (request: CommandRequest) => boolean;
    execute: (request: CommandRequest) => Promise<void>;
    help: { title: string; aliases: string[]; entries: string[]; examples: string[]; status: string };
  }): () => void;
  imageNames?(request: CommandRequest): Promise<string[]>;
  imageAttachments?(request: CommandRequest): Promise<Attachment[]>;
  send(request: CommandRequest, text: string): Promise<string[]>;
}

const commandKey = Symbol.for('coopanion.qq.commands.v1');
const command = /^\s*(?:搜素材|搜这个|查这个|以图搜素材|按图搜素材)[。！!？?]?\s*$/u;
const limit = 10;

export class GroupImageSearch {
  private bridge?: CommandBridge;
  private disconnect?: () => void;
  private controller?: AbortController;
  private reading = 0;

  constructor(private cfg: LibraryConfig, private client: LibraryClient, private selections: () => Selections,
    private readCover: ReadCover, private onReadFailure: (stage: string, status?: number) => void) {}

  connect() {
    const b = (globalThis as Record<symbol, unknown>)[commandKey] as CommandBridge | undefined;
    if (this.bridge === b) return;
    this.stop();
    this.bridge = b;
    if (!b?.imageNames) return;
    const controller = this.controller = new AbortController();
    this.disconnect = b.register({
      id: 'vrclibrary',
      help: {
        title: 'VRC 素材库',
        aliases: ['素材库', '搜素材'],
        entries: ['在已开放查询的群里 @ 机器人。带图发「搜素材」，或引用商品图回复「搜这个」。'],
        examples: ['附图 @霁雪 搜素材', '引用 9055074.png，回复 @霁雪 搜这个'],
        status: '按 BOOTH 号或封面标题查素材',
      },
      accepts: r => r.conversation.startsWith('group:') && command.test(r.text) &&
        r.segments.some(segment => segment.type === 'at' && String(segment.data?.qq) === r.account),
      execute: r => this.search(b, r, controller.signal),
    });
  }

  stop() {
    this.controller?.abort();
    this.disconnect?.();
    this.disconnect = undefined;
    this.bridge = undefined;
  }

  private async search(b: CommandBridge, r: CommandRequest, signal: AbortSignal) {
    const allowed = () => !signal.aborted && list(this.cfg.queryConversations).includes(r.conversation);
    if (!allowed()) return;
    const reply = async (text: string) => { if (allowed()) await b.send(r, text); };
    const request = { messageId: r.messageId, conversation: r.conversation, userId: r.userId, deliveredAt: Date.now() };
    this.selections().remember(request, []);
    let images: Attachment[];
    try {
      images = b.imageAttachments ? await b.imageAttachments(r) : (await b.imageNames!(r)).map(name => ({ name }));
    } catch {
      return reply('读取 QQ 引用图片失败。请引用原图，或把原图作为文件发出后再查。');
    }
    if (!allowed()) return;
    if (!images.length) return reply('请附上商品图，或引用原图后回复「@霁雪 搜这个」。');
    const ids = [...new Set(images.flatMap(image => boothFromName(image.name) ?? []))];
    if (ids.length > 1) return reply('这些图片文件名带有不同的 BOOTH 号，请引用其中一张图来查。');
    const ref = boothReference(ids[0]);
    if (!ref) {
      if (images.length !== 1) return reply('请单独发一张商品图，或引用其中一张来查。');
      return this.searchByCover(images[0], allowed, reply, signal);
    }

    let result: ReturnType<typeof page>;
    try {
      result = page(await this.client.query('search', { query: ref.url, limit: String(limit) }, signal), limit, ref.url);
    } catch {
      return reply(`BOOTH #${ref.id} 查询失败，请稍后再试。`);
    }
    if (!allowed()) return;
    const matches = result.items.filter(item => item.boothId === ref.id);
    if (!matches.length) {
      if (result.scanning) return reply(`BOOTH #${ref.id} 暂无匹配，素材库正在扫描，可以稍后再查。`);
      if (result.lookup?.status === 'unverified') return reply(`素材库暂未确认 BOOTH #${ref.id} 的匹配项。`);
      return reply(`当前可见素材中没有 BOOTH #${ref.id}。`);
    }

    const heading = `BOOTH #${ref.id} · 找到 ${result.total} 份素材`;
    const results = matches.map(({ title, id }, i) => `${i + 1}. ${title.replace(/\s+/gu, ' ').trim()}（素材 ID ${id}）`);
    const more = result.nextCursor ? ['只显示前 10 份。'] : [];
    await b.send(r, [heading, ...results, ...more].join('\n'));
    if (allowed()) this.selections().remember(request, matches, result.total);
  }

  private async searchByCover(image: Attachment, allowed: () => boolean,
    reply: (text: string) => Promise<void>, signal: AbortSignal) {
    if (!image.getUrl) return reply('当前 QQ 适配插件未提供原图，请直接发商品名或 BOOTH 号。');
    if (this.reading >= 2) return reply('正在读取其他封面，请稍后再试。');
    let titles: string[];
    this.reading++;
    try {
      const url = await image.getUrl();
      if (!allowed()) return;
      if (!url) return reply('QQ 没有返回可读取的原图，请重新发送商品图。');
      titles = await this.readCover(url, signal);
    } catch (error) {
      if (!allowed()) return;
      const stage = error instanceof CoverReadError ? error.stage : 'unknown';
      this.onReadFailure(stage, error instanceof CoverReadError ? error.status : undefined);
      const message = stage === 'download' ? 'QQ 原图下载失败，请重新发送商品图。'
        : stage === 'configuration' ? '当前视觉模型配置不可用，可以直接发商品名查库。'
        : stage === 'model' ? '视觉模型暂时无法处理这张图，可以直接发商品名查库。'
        : stage === 'output' ? '视觉模型没有返回可用的封面标题，可以直接发商品名查库。'
        : '这次没能读取封面，可以重新发图或直接发商品名。';
      return reply(message);
    } finally {
      this.reading--;
    }
    if (!allowed()) return;
    if (!titles.length) return reply('封面上没读到商品标题。请发标题清楚的商品图，或直接发商品名。');
    try {
      for (const title of titles) {
        if (!allowed()) return;
        const result = page(await this.client.query('search', { query: title, limit: '6' }, signal), 6);
        if (!result.items.length) continue;
        const results = result.items.map(({ title, id, boothId }, i) =>
          `${i + 1}. ${title.replace(/\s+/gu, ' ').trim()}（${boothId ? `BOOTH #${boothId} · ` : ''}素材 ID ${id}）`);
        return reply([`按封面标题「${title}」查到这些候选，请确认是哪一份。`, ...results].join('\n'));
      }
      return reply(`从封面读到「${titles[0]}」，当前可见素材中没有搜到这个标题。`);
    } catch {
      return reply(`从封面读到「${titles[0]}」，素材库查询失败，请稍后再试。`);
    }
  }
}
