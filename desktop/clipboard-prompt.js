'use strict';

(() => {
  if (window.top !== window.self) return;
  const panel = document.createElement('section');
  panel.className = 'clipboard-offer';
  panel.hidden = true;
  panel.innerHTML = deskMarkup`<span role="status">检测到百度网盘分享</span>
    <div><button class="btn primary" type="button">导入</button>
    <button class="btn" type="button">忽略</button></div>`;
  const label = panel.querySelector('span');
  const [importButton, dismissButton] = panel.querySelectorAll('button');
  const style = document.createElement('style');
  style.textContent = `
    .clipboard-offer[hidden] { display: none; }
    .clipboard-offer { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap;
      gap: 8px 12px; box-sizing: border-box; margin: 10px 0; padding: 8px 12px; border: 1px solid var(--line);
      border-radius: 10px; background: var(--field, var(--code, var(--card))); color: var(--ink); font-size: 13px; }
    .clipboard-offer > div { display: flex; flex-wrap: wrap; gap: 8px; }
    .clipboard-offer.floating { position: fixed; inset: 12px 18px auto; margin: 0; z-index: 20; }`;
  document.head.append(style);
  const header = document.querySelector('.wrap > .bar, .wrap > header, .wrap > .top, main > header');
  if (header) header.after(panel);
  else {
    panel.classList.add('floating');
    document.body.append(panel);
  }

  let id = '', request = false, dismissed = '';
  async function refresh() {
    if (document.hidden || !document.hasFocus() || request) return;
    request = true;
    try {
      const response = await fetch('/api/netdisk-clipboard', { cache: 'no-store' });
      if (!response.ok) return;
      const data = await response.json();
      const next = data.id && data.id !== dismissed ? data.id : '';
      if (id !== next) label.textContent = deskText('检测到百度网盘分享');
      id = next;
      panel.hidden = !id;
    } catch { /* 旧桌面版或页面正在跳转 */ }
    finally { request = false; }
  }

  async function act(action) {
    if (!id) return;
    const selected = id;
    importButton.disabled = dismissButton.disabled = true;
    try {
      const response = await fetch('/api/netdisk-clipboard', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-VRC-Desktop': '1' },
        body: JSON.stringify({ action, id: selected }),
      });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error);
      dismissed = selected;
      panel.hidden = true;
      if (data.url) location.assign(data.url);
    } catch (error) {
      label.textContent = error.message || deskText('无法打开网盘导入');
    } finally {
      importButton.disabled = dismissButton.disabled = false;
    }
  }

  importButton.addEventListener('click', event => { if (event.isTrusted) act('open'); });
  dismissButton.addEventListener('click', () => act('dismiss'));
  addEventListener('focus', refresh);
  document.addEventListener('visibilitychange', refresh);
  setInterval(refresh, 800);
  refresh();
})();
