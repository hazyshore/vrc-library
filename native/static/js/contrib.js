'use strict';
// 设置 → 贡献：我的贡献值、兑换今天额外的下载额度、排行、得分规则、记录；管理员可以调整分数和兑换比例。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const contribView = { data: null };
const CONTRIB_KINDS = ['upload', 'organize', 'bind', 'fix'];

async function loadContrib() {
  const who = isAdminUser() ? $('contribWho').value : '';
  try {
    contribView.data = await api('api/contrib' + (who ? '?user=' + encodeURIComponent(who) : ''));
  } catch (error) {
    $('contribMe').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
    return;
  }
  renderContrib();
}

function renderContrib() {
  const d = contribView.data;
  if (!d) return;
  const L = d.labels || {};
  const m = d.me;
  $('contribMe').innerHTML = `
    <div class="contrib-stat big"><b>${m.balance.toLocaleString()}</b><span>可用积分</span></div>
    <div class="contrib-stat"><b>${m.earned.toLocaleString()}</b><span>累计积分</span></div>
    <div class="contrib-stat"><b>${m.month.toLocaleString()}</b><span>本月</span></div>
    <div class="contrib-stat"><b>${d.rank ? '第 ' + d.rank : '—'}</b><span>排名</span></div>`;

  // 兑换：只有有每日下载限量的账号需要
  const q = d.quota || {};
  $('contribRedeem').hidden = !q.limit;
  if (q.limit) {
    $('contribRedeemHelp').textContent = `每 1 GB 需 ${d.rate} 积分，当日有效（0 点作废）。今天额度 ${formatSize(q.limit)}${q.bonus ? `（其中兑换 ${formatSize(q.bonus)}）` : ''}，已用 ${q.used ? formatSize(q.used) : '0'}。`;
    for (const opt of $('contribGB').options) opt.disabled = Number(opt.value) * d.rate > m.balance;
    $('contribRedeemBtn').disabled = d.rate > m.balance;
  }

  $('contribBoard').innerHTML = `<thead><tr><th>#</th><th>账号</th><th>本月</th><th>累计</th>${CONTRIB_KINDS.map((k) => `<th>${esc(L[k] || k)}</th>`).join('')}</tr></thead>
    <tbody>${d.board.map((r, i) => `<tr class="${r.user.toLowerCase() === me.name.toLowerCase() ? 'me' : ''}">
      <td class="rank r${i + 1}">${i + 1}</td><td>${esc(r.user)}</td><td>${r.month.toLocaleString()}</td><td><b>${r.earned.toLocaleString()}</b></td>
      ${CONTRIB_KINDS.map((k) => `<td>${(r.kinds[k] || 0).toLocaleString()}</td>`).join('')}</tr>`).join('')}</tbody>`;

  // 得分规则：管理员每项都能改（0 = 不计分），成员只看
  const admin = isAdminUser();
  $('contribRules').innerHTML = d.rules.map((r) => `<li class="${r.points ? '' : 'off'}">${admin
    ? `<input class="contrib-pts" type="number" min="0" max="1000" step="1" value="${r.points}" data-rule="${esc(r.id)}" aria-label="${esc(r.text)} 的分数" title="默认 ${r.default} 分；0 = 不计分">`
    : `<span class="pts">${r.points ? '+' + r.points : '不计分'}</span>`}<span class="kind">${esc(L[r.kind] || r.kind)}</span><span>${esc(r.text)}${admin && r.points !== r.default ? `<small class="contrib-default">（默认 ${r.default}）</small>` : ''}</span></li>`).join('');
  $('contribRulesActions').hidden = !admin;

  $('contribRecent').innerHTML = d.recent.map((e) => {
    const t = new Date(e.time * 1000);
    const showUser = isAdminUser() && !$('contribWho').value;
    return `<li class="${e.revoked ? 'revoked' : ''}"><time datetime="${t.toISOString()}" title="${esc(t.toLocaleString())}">${esc(activityTime(t))}</time>
      <span class="kind ${e.points < 0 ? 'neg' : ''}">${e.points > 0 ? '+' : ''}${e.points}</span>
      <span class="text">${showUser ? `<span class="user">${esc(e.user)}</span>` : ''}${esc(e.text)}${e.revoked ? '（已撤销，不算分）' : ''}</span></li>`;
  }).join('') || '<li><span class="empty">还没有记录。整理、上传、绑定来源都会得分。</span></li>';

  if (isAdminUser()) {
    const names = d.board.map((r) => r.user);
    const keep = $('contribWho').value;
    $('contribWho').innerHTML = `<option value="">所有账号</option>${names.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join('')}`;
    $('contribWho').value = keep;
    const keepAdj = $('contribAdjustUser').value;
    $('contribAdjustUser').innerHTML = names.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join('');
    if (keepAdj) $('contribAdjustUser').value = keepAdj;
    if (document.activeElement !== $('contribRate')) $('contribRate').value = d.rate;
  }
}

async function contribPost(body) {
  contribView.data = await api('api/contrib' + (isAdminUser() && $('contribWho').value ? '?user=' + encodeURIComponent($('contribWho').value) : ''), {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
  });
  renderContrib();
}

function bindContrib() {
  $('contribRedeemBtn').addEventListener('click', async () => {
    const gb = Number($('contribGB').value);
    try {
      await contribPost({ action: 'redeem', gb });
      me.quota = contribView.data.quota || me.quota;
      toast(`已兑换今天额外 ${gb} GB 下载额度`);
    } catch (error) { toast(error.message); }
  });
  $('contribWho').addEventListener('change', loadContrib);
  $('contribRulesSave').addEventListener('click', async () => {
    const rules = {};
    for (const input of document.querySelectorAll('#contribRules [data-rule]')) rules[input.dataset.rule] = Number(input.value);
    try {
      await contribPost({ action: 'points', rules });
      toast('得分规则已保存，之后的操作按新分数算（已经得的分不变）');
    } catch (error) { toast(error.message); }
  });
  $('contribRulesReset').addEventListener('click', async () => {
    const rules = {};
    for (const r of contribView.data.rules) rules[r.id] = r.default;
    try {
      await contribPost({ action: 'points', rules });
      toast('已恢复默认分数');
    } catch (error) { toast(error.message); }
  });
  $('contribRateSave').addEventListener('click', async () => {
    try {
      await contribPost({ action: 'rate', rate: Number($('contribRate').value) });
      toast('兑换比例已保存');
    } catch (error) { toast(error.message); }
  });
  $('contribAdjust').addEventListener('submit', async (event) => {
    event.preventDefault();
    try {
      await contribPost({ action: 'adjust', user: $('contribAdjustUser').value, points: Number($('contribAdjustPoints').value), reason: $('contribAdjustReason').value });
      $('contribAdjustPoints').value = '';
      $('contribAdjustReason').value = '';
      toast('已调整');
    } catch (error) { toast(error.message); }
  });
}
