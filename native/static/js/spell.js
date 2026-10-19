'use strict';
// 魔法小咒语：有「下载原文件」权限的人在详情里给素材念一句咒语，复制给访客；访客在顶栏「✨ 念咒语」里粘贴后，
// 这个素材就能下载了（服务器上按账号记着，7 天）。没有下载权限的成员也可以念咒语解锁。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// canDownload：能不能下载这个素材的原文件（有权限，或念咒语解锁了）
function canDownload(item) {
  return can('download') || Boolean(item && item.unlocked);
}

function openSpellDialog(mode) {
  $('spellMake').hidden = mode !== 'make';
  $('spellCastForm').hidden = mode !== 'cast';
  $('spellCopy').hidden = mode !== 'make';
  $('spellCast').hidden = mode !== 'cast';
  $('spellTitle').textContent = mode === 'make' ? '✨ 魔法咒语' : '✨ 念咒语';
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
    spellText = `✨ VRC 素材库魔法咒语：${data.spell} ✨`;
    $('spellMakeFor').textContent = `「${shownTitle(item)}」的咒语，${new Date(data.expires * 1000).toLocaleDateString()} 前有效：`;
    $('spellWords').textContent = data.spell;
    openSpellDialog('make');
  } catch (error) { toast(error.message); }
}

async function castSpell() {
  const text = $('spellInput').value.trim();
  if (!text) { toast('先把咒语粘贴进来'); return; }
  const btn = $('spellCast');
  btn.disabled = true;
  try {
    const data = await api('api/spell/cast', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ text }) });
    closeSpellDialog();
    toast(data.already ? `咒语念对了：「${data.title}」（你本来就能下载）` : `咒语生效！「${data.title}」7 天内可以下载`);
    softReload();
    try {
      const detail = await api('api/item?id=' + encodeURIComponent(data.id));
      openDetail(detail.item);
    } catch { /* 打不开详情也没关系，列表里已经能下载 */ }
  } catch (error) {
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
  $('spellCopy').addEventListener('click', () => copyText(spellText, '咒语'));
  $('spellDialog').addEventListener('click', (event) => { if (event.target.closest('[data-close-spell]')) closeSpellDialog(); });
  $('detailActions').addEventListener('click', (event) => {
    if (event.target.closest('[data-spell-make]') && state.detail) makeSpell(state.detail);
  });
}
