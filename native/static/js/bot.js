'use strict';

// 设置 → 机器人接入：专用 Token、接入信息、操作记录和拒绝的请求。

const BOT_SCOPE = {
  'catalog:read': uiText('查素材（搜索、详情、分类和模型）'),
  'stats:read': uiText('查数量和容量'),
  'freebies:read': uiText('查免费鸡蛋'),
  'freebies:download': uiText('下载免费鸡蛋到 NAS'),
  'share:create': uiText('分享文件（生成票据）'),
  'share:revoke': uiText('撤销文件票据'),
  'spell:create': uiText('生成魔法咒语'),
};
const BOT_STATUS = { active: uiText('可用'), expired: uiText('已过期'), revoked: uiText('已撤销') };
const BOT_SHARE_STATUS = { waiting: uiText('等待下载'), downloading: uiText('下载中'), done: uiText('已下载'), expired: uiText('没来取，已过期'), revoked: uiText('已撤销') };
const BOT_PLATFORM = new Map([['qq', 'QQ'], ['discord', 'Discord'], ['telegram', 'Telegram']]);
const bot = { data: null };

const botPost = (body) => api('api/bot-admin', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });

function botDate(sec) { return sec ? new Date(sec * 1000).toLocaleString(uiLanguage) : '—'; }

function botAudienceLabel(audience) {
  const channel = audience?.channel;
  const platform = BOT_PLATFORM.get(channel) ?? channel ?? uiText('未知平台');
  return audience?.conversation ? `${platform} · ${audience.conversation}` : platform;
}

function renderBotAdmin(d) {
  bot.data = d;
  $('botTokens').innerHTML = d.tokens.length
    ? uiMarkup`<table><thead><tr><th>名称</th><th>账号</th><th>能做什么</th><th>最近使用</th><th>到期</th><th>状态</th><th></th></tr></thead><tbody>${d.tokens.slice().reverse().map((t) => `<tr class="${t.status === 'active' ? '' : 'off'}">
      <td>${esc(t.name)}<br><small>${esc(t.id)}</small></td><td>${esc(t.user)}</td>
      <td>${t.scopes.map((s) => `<span class="chip" title="${esc(s)}">${esc(BOT_SCOPE[s] || s)}</span>`).join('')}${t.adult ? uiMarkup('<span class="chip">含成人内容</span>') : ''}</td>
      <td>${t.lastUsed ? timeAgo(t.lastUsed) : uiText('还没用过')}</td><td>${t.expires ? botDate(t.expires) : uiText('不过期')}</td><td>${BOT_STATUS[t.status] || t.status}</td>
      <td>${t.status === 'active' ? uiMarkup`<button class="text-btn danger" type="button" data-bot-revoke="${esc(t.id)}">撤销</button>` : ''}</td></tr>`).join('')}</tbody></table>`
    : uiMarkup('<p class="set-help">还没有 Token。</p>');
  const keepUser = $('botUser').value;
  $('botUser').innerHTML = d.accounts.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join('');
  if (keepUser) $('botUser').value = keepUser;
  if (!$('botScopes').querySelector('input')) {
    $('botScopes').insertAdjacentHTML('beforeend', d.scopes.map((s) => `<label><input type="checkbox" value="${esc(s)}"${s.endsWith(':read') ? ' checked' : ''}>${esc(BOT_SCOPE[s] || s)}</label>`).join(''));
  }
  // 内网 HTTP 地址（服务器按本机网卡和监听端口给出）；找不到时提示手动填
  const lan = d.lanUrls || [];
  $('botBase').value = lan[0] || '';
  $('mcpUrl').value = new URL('mcp', location.href).href.split('?')[0];
  $('botBase').placeholder = lan.length ? '' : uiText('请手动填 http://NAS内网IP:端口/');
  $('botLanMore').textContent = d.lanNote || (lan.length > 1 ? uiText`这台 NAS 还有这些内网地址，填哪个都行（选机器人容器能访问到的）：${lan.slice(1).join('、')}` : '');
  $('botInfo').textContent = uiText`HTTP API v1 · 素材库 ${d.version} · api/bot/v1/`;
  const shares = d.shares.map((s) => uiMarkup`<li><span class="bot-rec-kind">文件</span><span class="bot-rec-main"><span class="bot-rec-line"><b>${esc(s.title)}</b> · ${esc(s.name)} · ${formatSize(s.size)}</span><small>${esc(s.tokenName)} → ${esc(botAudienceLabel(s.audience))} · ${botDate(s.created)} · ${BOT_SHARE_STATUS[s.status] || s.status}${s.uses ? uiText` · 请求 ${s.uses} 次` : ''} · ${esc(s.id)}</small></span>${s.status === 'waiting' || s.status === 'downloading' ? uiMarkup`<button class="text-btn danger" type="button" data-bot-share-revoke="${esc(s.id)}">撤销</button>` : ''}</li>`);
  const spells = d.spells.map((s) => uiMarkup`<li><span class="bot-rec-kind spell">咒语</span><span class="bot-rec-main"><b>${esc(s.title)}</b><small>${esc(s.tokenName)} → ${esc(botAudienceLabel(s.audience))} · ${botDate(s.created)} · 到 ${botDate(s.expires)} 失效 · ${esc(s.id)}</small></span></li>`);
  const BOT_API = { info: uiText('能力'), search: uiText('搜索'), items: uiText('详情'), facets: uiText('分类 / 模型'), stats: uiText('统计'), freebies: uiText('免费鸡蛋'), shares: uiText('发文件'), spells: uiText('咒语') };
  const rejects = d.rejects || [];
  $('botRejects').innerHTML = rejects.length
    ? `<ul class="bot-rec-list">${rejects.map((x) => {
      const api = x.path.includes('coopanion-download') ? uiText('取文件') : BOT_API[x.path.replace(/^.*\/v1\//, '').split('/')[0]] || x.path;
      return `<li><span class="bot-rec-kind bad">${x.status}</span><span class="bot-rec-main"><b>${esc(api)}：${esc(x.error || x.code || '')}</b><small>${esc(x.token || uiText('凭据不对'))} · ${esc(x.method)} ${esc(x.path)} · ${botDate(x.time)}${x.code ? ' · ' + esc(x.code) : ''}</small></span></li>`;
    }).join('')}</ul>`
    : uiMarkup('<p class="set-help">最近没有被拒绝的请求。</p>');
  const jobs = (d.jobs || []).map((j) => uiMarkup`<li><span class="bot-rec-kind freebie">免费鸡蛋</span><span class="bot-rec-main"><span class="bot-rec-line"><b>${esc(j.title)}</b> · ${j.files} 个文件 · ${j.ready ? uiText('已入库') : uiText('下载中或未完成')}</span><small>${esc(j.tokenName)} → ${esc(botAudienceLabel(j.audience))} · ${botDate(j.created)} · BOOTH ${esc(j.booth)} · ${esc(j.id)}</small></span></li>`);
  $('botRecords').innerHTML = shares.length || spells.length || jobs.length ? `<ul class="bot-rec-list">${[...jobs, ...shares, ...spells].join('')}</ul>` : uiMarkup('<p class="set-help">还没有发过。</p>');
}

async function loadBotAdmin() {
  try { renderBotAdmin(await api('api/bot-admin')); } catch (error) { $('botTokens').innerHTML = `<p class="set-help">${esc(error.message)}</p>`; }
}

function bindBotAdmin() {
  const run = async (body, done) => {
    try { const d = await botPost(body); renderBotAdmin(d); if (done) done(d); } catch (error) { toast(error.message); }
  };
  $('botCreate').addEventListener('submit', (event) => {
    event.preventDefault();
    const scopes = [...$('botScopes').querySelectorAll('input:checked')].map((i) => i.value);
    run({ action: 'create', name: $('botName').value, user: $('botUser').value, days: Number($('botDays').value), scopes, adult: $('botAdult').checked }, (d) => {
      $('botName').value = '';
      $('botSecretValue').value = d.created.token;
      $('botSecret').hidden = false;
      $('botSecretValue').select();
    });
  });
  $('botSecretCopy').addEventListener('click', () => copyText($('botSecretValue').value, ' Token'));
  $('mcpUrlCopy').addEventListener('click', () => copyText($('mcpUrl').value, uiText(' MCP 地址')));
  $('botSecretHide').addEventListener('click', () => { $('botSecretValue').value = ''; $('botSecret').hidden = true; });
  $('botBaseCopy').addEventListener('click', () => copyText($('botBase').value, uiText('服务地址')));
  $('botIdemGo').addEventListener('click', async () => {
    const key = $('botIdem').value.trim();
    if (key.length < 6) { toast(uiText('幂等键至少填 6 位')); return; }
    try {
      const d = await api('api/bot-admin?idem=' + encodeURIComponent(key));
      const rows = d.idem || [];
      $('botIdemResult').innerHTML = rows.length
        ? `<ul class="bot-rec-list">${rows.map((x) => uiMarkup`<li><span class="bot-rec-kind">${x.kind === 'spell' ? uiText('咒语') : uiText('文件')}</span><span class="bot-rec-main"><b>已处理（${x.status}）</b><small>${botDate(x.created)} · ${esc(x.key.slice(0, 16))}… · ${esc((x.result && x.result.id) || '')}</small></span></li>`).join('')}</ul>`
        : uiMarkup('<p class="set-help">没有这个幂等键的记录：素材库没收到过这个请求（或者处理失败了），机器人可以重新发。</p>');
    } catch (error) { toast(error.message); }
  });
  $('settings').addEventListener('click', (event) => {
    const revoke = event.target.closest('[data-bot-revoke]');
    if (revoke && confirm(uiText('撤销这个 Token？机器人马上就不能用它了，撤销后不能恢复。'))) run({ action: 'revoke', id: revoke.dataset.botRevoke }, () => toast(uiText('已撤销')));
    const share = event.target.closest('[data-bot-share-revoke]');
    if (share) run({ action: 'share-revoke', id: share.dataset.botShareRevoke }, () => toast(uiText('已撤销这张文件票据')));
  });
}
