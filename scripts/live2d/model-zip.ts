import { BlobReader, ZipReader } from '@zip.js/zip.js/lib/zip-core.js';

export async function openModelZip(file: File) {
  const reader = new ZipReader(new BlobReader(file), { useWebWorkers: false });
  try {
    const entries = new Map();
    for (const entry of await reader.getEntries()) {
      if (!('getData' in entry)) continue;
      const path = entry.filename.replaceAll('\\', '/');
      if (entries.has(path)) throw new Error('ZIP 中有重复文件路径，请重新打包模型');
      const writeTo = async (consume: (chunk: Uint8Array<ArrayBuffer>) => void | Promise<void>) => {
        if (entry.encrypted) throw new Error('ZIP 已加密，请先解压后重新打包');
        let actual = 0;
        await entry.getData(new WritableStream<Uint8Array<ArrayBuffer>>({
          write(chunk) {
            actual += chunk.length;
            if (actual > entry.uncompressedSize) throw new Error('文件大小与 ZIP 目录不符');
            return consume(chunk);
          },
        }), { checkCrc32: true });
        if (actual !== entry.uncompressedSize) throw new Error('文件读取不完整，请检查 ZIP');
      };
      entries.set(path, {
        size: entry.uncompressedSize, writeTo,
        async read() {
          const chunks: Uint8Array<ArrayBuffer>[] = [];
          await writeTo(chunk => { chunks.push(chunk); });
          return new Blob(chunks);
        },
      });
    }
    return { entries, close: () => reader.close() };
  } catch (error) {
    await reader.close();
    throw error;
  }
}
