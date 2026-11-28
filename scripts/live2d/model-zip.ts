import { BlobReader, ZipReader } from '@zip.js/zip.js/lib/zip-core.js';

export async function openModelZip(file: File) {
  const reader = new ZipReader(new BlobReader(file), { useWebWorkers: false });
  try {
    const entries = new Map();
    for (const entry of await reader.getEntries()) {
      if (!('getData' in entry)) continue;
      const path = entry.filename.replaceAll('\\', '/');
      if (entries.has(path)) throw new Error('ZIP 中有重复文件路径，请重新打包模型');
      entries.set(path, {
        size: entry.uncompressedSize,
        async read() {
          if (entry.encrypted) throw new Error('模型 ZIP 已加密，请先解压后重新打包');
          const chunks: Uint8Array<ArrayBuffer>[] = [];
          let actual = 0;
          await entry.getData(new WritableStream<Uint8Array<ArrayBuffer>>({
            write(chunk) {
              actual += chunk.length;
              if (actual > entry.uncompressedSize) throw new Error('模型文件大小与 ZIP 目录不符');
              chunks.push(chunk);
            },
          }), { checkCrc32: true });
          if (actual !== entry.uncompressedSize) throw new Error('模型文件读取不完整，请检查 ZIP');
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
