'use strict';
// 设置 → 贡献：我的贡献值、兑换今天额外的下载额度、排行、得分规则、记录；管理员可以调整分数和兑换比例。
// 排行和趋势所有人都能看（访客也能），趋势可以选任何账号；记录只有管理员能看别人的。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// trend：趋势图看谁（'' = 所有账号合计）；第一次打开时成员默认看自己，管理员和访客看合计
const contribView = { data: null, days: 30, trend: null };
const CONTRIB_KINDS = ['upload', 'organize', 'bind', 'fix'];

function contribQuery() {
  if (contribView.trend === null) contribView.trend = isAdminUser() || isGuestUser() ? '' : me.name;
  const who = isAdminUser() ? $('contribWho').value : '';
  return `api/contrib?days=${contribView.days}&trend=${encodeURIComponent(contribView.trend)}` + (who ? '&user=' + encodeURIComponent(who) : '');
}

// pickContribTrend：换趋势图看的账号；管理员的「记录」跟着一起换
function pickContribTrend(user) {
  contribView.trend = user;
  if (isAdminUser()) $('contribWho').value = user;
  return loadContrib();
}

async function loadContrib() {
  try {
    contribView.data = await api(contribQuery());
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

  // 账号维持：成员每天扣分，提醒还能用几天
  const u = d.upkeep || {};
  const member = me.role === 'member';
  $('contribUpkeepNote').hidden = !member || !u.daily;
  if (member && u.daily) {
    const days = Math.floor(m.balance / u.daily);
    $('contribUpkeepNote').classList.toggle('warn', days <= 3);
    $('contribUpkeepNote').textContent = `成员账号每天扣 ${u.daily} 积分维持，可用积分扣到 0 账号会停用（管理员给你加分后自动恢复）。按现在的积分还能用 ${days} 天，上传、整理、绑定来源都能挣积分。`;
  }
  if (isAdminUser()) {
    for (const [id, v] of [['upkeepDaily', u.daily], ['upkeepWelcome', u.welcome], ['upkeepExpire', u.expire]]) {
      if (document.activeElement !== $(id)) $(id).value = v ?? '';
    }
  }

  // 兑换：只有有每日下载限量的账号需要
  const q = d.quota || {};
  $('contribRedeem').hidden = !q.limit;
  if (q.limit) {
    $('contribRedeemHelp').textContent = `每 1 GB 需 ${d.rate} 积分，当日有效（0 点作废）。今天额度 ${formatSize(q.limit)}${q.bonus ? `（其中兑换 ${formatSize(q.bonus)}）` : ''}，已用 ${q.used ? formatSize(q.used) : '0'}。`;
    for (const opt of $('contribGB').options) opt.disabled = Number(opt.value) * d.rate > m.balance;
    $('contribRedeemBtn').disabled = d.rate > m.balance;
  }

  renderContribTrend();

  const showBalance = isAdminUser(); // 可用积分（累计得分扣掉每日维持和兑换之后）只有管理员看得到
  $('contribBoard').innerHTML = `<thead><tr><th>#</th><th>账号</th><th>今天</th><th>本月</th><th>累计</th>${showBalance ? '<th title="现在实际能用的积分：累计得分扣掉每日维持和兑换，加上赠送">可用积分</th>' : ''}${CONTRIB_KINDS.map((k) => `<th>${esc(L[k] || k)}</th>`).join('')}</tr></thead>
    <tbody>${d.board.map((r, i) => `<tr class="${r.user.toLowerCase() === me.name.toLowerCase() ? 'me' : ''} pick${r.user === contribView.trend ? ' on' : ''}" data-user="${esc(r.user)}" title="看 ${esc(r.user)} 的贡献趋势${isAdminUser() ? '和记录' : ''}（再点一次回到所有账号合计）">
      <td class="rank r${i + 1}">${i + 1}</td><td>${esc(r.user)}</td><td>${(r.today || 0).toLocaleString()}</td><td>${r.month.toLocaleString()}</td><td><b>${r.earned.toLocaleString()}</b></td>${showBalance ? `<td>${r.balance.toLocaleString()}</td>` : ''}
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

  // 趋势图旁边的账号选择：所有人都有；管理员的「记录」和它是同一个范围
  const names = d.board.map((r) => r.user);
  $('contribTrendWho').innerHTML = `<option value="">所有账号合计</option>${names.map((n) => `<option value="${esc(n)}">${esc(n)}${n.toLowerCase() === me.name.toLowerCase() ? '（我）' : ''}</option>`).join('')}`;
  $('contribTrendWho').value = contribView.trend || '';
  if (isAdminUser()) {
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
  contribView.data = await api(contribQuery(), {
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
  $('contribWho').addEventListener('change', () => pickContribTrend($('contribWho').value));
  $('contribTrendWho').addEventListener('change', () => pickContribTrend($('contribTrendWho').value));
  // 点排行榜的某一行：看这个人的趋势（管理员还有记录）；再点一次回到所有账号合计
  $('contribBoard').addEventListener('click', (event) => {
    const row = event.target.closest('tr[data-user]');
    if (!row) return;
    pickContribTrend(row.dataset.user === contribView.trend ? '' : row.dataset.user)
      .then(() => $('contribChart').scrollIntoView({ behavior: 'smooth', block: 'center' }));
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
  $('upkeepSave').addEventListener('click', async () => {
    try {
      await contribPost({ action: 'upkeep', daily: Number($('upkeepDaily').value), welcome: Number($('upkeepWelcome').value), expire: Number($('upkeepExpire').value) });
      toast('账号维持规则已保存');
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

/* ---------- 贡献趋势（K 线） ---------- */
// 每天一根蜡烛：开盘、收盘是这天开始、结束时的分数，上下影线是当天到过的最高、最低，红涨绿跌。
// 看自己（管理员看谁都行）时按可用积分，兑换、每日扣分也会让它跌；看别人和合计时按累计得分（别人的可用积分不公开）。
// 下面的柱子是每天得的分（不算兑换、撤销的），还有一条 5 日均线。悬停（或手指按住）看那天的开高低收和明细。

const WEEKDAY = '日一二三四五六';
const CHART = { H: 240, top: 32, price: 126, volTop: 172, volH: 36, left: 40, right: 14 };

function niceMax(v) {
  if (v <= 5) return 5;
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
  return 10 * p;
}

// 纵轴刻度的间隔：1、2、2.5、5 × 10ⁿ，大约分成 4 格
function niceStep(span) {
  const raw = span / 4;
  const p = 10 ** Math.floor(Math.log10(raw));
  for (const m of [1, 2, 2.5, 5]) if (m * p >= raw) return Math.max(1, m * p);
  return 10 * p;
}

function dayLabel(day, withWeekday) {
  const [y, m, d] = day.split('-').map(Number);
  const w = new Date(y, m - 1, d).getDay();
  return `${m}/${d}${withWeekday ? `（周${WEEKDAY[w]}）` : ''}`;
}

function klineName() {
  return contribView.data && contribView.data.kline === 'balance' ? '可用积分' : '累计得分';
}

function signed(v) {
  return `${v > 0 ? '+' : ''}${v.toLocaleString()}`;
}

function renderContribTrend() {
  const d = contribView.data;
  const days = (d && d.daily) || [];
  const L = (d && d.labels) || {};
  const total = days.reduce((s, x) => s + x.points, 0);
  const best = days.reduce((b, x) => (x.points > (b ? b.points : 0) ? x : b), null);
  const active = days.filter((x) => x.points > 0).length;
  const name = klineName();
  const first = days[0], last = days[days.length - 1];
  $('contribTrendSum').innerHTML = days.length
    ? `${name} ${first.open.toLocaleString()} → <b>${last.close.toLocaleString()}</b>（${signed(last.close - first.open)}） · 近 ${days.length} 天共得 <b>${total.toLocaleString()}</b> 分 · 有得分的 ${active} 天${best ? ` · 最多 ${best.points.toLocaleString()}（${dayLabel(best.day)}）` : ''}`
    : '';
  // 数据表（倒序：最近的在上）
  $('contribDaily').innerHTML = `<thead><tr><th>日期</th><th>${name}</th><th>涨跌</th><th>得分</th>${CONTRIB_KINDS.map((k) => `<th>${esc(L[k] || k)}</th>`).join('')}<th>调整</th></tr></thead>
    <tbody>${days.slice().reverse().map((x) => `<tr><td>${esc(dayLabel(x.day, true))}</td><td>${x.close.toLocaleString()}</td><td class="${x.close > x.open ? 'up' : x.close < x.open ? 'down' : ''}">${signed(x.close - x.open)}</td><td><b>${x.points.toLocaleString()}</b></td>${CONTRIB_KINDS.map((k) => `<td>${((x.kinds || {})[k] || 0).toLocaleString()}</td>`).join('')}<td>${((x.kinds || {}).adjust || 0).toLocaleString()}</td></tr>`).join('')}</tbody>`;
  drawContribChart();
}

function drawContribChart() {
  const box = $('contribChart');
  const days = (contribView.data && contribView.data.daily) || [];
  const W = box.clientWidth;
  contribView.geom = null;
  if (!W || !days.length) { box.innerHTML = ''; return; }
  if (!days.some((x) => x.points !== 0 || x.high !== x.low)) {
    const now = days[days.length - 1].close;
    box.innerHTML = `<p class="contrib-chart-empty">${now ? `这段时间${klineName()}一直是 ${now.toLocaleString()}，没有变化。` : '这段时间还没有得分。'}整理、上传、绑定来源都会得分。</p>`;
    return;
  }
  const { H, top, price, volTop, volH, left, right } = CHART;
  const n = days.length, iw = W - left - right, sw = iw / n;
  let lo = Math.min(...days.map((x) => x.low)), hi = Math.max(...days.map((x) => x.high));
  if (hi - lo < 4) { const mid = (hi + lo) / 2; lo = Math.floor(mid - 2); hi = lo + 4; }
  const step = niceStep(hi - lo);
  const yMin = Math.floor(lo / step) * step, yMax = Math.ceil(hi / step) * step;
  const y = (v) => top + (1 - (v - yMin) / (yMax - yMin)) * price;
  const cx = (i) => left + (i + 0.5) * sw;
  const bw = Math.max(1, Math.min(12, sw * 0.62));
  const ticks = [];
  for (let v = yMin; v <= yMax + step / 2; v += step) ticks.push(v);
  const volMax = niceMax(Math.max(...days.map((x) => x.points), 1));
  const every = n > 45 ? 14 : 7; // x 轴每隔几天标一次日期，最后一天写「今天」
  const xLabels = days.map((dd, i) => ({ i, text: i === n - 1 ? '今天' : dayLabel(dd.day) }))
    .filter((l) => l.i === n - 1 || (n - 1 - l.i) % every === 0 && n - 1 - l.i >= every * 0.6);
  const trend = (x) => (x.close > x.open ? 'up' : x.close < x.open ? 'down' : 'flat');
  const candles = days.map((x, i) => {
    const c = cx(i).toFixed(1), yo = y(x.open), yc = y(x.close);
    const bodyTop = Math.min(yo, yc), bodyH = Math.max(1, Math.abs(yo - yc));
    return `<g class="${trend(x)}"><line x1="${c}" x2="${c}" y1="${y(x.high).toFixed(1)}" y2="${y(x.low).toFixed(1)}"/><rect x="${(cx(i) - bw / 2).toFixed(1)}" y="${bodyTop.toFixed(1)}" width="${bw.toFixed(1)}" height="${bodyH.toFixed(1)}"/></g>`;
  }).join('');
  const vols = days.map((x, i) => {
    if (x.points <= 0) return '';
    const h = Math.max(1, (x.points / volMax) * volH);
    return `<rect class="${trend(x)}" x="${(cx(i) - bw / 2).toFixed(1)}" y="${(volTop + volH - h).toFixed(1)}" width="${bw.toFixed(1)}" height="${h.toFixed(1)}"/>`;
  }).join('');
  // 5 日均线：前 4 天凑不满 5 天，不画
  const ma = days.map((x, i) => (i < 4 ? null : days.slice(i - 4, i + 1).reduce((s, d) => s + d.close, 0) / 5))
    .map((v, i) => (v === null ? '' : `${cx(i).toFixed(1)},${y(v).toFixed(1)}`)).filter(Boolean);
  let peak = 0;
  days.forEach((x, i) => { if (x.high >= days[peak].high) peak = i; });
  const peakX = cx(peak), peakY = y(days[peak].high);
  const anchor = peakX < left + 30 ? 'start' : peakX > W - right - 30 ? 'end' : 'middle';
  box.innerHTML = `<svg viewBox="0 0 ${W} ${H}" width="${W}" height="${H}" role="img" aria-label="近 ${n} 天${klineName()}的日 K 线，从 ${days[0].open} 到 ${days[n - 1].close}，最高 ${days[peak].high}">
    <g class="grid">${ticks.map((v) => `<line x1="${left}" x2="${W - right}" y1="${y(v)}" y2="${y(v)}"/><text x="${left - 6}" y="${y(v) + 4}" text-anchor="end">${v.toLocaleString()}</text>`).join('')}
      <line class="vol-base" x1="${left}" x2="${W - right}" y1="${volTop + volH}" y2="${volTop + volH}"/></g>
    <g class="xaxis">${xLabels.map((l) => `<text x="${cx(l.i)}" y="${H - 8}" text-anchor="${l.i === n - 1 ? 'end' : 'middle'}">${esc(l.text)}</text>`).join('')}</g>
    <g class="vol">${vols}</g>
    <g class="candles">${candles}</g>
    ${ma.length > 1 ? `<polyline class="ma" points="${ma.join(' ')}"/>` : ''}
    <g class="legend"><line x1="${W - right - 66}" x2="${W - right - 52}" y1="8" y2="8"/><text x="${W - right}" y="12" text-anchor="end">5 日均线</text></g>
    <text class="peak" x="${peakX}" y="${peakY - 7}" text-anchor="${anchor}">${days[peak].high.toLocaleString()}</text>
    <g class="hover"><g class="hx"><rect class="band" x="${(-sw / 2).toFixed(1)}" y="${top}" width="${sw.toFixed(1)}" height="${volTop + volH - top}"/><circle class="hdot" cx="0" cy="0" r="4"/></g></g>
    <rect class="hit" x="${left}" y="0" width="${iw}" height="${H}"/>
  </svg><div class="contrib-tip" hidden></div>`;
  contribView.geom = { left, sw, n, cx: days.map((_, i) => cx(i)), cy: days.map((x) => y(x.close)) };
  box.dataset.at = '';
}

function bindContribChart() {
  const box = $('contribChart');
  const show = (event) => {
    const days = (contribView.data && contribView.data.daily) || [];
    const svg = box.querySelector('svg');
    const g = contribView.geom;
    if (!svg || !g || !days.length) return;
    const rect = svg.getBoundingClientRect();
    const i = Math.max(0, Math.min(g.n - 1, Math.floor((event.clientX - rect.left - g.left) / g.sw)));
    const cx = g.cx[i], cy = g.cy[i];
    if (box.dataset.at === String(i)) return; // 还在同一天：不用动
    const first = !box.classList.contains('hovering'); // 刚移进来：直接出现在这一天，不从上次的位置滑过来
    box.classList.toggle('snap', first);
    box.dataset.at = String(i);
    // 高亮的竖条和收盘点用 transform 定位，CSS 里加了缓动，左右划过时平滑地滑到下一天
    svg.querySelector('.hx').style.transform = `translateX(${cx}px)`;
    svg.querySelector('.hdot').style.transform = `translateY(${cy}px)`;
    const L = contribView.data.labels || {};
    const day = days[i];
    const change = day.close - day.open;
    const parts = Object.entries(day.kinds || {}).filter(([, v]) => v).sort((a, b) => b[1] - a[1])
      .map(([k, v]) => `<li><span>${esc(L[k] || k)}</span><b>${signed(v)}</b></li>`).join('');
    const tip = box.querySelector('.contrib-tip');
    tip.innerHTML = `<div class="tip-day">${esc(dayLabel(day.day, true))}${i === days.length - 1 ? ' · 今天' : ''}</div>
      <div class="tip-total">${day.close.toLocaleString()} <span class="${change > 0 ? 'up' : change < 0 ? 'down' : ''}">${signed(change)}</span></div>
      <dl class="tip-ohlc"><dt>开</dt><dd>${day.open.toLocaleString()}</dd><dt>高</dt><dd>${day.high.toLocaleString()}</dd><dt>低</dt><dd>${day.low.toLocaleString()}</dd><dt>收</dt><dd>${day.close.toLocaleString()}</dd></dl>
      ${parts ? `<ul>${parts}</ul>` : '<div class="tip-none">这天没有变动</div>'}`;
    tip.hidden = false;
    // 提示框放在竖条旁边（右边放不下就放左边），上下以收盘点为中心
    const tw = tip.offsetWidth, th = tip.offsetHeight;
    const tx = cx + g.sw / 2 + 10 + tw <= box.clientWidth ? cx + g.sw / 2 + 10 : cx - g.sw / 2 - 10 - tw;
    const ty = Math.max(0, Math.min(CHART.H - th, cy - th / 2));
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
