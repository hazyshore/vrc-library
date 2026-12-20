import { api } from './common.js';
import { wait } from './purchases.js';

function fileHash(file, signal, report) {
  return new Promise((resolve, reject) => {
    const worker = new Worker('upload-hash.js');
    const close = () => {
      worker.terminate();
      signal.removeEventListener('abort', stop);
    };
    const stop = () => {
      close();
      reject(new DOMException('操作已停止', 'AbortError'));
    };
    if (signal.aborted) return stop();
    signal.addEventListener('abort', stop, { once: true });
    worker.onmessage = ({ data }) => {
      if (data.bytes !== undefined) return report('核对内容', data.bytes / file.size);
      close();
      if (data.sha256) resolve(data.sha256);
      else reject(new Error(data.error || '文件校验失败'));
    };
    worker.onerror = () => { close(); reject(new Error('文件校验失败')); };
    worker.postMessage({ file });
  });
}

function retryable(error) {
  return error.data?.retryable !== false && (!error.status || [408, 429, 500, 502, 503, 504].includes(error.status));
}

async function retry(fn, signal, report) {
  for (let attempt = 0; ; attempt++) {
    signal.throwIfAborted();
    try { return await fn(); }
    catch (error) {
      if (signal.aborted || attempt >= 3 || !retryable(error)) throw error;
      report('等待重试 ' + (attempt + 1) + '/3');
      await wait(750 * 2 ** attempt);
    }
  }
}

export async function upload(base, target, item, file, dir, signal, report, keep = false) {
  if (!file.size) throw new Error('文件为空');
  const sha256 = await fileHash(file, signal, report);
  const request = { target, dir, name: file.name, size: file.size, sha256, product: item?.url || '' };
  const call = (path, body) => api(base, 'upload/' + path, { body, signal });
  report('查重中', 0);
  let check = await call('check', { ...request, keep });
  while (check.id) {
    await wait(400);
    check = await call('check', { id: check.id });
  }
  if (check.target) return { text: '目标分类已有相同文件，已跳过' };
  if (!keep && check.elsewhere?.length) {
    return { text: '其他位置已有相同文件 · ' + check.elsewhere.map(m => m.path).join('、'), duplicate: true };
  }
  const start = await retry(() => call('start', request), signal, report);
  if (start.exists) return { text: '文件已存在，已跳过' };
  if (!start.id) throw new Error('服务器未创建上传任务');
  const id = start.id;
  let offset = start.received || 0;
  let chunkSize = 8 << 20;
  while (offset < file.size) {
    report('上传中', offset / file.size);
    const end = Math.min(offset + chunkSize, file.size);
    const params = new URLSearchParams({ id, offset });
    const next = await retry(async () => {
      try {
        return await api(base, 'upload/chunk?' + params, { chunk: file.slice(offset, end), signal, timeout: 120000 });
      } catch (error) {
        if (error.status === 409 && error.data.received === end) return error.data;
        if (error.status === 413 && chunkSize > (512 << 10)) {
          chunkSize /= 2;
          return null;
        }
        throw error;
      }
    }, signal, report);
    if (!next) continue;
    if (next.received !== end) throw new Error('服务器返回的上传进度不一致，请重试');
    offset = end;
  }
  report('保存中', 1);
  const done = await retry(async () => {
    try { return await call('finish', { id }); }
    catch (error) {
      if (!signal.aborted && (retryable(error) || error.status === 404)) {
        const receipt = await call('status', { id }).catch(() => null);
        if (receipt?.completed) return receipt;
      }
      throw error;
    }
  }, signal, report);
  if (!done.completed) throw new Error('未收到保存回执，请重新查库');
  if (done.sourceWarning) return { text: '文件已上传，来源需要核对 · ' + done.sourceWarning, warning: true };
  return { text: done.exists ? '已跳过重复文件' : '已入库 · ' + (done.name || file.name) };
}
