// 文字跟随当前窗口；参考图可能超过 sessionStorage 的容量，单独放进 IndexedDB。
const aiDrafts = {
  project(list, current, requested = '') {
    const saved = sessionStorage.getItem(location.pathname + '-project');
    return requested || list.find((p) => p.Path === saved)?.Path || current || list[0]?.Path || '';
  },
  rememberProject(path) {
    sessionStorage.setItem(location.pathname + '-project', path);
  },
  key(path, session = '') {
    return JSON.stringify([location.pathname, path.toLowerCase(), session]);
  },
  text(key) {
    return sessionStorage.getItem(key) || '';
  },
  setText(key, text) {
    if (text) sessionStorage.setItem(key, text);
    else sessionStorage.removeItem(key);
  },
  async images(key, value) {
    if (!this.db) {
      this.db = new Promise((resolve, reject) => {
        const req = indexedDB.open('vrc-ai-drafts', 1);
        req.onupgradeneeded = () => req.result.createObjectStore('images');
        req.onsuccess = () => resolve(req.result);
        req.onerror = () => reject(req.error);
      });
    }
    const db = await this.db;
    return new Promise((resolve, reject) => {
      const tx = db.transaction('images', value === undefined ? 'readonly' : 'readwrite');
      const store = tx.objectStore('images');
      let read;
      if (value === undefined) read = store.get(key);
      else if (value.length) store.put(value, key);
      else store.delete(key);
      tx.oncomplete = () => resolve(read?.result || []);
      tx.onabort = () => reject(tx.error);
    });
  },
};
