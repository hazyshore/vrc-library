'use strict';
// 设置 → 外网访问：HTTPS 端口、代理协议、证书（自动生成 / 上传自己的）。只有管理员。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

let httpsData = null;

async function loadHTTPS() {
  try { httpsData = await api('api/https'); } catch (error) { $('httpsStatus').textContent = error.message; return; }
  renderHTTPS();
}

function renderHTTPS() {
  const d = httpsData;
  $('httpsToggle').checked = d.enabled;
  $('httpsPort').value = d.port;
  $('httpsProxyToggle').checked = d.proxyProtocol;
  if (document.activeElement !== $('httpsHosts')) $('httpsHosts').value = (d.hosts || []).join('\n');
  const status = $('httpsStatus');
  status.classList.toggle('warn', Boolean(d.error));
  // 局域网地址：192.168 优先（172.x 常是虚拟网卡）
  const names = d.names || [];
  const lan = names.find((n) => n.startsWith('192.168.')) || names.find((n) => /^(10\.|172\.(1[6-9]|2\d|3[01])\.)/.test(n)) || location.hostname;
  const share = d.desktopHTTP;
  $('desktopHTTPBlock').hidden = !share;
  if (share) {
    $('desktopHTTPToggle').checked = share.enabled;
    const status = $('desktopHTTPStatus');
    status.classList.toggle('warn', Boolean(share.error));
    status.textContent = share.error || (share.running ? uiText('已开启，访问时使用素材库账号登录。') : uiText('已关闭'));
  }
  status.textContent = d.error
    ? d.error
    : d.running
      ? uiText`已开启：局域网里可以用 https://${lan}:${d.port} 试一下${d.proxyProtocol ? uiText('（开了代理协议后只能经 frpc 访问）') : ''}`
      : uiText('未开启');
  renderACME();
  const c = d.cert;
  $('httpsCert').innerHTML = c
    ? uiMarkup`<dl class="https-info">
        <dt>类型</dt><dd>${d.acme ? uiText`自动申请的 Let's Encrypt 证书（签发者：${esc(c.issuer)}；所有设备直接认可）` : d.custom ? uiText`上传的证书（签发者：${esc(c.issuer)}）` : uiText('自动生成（需要在设备上信任根证书，见下方说明）')}</dd>
        <dt>包含地址</dt><dd>${c.names.map(esc).join('、')}</dd>
        <dt>到期</dt><dd>${new Date(c.notAfter).toLocaleDateString(uiLanguage)}${d.custom && !d.acme ? uiText('（到期前记得换新的）') : uiText('（到期前自动续期）')}</dd>
        <dt>SHA-256 指纹</dt><dd><code>${esc(c.fingerprint)}</code></dd>
        ${d.ca ? uiMarkup`<dt>根证书指纹</dt><dd><code>${esc(d.ca.fingerprint)}</code></dd>` : ''}
      </dl>`
    : uiMarkup('<p class="set-help">开启后自动生成。</p>');
  $('httpsCA').hidden = d.custom || d.acme || !d.ca;
  $('httpsSelfSigned').hidden = !d.custom && !d.acme;
  const remote = (d.hosts || [])[0] || uiText('穿透服务器的地址');
  $('httpsFrpc').textContent = `# frpc.toml（frp 0.52 及以上）
[[proxies]]
name = "vrc-library"
type = "tcp"
localIP = "127.0.0.1"   # frpc 与素材库在同一设备时使用；在其他设备上运行时填素材库的局域网 IP
localPort = ${d.port}
remotePort = 18487        # 换成服务商分配给你的远程端口
${d.proxyProtocol ? '' : '# 想让素材库看到访客真实 IP：加上下面这行，再打开上面的「代理协议」\n# '}transport.proxyProtocolVersion = "v2"

# 之后访问：https://${remote}:18487`;
}

// 自动申请：填写区、进度；申请中每 2 秒刷新一次
function renderACME() {
  const d = httpsData;
  const st = d.acmeStatus || {};
  if (document.activeElement !== $('acmeDomain')) $('acmeDomain').value = d.acmeDomain || (d.hosts || []).find((h) => /[a-z]/.test(h) && h.includes('.')) || '';
  if (document.activeElement !== $('acmeEmail')) $('acmeEmail').value = d.acmeEmail || '';
  $('acmeToken').placeholder = d.hasToken ? uiText('已保存（不改就留空）') : uiText('粘贴令牌');
  $('acmeClearToken').hidden = !d.hasToken;
  $('acmeStart').disabled = Boolean(st.running);
  $('acmeStart').textContent = st.running ? uiText('申请中…') : d.acme ? uiText('重新申请') : uiText('申请证书');
  const status = $('acmeStatus');
  status.classList.toggle('warn', Boolean(st.error));
  status.textContent = st.running ? uiText`${st.step || uiText('申请中')}…（一般 1 分钟内完成）`
    : st.error ? uiText`申请失败：${st.error}`
    : d.acme ? uiText`正在使用 ${d.acmeDomain} 的 Let's Encrypt 证书${st.done && !st.done.startsWith('0001') ? uiText`，${new Date(st.done).toLocaleString(uiLanguage)} 申请` : ''}，到期前自动续期。`
    : '';
  clearTimeout(renderACME.timer);
  if (st.running) renderACME.timer = setTimeout(async () => { if (!$('settings').hidden) await loadHTTPS(); }, 2000);
}

async function startACME() {
  const domain = $('acmeDomain').value.trim();
  const token = $('acmeToken').value.trim();
  if (!domain) { toast(uiText('先填域名')); return; }
  if (!token && !httpsData.hasToken) { toast(uiText('先粘贴 Cloudflare API 令牌')); return; }
  const body = { acmeDomain: domain, acmeEmail: $('acmeEmail').value.trim(), cfToken: token, acmeStart: true };
  if (!httpsData.enabled) body.enabled = true; // 申请证书就是为了用 HTTPS：顺便打开
  if (await saveHTTPS(body, uiText('开始申请证书'))) $('acmeToken').value = '';
}

async function saveHTTPS(body, message) {
  try {
    httpsData = await api('api/https', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
    renderHTTPS();
    if (httpsData.error) toast(httpsData.error); else if (message) toast(message);
    return true;
  } catch (error) {
    toast(error.message);
    if (httpsData) renderHTTPS(); // 开关放回原样
    return false;
  }
}

function bindHTTPS() {
  $('desktopHTTPToggle').addEventListener('change', async (e) => {
    const toggle = e.target;
    toggle.disabled = true;
    try {
      httpsData = await api('api/https', {method: 'POST', headers: {'Content-Type': 'application/json'},
        body: JSON.stringify({desktopHTTP: toggle.checked})});
      renderHTTPS();
    } catch (error) {
      await loadHTTPS();
      $('desktopHTTPStatus').textContent = error.message;
      $('desktopHTTPStatus').classList.add('warn');
    } finally { toggle.disabled = false; }
  });
  $('httpsToggle').addEventListener('change', (e) => saveHTTPS({ enabled: e.target.checked }, e.target.checked ? uiText('HTTPS 端口已开启') : uiText('HTTPS 端口已关闭')));
  $('httpsProxyToggle').addEventListener('change', (e) => {
    if (e.target.checked && !confirm(uiText('打开后这个端口只接受 frpc 带「代理协议」的连接。frpc 里已经加上 transport.proxyProtocolVersion = "v2" 了吗？'))) { e.target.checked = false; return; }
    saveHTTPS({ proxyProtocol: e.target.checked }, e.target.checked ? uiText('已打开代理协议') : uiText('已关闭代理协议'));
  });
  $('httpsSave').addEventListener('click', () => saveHTTPS({
    port: Number($('httpsPort').value) || 0,
    hosts: $('httpsHosts').value.split(/[\s,，]+/).filter(Boolean),
  }, uiText('已保存')));
  $('httpsUploadToggle').addEventListener('click', () => { $('httpsUpload').hidden = !$('httpsUpload').hidden; });
  $('httpsUploadSave').addEventListener('click', async () => {
    const ok = await saveHTTPS({ cert: $('httpsCertPem').value.trim(), key: $('httpsKeyPem').value.trim() }, uiText('已换成上传的证书'));
    if (ok) { $('httpsCertPem').value = ''; $('httpsKeyPem').value = ''; $('httpsUpload').hidden = true; }
  });
  $('httpsSelfSigned').addEventListener('click', () => saveHTTPS({ useSelfSigned: true }, uiText('已换回自动生成的证书')));
  $('acmeStart').addEventListener('click', startACME);
  $('acmeClearToken').addEventListener('click', () => { if (confirm(uiText('删除保存的 Cloudflare API 令牌？删除后证书到期时不能自动续期。'))) saveHTTPS({ cfToken: '-' }, uiText('已删除令牌')); });
}

/* ---------- 设置 → BOOTH：商店访问代理（netproxy.go） ---------- */

function netTime(sec) {
  return new Date(sec * 1000).toLocaleTimeString(uiLanguage, { hour: '2-digit', minute: '2-digit' });
}

function probeText(r) {
  if (!r) return uiText('无可用代理');
  if (r.redirect) return uiText`跳转 HTTP ${r.status}（${r.ms} ms）`;
  return r.ok ? `${r.ms} ms` : uiText`失败（${r.error || 'HTTP ' + r.status}）`;
}

let networkBusy = false;
let boothNodeRevision;
let boothTestRequest;
const boothDelays = new Map();

function revealBoothResult(element) {
  if (element.hidden || !element.animate || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  element.getAnimations().forEach(animation => animation.cancel());
  element.animate([
    { opacity: .45, transform: 'translateY(4px)' },
    { opacity: 1, transform: 'translateY(0)' },
  ], { duration: 240, easing: 'ease-out' });
}

function renderNetwork(d) {
  if (document.activeElement !== $('netProxy')) $('netProxy').value = d.proxy || '';
  const a = d.accelerator;
  $('boothAccel').hidden = !a;
  $('boothAccelDockerHint').hidden = !d.acceleratorDocker;
  if (a) renderBoothAccelerator(a);
  $('netProxyHelp').textContent = a?.enabled
    ? uiText('五家商店的商品资料和图片、BOOTH 已购和免费鸡蛋下载优先使用当前节点。关闭内置加速后使用下方的外部代理。')
    : uiText('外部 HTTP 或 SOCKS5 代理支持五家商店的商品资料和图片，以及 BOOTH 已购和免费鸡蛋下载。代理失败时仅该域名直连 5 分钟。');
  let text;
  if (a?.enabled && !a.ready) text = uiText('加速组件暂时不可用，正在直连。');
  else if (!a?.enabled && !d.proxy) text = uiText('未设置代理，直接访问商店。');
  else if (d.downUntil) text = uiText`最近请求的域名暂时直连（${netTime(d.downUntil)} 后再试代理）${!a?.enabled && d.lastError ? uiText('。原因：') + d.lastError : ''}`;
  else if (d.route === 'proxy') text = uiText('最近一次请求已走代理。各商店的连通情况请点「对比直连和代理」。');
  else text = uiText('已设置代理，尚无访问记录。');
  $('netProxyStatus').textContent = text;
  $('boothLatency').hidden = !d.itemDirect;
  if (d.itemDirect) {
    for (const [key, id] of Object.entries({
      itemDirect: 'boothItemDirect', itemProxy: 'boothItemProxy',
      imageDirect: 'boothImageDirect', imageProxy: 'boothImageProxy',
    })) $(id).textContent = probeText(d[key]);
    for (const shop of ['gumroad', 'payhip', 'itch', 'jinxxy']) {
      for (const route of ['Direct', 'Proxy']) $(shop + route).textContent = probeText(d[shop + route]);
    }
  }
}

function renderBoothAccelerator(a) {
  const hasNodes = a.nodes.length > 0;
  if (boothNodeRevision !== a.revision) {
    boothTestRequest?.abort();
    boothNodeRevision = a.revision;
    boothDelays.clear();
    $('boothTestStatus').textContent = '';
    $('boothTestProgress').hidden = true;
    $('boothLastProbe').hidden = true;
  }
  const sub = a.subscription;
  $('boothSubInfo').hidden = !sub;
  $('boothSubscribe').textContent = sub ? uiText('更换订阅') : uiText('导入订阅');
  if (sub) {
    $('boothSubAuto').checked = sub.auto;
    const fields = [uiText`${a.nodes.length} 个节点`];
    const quota = $('boothQuota');
    quota.hidden = sub.remaining == null || !sub.total;
    if (!quota.hidden) {
      fields.push(uiText`剩余 ${formatBytes(sub.remaining) || '0 B'} / ${formatBytes(sub.total)}`);
      quota.firstElementChild.style.transform = `scaleX(${sub.remaining / sub.total})`;
    }
    if (sub.expire) fields.push(new Date(sub.expire * 1000).toLocaleDateString(uiLanguage) + uiText(' 到期'));
    fields.push(uiText('上次更新 ') + new Date(sub.updated * 1000).toLocaleString(uiLanguage));
    $('boothSubSummary').replaceChildren(...fields.map(text => {
      const field = document.createElement('span');
      field.textContent = text;
      return field;
    }));
    $('boothSubError').textContent = sub.error ? uiText('更新失败，已保留原配置。') + sub.error : '';
  }
  $('boothAccelEnabled').checked = a.enabled;
  $('boothAccelEnabled').disabled = !hasNodes;
  $('boothNodeActions').hidden = !hasNodes;
  renderBoothNodes(a.nodes, a.node);
  $('boothAccelStatus').textContent = a.error || (hasNodes && !a.enabled ? uiText('配置已保存，可以启用加速。') : '');
}

function renderBoothNodes(names, selected) {
  const select = $('boothAccelNode');
  const delay = name => boothDelays.get(name) || Number.MAX_SAFE_INTEGER;
  const sorted = [...names].sort((a, b) => delay(a) - delay(b));
  select.replaceChildren(...sorted.map(name => {
    const ms = boothDelays.get(name);
    const suffix = ms == null ? '' : ms ? ` · ${ms} ms` : uiText(' · 不可用');
    return new Option(name + suffix, name);
  }));
  select.value = selected;
}

function leaveBoothNetwork() {
  boothTestRequest?.abort();
  $('boothSubURL').value = '';
}

async function testBoothNodes() {
  if (boothTestRequest) {
    boothTestRequest.abort();
    return;
  }
  if (networkBusy) return;
  const request = new AbortController();
  boothTestRequest = request;
  const revision = boothNodeRevision;
  const select = $('boothAccelNode');
  const names = [...select.options].map(option => option.value);
  const queue = names.values();
  const status = $('boothTestStatus');
  const button = $('boothNodeTest');
  const progress = $('boothTestProgress');
  const latest = $('boothLastProbe');
  progress.getAnimations().forEach(animation => animation.cancel());
  progress.firstElementChild.style.transform = 'scaleX(0)';
  progress.hidden = false;
  button.setAttribute('aria-busy', 'true');
  button.textContent = uiText('停止测速');
  boothDelays.clear();
  renderBoothNodes(names, select.value);
  status.textContent = uiText`正在测试 HTTPS 延迟 0 / ${names.length}`;
  async function worker() {
    for (const node of queue) {
      if (request.signal.aborted) return;
      const options = networkJSON({ action: 'delay', node, revision });
      const result = await api('api/booth-accelerator', { ...options, signal: request.signal });
      if (request.signal.aborted) return;
      boothDelays.set(node, result.ms);
      progress.firstElementChild.style.transform = `scaleX(${boothDelays.size / names.length})`;
      latest.hidden = false;
      latest.firstElementChild.textContent = node;
      latest.lastElementChild.textContent = result.ms ? `${result.ms} ms` : uiText('不可用');
      revealBoothResult(latest);
      status.textContent = uiText`正在测试 HTTPS 延迟 ${boothDelays.size} / ${names.length}`;
    }
  }
  try {
    await Promise.all([worker(), worker(), worker()]);
    if (!request.signal.aborted) {
      const usable = [...boothDelays.values()].filter(ms => ms > 0).length;
      status.textContent = uiText`${usable} / ${names.length} 个节点可用，展开节点列表查看 HTTPS 延迟。`;
    }
  } catch (error) {
    if (!request.signal.aborted) {
      request.abort(error);
      await loadNetwork();
      status.textContent = error.message;
    }
  } finally {
    if (request.signal.aborted || !progress.animate || matchMedia('(prefers-reduced-motion: reduce)').matches) {
      progress.hidden = true;
    } else {
      const fade = progress.animate([{ opacity: 1 }, { opacity: 0 }], { delay: 200, duration: 180 });
      fade.onfinish = () => { progress.hidden = true; };
    }
    latest.hidden = true;
    button.removeAttribute('aria-busy');
    if (revision === boothNodeRevision) {
      if (request.signal.reason?.name === 'AbortError') status.textContent = uiText('已停止测速');
      renderBoothNodes(names, select.value);
      revealBoothResult(status);
    }
    button.textContent = uiText('节点测速');
    boothTestRequest = null;
  }
}

async function loadNetwork() {
  if (networkBusy) return;
  try { renderNetwork(await api('api/network')); } catch (error) { $('netProxyStatus').textContent = error.message; }
}

function networkJSON(body) {
  return { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

async function updateBoothAccelerator(options, trigger) {
  if (networkBusy) return;
  boothTestRequest?.abort();
  networkBusy = true;
  const panel = $('boothAccel');
  panel.inert = true;
  trigger?.setAttribute('aria-busy', 'true');
  $('netProxyTest').disabled = true;
  $('netProxySave').disabled = true;
  $('boothAccelStatus').textContent = uiText('正在应用加速设置…');
  try {
    const query = options.body instanceof File ? '?action=import' : '';
    const result = await api('api/booth-accelerator' + query, options);
    $('boothSubURL').value = '';
    renderBoothAccelerator(result);
    if (trigger) revealBoothResult(result.subscription ? $('boothSubInfo') : $('boothNodeActions'));
    renderNetwork(await api('api/network'));
  } catch (error) {
    try { renderNetwork(await api('api/network')); } catch (_) {}
    if ($('boothSubInfo').hidden || !$('boothSubError').textContent.endsWith(error.message)) {
      $('boothAccelStatus').textContent = error.message;
    }
  } finally {
    trigger?.removeAttribute('aria-busy');
    panel.inert = false;
    $('netProxyTest').disabled = false;
    $('netProxySave').disabled = false;
    networkBusy = false;
  }
}

function bindNetwork() {
  enhanceSelect($('boothAccelNode'), { allowTouch: true });
  $('boothSubscribe').addEventListener('click', () => {
    const url = $('boothSubURL').value.trim();
    if (!url) {
      $('boothAccelStatus').textContent = uiText('请先粘贴 Clash 订阅链接。');
      $('boothSubURL').focus();
      return;
    }
    updateBoothAccelerator(networkJSON({ action: 'subscribe', url }), $('boothSubscribe'));
  });
  $('boothSubURL').addEventListener('keydown', event => {
    if (event.key === 'Enter') $('boothSubscribe').click();
  });
  $('boothSubAuto').addEventListener('change', () => updateBoothAccelerator(networkJSON({ action: 'auto', enabled: $('boothSubAuto').checked })));
  $('boothSubRefresh').addEventListener('click', () => updateBoothAccelerator(networkJSON({ action: 'refresh' }), $('boothSubRefresh')));
  $('boothNodeTest').addEventListener('click', testBoothNodes);
  $('boothAccelImport').addEventListener('click', () => $('boothAccelFile').click());
  $('boothAccelFile').addEventListener('change', () => {
    const input = $('boothAccelFile');
    const file = input.files[0];
    input.value = '';
    if (!file || (!$('boothSubInfo').hidden && !confirm(uiText('导入 YAML 文件将替换当前订阅并停止自动更新，继续吗？')))) return;
    updateBoothAccelerator({ method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file }, $('boothAccelImport'));
  });
  $('boothAccelNode').addEventListener('change', () => updateBoothAccelerator(networkJSON({ action: 'select', node: $('boothAccelNode').value })));
  $('boothAccelEnabled').addEventListener('change', () => updateBoothAccelerator(networkJSON({ action: 'enable', enabled: $('boothAccelEnabled').checked })));
  $('boothAccelRemove').addEventListener('click', () => {
    if (confirm(uiText('移除已导入的 Clash 配置和全部节点？'))) updateBoothAccelerator(networkJSON({ action: 'remove' }));
  });
  $('netProxySave').addEventListener('click', async () => {
    try {
      renderNetwork(await api('api/network', networkJSON({ proxy: $('netProxy').value.trim() })));
      toast($('netProxy').value.trim() ? uiText('已保存外部代理') : uiText('已清除外部代理'));
    } catch (error) { toast(error.message); }
  });
  $('netProxy').addEventListener('keydown', (event) => { if (event.key === 'Enter') $('netProxySave').click(); });
  $('netProxyTest').addEventListener('click', async () => {
    boothTestRequest?.abort();
    const btn = $('netProxyTest');
    networkBusy = true;
    btn.disabled = true;
    $('netProxySave').disabled = true;
    $('boothAccel').inert = true;
    $('boothLatency').hidden = true;
    $('netProxyStatus').textContent = uiText('正在对比五家商店的直连和代理，最多等待 15 秒…');
    try {
      renderNetwork(await api('api/network', networkJSON({ action: 'test' })));
    } catch (error) {
      $('netProxyStatus').textContent = error.message;
    } finally {
      $('boothAccel').inert = false;
      $('netProxySave').disabled = false;
      btn.disabled = false;
      networkBusy = false;
    }
  });
}
