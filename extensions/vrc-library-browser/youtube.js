import { account, api, can, config } from './common.js';

export const videoDomains = [
  'youtube.com', 'youtube-nocookie.com', 'googlevideo.com', 'ytimg.com', 'youtu.be',
];
export const videoHosts = [
  'youtubei.googleapis.com', 'youtube.googleapis.com', 'yt3.ggpht.com', 'yt3.googleusercontent.com',
];
export const videoOrigins = [
  ...videoDomains.map(d => 'https://*.' + d + '/*'),
  ...videoHosts.map(d => 'https://' + d + '/*'),
];

export function videoEndpoint(base) {
  const u = new URL(base);
  if (u.pathname !== '/' || u.username || u.password || !['http:', 'https:'].includes(u.protocol)) {
    throw new Error('请使用素材库服务的直连地址，暂不支持带子路径的反向代理。');
  }
  if (u.protocol === 'http:' && !/^(localhost|127\.0\.0\.1|10\.\d+\.\d+\.\d+|192\.168\.\d+\.\d+|172\.(1[6-9]|2\d|3[01])\.\d+\.\d+|\[::1\]|[\w.-]+\.local)$/i.test(u.hostname)) {
    throw new Error('请使用 HTTPS 或可信局域网内的 NAS 地址。');
  }
  const port = Number(u.port || (u.protocol === 'https:' ? 443 : 80));
  return { host: u.hostname, port, protocol: u.protocol === 'https:' ? 'HTTPS' : 'PROXY' };
}

function videoPAC(endpoint) {
  const target = JSON.stringify(endpoint.protocol + ' ' + endpoint.host + ':' + endpoint.port);
  return [
    'function FindProxyForURL(url, host) {',
    '  if (url.substring(0,6) !== "https:") return "DIRECT";',
    '  host = host.toLowerCase();',
    '  var domains = ' + JSON.stringify(videoDomains) + ';',
    '  var hosts = ' + JSON.stringify(videoHosts) + ';',
    '  for (var i=0;i<domains.length;i++) {',
    '    if (host === domains[i] || dnsDomainIs(host, "." + domains[i])) return ' + target + ';',
    '  }',
    '  for (var j=0;j<hosts.length;j++) if (host === hosts[j]) return ' + target + ';',
    '  return "DIRECT";',
    '}'
  ].join('\n');
}

const alarm = 'youtube-lease';
const scope = 'regular_only';
const lease = () => chrome.storage.session.get('videoLease').then(s => s.videoLease);
const request = (v, action) => api(v.base, 'youtube-lease', { body: { action, user: v.user, token: v.token }, timeout: 8000 });

async function stop(message = '') {
  const v = await lease();
  await chrome.proxy.settings.clear({ scope });
  await chrome.storage.session.remove('videoLease');
  await chrome.alarms.clear(alarm);
  await chrome.storage.local.set({ videoStatus: message });
  if (v) await request(v, 'stop').catch(() => {});
}

async function start() {
  const { base } = await config();
  const endpoint = videoEndpoint(base);
  const current = await chrome.proxy.settings.get({ incognito: false });
  if (current.levelOfControl !== 'controllable_by_this_extension' || !['system', 'direct'].includes(current.value.mode)) {
    throw new Error('浏览器已有代理规则或由其他扩展、策略管理。请使用单独的浏览器配置。');
  }
  const me = await account(base);
  if (!can(me, 'booth')) throw new Error('当前账号没有商品来源权限');
  const v = { base, user: me.name, ...endpoint };
  const grant = await request(v, 'start');
  if (!/^[a-f0-9]{64}$/.test(grant.token)) throw new Error('请升级素材库服务端至测试版 0.1.23 或以上');
  v.token = grant.token;
  try {
    if ((await config()).base !== base) throw new Error('素材库连接已变更');
    await chrome.storage.session.set({ videoLease: v });
    await chrome.storage.local.set({ videoStatus: '正在验证 NAS 播放连接…' });
    await chrome.proxy.settings.set({ value: { mode: 'pac_script', pacScript: { data: videoPAC(endpoint) } }, scope });
    const check = await chrome.proxy.settings.get({ incognito: false });
    if (check.levelOfControl !== 'controlled_by_this_extension') throw new Error('未能应用浏览器代理规则');
    // 反向代理可能接受普通网页请求却不支持 CONNECT。核对实际连接，不只查看 PAC 设置。
    await fetch('https://www.youtube-nocookie.com/robots.txt', {
      signal: AbortSignal.timeout(10000), cache: 'no-store', redirect: 'manual', credentials: 'omit'
    }).catch(() => {});
    if (!(await request(v, 'check')).connected) {
      throw new Error('未能通过 NAS 建立播放连接，已恢复代理设置。请确认使用素材库直连地址，并检查节点。');
    }
    if ((await config()).base !== base) throw new Error('素材库连接已变更');
    await chrome.alarms.create(alarm, { periodInMinutes: 1 });
    await chrome.storage.local.set({ videoStatus: '已开启 · ' + me.name + ' · 使用素材库当前 Clash 节点' });
  } catch (error) {
    await stop();
    throw error;
  }
}

async function renew() {
  const v = await lease();
  if (!v) return stop();
  try {
    if ((await config()).base !== v.base) throw new Error('已更换素材库');
    const current = await chrome.proxy.settings.get({ incognito: false });
    if (current.levelOfControl !== 'controlled_by_this_extension') throw new Error('浏览器代理权限已变化');
    if (!await chrome.permissions.contains({ origins: videoOrigins })) throw new Error('商店播放权限已撤销');
    await request(v, 'renew');
  } catch (error) {
    await stop('已停止 YouTube 加速 · ' + error.message);
  }
}

// 只响应已连接素材库的代理认证，不回答站点登录请求。
async function credentials(info) {
  if (!info.isProxy || info.realm !== 'VRC-YouTube' || info.scheme !== 'basic') return {};
  const v = await lease();
  if (!v || info.challenger.host !== v.host || Number(info.challenger.port) !== v.port) return { cancel: true };
  return { authCredentials: { username: 'vrc-video', password: v.token } };
}

export function bindVideoProxy() {
  const attempts = new Set();
  chrome.webRequest.onAuthRequired.addListener((info, respond) => {
    if (!info.isProxy || info.realm !== 'VRC-YouTube') { respond({}); return; }
    if (attempts.has(info.requestId)) { respond({ cancel: true }); return; }
    attempts.add(info.requestId);
    if (attempts.size > 512) attempts.delete(attempts.values().next().value);
    credentials(info).then(respond, () => respond({ cancel: true }));
  }, { urls: videoOrigins }, ['asyncBlocking']);

  let pending = Promise.resolve();
  const run = fn => {
    const result = pending.then(fn);
    pending = result.catch(() => {});
    return result;
  };
  chrome.runtime.onMessage.addListener((msg, sender, reply) => {
    if (sender.id !== chrome.runtime.id || sender.url?.split('?')[0] !== chrome.runtime.getURL('settings.html')) return;
    if (msg.action !== 'videoStart' && msg.action !== 'videoStop') return;
    run(msg.action === 'videoStart' ? start : stop).then(() => reply({ ok: true }), e => reply({ error: e.message }));
    return true;
  });
  chrome.alarms.onAlarm.addListener(event => { if (event.name === alarm) run(renew); });
  chrome.runtime.onStartup.addListener(() => run(stop));
  chrome.runtime.onInstalled.addListener(() => run(stop));
  chrome.storage.onChanged.addListener((changes, area) => {
    if (area === 'local' && changes.base) run(stop);
  });
}
