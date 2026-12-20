export function libraryBase(raw) {
  let u;
  try { u = new URL(raw.trim()); } catch { throw new Error('请输入包含 http:// 或 https:// 的完整素材库地址'); }
  if (!['https:', 'http:'].includes(u.protocol) || u.username || u.password) throw new Error('请填写不含用户名和密码的素材库地址');
  const path = u.pathname.replace(/\/(?:index\.html|login)\/?$/, '/').replace(/\/+$/, '');
  return u.origin + path + '/';
}

export function originPattern(base) {
  const url = new URL(base);
  return url.protocol + '//' + url.hostname + '/*';
}

export const config = () => chrome.storage.local.get({ base: '' });

export async function api(base, path, { body, chunk, signal, timeout = 30000 } = {}) {
  const headers = { 'X-VRC-Request': '1' };
  const controller = new AbortController();
  const abort = () => controller.abort();
  const timer = setTimeout(abort, timeout);
  if (signal?.aborted) abort();
  signal?.addEventListener('abort', abort, { once: true });
  try {
    if (body) headers['Content-Type'] = 'application/json';
    const res = await fetch(base + 'api/' + path, {
      method: chunk ? 'PUT' : body ? 'POST' : 'GET', headers,
      credentials: 'include', redirect: 'error', cache: 'no-store', signal: controller.signal,
      body: chunk || (body ? JSON.stringify(body) : undefined)
    });
    const data = await res.json().catch(() => null);
    if (!res.ok) {
      const message = res.status === 401 ? '请在这个浏览器中登录素材库' : data?.error || '素材库请求失败（' + res.status + '）';
      throw Object.assign(new Error(message), { status: res.status, data });
    }
    if (!data) throw new Error('没有收到素材库数据，请核对地址和登录状态');
    return data;
  } catch (error) {
    if (signal?.aborted) throw new DOMException('操作已停止', 'AbortError');
    if (error instanceof TypeError || error.name === 'AbortError') throw new Error('连接素材库失败，请检查网络、证书和扩展权限');
    throw error;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', abort);
  }
}

export async function account(base, expected = '') {
  if (!base) throw new Error('请先连接素材库');
  if (!await chrome.permissions.contains({ origins: [originPattern(base)] })) throw new Error('请在连接设置中重新授权素材库地址');
  const info = await api(base, 'extension/info');
  if (info.protocolVersion !== 1) throw new Error('素材库查询协议不兼容');
  const me = await api(base, 'me');
  if (!me.name || (expected && expected !== me.name)) throw new Error('素材库账号已变化，请重新打开扩展');
  return me;
}

export function can(me, permission) {
  return me.role === 'admin' || (me.role !== 'guest' && Boolean(me.perms?.[permission]));
}
