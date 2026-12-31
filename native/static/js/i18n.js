'use strict';

// "system" is a saved preference, an empty value means the user hasn't chosen yet.
// Login and launchers can queue a choice for the first successful authentication.
const uiLocale = (() => {
  const root = document.documentElement;
  const key = (root.dataset.userCookie === 'vrc_user_test' ? 'vrclib-test.' : 'vrclib.') + 'language';
  const select = document.getElementById('languageSelect');
  const login = !document.getElementById('app');
  const embedded = root.dataset.fnos && window.parent !== window;
  const mac = window.webkit?.messageHandlers?.vrcLanguage;
  const valid = value => ['system', 'zh-CN', 'en-US', 'ja-JP'].includes(value) ? value : '';
  const normalize = lang => ({ zh: 'zh-CN', ja: 'ja-JP' })[String(lang).toLowerCase().split(/[-_]/)[0]] || 'en-US';
  const read = (name, temporary = false) => {
    try { return (temporary ? sessionStorage : localStorage).getItem(name) || ''; } catch { return ''; }
  };
  const write = (name, value, temporary = false) => {
    try {
      const storage = temporary ? sessionStorage : localStorage;
      if (value) storage.setItem(name, value);
      else storage.removeItem(name);
      return true;
    } catch { return false; }
  };
  const windows = location.hash.startsWith('#vrc-desktop') || read('vrc-desktop', true) === '1';
  const hostKey = key + '.host';
  const pendingKey = key + '.pending';
  const resolve = (value, system) => value && value !== 'system' ? value : normalize(
    embedded ? read(hostKey, true) || root.dataset.fnos : system || navigator.language);
  let saved = valid(read(key));
  let system = (mac || windows) && read(key + '.system', true);
  const current = resolve(saved, system);
  root.lang = current;
  const display = () => { select.value = saved === 'system' ? '' : saved; };
  display();
  let busy = false;
  let accountName = '';
  let hasLauncher = false;

  async function desktop(pref) {
    try {
      if (mac) return await mac.postMessage(pref || {});
      if (!windows) return null;
      const opts = { cache: 'no-store', signal: AbortSignal.timeout?.(2500) };
      if (pref) Object.assign(opts, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Desktop': '1' }, body: JSON.stringify(pref) });
      const response = await fetch('http://wails.localhost/api/language', opts);
      return response.ok ? await response.json() : null;
    } catch { return null; } // 兼容没有语言接口的旧客户端
  }

  async function saveAccount(value) {
    const response = await fetch('api/me', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-VRC-Request': '1' },
      body: JSON.stringify({ prefs: { language: value } }), signal: AbortSignal.timeout?.(8000),
    });
    if (!response.ok) throw new Error(uiText('无法保存语言设置'));
  }

  function apply(value, resolved, force = false) {
    if (resolved) {
      system = resolved;
      write(key + '.system', system, true);
    }
    if (value && !write(key, value)) return false;
    saved = value;
    display();
    if (force || resolve(value, system) !== current) {
      // 宿主和账号自动同步时不要中断正在进行的操作。
      if (!force && (document.querySelector('input:focus, textarea:focus, dialog[open], [role="dialog"]:not([hidden])') ||
          window.hasPendingLibraryWork?.())) return true;
      if (!value && resolved && read(key + '.system', true) !== resolved) return true;
      location.reload();
    }
    return true;
  }

  async function change(value) {
    if (busy || !valid(value)) return;
    busy = select.disabled = true;
    try {
      if (!login) await saveAccount(value);
      const shell = await desktop({ value, pending: login });
      write(pendingKey, login ? value : '', true);
      if (!apply(value, shell?.resolved, true)) alert(uiText('请允许浏览器保存语言设置。'));
    } catch {
      display();
      alert(uiText('无法保存语言设置'));
    } finally { busy = select.disabled = false; }
  }
  select.addEventListener('change', () => void change(select.value || 'system'));

  const initialDesktop = desktop();
  if (login) initialDesktop.then(shell => {
    if (!busy && shell && !read(pendingKey, true)) apply(valid(shell.value) || saved, shell.resolved);
  });

  async function syncAccount(data, shellPromise = initialDesktop) {
    if (busy || !data?.name || (accountName && accountName !== data.name)) return;
    const shell = await shellPromise;
    if (busy) return;
    accountName = data.name;
    hasLauncher = Boolean(shell);
    const account = valid(data.prefs?.language);
    const pending = valid(read(pendingKey, true)) || (shell?.pending && valid(shell.value));
    const value = pending || account || valid(shell?.value) || saved;
    if (value && value !== account && (pending || shell?.value)) {
      try { await saveAccount(value); } catch { return; }
    }
    write(pendingKey, '', true);
    let resolved = shell?.resolved;
    if (shell && value && (shell.pending || value !== shell.value)) {
      resolved = (await desktop({ value, pending: false }))?.resolved;
    }
    apply(value, resolved);
  }

  if (!login) {
    const refresh = async () => {
      if (busy || !accountName || document.hidden) return;
      try {
        const response = await fetch('api/me', { cache: 'no-store' });
        if (response.ok) await syncAccount(await response.json(), desktop());
      } catch { /* 离线时保留当前显示 */ }
    };
    document.addEventListener('visibilitychange', refresh);
    window.addEventListener('storage', e => { if (e.key === key) void refresh(); });
  }

  if (embedded && (!saved || saved === 'system')) {
    const sdkURL = new URL('vendor/trim-web-app.js', document.currentScript.src);
    sdkURL.search = new URL(document.currentScript.src).search;
    const sync = language => {
      if (!language || typeof language !== 'string' || busy || (saved && saved !== 'system')) return;
      if (write(hostKey, normalize(language), true)) apply(saved);
    };
    import(sdkURL.href).then(async ({ TrimApp }) => {
      const sdk = new TrimApp();
      sync((await sdk.getPlatformConfig())?.language);
      if (sdk.isWeb && !sdk.isStandaloneWeb) await sdk.$on('os/language', sync);
    }).catch(() => {});
  }
  return { current, syncAccount, get configured() { return hasLauncher || Boolean(saved); } };
})();
const uiLanguage = uiLocale.current;


// 词典以中文源文案为键，值依次为英文和日文。模板参数按位置重排，参数内容不再参与翻译。
function uiText(source, ...args) {
  if (Array.isArray(source)) {
    const key = source.reduce((text, part, i) => text + '{' + (i - 1) + '}' + part);
    return uiText(key).replace(/\{(\d+)\}/g, (token, i) => i < args.length ? String(args[i]) : token);
  }
  if (uiLanguage === 'zh-CN' || typeof source !== 'string') return source;
  const key = source.trim();
  if (!Object.hasOwn(uiMessages, key)) return source;
  const [english, japanese] = uiMessages[key];
  return source.replace(key, () => (uiLanguage === 'ja-JP' && japanese) || english || key);
}

// HTML 模板只翻译源码中的静态文本和引号内的文案。沿用调用处对动态值的转义，
// 不解析或改写素材名、路径、用户输入以及插值产生的 HTML。
const uiMarkupCache = new WeakMap();
function uiMarkup(source, ...args) {
  function translate(literal) {
    if (uiLanguage === 'zh-CN') return literal;
    return literal.replace(/[^<>"\n]+/g, part => {
      const text = uiText(part);
      return text === part ? part : esc(text);
    });
  }
  if (typeof source === 'string') return translate(source);
  let parts = uiMarkupCache.get(source);
  if (!parts) {
    parts = source.map(translate);
    uiMarkupCache.set(source, parts);
  }
  return parts.reduce((html, part, i) => html + String(args[i - 1]) + part);
}

// 页面初始化时执行一次，此时还没有加载素材或账号数据。
if (uiLanguage !== 'zh-CN') {
  const walker = document.createTreeWalker(document, NodeFilter.SHOW_TEXT);
  for (let node; (node = walker.nextNode());) {
    const parent = node.parentElement;
    if (!parent || parent.matches('script,style,option[lang]')) continue;
    const text = uiText(node.data);
    if (text !== node.data) node.data = text;
  }
  for (const name of ['title', 'aria-label', 'placeholder', 'alt', 'data-menu', 'data-hint', 'data-tip']) {
    for (const el of document.querySelectorAll('[' + name + ']')) {
      el.setAttribute(name, el.getAttribute(name).split('\n').map(s => uiText(s)).join('\n'));
    }
  }
}
