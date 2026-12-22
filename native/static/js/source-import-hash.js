'use strict';

// Classic worker also runs on plain HTTP NAS installations, where SubtleCrypto
// may be unavailable. Keep hashing and ZIP decompression off the UI thread.
importScripts('vendor/js-sha256/sha256.min.js');
let zip;
self.onmessage = async ({ data }) => {
  try {
    if (data.backup) {
      const { openModelZip } = await import('../live2d/model-zip-v1.js');
      zip = await openModelZip(data.backup);
    }
    const proofs = [];
    let last = 0;
    for (const m of data.members) {
      const digest = sha256.create(), file = m.file, entry = file ? null : zip?.entries.get(m.archive);
      if (!file && !entry) continue;
      try {
        const size = file ? file.size : entry.size;
        let bytes = 0;
        function consume(chunk) {
          digest.update(chunk); bytes += chunk.byteLength;
          const now = Date.now();
          if (now - last > 400) {
            self.postMessage({ progress: { name: m.path, size, bytes } });
            last = now;
          }
        }
        if (file) {
          for (let i = 0; i < size; i += 4 << 20) consume(await file.slice(i, i + (4 << 20)).arrayBuffer());
        } else await entry.writeTo(consume);
        const hash = digest.hex();
        if (m.expectedHash && hash !== String(m.expectedHash).toLowerCase()) {
          throw new Error(m.path + ' 与旧库记录的校验值不符，请核对原件或重新导出。');
        }
        proofs.push({ path: m.path, size, hash });
      } catch (err) {
        if (!['NotFoundError','NotReadableError'].includes(err.name)) throw err;
      }
    }
    self.postMessage({ proofs });
  } catch (err) { self.postMessage({ error: err.message || '原件校验失败' }); }
};
