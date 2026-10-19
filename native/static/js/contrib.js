'use strict';
// 设置 → 贡献：我的贡献值、兑换今天额外的下载额度、排行、得分规则、记录；管理员可以调整分数和兑换比例。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const contribView = { data: null, days: 30 };
const CONTRIB_KINDS = ['upload', 'organize', 'bind', 'fix'];

async function loadContrib() {
  const who = isAdminUser() ? $('contribWho').value : '';
  try {
    contribView.data = await api(`api/contrib?days=${contribView.days}` + (who ? '&user=' + encodeURIComponent(who) : ''));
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
    <div class="contrib-stat"><b>${(m.today || 0).toLocaleString()}</b><span>今天</span></div>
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

  renderContribTrend();

  $('contribBoard').innerHTML = `<thead><tr><th>#</th><th>账号</th><th>今天</th><th>本月</th><th>累计</th>${CONTRIB_KINDS.map((k) => `<th>${esc(L[k] || k)}</th>`).join('')}</tr></thead>
    <tbody>${d.board.map((r, i) => `<tr class="${r.user.toLowerCase() === me.name.toLowerCase() ? 'me' : ''}${isAdminUser() ? ' pick' : ''}${isAdminUser() && r.user === $('contribWho').value ? ' on' : ''}" data-user="${esc(r.user)}"${isAdminUser() ? ` title="看 ${esc(r.user)} 的贡献趋势和记录（再点一次回到所有账号）"` : ''}>
      <td class="rank r${i + 1}">${i + 1}</td><td>${esc(r.user)}</td><td>${(r.today || 0).toLocaleString()}</td><td>${r.month.toLocaleString()}</td><td><b>${r.earned.toLocaleString()}</b></td>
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
    // 趋势图旁边的账号选择：和「记录」的选择是同一个范围
    $('contribTrendWho').innerHTML = `<option value="">所有账号合计</option>${names.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join('')}`;
    $('contribTrendWho').value = keep;
    const keepAdj = $('contribAdjustUser').value;
    $('contribAdjustUser').innerHTML = names.map((n) => `<option value="${esc(n)}">${esc(n)}</option>`).join('');
    if (keepAdj) $('contribAdjustUser').value = keepAdj;
    if (document.activeElement !== $('contribRate')) $('contribRate').value = d.rate;
  }
}

async function contribPost(body) {
  contribView.data = await api(`api/contrib?days=${contribView.days}` + (isAdminUser() && $('contribWho').value ? '&user=' + encodeURIComponent($('contribWho').value) : ''), {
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
  $('contribTrendWho').addEventListener('change', () => { $('contribWho').value = $('contribTrendWho').value; loadContrib(); });
  // 管理员点排行榜的某一行：看这个人的趋势和记录；再点一次回到所有账号
  $('contribBoard').addEventListener('click', (event) => {
    const row = event.target.closest('tr[data-user]');
    if (!row || !isAdminUser()) return;
    const user = row.dataset.user === $('contribWho').value ? '' : row.dataset.user;
    $('contribWho').value = user;
    loadContrib().then(() => $('contribChart').scrollIntoView({ behavior: 'smooth', block: 'center' }));
  });
  $('contribRange').addEventListener('click', (event) => {
    const btn = event.target.closest('[data-days]');
    if (!btn || Number(btn.dataset.days) === contribView.days) return;
    contribView.days = Number(btn.dataset.days);
    for (const b of $('contribRange').children) b.setAttribute('aria-pressed', String(b === btn));
    loadContrib();
  });
  bindContribChart();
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

/* ---------- 贡献趋势（折线图） ---------- */
// 一条线：每天得的分（不算兑换、撤销的）。成员看自己的；管理员看「记录」里选的账号，没选时是所有账号合计。
// 标出最高的一天，悬停（或手指按住）看那天的分数和各类明细；下面可以展开每天的数据表。

const WEEKDAY = '日一二三四五六';

function niceMax(v) {
  if (v <= 5) return 5;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
  return 10 * p;
}

function dayLabel(day, withWeekday) {
  const [y, m, d] = day.split('-').map(Number);
  const w = new Date(y, m - 1, d).getDay();
  return `${m}/${d}${withWeekday ? `（周${WEEKDAY[w]}）` : ''}`;
}

function renderContribTrend() {
  const d = contribView.data;
  const days = (d && d.daily) || [];
  const L = (d && d.labels) || {};
  const admin = isAdminUser();
  const who = admin ? $('contribWho').value : '';
  $('contribScope').textContent = admin ? '' : '· 我的'; // 管理员旁边有账号选择
  const total = days.reduce((s, x) => s + x.points, 0);
  const best = days.reduce((b, x) => (x.points > (b ? b.points : 0) ? x : b), null);
  const active = days.filter((x) => x.points > 0).length;
  $('contribTrendSum').innerHTML = days.length
    ? `近 ${days.length} 天共 <b>${total.toLocaleString()}</b> 分 · 有得分的 ${active} 天 · 日均 ${(total / days.length).toFixed(1)}${best ? ` · 最多 ${best.points.toLocaleString()}（${dayLabel(best.day)}）` : ''}`
    : '';
  // 数据表（倒序：最近的在上）
  $('contribDaily').innerHTML = `<thead><tr><th>日期</th><th>合计</th>${CONTRIB_KINDS.map((k) => `<th>${esc(L[k] || k)}</th>`).join('')}<th>调整</th></tr></thead>
    <tbody>${days.slice().reverse().map((x) => `<tr><td>${esc(dayLabel(x.day, true))}</td><td><b>${x.points.toLocaleString()}</b></td>${CONTRIB_KINDS.map((k) => `<td>${((x.kinds || {})[k] || 0).toLocaleString()}</td>`).join('')}<td>${((x.kinds || {}).adjust || 0).toLocaleString()}</td></tr>`).join('')}</tbody>`;
  drawContribChart();
}

function drawContribChart() {
  const box = $('contribChart');
  const days = (contribView.data && contribView.data.daily) || [];
  const W = box.clientWidth;
  if (!W || !days.length) { box.innerHTML = ''; return; }
  if (!days.some((x) => x.points !== 0)) {
    box.innerHTML = '<p class="contrib-chart-empty">这段时间还没有得分。整理、上传、绑定来源都会得分。</p>';
    return;
  }
  const H = 200, top = 22, bottom = 26, left = 36, right = 14;
  const vals = days.map((x) => x.points);
  const max = niceMax(Math.max(...vals, 1));
  const min = Math.min(0, ...vals);
  const iw = W - left - right, ih = H - top - bottom;
  const x = (i) => left + (days.length === 1 ? iw / 2 : (i / (days.length - 1)) * iw);
  const y = (v) => top + (1 - (v - min) / (max - min)) * ih;
  const pts = vals.map((v, i) => `${x(i).toFixed(1)},${y(v).toFixed(1)}`);
  const ticks = [min, (max + min) / 2, max].filter((v, i, a) => a.indexOf(v) === i);
  const step = days.length > 45 ? 14 : 7; // x 轴每隔几天标一次日期，最后一天写「今天」
  const xLabels = days.map((dd, i) => ({ i, text: i === days.length - 1 ? '今天' : dayLabel(dd.day) }))
    .filter((l) => l.i === days.length - 1 || (days.length - 1 - l.i) % step === 0 && days.length - 1 - l.i >= step * 0.6);
  let peak = 0;
  vals.forEach((v, i) => { if (v >= vals[peak]) peak = i; });
  const peakX = x(peak), peakY = y(vals[peak]);
  const anchor = peakX < left + 30 ? 'start' : peakX > W - right - 30 ? 'end' : 'middle';
  box.innerHTML = `<svg viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="近 ${days.length} 天每天的贡献得分折线图，最多一天 ${vals[peak]} 分">
    <g class="grid">${ticks.map((v) => `<line x1="${left}" x2="${W - right}" y1="${y(v)}" y2="${y(v)}"/><text x="${left - 6}" y="${y(v) + 4}" text-anchor="end">${v.toLocaleString()}</text>`).join('')}</g>
    <g class="xaxis">${xLabels.map((l) => `<text x="${x(l.i)}" y="${H - 8}" text-anchor="${l.i === days.length - 1 ? 'end' : 'middle'}">${esc(l.text)}</text>`).join('')}</g>
    <path class="area" d="M${x(0)},${y(Math.max(min, 0))} L${pts.join(' L')} L${x(days.length - 1)},${y(Math.max(min, 0))} Z"/>
    <polyline class="line" points="${pts.join(' ')}"/>
    ${days.length <= 31 ? vals.map((v, i) => (v > 0 && i !== peak ? `<circle class="pt" cx="${x(i).toFixed(1)}" cy="${y(v).toFixed(1)}" r="3"/>` : '')).join('') : ''}
    ${vals[peak] > 0 ? `<circle class="dot" cx="${peakX}" cy="${peakY}" r="4"/><text class="peak" x="${peakX}" y="${peakY - 9}" text-anchor="${anchor}">${vals[peak].toLocaleString()}</text>` : ''}
    <g class="hover"><g class="hx"><line class="cross" x1="0" x2="0" y1="${top}" y2="${top + ih}"/><circle class="hdot" cx="0" cy="0" r="5"/></g></g>
    <rect class="hit" x="${left}" y="0" width="${iw}" height="${H}"/>
  </svg><div class="contrib-tip" hidden></div>`;
  box.dataset.left = left; box.dataset.iw = iw;
  box.dataset.at = '';
}

function bindContribChart() {
  const box = $('contribChart');
  const show = (event) => {
    const days = (contribView.data && contribView.data.daily) || [];
    const svg = box.querySelector('svg');
    if (!svg || !days.length) return;
    const rect = svg.getBoundingClientRect();
    const left = Number(box.dataset.left), iw = Number(box.dataset.iw);
    const rel = (event.clientX - rect.left - left) / iw;
    const i = Math.max(0, Math.min(days.length - 1, Math.round(rel * (days.length - 1))));
    const vals = days.map((x) => x.points);
    const max = niceMax(Math.max(...vals, 1)), min = Math.min(0, ...vals);
    const H = 200, top = 22, bottom = 26, ih = H - top - bottom;
    const cx = left + (days.length === 1 ? iw / 2 : (i / (days.length - 1)) * iw);
    const cy = top + (1 - (vals[i] - min) / (max - min)) * ih;
    if (box.dataset.at === String(i)) return; // 还在同一天：不用动
    const first = !box.classList.contains('hovering'); // 刚移进来：直接出现在这一天，不从上次的位置滑过来
    box.classList.toggle('snap', first);
    box.dataset.at = String(i);
    // 十字线和高亮点用 transform 定位，CSS 里加了缓动，左右划过时平滑地滑到下一天
    svg.querySelector('.hx').style.transform = `translateX(${cx}px)`;
    svg.querySelector('.hdot').style.transform = `translateY(${cy}px)`;
    const L = contribView.data.labels || {};
    const day = days[i];
    const parts = Object.entries(day.kinds || {}).filter(([, v]) => v).sort((a, b) => b[1] - a[1])
      .map(([k, v]) => `<li><span>${esc(L[k] || k)}</span><b>${v > 0 ? '+' : ''}${v.toLocaleString()}</b></li>`).join('');
    const tip = box.querySelector('.contrib-tip');
    tip.innerHTML = `<div class="tip-day">${esc(dayLabel(day.day, true))}${i === days.length - 1 ? ' · 今天' : ''}</div><div class="tip-total">${day.points.toLocaleString()} 分</div>${parts ? `<ul>${parts}</ul>` : '<div class="tip-none">没有得分</div>'}`;
    tip.hidden = false;
    // 提示框放在十字线旁边（右边放不下就放左边），上下以那个点为中心：不挡住点和线
    const tw = tip.offsetWidth, th = tip.offsetHeight;
    const tx = cx + 16 + tw <= box.clientWidth ? cx + 16 : cx - 16 - tw;
    const ty = Math.max(0, Math.min(H - th, cy - th / 2));
    tip.style.transform = `translate(${Math.max(0, tx)}px, ${ty}px)`;
    box.classList.add('hovering');
    if (first) { void box.offsetWidth; box.classList.remove('snap'); } // 先按新位置排好版，再恢复缓动
  };
  const hide = () => {
    box.classList.remove('hovering');
    box.dataset.at = '';
  };
  box.addEventListener('pointermove', (e) => { if (e.target.closest('.hit')) show(e); });
  box.addEventListener('pointerdown', (e) => { if (e.target.closest('.hit')) show(e); });
  box.addEventListener('pointerleave', hide);
  if (window.ResizeObserver) {
    let last = 0;
    new ResizeObserver(() => { if (box.clientWidth !== last) { last = box.clientWidth; drawContribChart(); } }).observe(box);
  }
}
