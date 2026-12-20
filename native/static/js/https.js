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
    status.textContent = share.error || (share.running ? '已开启，访问时使用素材库账号登录。' : '已关闭');
  }
  status.textContent = d.error
    ? d.error
    : d.running
      ? `已开启：局域网里可以用 https://${lan}:${d.port} 试一下${d.proxyProtocol ? '（开了代理协议后只能经 frpc 访问）' : ''}`
      : '未开启';
  renderACME();
  const c = d.cert;
  $('httpsCert').innerHTML = c
    ? `<dl class="https-info">
        <dt>类型</dt><dd>${d.acme ? `自动申请的 Let's Encrypt 证书（签发者：${esc(c.issuer)}；所有设备直接认可）` : d.custom ? `上传的证书（签发者：${esc(c.issuer)}）` : '自动生成（需要在设备上信任根证书，见下方说明）'}</dd>
        <dt>包含地址</dt><dd>${c.names.map(esc).join('、')}</dd>
        <dt>到期</dt><dd>${new Date(c.notAfter).toLocaleDateString()}${d.custom && !d.acme ? '（到期前记得换新的）' : '（到期前自动续期）'}</dd>
        <dt>SHA-256 指纹</dt><dd><code>${esc(c.fingerprint)}</code></dd>
        ${d.ca ? `<dt>根证书指纹</dt><dd><code>${esc(d.ca.fingerprint)}</code></dd>` : ''}
      </dl>`
    : '<p class="set-help">开启后自动生成。</p>';
  $('httpsCA').hidden = d.custom || d.acme || !d.ca;
  $('httpsSelfSigned').hidden = !d.custom && !d.acme;
  const remote = (d.hosts || [])[0] || '穿透服务器的地址';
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
  $('acmeToken').placeholder = d.hasToken ? '已保存（不改就留空）' : '粘贴令牌';
  $('acmeClearToken').hidden = !d.hasToken;
  $('acmeStart').disabled = Boolean(st.running);
  $('acmeStart').textContent = st.running ? '申请中…' : d.acme ? '重新申请' : '申请证书';
  const status = $('acmeStatus');
  status.classList.toggle('warn', Boolean(st.error));
  status.textContent = st.running ? `${st.step || '申请中'}…（一般 1 分钟内完成）`
    : st.error ? `申请失败：${st.error}`
    : d.acme ? `正在使用 ${d.acmeDomain} 的 Let's Encrypt 证书${st.done && !st.done.startsWith('0001') ? `，${new Date(st.done).toLocaleString()} 申请` : ''}，到期前自动续期。`
    : '';
  clearTimeout(renderACME.timer);
  if (st.running) renderACME.timer = setTimeout(async () => { if (!$('settings').hidden) await loadHTTPS(); }, 2000);
}

async function startACME() {
  const domain = $('acmeDomain').value.trim();
  const token = $('acmeToken').value.trim();
  if (!domain) { toast('先填域名'); return; }
  if (!token && !httpsData.hasToken) { toast('先粘贴 Cloudflare API 令牌'); return; }
  const body = { acmeDomain: domain, acmeEmail: $('acmeEmail').value.trim(), cfToken: token, acmeStart: true };
  if (!httpsData.enabled) body.enabled = true; // 申请证书就是为了用 HTTPS：顺便打开
  if (await saveHTTPS(body, '开始申请证书')) $('acmeToken').value = '';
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
  $('httpsToggle').addEventListener('change', (e) => saveHTTPS({ enabled: e.target.checked }, e.target.checked ? 'HTTPS 端口已开启' : 'HTTPS 端口已关闭'));
  $('httpsProxyToggle').addEventListener('change', (e) => {
    if (e.target.checked && !confirm('打开后这个端口只接受 frpc 带「代理协议」的连接。frpc 里已经加上 transport.proxyProtocolVersion = "v2" 了吗？')) { e.target.checked = false; return; }
    saveHTTPS({ proxyProtocol: e.target.checked }, e.target.checked ? '已打开代理协议' : '已关闭代理协议');
  });
  $('httpsSave').addEventListener('click', () => saveHTTPS({
    port: Number($('httpsPort').value) || 0,
    hosts: $('httpsHosts').value.split(/[\s,，]+/).filter(Boolean),
  }, '已保存'));
  $('httpsUploadToggle').addEventListener('click', () => { $('httpsUpload').hidden = !$('httpsUpload').hidden; });
  $('httpsUploadSave').addEventListener('click', async () => {
    const ok = await saveHTTPS({ cert: $('httpsCertPem').value.trim(), key: $('httpsKeyPem').value.trim() }, '已换成上传的证书');
    if (ok) { $('httpsCertPem').value = ''; $('httpsKeyPem').value = ''; $('httpsUpload').hidden = true; }
  });
  $('httpsSelfSigned').addEventListener('click', () => saveHTTPS({ useSelfSigned: true }, '已换回自动生成的证书'));
  $('acmeStart').addEventListener('click', startACME);
  $('acmeClearToken').addEventListener('click', () => { if (confirm('删除保存的 Cloudflare API 令牌？删除后证书到期时不能自动续期。')) saveHTTPS({ cfToken: '-' }, '已删除令牌'); });
}

/* ---------- 设置 → BOOTH：访问 BOOTH 的代理（netproxy.go） ---------- */

function netTime(sec) {
  return new Date(sec * 1000).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

function probeText(r) {
  if (!r) return '无可用代理';
  return r.ok ? `${r.ms} ms` : `失败（${r.error || 'HTTP ' + r.status}）`;
}

let networkBusy = false;

function renderNetwork(d) {
  if (document.activeElement !== $('netProxy')) $('netProxy').value = d.proxy || '';
  const a = d.accelerator;
  $('boothAccel').hidden = !a;
  $('boothAccelDockerHint').hidden = !d.acceleratorDocker;
  if (a) renderBoothAccelerator(a);
  $('netProxyHelp').textContent = a?.enabled
    ? 'BOOTH 正在使用内置加速。关闭内置加速后，BOOTH 会使用这里保存的外部代理。'
    : '已有 HTTP 或 SOCKS5 代理时，可填写素材库后端能访问的地址。代理不可用时自动直连，5 分钟后再试。';
  let text;
  if (a?.enabled && !a.ready) text = '加速组件暂时不可用，正在直连。';
  else if (!a?.enabled && !d.proxy) text = '没有设代理，直接访问 BOOTH。';
  else if (d.downUntil) text = `代理暂时不可用，正在直连（${netTime(d.downUntil)} 后再试代理）${!a?.enabled && d.lastError ? '。原因：' + d.lastError : ''}`;
  else if (d.route === 'proxy') text = '最近一次经代理访问 BOOTH 成功。';
  else text = '已设代理，还没有访问过 BOOTH。';
  $('netProxyStatus').textContent = text;
  $('boothLatency').hidden = !d.itemDirect;
  if (d.itemDirect) {
    for (const [key, id] of Object.entries({
      itemDirect: 'boothItemDirect', itemProxy: 'boothItemProxy',
      imageDirect: 'boothImageDirect', imageProxy: 'boothImageProxy',
    })) $(id).textContent = probeText(d[key]);
  }
}

function renderBoothAccelerator(a) {
  const hasNodes = a.nodes.length > 0;
  $('boothAccelEnabled').checked = a.enabled;
  $('boothAccelEnabled').disabled = !hasNodes;
  $('boothAccelNodeRow').hidden = !hasNodes;
  $('boothAccelRemove').hidden = !hasNodes;
  const select = $('boothAccelNode');
  if (select.options.length !== a.nodes.length || a.nodes.some((name, i) => select.options[i].value !== name)) {
    select.replaceChildren(...a.nodes.map(name => new Option(name, name)));
  }
  select.value = a.node;
  $('boothAccelStatus').textContent = a.error || (hasNodes && !a.enabled ? '配置已保存，可以启用加速。' : '');
}

async function loadNetwork() {
  if (networkBusy) return;
  try { renderNetwork(await api('api/network')); } catch (error) { $('netProxyStatus').textContent = error.message; }
}

function networkJSON(body) {
  return { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) };
}

async function updateBoothAccelerator(options, query = '') {
  if (networkBusy) return;
  networkBusy = true;
  const panel = $('boothAccel');
  panel.inert = true;
  $('netProxyTest').disabled = true;
  $('netProxySave').disabled = true;
  $('boothAccelStatus').textContent = '正在应用加速设置…';
  try {
    await api('api/booth-accelerator' + query, options);
    renderNetwork(await api('api/network'));
  } catch (error) {
    try { renderNetwork(await api('api/network')); } catch (_) {}
    $('boothAccelStatus').textContent = error.message;
  } finally {
    panel.inert = false;
    $('netProxyTest').disabled = false;
    $('netProxySave').disabled = false;
    networkBusy = false;
  }
}

function bindNetwork() {
  enhanceSelect($('boothAccelNode'), { allowTouch: true });
  $('boothAccelImport').addEventListener('click', () => $('boothAccelFile').click());
  $('boothAccelFile').addEventListener('change', () => {
    const input = $('boothAccelFile');
    const file = input.files[0];
    input.value = '';
    if (file) updateBoothAccelerator({ method: 'POST', headers: { 'Content-Type': 'application/octet-stream' }, body: file }, '?action=import');
  });
  $('boothAccelNode').addEventListener('change', () => updateBoothAccelerator(networkJSON({ action: 'select', node: $('boothAccelNode').value })));
  $('boothAccelEnabled').addEventListener('change', () => updateBoothAccelerator(networkJSON({ action: 'enable', enabled: $('boothAccelEnabled').checked })));
  $('boothAccelRemove').addEventListener('click', () => {
    if (confirm('移除已导入的 Clash 配置和全部节点？')) updateBoothAccelerator(networkJSON({ action: 'remove' }));
  });
  $('netProxySave').addEventListener('click', async () => {
    try {
      renderNetwork(await api('api/network', networkJSON({ proxy: $('netProxy').value.trim() })));
      toast($('netProxy').value.trim() ? '已保存外部代理' : '已清除外部代理');
    } catch (error) { toast(error.message); }
  });
  $('netProxy').addEventListener('keydown', (event) => { if (event.key === 'Enter') $('netProxySave').click(); });
  $('netProxyTest').addEventListener('click', async () => {
    const btn = $('netProxyTest');
    networkBusy = true;
    btn.disabled = true;
    $('netProxySave').disabled = true;
    $('boothAccel').inert = true;
    $('boothLatency').hidden = true;
    $('netProxyStatus').textContent = '正在请求商品资料和商品图，最多等待 15 秒…';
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
