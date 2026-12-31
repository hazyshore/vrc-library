'use strict';
// 魔法小咒语：有「下载原文件」权限的人在详情里给素材念一句咒语，复制给访客；访客在顶栏「✨ 念咒语」里粘贴后，
// 这个素材就能下载了（服务器上按账号记着，7 天）。没有下载权限的成员也可以念咒语解锁。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// canDownload：能不能下载这个素材的原文件（有权限，或念咒语解锁了）
function canDownload(item) {
  return can('download') || Boolean(item && item.unlocked);
}

// ---------- 特效：都在 1 秒左右，系统开了「减少动态效果」就不播 ----------

const reduceMotion = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches;
const SPARKLE_COLORS = ['#f5c542', '#ffd97a', '#7cc4ff', '#ff9ec7', '#ffffff'];

// sparkleBurst：从 (x, y) 迸出一圈小星星（页面坐标）
function sparkleBurst(x, y, count = 14, spread = 1) {
  if (reduceMotion() || !Element.prototype.animate) return;
  const layer = document.createElement('div');
  layer.className = 'sparkle-layer';
  document.body.appendChild(layer);
  for (let i = 0; i < count; i++) {
    const s = document.createElement('span');
    s.className = 'sparkle';
    s.textContent = i % 3 === 0 ? '✦' : '•';
    s.style.color = SPARKLE_COLORS[i % SPARKLE_COLORS.length];
    s.style.left = `${x}px`;
    s.style.top = `${y}px`;
    layer.appendChild(s);
    const angle = (i / count) * Math.PI * 2 + Math.random() * 0.5;
    const dist = (40 + Math.random() * 70) * spread;
    const dx = Math.cos(angle) * dist, dy = Math.sin(angle) * dist;
    s.animate([
      { transform: 'translate(-50%, -50%) scale(.4)', opacity: 1 },
      { transform: `translate(calc(-50% + ${dx * 0.7}px), calc(-50% + ${dy * 0.7}px)) scale(1.1)`, opacity: 1, offset: 0.6 },
      { transform: `translate(calc(-50% + ${dx}px), calc(-50% + ${dy + 12}px)) scale(.6)`, opacity: 0 },
    ], { duration: 700 + Math.random() * 300, easing: 'cubic-bezier(.2, .7, .3, 1)', fill: 'forwards' });
  }
  setTimeout(() => layer.remove(), 1200);
}

function burstFrom(el, count, spread) {
  const r = el.getBoundingClientRect();
  sparkleBurst(r.left + r.width / 2, r.top + r.height / 2, count, spread);
}

// 念错：输入框左右抖一下、边框闪红
function shakeInput() {
  const input = $('spellInput');
  input.classList.remove('shake');
  void input.offsetWidth;
  input.classList.add('shake');
}

// 卡片上的 ✨ 角标：念咒语解锁的素材，悬停显示还剩几天
function spellBadge(item) {
  if (!item.unlocked) return '';
  const days = Math.max(1, Math.ceil(((item.unlockEnd || 0) * 1000 - Date.now()) / 86400000));
  return uiMarkup`<span class="spell-chip" title="咒语解锁 · 还剩 ${days} 天可以下载">✨</span>`;
}

function openSpellDialog(mode) {
  $('spellMake').hidden = mode !== 'make';
  $('spellCastForm').hidden = mode !== 'cast';
  $('spellDone').hidden = true;
  $('spellCopy').hidden = mode !== 'make';
  $('spellCast').hidden = mode !== 'cast';
  $('spellTitle').textContent = mode === 'make' ? uiText('✨ 魔法咒语') : uiText('✨ 念咒语');
  $('spellDialog').hidden = false;
  if (mode === 'cast') { $('spellInput').value = ''; setTimeout(() => $('spellInput').focus(), 30); }
}

function closeSpellDialog() {
  $('spellDialog').hidden = true;
}

let spellText = '';

async function makeSpell(item) {
  try {
    const data = await api('api/spell', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id }) });
    spellText = uiText`✨ VRC 素材库魔法咒语：${data.spell} ✨`;
    $('spellMakeFor').textContent = uiText`「${shownTitle(item)}」的咒语，${new Date(data.expires * 1000).toLocaleDateString(uiLanguage)} 前有效：`;
    // 四个词依次浮现
    $('spellWords').innerHTML = data.spell.split('·').map((w, i) => `${i ? '<span class="sep">·</span>' : ''}<span class="sw" style="--i:${i}">${esc(w)}</span>`).join('');
    openSpellDialog('make');
  } catch (error) { toast(error.message); }
}

async function castSpell() {
  const text = $('spellInput').value.trim();
  if (!text) { toast(uiText('先把咒语粘贴进来')); return; }
  const btn = $('spellCast');
  btn.disabled = true;
  try {
    const data = await api('api/spell/cast', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ text }) });
    let detail = null;
    try { detail = (await api('api/item?id=' + encodeURIComponent(data.id))).item; } catch { /* 打不开详情也没关系，列表里已经能下载 */ }
    // 生效卡片：封面 + 金色光环 + 一圈星星，停一会儿再打开详情
    $('spellCastForm').hidden = true;
    $('spellCast').hidden = true;
    $('spellDoneTitle').textContent = `「${data.title}」`;
    const img = $('spellDoneCover');
    img.hidden = !(detail && detail.cover);
    if (detail && detail.cover) img.src = thumbURL(detail, detail.cover, 360);
    $('spellDone').hidden = false;
    $('spellTitle').textContent = uiText('✨ 咒语生效');
    requestAnimationFrame(() => burstFrom($('spellDone').querySelector('.spell-ring'), 22, 1.3));
    softReload();
    await new Promise((r) => setTimeout(r, reduceMotion() ? 300 : 1100));
    closeSpellDialog();
    toast(data.already ? uiText`咒语念对了：「${data.title}」（你本来就能下载）` : uiText`咒语生效！「${data.title}」7 天内可以下载`);
    if (detail) {
      openDetail(detail);
      // 下载按钮发一次光：告诉访客就是这里能下载
      setTimeout(() => {
        $('detail').classList.remove('spell-glow');
        void $('detail').offsetWidth;
        $('detail').classList.add('spell-glow');
        setTimeout(() => $('detail').classList.remove('spell-glow'), 3000);
      }, 350);
    }
  } catch (error) {
    shakeInput();
    toast(error.message);
  } finally {
    btn.disabled = false;
  }
}

function bindSpell() {
  // 没有下载权限的账号（访客、关了下载的成员）才需要念咒语
  $('spellCastBtn').hidden = can('download');
  $('spellCastBtn').addEventListener('click', () => openSpellDialog('cast'));
  $('spellCast').addEventListener('click', castSpell);
  $('spellCastForm').addEventListener('submit', (event) => { event.preventDefault(); castSpell(); });
  $('spellInput').addEventListener('keydown', (event) => { if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); castSpell(); } });
  $('spellCopy').addEventListener('click', () => { copyText(spellText, uiText('咒语')); burstFrom($('spellCopy'), 12, 0.8); });
  $('spellInput').addEventListener('animationend', () => $('spellInput').classList.remove('shake'));
  $('spellDialog').addEventListener('click', (event) => { if (event.target.closest('[data-close-spell]')) closeSpellDialog(); });
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('[data-spell-make]') && state.detail) makeSpell(state.detail);
  });
}
