import { purchases } from './purchases.js';

// 离屏页面负责解析购买页，后台只接收公开商品地址和名称。
async function run() {
  const tasks = await chrome.runtime.sendMessage({ action: 'scheduledTasks' });
  for (const { id, platform, store } of tasks) {
    const cards = [];
    const signal = AbortSignal.timeout(180000);
    let failed = false;
    try {
      for await (const item of purchases(platform, store, signal, () => {}, true)) {
        if (!item) continue;
        cards.push({ url: item.url, name: item.name });
        if (cards.length >= 50) break;
      }
    } catch { failed = true; }
    await chrome.runtime.sendMessage({ action: 'saveRecent', id, cards, failed });
  }
}

run().finally(() => chrome.runtime.sendMessage({ action: 'scheduleDone' }));
