(() => {
  const hostId = 'vrcDesktopDownloads';
  if (document.getElementById(hostId)) return;
  const trigger = document.createElement('button');
  trigger.type = 'button';
  trigger.className = 'text-icon-btn';
  trigger.title = deskText('下载列表（Ctrl+J）');
  trigger.setAttribute('aria-label', deskText('下载列表'));
  trigger.setAttribute('aria-expanded', 'false');
  const icon = (paths) => '<svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' + paths + '</svg>';
  trigger.innerHTML = icon('<path d="M12 3v12m-4-4 4 4 4-4M4 16v4h16v-4"/>');
  const settings = document.getElementById('settingsBtn');
  if (settings) settings.before(trigger);
  else {
    trigger.style.cssText = 'position:fixed;right:16px;top:12px;z-index:9999';
    document.body.append(trigger);
  }
  const host = document.createElement('aside');
  host.id = hostId;
  host.setAttribute('popover', 'manual');
  host.setAttribute('aria-label', deskText('下载列表'));
  host.style.cssText = 'position:fixed;inset:48px 12px auto auto;margin:0;padding:0;border:1px solid var(--line,#d8e0e8);border-radius:12px;width:min(360px,calc(100vw - 24px));background:var(--surface,#fff);color:var(--ink,#16202a);box-shadow:var(--shadow,0 6px 22px #17223426);z-index:2147483646';
  host.hidden = true;
  trigger.setAttribute('aria-controls', host.id);
  document.body.append(host);
  const root = host.attachShadow({mode:'open'});
  root.innerHTML = deskMarkup`<style>
    *{box-sizing:border-box}
    section{font:13px/1.45 var(--font-ui,system-ui);color:var(--ink);background:var(--surface)}
    header,footer,.entry{display:flex;align-items:center;gap:10px}
    header{padding:12px 14px;border-bottom:1px solid var(--line)}
    h2{font-size:16px;margin:0;flex:1}
    button{font:inherit;cursor:pointer;color:var(--muted);background:none;border:0;border-radius:6px;padding:5px 7px}
    button:hover{color:var(--accent);background:var(--accent-soft)}
    button:focus-visible{outline:2px solid var(--accent)}
    button:disabled{opacity:.5;cursor:default}
    .icon{display:grid;place-items:center;width:30px;height:30px;padding:0}
    main{max-height:min(340px,56vh);overflow:auto;padding:0 14px}
    .entry{padding:12px 0;min-height:62px}
    .entry+.entry{border-top:1px solid var(--line)}
    .type{flex:none;display:grid;place-items:center;width:41px;height:40px;border-radius:8px;background:var(--accent-soft);color:var(--accent);font:bold 11px var(--font-data,monospace)}
    .body{flex:1;min-width:0}
    strong{display:block;font-weight:600;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
    small,p,footer span{color:var(--muted)}
    small{font-size:12px;display:block;margin-top:3px;font-variant-numeric:tabular-nums}
    progress{display:block;width:100%;height:4px;margin-top:6px;accent-color:var(--accent)}
    [hidden]{display:none!important}
    p{text-align:center;padding:25px 0}
    footer{justify-content:space-between;border-top:1px solid var(--line);padding:6px 12px;font-size:12px}
    .error small{color:var(--danger)}
  </style><section><header><h2>下载列表</h2><button class="icon folder" title="打开下载文件夹" aria-label="打开下载文件夹"></button><button class="icon close" title="收起" aria-label="收起下载列表">✕</button></header><main><p>暂无下载记录</p></main><footer><span></span><button class="clear">清除已结束</button></footer></section>`;
  root.querySelector('.folder').innerHTML = icon('<path d="M3 7V5h6l2 2h10v12H3z"/>');
  const main = root.querySelector('main');
  const caption = root.querySelector('footer span');
  const clear = root.querySelector('.clear');
  const rows = new Map();
  let timer, generation = 0;
  const bytes = n => n >= 1048576 ? (n / 1048576).toFixed(1) + ' MB' : n >= 1024 ? Math.round(n / 1024) + ' KB' : n + ' B';
  async function request(action, id) {
    const query = action ? '?' + new URLSearchParams({action, id: id || ''}) : '';
    const res = await fetch('http://wails.localhost/api/mod/download-list' + query, action ? {method:'POST', headers:{'X-VRC-Desktop':'1'}} : {});
    if (!res.ok) throw new Error(deskText('无法读取桌面下载任务'));
    return res.json();
  }
  function render(jobs) {
    const active = jobs.filter(j => j.phase === 'running').length;
    caption.textContent = active ? active + deskText(' 个进行中') : deskText('最近 10 分钟');
    clear.disabled = jobs.length === active;
    main.querySelector('p').hidden = !!jobs.length;
    const live = new Set(jobs.map(j => j.id));
    for (const [id, el] of rows) if (!live.has(id)) { el.remove(); rows.delete(id); }
    let prev = main.querySelector('p');
    for (const job of jobs) {
      let el = rows.get(job.id);
      if (!el) {
        el = document.createElement('div');
        el.innerHTML = deskMarkup('<span class="type"></span><div class="body"><strong></strong><small></small><progress max="100" aria-label="下载进度"></progress></div><button>取消</button>');
        el.lastChild.onclick = () => act(el.dataset.phase === 'done' ? 'locate' : 'cancel', job.id);
        rows.set(job.id, el);
      }
      if (el.previousElementSibling !== prev) prev.after(el);
      prev = el;
      el.className = 'entry ' + job.phase;
      el.dataset.phase = job.phase;
      el.firstChild.textContent = job.name.match(/\.([a-z0-9]{1,5})$/i)?.[1].toUpperCase() || deskText('文件');
      const [title, status, bar] = el.children[1].children;
      title.textContent = title.title = job.name;
      const running = job.phase === 'running';
      status.textContent = running ? (job.total > 0 ? bytes(job.done) + ' / ' + bytes(job.total) : deskText('已下载 ') + bytes(job.done)) :
        job.phase === 'done' ? deskText('已完成 · ') + bytes(job.done) : job.phase === 'canceled' ? deskText('已取消') : deskText(job.error) || deskText('下载失败');
      bar.hidden = !running;
      if (job.total > 0) bar.value = 100 * job.done / job.total;
      else bar.removeAttribute('value');
      el.lastChild.textContent = running ? deskText('取消') : deskText('定位');
      el.lastChild.title = running ? deskText('取消这项下载') : deskText('在文件夹中显示');
      el.lastChild.hidden = !running && job.phase !== 'done';
    }
  }
  async function refresh() {
    clearTimeout(timer);
    const current = ++generation;
    try { const jobs = await request(); if (current === generation) render(jobs); }
    catch { if (current === generation) caption.textContent = deskText('无法读取下载列表'); }
    if (!host.hidden && current === generation) timer = setTimeout(refresh, 900);
  }
  async function act(action, id) {
    try { await request(action, id); if (!host.hidden) refresh(); }
    catch { caption.textContent = deskText('操作失败，请重试'); }
  }
  function show() {
    host.hidden = false;
    host.showPopover?.();
    trigger.setAttribute('aria-expanded', 'true');
    refresh();
  }
  function close(focus) {
    generation++;
    clearTimeout(timer);
    host.hidePopover?.();
    host.hidden = true;
    trigger.setAttribute('aria-expanded', 'false');
    if (focus) trigger.focus();
  }
  trigger.onclick = () => host.hidden ? show() : close(true);
  root.querySelector('.close').onclick = () => close(true);
  root.querySelector('.folder').onclick = () => act('folder');
  clear.onclick = () => act('clear');
  window.addEventListener('vrc-download-start', show);
  document.addEventListener('pointerdown', e => {
    if (!host.hidden && !e.composedPath().includes(host) && !trigger.contains(e.target)) close(false);
  }, true);
  document.addEventListener('keydown', e => {
    if (e.ctrlKey && e.key.toLowerCase() === 'j') { e.preventDefault(); show(); root.querySelector('.close').focus(); }
    else if (!host.hidden && e.key === 'Escape') { e.preventDefault(); e.stopImmediatePropagation(); close(true); }
  }, true);
  const style = document.createElement('style');
  style.textContent = '#deskDownloads>div:not(#deskImportTask),#deskDownloads:has(#deskImportTask[hidden]){display:none!important}';
  document.head.append(style);
})();
