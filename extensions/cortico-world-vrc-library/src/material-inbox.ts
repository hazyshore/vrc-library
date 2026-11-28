import { createHash } from 'node:crypto';
import { chmod, lstat, mkdir, mkdtemp, readFile, readdir, rename, rm, statfs, writeFile } from 'node:fs/promises';
import { extname, isAbsolute, join } from 'node:path';
import { list, type LibraryConfig } from './config.ts';
import { archiveExt, pictureExt, transfer, type Transfer } from './inbox-transfer.ts';

const key = Symbol.for('coopanion.vrclibrary.group-material.v1');
const MiB = 1024 ** 2;
const maxCover = 10 * MiB;
const coverLimit = 4;
const reserve = 512 * MiB;
const extensions = new Map([['image/png', '.png'], ['image/jpeg', '.jpg'], ['image/gif', '.gif'], ['image/webp', '.webp']]);

export interface GroupMaterial {
  account: string;
  group: string;
  sender: string;
  key: string;
  time: number;
  source: 'message' | 'notice';
  messageId: string;
  image: boolean;
  name: string;
  size: number;
  getUrl(): Promise<string>;
  allowed(): boolean;
}

type Item = GroupMaterial & { id: string; ext: string; until: number; window: number; directory: string };
type Receipt = {
  id: string; group: string; sender: string; name: string; at: string;
  state: 'queued' | 'downloading' | 'saved' | 'failed';
  covers?: number; ambiguous?: number; bytes?: number; folder?: string; detail?: string;
  account?: string; directory?: string; boothId?: string; existed?: boolean;
  published?: boolean; notice?: 'attempted' | 'sent' | 'failed' | 'skipped';
};

type InboxHooks = {
  checkBooth?(id: string, signal: AbortSignal): Promise<boolean | undefined>;
  ready?(): boolean;
  notify?(account: string, group: string, message: string): Promise<boolean>;
};
const scope = (v: GroupMaterial) => `${v.account}/${v.group}/${v.sender}`;
const markerId = (id: string) => id.replace(/[0-9a-f]/g, hex => String.fromCharCode(97 + parseInt(hex, 16)));
export function boothFromName(name: string) {
  const explicit = name.match(/\bbooth[\s_#:-]*([1-9]\d{3,8})(?!\d)/i)?.[1];
  const leading = name.match(/^([1-9]\d{3,8})(?=[\s._-])/u)?.[1];
  return explicit ?? (leading && !/^(?:19|20)\d{6}$/.test(leading) ? leading : undefined);
}
function uniqueBooth(codes: Set<string>) {
  return codes.size === 1 ? codes.values().next().value : undefined;
}
const fileStem = (name: string) => name.slice(0, name.length - extname(name).length).normalize('NFC').toLowerCase();

type CoverMatch = { id: string; image: GroupMaterial; code?: string; choices: Item[]; owner?: Item };
type Upload = { first: number; last: number; item: Item } |
  { first: number; last: number; covers: CoverMatch[]; code?: string };

function matchUploadOrder(uploads: Upload[]) {
  // A complete sequence has one archive and one cover run per adjacent pair.
  // The direction can switch between pairs. Ties between uploads don't establish their order.
  if (uploads.length % 2 || uploads.some((upload, i) => i > 0 && uploads[i - 1].last >= upload.first)) return;
  const proposals: Array<{ cover: CoverMatch; owner: Item }> = [];
  for (let i = 0; i < uploads.length; i += 2) {
    const [first, second] = [uploads[i], uploads[i + 1]];
    const owner = 'item' in first ? first.item : 'item' in second ? second.item : undefined;
    const covers = 'covers' in first ? first.covers : 'covers' in second ? second.covers : undefined;
    if (!owner || !covers || covers.some(cover => !cover.choices.includes(owner))) return;
    for (const cover of covers) proposals.push({ cover, owner });
  }
  for (const { cover, owner } of proposals) cover.owner = owner;
}

function matchCovers(archives: Item[], images: Iterable<[string, GroupMaterial]>): CoverMatch[] {
  const matches: CoverMatch[] = [];
  for (const [id, image] of images) {
    const nearby = archives.filter(item => Math.abs(item.time - image.time) <= item.window);
    if (!nearby.length) continue;
    const code = boothFromName(image.name);
    const sameMessage = nearby.filter(item => item.messageId && item.messageId === image.messageId);
    const compatible = nearby.filter(item => {
      const archiveCode = boothFromName(item.name);
      return !code || !archiveCode || archiveCode === code;
    });
    const sameBooth = compatible.filter(item => code && boothFromName(item.name) === code);
    const sameStem = compatible.filter(item => image.name && fileStem(item.name) === fileStem(image.name));
    const choices = [sameMessage, sameBooth, sameStem, compatible].find(items => items.length) ?? [];
    matches.push({ id, image, code, choices, owner: choices.length === 1 ? choices[0] : undefined });
  }

  const timeline = [
    ...archives.map(item => ({ time: item.time, item, cover: undefined })),
    ...matches.filter(match => match.choices.length).map(cover => ({ time: cover.image.time, item: undefined, cover })),
  ].sort((a, b) => a.time - b.time);
  const maxGap = Math.max(...archives.map(item => item.window));
  let uploads: Upload[] = [];
  for (const event of timeline) {
    let previous = uploads.at(-1);
    if (previous && event.time - previous.last > maxGap) {
      matchUploadOrder(uploads);
      uploads = [];
      previous = undefined;
    }
    if (event.item) {
      uploads.push({ first: event.time, last: event.time, item: event.item });
      continue;
    }
    const cover = event.cover!;
    if (previous && 'covers' in previous && (!previous.code || !cover.code || previous.code === cover.code)) {
      previous.last = event.time;
      previous.covers.push(cover);
      previous.code ??= cover.code;
    } else {
      uploads.push({ first: event.time, last: event.time, covers: [cover], code: cover.code });
    }
  }
  matchUploadOrder(uploads);
  return matches;
}
const safePart = (name: string) => Array.from(name.normalize('NFC')
  .replace(/[<>:"/\\|?*\p{Cc}\p{Cf}]/gu, '_').replace(/^[. ]+|[. ]+$/g, '')).slice(0, 46).join('') || '素材';
const bounded = (n: number, min: number, max: number, fallback: number) => Number.isInteger(n) && n >= min && n <= max ? n : fallback;

export class MaterialInbox {
  private images = new Map<string, GroupMaterial>();
  private usedImages = new Set<string>();
  private anchors = new Map<string, Item>();
  private pending = new Map<string, Item>();
  private receipts = new Map<string, Receipt>();
  private task?: Promise<void>;
  private timer?: ReturnType<typeof setInterval>;
  private controller = new AbortController();
  private consumer = (item: GroupMaterial) => this.accept(item);
  private active = false;

  constructor(private cfg: LibraryConfig, private dataDir: string, private fetchFile: Transfer = transfer,
    private now = Date.now, private hooks: InboxHooks = {}) {}

  get directory() { return this.cfg.inboxDirectory?.trim() || join(this.dataDir, 'vrc-library', 'qq-inbox'); }
  private get window() { return bounded(this.cfg.inboxWindowMinutes, 1, 30, 10) * 60_000; }
  private get fileLimit() { return bounded(this.cfg.inboxMaxFileMiB, 1, 8192, 2048) * MiB; }
  private get quota() { return bounded(this.cfg.inboxQuotaGiB, 1, 2048, 20) * 1024 * MiB; }
  private get journal() { return join(this.dataDir, 'vrc-library', 'qq-inbox-receipts.json'); }

  async start() {
    if (this.active) return;
    this.active = true;
    this.controller = new AbortController();
    try {
      const saved = JSON.parse(await readFile(this.journal, 'utf8')) as Receipt[];
      for (const row of saved.slice(-100)) this.receipts.set(row.id, row);
    } catch { /* fresh inbox, or receipts unavailable */ }
    if (!this.active) return;
    (globalThis as Record<symbol, unknown>)[key] = this.consumer;
    this.timer = setInterval(() => { void this.drain().catch(() => {}); }, 5000);
    this.timer.unref();
  }

  async stop() {
    this.active = false;
    const registry = globalThis as Record<symbol, unknown>;
    if (registry[key] === this.consumer) delete registry[key];
    clearInterval(this.timer);
    this.controller.abort();
    await this.task;
    this.pending.clear();
    this.anchors.clear();
    this.images.clear();
    this.usedImages.clear();
  }

  private allowed(item: GroupMaterial) {
    return this.active && this.cfg.inboxEnabled === true && list(this.cfg.inboxGroups ?? '').includes(item.group) && item.allowed();
  }

  state() {
    return { enabled: this.cfg.inboxEnabled === true, groups: list(this.cfg.inboxGroups ?? ''), directory: this.directory,
      windowMinutes: this.window / 60_000, entries: [...this.receipts.values()].reverse().slice(0, 100) };
  }

  private setReceipt(item: Item, update: Partial<Receipt> & Pick<Receipt, 'state'>) {
    this.receipts.delete(item.id);
    this.receipts.set(item.id, { id: item.id, group: item.group, sender: item.sender,
      name: item.name, at: new Date(item.time).toISOString(), ...update });
    while (this.receipts.size > 100) this.receipts.delete(this.receipts.keys().next().value!);
  }

  accept(event: GroupMaterial) {
    if (!this.allowed(event) || !isAbsolute(this.directory)) return;
    const now = this.now();
    if (!Number.isSafeInteger(event.time) || Math.abs(now - event.time) > this.window) return;
    const ext = extname(event.name).toLowerCase();
    const id = createHash('sha256').update(`${scope(event)}/${event.key}`).digest('hex').slice(0, 24);
    if (event.image || pictureExt.has(ext)) {
      if (event.size > maxCover) return;
      const previous = this.images.get(id);
      if (previous) {
        if (!previous.messageId && event.messageId) previous.messageId = event.messageId;
        return;
      }
      this.images.set(id, event);
      while (this.images.size > 512) this.forgetImage(this.images.keys().next().value!);
      return;
    }
    if (!archiveExt.has(ext) || this.receipts.get(id)?.state === 'saved') return;
    const existing = this.anchors.get(id);
    if (existing) {
      if (!existing.messageId && event.messageId) existing.messageId = event.messageId;
      return;
    }
    // Some NapCat versions emit both a message segment and a group_upload notice for one upload.
    const duplicate = [...this.anchors.values()].find(v => scope(v) === scope(event) && v.source !== event.source &&
        v.name === event.name && v.size === event.size && v.size > 0 && Math.abs(v.time - event.time) <= 3000);
    if (duplicate) {
      if (!duplicate.messageId && event.messageId) duplicate.messageId = event.messageId;
      return;
    }
    const item = { ...event, id, ext, window: this.window, until: now + this.window, directory: this.directory };
    if (this.pending.size >= 24 || event.size > this.fileLimit) {
      this.setReceipt(item, { state: 'failed', detail: this.pending.size >= 24 ? '收件队列已满，请稍后重发。' : '超过单个压缩包大小上限。' });
      return;
    }
    this.anchors.set(id, item);
    this.pending.set(id, item);
    this.setReceipt(item, { state: 'queued', detail: '等待同一发送者的封面。' });
  }

  drain() {
    if (!this.active) return Promise.resolve();
    return this.task ??= this.process().finally(() => { this.task = undefined; });
  }

  private forgetImage(id: string) {
    this.images.delete(id);
    this.usedImages.delete(id);
  }

  private async process() {
    const plans = new Map<string, CoverMatch[]>();
    for (const item of this.pending.values()) {
      if (item.until > this.now()) continue;
      this.pending.delete(item.id);
      const signal = this.controller.signal;
      if (signal.aborted) return;
      const sender = scope(item);
      let plan = plans.get(sender);
      if (!plan) {
        const archives = [...this.anchors.values()].filter(archive => scope(archive) === sender);
        const images = [...this.images].filter(([, image]) => scope(image) === sender && this.allowed(image));
        plan = matchCovers(archives, images);
        plans.set(sender, plan);
      }
      const available = plan.filter(cover => !this.usedImages.has(cover.id));
      const selected = available.filter(cover => cover.owner === item);
      const ambiguous = available.filter(cover => !cover.owner && cover.choices.includes(item)).length;
      this.setReceipt(item, { state: 'downloading', ambiguous });
      try {
        const saved = await this.save(item, selected.map(cover => cover.image), signal);
        // Retain the timeline while later archives in this burst are waiting for their own window.
        for (const cover of selected) if (this.images.has(cover.id)) this.usedImages.add(cover.id);
        this.setReceipt(item, { state: 'saved', ...saved, ambiguous, account: item.account, directory: item.directory });
      } catch (error) {
        this.setReceipt(item, { state: 'failed', ambiguous, detail: signal.aborted ? '收件已停止。' : error instanceof Error && !('code' in error) ? error.message : '下载中断或目录不可写。' });
      }
      await this.persist().catch(() => {});
    }
    const horizon = this.now() - 60 * 60_000;
    for (const [id, event] of this.images) if (event.time < horizon) this.forgetImage(id);
    for (const [id, item] of this.anchors) if (!this.pending.has(id) && item.time < horizon) this.anchors.delete(id);
    await this.confirmPublished();
  }

  private async confirmPublished() {
    for (const entry of this.receipts.values()) {
      if (!this.active || this.controller.signal.aborted) return;
      if (entry.state !== 'saved' || entry.notice || !entry.account || !entry.directory ||
          entry.directory !== this.directory || !/^[0-9a-f]{24}$/.test(entry.id)) continue;
      if (!entry.published) {
        const marker = join(entry.directory, '.qq-published', markerId(entry.id));
        if (!(await lstat(marker).catch(() => undefined))?.isFile()) continue;
        entry.published = true;
        await this.persist();
        await rm(marker, { force: true }).catch(() => {});
      }
      if (this.cfg.inboxNotify === false || !this.cfg.inboxEnabled || !list(this.cfg.inboxGroups ?? '').includes(entry.group) ||
          this.now() - Date.parse(entry.at) > 86_400_000) {
        entry.notice = 'skipped';
        await this.persist();
        continue;
      }
      if (!this.hooks.ready?.() || !this.hooks.notify) continue;
      const file = Array.from(entry.name.replace(/[\p{Cc}\p{Cf}]/gu, '').trim()).slice(0, 90).join('');
      const booth = entry.boothId ? `（BOOTH #${entry.boothId}${entry.existed ? '，库内已有同号，仍已保存本次文件' : ''}）` : '';
      // Claim the receipt on disk before sending. A timeout can mean QQ accepted the message.
      entry.notice = 'attempted';
      await this.persist();
      const sent = await this.hooks.notify(entry.account, entry.group, `已入库：${file || '群文件'}${booth}`).catch(() => false);
      entry.notice = sent ? 'sent' : 'failed';
      await this.persist();
    }
  }

  private async persist() {
    const file = this.journal;
    await mkdir(join(this.dataDir, 'vrc-library'), { recursive: true, mode: 0o700 });
    await writeFile(file + '.next', JSON.stringify([...this.receipts.values()].filter(row => row.state === 'saved' || row.state === 'failed')), { mode: 0o600 });
    await rename(file + '.next', file);
  }

  private async save(item: Item, covers: GroupMaterial[], signal: AbortSignal) {
    const check = () => {
      signal.throwIfAborted();
      if (!this.allowed(item) || item.directory !== this.directory) throw Error('收件设置或群权限已变化。');
    };
    check();
    const root = item.directory;
    await mkdir(root, { recursive: true, mode: 0o700 });
    const staging = join(root, '.qq-staging');
    await mkdir(staging, { recursive: true, mode: 0o700 });
    if (!(await lstat(staging)).isDirectory()) throw Error('收件临时目录无效。');
    const stem = safePart(item.name.slice(0, -item.ext.length));
    const folder = `QQ-${markerId(item.id)}-${stem}`;
    const target = join(root, folder);
    const existing = await lstat(target).catch(err => { if (err.code !== 'ENOENT') throw err; });
    const archiveCode = boothFromName(item.name);
    if (existing) {
      if (!existing.isDirectory() || !(await lstat(join(target, stem + item.ext)).catch(() => undefined))?.isFile()) throw Error('目标目录重名，未覆盖。');
      const names = await readdir(target, { withFileTypes: true });
      const originals = names.filter(f => f.isFile() && (f.name === stem + item.ext || pictureExt.has(extname(f.name))));
      let bytes = 0;
      for (const f of originals) bytes += (await lstat(join(target, f.name))).size;
      const codes = new Set(originals.flatMap(f => boothFromName(f.name) ?? []));
      return { folder, covers: originals.length - 1, bytes, boothId: archiveCode ?? uniqueBooth(codes), detail: '已保存，跳过重复上传。' };
    }
    let used = 0;
    for (const dir of await readdir(root, { withFileTypes: true })) {
      if (!dir.isDirectory() || !/^QQ-[a-p]{24}-/.test(dir.name)) continue;
      for (const file of await readdir(join(root, dir.name), { withFileTypes: true })) {
        if (file.isFile()) used += (await lstat(join(root, dir.name, file.name))).size;
      }
    }
    const disk = await statfs(root);
    const limit = Math.min(this.fileLimit, this.quota - used, disk.bavail * disk.bsize - reserve);
    if (limit <= 0 || item.size > limit) throw Error('收件配额已满或磁盘剩余空间不足。');
    const stage = await mkdtemp(join(staging, 'receive-'));
    try {
      const archive = await this.fetchFile(await item.getUrl(), join(stage, stem + item.ext), limit, item.size, item.ext, signal);
      let total = archive.bytes;
      let failedCovers = 0;
      const coverFiles = new Map<string, { path: string; ext: string; codes: Set<string> }>();
      for (const cover of covers.slice(0, 2 * coverLimit)) {
        check();
        if (!this.allowed(cover)) continue;
        const temp = join(stage, 'cover.part');
        try {
          const max = Math.min(maxCover, this.quota - used - total, disk.bavail * disk.bsize - reserve - total);
          if (max <= 0) throw Error('封面超出剩余配额。');
          const image = await this.fetchFile(await cover.getUrl(), temp, max, cover.image ? 0 : cover.size, '', signal);
          const ext = extensions.get(image.mime ?? '');
          if (!ext) throw Error('封面格式不支持。');
          // QQ may report one uploaded picture through both a message and a file notice.
          const hash = createHash('sha256').update(await readFile(temp)).digest('hex');
          const code = boothFromName(cover.name);
          const duplicate = coverFiles.get(hash);
          if (duplicate) {
            if (code) duplicate.codes.add(code);
            await rm(temp);
            continue;
          }
          if (coverFiles.size === coverLimit) {
            await rm(temp);
            continue;
          }
          const path = join(stage, `cover-${coverFiles.size}.part`);
          await rename(temp, path);
          coverFiles.set(hash, { path, ext, codes: new Set(code ? [code] : []) });
          total += image.bytes;
        } catch {
          failedCovers++;
          await rm(temp, { force: true });
        }
      }
      const codes = new Set([...coverFiles.values()].flatMap(cover => [...cover.codes]));
      const boothId = archiveCode ?? uniqueBooth(codes);
      const coverStem = archiveCode ? stem : boothId ? `BOOTH-${boothId}` : stem;
      const ordered = [...coverFiles.values()].sort((a, b) =>
        Number(!!boothId && b.codes.has(boothId)) - Number(!!boothId && a.codes.has(boothId)));
      for (const [index, cover] of ordered.entries()) {
        const suffix = index ? `-${index + 1}` : '';
        await rename(cover.path, join(stage, coverStem + suffix + cover.ext));
      }
      const detail = [
        failedCovers ? `${failedCovers} 张封面下载失败，压缩包已保存。` : '',
        !archiveCode && codes.size > 1 ? '已保存封面。原图文件名含多个不同的 BOOTH 号，未自动选用。' : '',
      ].filter(Boolean).join(' ') || undefined;
      const existed = boothId && this.cfg.inboxCheckBooth !== false
        ? await this.hooks.checkBooth?.(boothId, signal).catch(() => undefined) : undefined;
      check();
      // A configured shared directory may be read by the library under a different group member.
      if (this.cfg.inboxDirectory?.trim()) {
        for (const name of await readdir(stage)) await chmod(join(stage, name), 0o640);
        await chmod(stage, 0o750);
      }
      check();
      await rename(stage, target);
      return { folder, covers: coverFiles.size, bytes: total, boothId, existed, detail };
    } finally { await rm(stage, { recursive: true, force: true }); }
  }
}
