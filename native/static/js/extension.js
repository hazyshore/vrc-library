'use strict';

// 设置 → 浏览器扩展：开关、访客、名称匹配灵敏度、最近谁在用、接入信息（extension_settings.go）。

const EXT_ROLE = { admin: uiText('管理员'), member: uiText('成员'), guest: uiText('访客') };

function renderExtensionSettings(d) {
  $('extEnabled').checked = !d.disabled;
  $('extGuests').checked = !d.noGuests;
  $('extNameMatch').value = d.nameMatch || 'normal';
  $('extGuests').disabled = $('extNameMatch').disabled = d.disabled;
  $('extStatus').textContent = d.disabled ? uiText('已关闭：扩展查询会被拒绝。') : '';
  const usage = d.usage || [];
  $('extUsage').innerHTML = usage.length
    ? uiMarkup`<table><thead><tr><th>账号</th><th>最近一次</th><th>今天查询</th><th>累计</th><th>浏览器</th></tr></thead><tbody>${usage.map((u) =>
      `<tr><td>${esc(u.name)} <small>${esc(EXT_ROLE[u.role] || u.role)}</small></td><td>${timeAgo(u.last / 1000)}</td><td>${u.today}</td><td>${u.queries}</td><td>${esc(u.client || '—')}</td></tr>`).join('')}</tbody></table>`
    : uiMarkup('<p class="set-help">应用启动以来还没有扩展连上来。在扩展里填好地址、登录素材库后，这里会显示。</p>');
  $('extBase').value = location.origin + location.pathname.replace(/index\.html$/, '');
  $('extInfo').textContent = uiText`协议版本 ${d.protocolVersion} · 素材库 ${d.libraryVersion} · 单个查询 /api/extension/lookup，批量查询 /api/extension/lookup-batch（一次最多 ${d.maxBatch} 个）`;
}

async function loadExtensionSettings() {
  try { renderExtensionSettings(await api('api/extension-settings')); } catch (error) { $('extStatus').textContent = error.message; }
}

function bindExtensionSettings() {
  const save = async () => {
    try {
      renderExtensionSettings(await api('api/extension-settings', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ disabled: !$('extEnabled').checked, noGuests: !$('extGuests').checked, nameMatch: $('extNameMatch').value }),
      }));
      toast(uiText('已保存浏览器扩展设置'));
    } catch (error) { toast(error.message); loadExtensionSettings(); }
  };
  ['extEnabled', 'extGuests', 'extNameMatch'].forEach((id) => $(id).addEventListener('change', save));
  $('extCopy').addEventListener('click', async () => {
    try { await navigator.clipboard.writeText($('extBase').value); toast(uiText('已复制素材库地址')); } catch { $('extBase').select(); toast(uiText('请手动复制（浏览器不让直接写剪贴板）')); }
  });
}
