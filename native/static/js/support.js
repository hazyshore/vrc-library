'use strict';

// Keep only known operation names and numeric diagnostics. Query strings, error
// messages and request bodies can contain filenames, account details or keys.
const supportTimeline = [];
const supportOperations = new Set(('items state settings upload move merge backup tree trash sources ' +
  'part-find assistant booth booth-owned netdisk boards search thumb raw about mod modinfo scan').split(' '));

function recordSupportEvent(message) {
  supportTimeline.push(new Date().toISOString() + '  ' + message);
  if (supportTimeline.length > 80) supportTimeline.shift();
}

function recordSupportRequest(input, status, started, desktop = false) {
  try {
    const url = new URL(input instanceof Request ? input.url : input, document.baseURI);
    if (!desktop && url.origin !== location.origin) return;
    const operation = url.pathname.match(/(?:^|\/)api\/([^/]+)/)?.[1];
    const label = supportOperations.has(operation) ? operation : uiText('其他');
    const ms = Math.round(performance.now() - started);
    recordSupportEvent(`${desktop ? uiText('桌面接口') : uiText('页面请求')} ${label} · ${status ? 'HTTP ' + status : uiText('网络连接失败')} · ${ms} ms`);
  } catch { /* An unrecognized request still follows its normal fetch path. */ }
}

function supportErrorType(error) {
  const type = error?.name;
  return ['TypeError', 'ReferenceError', 'RangeError', 'SyntaxError', 'AbortError',
    'QuotaExceededError', 'SecurityError', 'NetworkError', 'TimeoutError'].includes(type) ? type : 'Error';
}

window.addEventListener('error', event => {
  if (event instanceof ErrorEvent) {
    const script = Array.from(document.scripts).find(s => s.src === event.filename);
    const name = script?.getAttribute('src')?.match(/^js\/([\w-]+\.js)(?:\?v=[a-f0-9]+)?$/)?.[1];
    recordSupportEvent(uiText`脚本异常 · ${supportErrorType(event.error)} · ${name || uiText('未知脚本')} · 行 ${event.lineno} 列 ${event.colno}`);
  } else if (event.target instanceof HTMLScriptElement || event.target instanceof HTMLLinkElement) {
    recordSupportEvent(uiText('页面脚本或样式加载失败'));
  }
}, true);
window.addEventListener('unhandledrejection', event => recordSupportEvent(uiText('页面异步操作异常 · ') + supportErrorType(event.reason)));

async function exportSupportLog() {
  const button = $('aboutExportSupport');
  const status = $('aboutExportStatus');
  const description = $('aboutProblem').value.trim();
  const events = supportTimeline.slice();
  const now = new Date();
  const browser = navigator.userAgent.match(/(?:Edg|Firefox|Chrome|Version)\/[\d.]+/g) || [];
  const lines = [uiText('VRC 素材库诊断日志'), uiText('生成时间 ') + now.toISOString(),
    uiText('问题描述 ') + (description || uiText('未填写')), uiText('服务端版本 ') + (settingsData?.version || uiText('未知')),
    uiText('访问方式 ') + (inDesktop ? uiText('桌面客户端') : window.top === window.self ? uiText('浏览器') : uiText('内嵌页面')),
    uiText('浏览器版本标识 ') + (browser.join(' ') || uiText('未知')), uiText`窗口 ${innerWidth} × ${innerHeight}`];
  $('aboutExportFallback').hidden = true;
  button.disabled = true;
  status.textContent = uiText('正在整理日志…');
  try {
    if (inDesktop) lines.push(uiText('桌面客户端版本 ') + (about.desktopVersion || uiText('未知')));
    if (isAdminUser()) {
      try {
        const response = await nativeFetch('api/about/support', { signal: AbortSignal.timeout(5000) });
        if (!response.ok) throw new Error();
        const data = await response.json();
        lines.push('', uiText('服务端状态'), uiText('运行环境 ') + data.environment,
          uiText('扫描 ') + data.scanState + ' · ' + aboutDate(data.scanAt) + ' · ' + aboutDuration(data.scanSeconds),
          uiText('备份 ') + data.backupStatus + ' · ' + aboutDate(data.backupAt),
          ...data.issues, '', uiText('最近服务端事件'), ...(data.events || []).map(e => e.at + '  ' + e.message));
      } catch { lines.push(uiText('导出时未能读取服务端日志')); }
    }
    lines.push('', uiText('本页最近事件'), ...(events.length ? events : [uiText('暂无记录')]));
    const text = lines.join('\n');
    const name = 'vrc-diagnostic-' + now.toISOString().replace(/[:.]/g, '-') + '.txt';
    const url = URL.createObjectURL(new Blob([text], { type: 'text/plain;charset=utf-8' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = name;
    document.body.append(link);
    try { link.click(); } finally { link.remove(); setTimeout(() => URL.revokeObjectURL(url), 60000); }
    status.textContent = uiText('已请求下载。也可以复制下方日志发给维护者。');
  } catch {
    status.textContent = uiText('无法保存文件，可以复制下方日志。');
  } finally {
    const field = $('aboutExportFallback');
    field.hidden = false;
    field.value = lines.join('\n');
    button.disabled = false;
  }
}
