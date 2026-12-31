'use strict';
// 工具函数、页面状态、接口请求、提示条。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。


const $ = (id) => document.getElementById(id);
const PAGE = 120;
const state = {
  dir: '', q: '', kind: '', sort: 'new',
  items: [], total: 0, loading: false, done: false, token: 0,
  tree: null, singleRoot: false, expanded: new Set(),
  detail: null, imageIndex: 0,
  avatar: '', avatars: [], direct: false,
  ctags: [], // 「标签」页选的规范标签 [{ key, name }]，可以叠加
  cat: '', // 选了标签或模型后，标签条上点的素材类型（「衣服」「头发」…）
  seed: Math.random().toString(36).slice(2, 10), // 「随机」排序用，换一批时换掉
};

// 本地存储按实例和账号分开。新账号可以沿用同一实例旧版的设备设置。
const prefsCookie = document.documentElement.dataset.userCookie || 'vrc_user';
const DEVICE_STORE_PREFIX = prefsCookie === 'vrc_user_test' ? 'vrclib-test.' : 'vrclib.';
const STORE_PREFIX = (() => {
  const cookie = document.cookie.split(';').map(value => value.trimStart()).find(value => value.startsWith(prefsCookie + '='));
  const name = cookie?.slice(prefsCookie.length + 1);
  return DEVICE_STORE_PREFIX + (name ? decodeURIComponent(name) + '.' : '');
})();
// 排序不沿用设备上的旧值：别人在这台设备上选过「随机」时，新账号也该从「最近入库」开始
const NO_DEVICE_FALLBACK = new Set(['sort']);
const store = {
  get(key, fallback) {
    try {
      let v = localStorage.getItem(STORE_PREFIX + key);
      if (v === null && STORE_PREFIX !== DEVICE_STORE_PREFIX && !NO_DEVICE_FALLBACK.has(key)) v = localStorage.getItem(DEVICE_STORE_PREFIX + key);
      return v === null ? fallback : JSON.parse(v);
    } catch { return fallback; }
  },
  set(key, value, local) {
    try { localStorage.setItem(STORE_PREFIX + key, JSON.stringify(value)); } catch { /* 隐私模式下忽略 */ }
    if (!local && store.onSet) store.onSet(key, value); // 跟着账号走的显示偏好同步到服务器（account.js）
  },
};

// 改动类请求一律带上 X-VRC-Request 头（服务器据此拒绝别的网站伪造的请求）；登录失效时回到登录页。
const nativeFetch = window.fetch.bind(window);
window.fetch = (input, init = {}) => {
  const method = String(init.method || 'GET').toUpperCase();
  if (method !== 'GET' && method !== 'HEAD') {
    const headers = new Headers(init.headers || {});
    headers.set('X-VRC-Request', '1');
    init = { ...init, headers };
  }
  const started = performance.now();
  return nativeFetch(input, init).then((response) => {
    if (!response.ok || performance.now() - started >= 5000 || method !== 'GET') recordSupportRequest(input, response.status, started);
    if (response.status === 401 && !String(input).includes('api/login')) location.href = 'login';
    // 这次操作得了贡献分：在操作的位置飘出「+N」（fx.js）
    const pts = Number(response.headers.get('X-VRC-Points'));
    if (pts > 0 && typeof showPoints === 'function') showPoints(pts, String(input));
    return response;
  }, error => {
    if (error?.name !== 'AbortError') recordSupportRequest(input, 0, started);
    throw error;
  });
};

const ICON = {
  folder: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7.5a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z"/></svg>',
  chevron: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m9 6 6 6-6 6"/></svg>',
  download: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M12 4v11m0 0-4.5-4.5M12 15l4.5-4.5M5 19h14"/></svg>',
  stack: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="m12 4 8 4-8 4-8-4zM4 12l8 4 8-4M4 16l8 4 8-4"/></svg>',
  open: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M14 4h6v6M20 4l-9 9M18 14v5H5V6h5"/></svg>',
  image: '<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="14" rx="2"/><path d="m4 16 5-5 4 4 2-2 5 5"/></svg>',
  search: '<svg viewBox="0 0 24 24" aria-hidden="true"><circle cx="11" cy="11" r="6.5"/><path d="m16 16 4 4"/></svg>',
  trash: '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M4.5 7h15M9.5 7V4.8h5V7M6.5 7l.9 12.2h9.2l.9-12.2M10.2 10.5v5.5M13.8 10.5v5.5"/></svg>',
};

function esc(text) {
  return String(text ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
}

function formatBytes(bytes) {
  if (!bytes) return '';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let value = bytes, unit = 0;
  while (value >= 1024 && unit < units.length - 1) { value /= 1024; unit++; }
  return (value >= 100 || unit === 0 ? value.toFixed(0) : value.toFixed(1)) + ' ' + units[unit];
}

function formatSize(bytes) { return formatBytes(bytes); }

function formatDate(seconds) {
  if (!seconds) return '';
  const d = new Date(seconds * 1000);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

function thumbURL(item, name, width) {
  return `thumb?id=${encodeURIComponent(item.id)}&n=${encodeURIComponent(name)}&w=${width}`;
}
function importCoverURL(item) {
  return `thumb?id=${encodeURIComponent(item.id)}&importCover=${encodeURIComponent(item.importCover)}`;
}
function packagePreviewLabel(item) {
  return item.archiveCover ? uiText('压缩包展示图') : uiText('预制件预览图');
}
function packagePreviewURL(item, width) {
  const size = item.archiveCover && width ? `&w=${width}` : '';
  return `thumb?id=${encodeURIComponent(item.id)}&preview=${encodeURIComponent(item.packagePreview)}${size}`;
}
function boothURL(id) {
  return `https://booth.pm/ja/items/${encodeURIComponent(id)}`;
}
function isProductImage(file) {
  return /^(png|jpe?g|webp|gif|psd|tga|tiff?|bmp|exr|hdr)$/i.test(file.e);
}

function rawURL(item, name, download) {
  return `raw?id=${encodeURIComponent(item.id)}&n=${encodeURIComponent(name)}${download ? '&dl=1' : ''}`;
}

// 标题里的 "46アバター対応"、"10 avatars" 等，是 VRChat 素材最常用的适配信息。
function avatarSupport(title) {
  const m = /(\d{1,3})\s*(?:アバター|avatars?|体)\s*(?:対応|对应|support)/i.exec(title);
  return m ? Number(m[1]) : 0;
}

function uniqueExts(item) {
  return [...new Set((item.files || []).map((f) => f.e.toLowerCase()))];
}

// 读数据的请求（GET）连接被断开时（网络不稳、经 FRP 转发）自动重试两次；改动类请求不重试，免得做两遍。
async function api(path, options) {
  let response;
  for (let attempt = 0; ; attempt++) {
    try {
      response = await fetch(path, options);
      break;
    } catch (error) {
      const method = String((options && options.method) || 'GET').toUpperCase();
      if (attempt >= 2 || method !== 'GET' || error.name === 'AbortError') throw error;
      await new Promise((resolve) => setTimeout(resolve, 700 * (attempt + 1)));
    }
  }
  if (!response.ok) {
    let message = uiText`请求失败（${response.status}）`;
    try { message = (await response.json()).error || message; } catch { /* 非 JSON */ }
    throw Object.assign(new Error(uiText(message)), { status: response.status });
  }
  return response.json();
}

// 提示条：弹起滑入，左边按内容配图标（出错 ⚠ / 完成 ✓），底部细条倒数，到时间淡出。
// kind 不传时按文字猜；图标和倒数条都画在 CSS 里，textContent 只有提示文字。
const TOAST_BAD = /失败|错误|出错|无法|不能|不支持|不对|拒绝|没有权限|请先|超出|太大|过大/;
const TOAST_OK = /^已|完成|成功|已保存|已复制/;
function toastKind(message) {
  return TOAST_BAD.test(message) ? 'error' : TOAST_OK.test(message) ? 'ok' : 'info';
}
function showToast(ms, kind) {
  const el = $('toast');
  el.dataset.kind = kind;
  el.style.setProperty('--toast-ms', ms + 'ms');
  clearTimeout(hideToast.timer);
  el.classList.remove('leaving', 'in');
  el.hidden = false;
  void el.offsetWidth; // 重新开始滑入和倒数
  el.classList.add('in');
  clearTimeout(toast.timer);
  toast.timer = setTimeout(hideToast, ms);
}
function hideToast() {
  const el = $('toast');
  if (el.hidden) return;
  el.classList.add('leaving');
  clearTimeout(hideToast.timer);
  hideToast.timer = setTimeout(() => { el.hidden = true; el.classList.remove('leaving', 'in'); toast.lockedUntil = 0; }, 180);
}
// quiet：后台状态类提示（如「扫描完成」），带操作按钮的提示（撤销）显示期间不顶掉它
function toast(message, quiet, kind) {
  if (quiet && Date.now() < (toast.lockedUntil || 0)) return;
  toast.lockedUntil = 0;
  $('toast').textContent = uiText(message);
  const k = kind || toastKind(String(message));
  showToast(k === 'error' ? 4000 : 2200, k); // 出错的多留一会儿，来得及看完
}
