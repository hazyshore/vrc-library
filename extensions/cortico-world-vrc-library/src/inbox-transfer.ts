import { lookup } from 'node:dns/promises';
import { createWriteStream } from 'node:fs';
import { request } from 'node:https';
import type { IncomingMessage } from 'node:http';
import { BlockList } from 'node:net';
import { Transform } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import { imageMime } from './product-images.ts';

export const archiveExt = new Set(['.zip', '.rar', '.7z', '.unitypackage']);
export const pictureExt = new Set(['.png', '.jpeg', '.jpg', '.webp', '.gif']);
const local = new BlockList();
for (const [ip, prefix] of [['0.0.0.0', 8], ['10.0.0.0', 8], ['100.64.0.0', 10], ['127.0.0.0', 8],
  ['169.254.0.0', 16], ['172.16.0.0', 12], ['192.0.0.0', 24], ['192.168.0.0', 16], ['198.18.0.0', 15],
  ['224.0.0.0', 4], ['240.0.0.0', 4]] as const) local.addSubnet(ip, prefix);

export function qqMediaUrl(input: string): URL {
  let url: URL;
  try { url = new URL(input); } catch { throw Error('QQ 媒体地址无效。'); }
  if (!['https:', 'http:'].includes(url.protocol) || url.port || url.username || url.password || url.hash ||
      !/^[a-z0-9.-]+\.(?:qq\.com(?:\.cn)?|qpic\.cn)$/i.test(url.hostname)) throw Error('下载地址不在允许的 QQ 域名内。');
  url.protocol = 'https:';
  return url;
}

async function open(input: string, signal: AbortSignal, redirects = 0): Promise<IncomingMessage> {
  const url = qqMediaUrl(input);
  const { address } = await lookup(url.hostname, { family: 4 });
  if (local.check(address)) throw Error('QQ 下载地址解析到非公网地址。');
  const res = await new Promise<IncomingMessage>((resolve, reject) => {
    const req = request(url, { signal, family: 4, agent: false, lookup: (_host, _opts, cb) => cb(null, address, 4) }, resolve);
    req.setTimeout(45_000, () => req.destroy());
    req.once('error', () => reject(Error('QQ 下载连接失败或超时。')));
    req.end();
  });
  if ([301, 302, 303, 307, 308].includes(res.statusCode ?? 0) && res.headers.location && redirects < 3) {
    res.destroy();
    return open(new URL(res.headers.location, url).href, signal, redirects + 1);
  }
  if (res.statusCode !== 200) {
    res.destroy();
    throw Error(`QQ 下载失败（HTTP ${res.statusCode ?? 0}），可能已过期。`);
  }
  return res;
}

function archiveMatches(header: Buffer, ext: string) {
  const hex = header.toString('hex');
  if (ext === '.zip') return /^(504b0304|504b0506|504b0708)/.test(hex);
  if (ext === '.rar') return hex.startsWith('526172211a07');
  if (ext === '.7z') return hex.startsWith('377abcaf271c');
  return ext === '.unitypackage' && hex.startsWith('1f8b08');
}

export type Transfer = (url: string, path: string, max: number, size: number, ext: string, signal: AbortSignal) => Promise<{ bytes: number; mime?: string }>;

export const transfer: Transfer = async (url, path, max, expected, ext, signal) => {
  const deadline = AbortSignal.any([signal, AbortSignal.timeout(ext ? 45 * 60_000 : 60_000)]);
  const response = await open(url, deadline);
  const length = Number(response.headers['content-length'] ?? 0);
  if (length > max || (expected && length && length !== expected)) {
    response.destroy();
    throw Error('文件大小超限或与 QQ 公布大小不一致。');
  }
  let bytes = 0;
  let header: Buffer = Buffer.alloc(0);
  let mime: string | undefined;
  let checked = false;
  const verify = () => {
    mime = ext ? undefined : imageMime(header);
    if (ext ? !archiveMatches(header, ext) : !mime) throw Error('内容与支持的素材文件格式不一致。');
    checked = true;
  };
  const validate = new Transform({
    transform(chunk: Buffer, _encoding, cb) {
      try {
        bytes += chunk.length;
        if (bytes > max) throw Error('下载超出大小上限。');
        if (!checked) {
          header = Buffer.concat([header, chunk.subarray(0, 12 - header.length)]);
          if (header.length >= 12) verify();
        }
        cb(null, chunk);
      } catch (error) { cb(error as Error); }
    },
    flush(cb) {
      try {
        if (!checked) verify();
        if ((expected && expected !== bytes) || (length && length !== bytes)) throw Error('下载字节数不完整。');
        cb();
      } catch (error) { cb(error as Error); }
    },
  });
  await pipeline(response, validate, createWriteStream(path, { flags: 'wx', mode: 0o600 }), { signal: deadline });
  return { bytes, mime };
};
