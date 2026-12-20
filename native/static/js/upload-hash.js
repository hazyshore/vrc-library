'use strict';

importScripts('vendor/js-sha256/sha256.min.js');

const digest = sha256.create();
self.onmessage = async ({ data }) => {
  try {
    if (data.file) {
      const { file } = data;
      const chunkSize = 4 << 20;
      let reported = 0;
      for (let start = 0; start < file.size; start += chunkSize) {
        const end = Math.min(start + chunkSize, file.size);
        digest.update(await file.slice(start, end).arrayBuffer());
        if (Date.now() - reported > 300) {
          reported = Date.now();
          self.postMessage({ bytes: end });
        }
      }
      self.postMessage({ sha256: digest.hex() });
      return;
    }
    // Desktop inbox files are read over its local transfer bridge.
    digest.update(data.chunk);
    self.postMessage(data.last ? { sha256: digest.hex() } : { received: true });
  } catch (error) {
    self.postMessage({ error: error.message || '无法读取文件内容' });
  }
};
