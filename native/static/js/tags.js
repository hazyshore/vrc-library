'use strict';
// 「标签」页：按分组浏览整理过的中文标签（tagdict.go），点一个筛出本地带这个标签的素材。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const tagPage = { data: null, filter: '' };

async function openTagPage() {
  $('tagPage').hidden = false;
  document.body.style.overflow = 'hidden';
  $('tagSearch').value = tagPage.filter = '';
  $('tagBody').innerHTML = '<p class="set-help">读取中…</p>';
  try {
    tagPage.data = await api('api/tags');
  } catch (error) {
    $('tagBody').innerHTML = `<p class="set-help">${esc(error.message)}</p>`;
    return;
  }
  renderTagPage();
  $('tagSearch').focus({ preventScroll: true });
}

function closeTagPage() {
  $('tagPage').hidden = true;
  document.body.style.overflow = '';
}

function tagPill(t) {
  const tip = [t.hint, t.raw && t.raw.length ? `BOOTH 标签：${t.raw.join('、')}` : '按商品名和介绍里的关键词'].filter(Boolean).join('\n');
  return `<button class="tag-pill" type="button" data-ctag="${esc(t.key)}" data-name="${esc(t.name)}" title="${esc(tip)}">${esc(t.name)}<span>${t.count.toLocaleString()}</span></button>`;
}

function renderTagPage() {
  const d = tagPage.data;
  if (!d) return;
  const q = tagPage.filter.trim().toLowerCase();
  const match = (t) => !q || t.name.toLowerCase().includes(q) || (t.raw || []).some((r) => r.toLowerCase().includes(q));
  const groups = d.groups.map((g) => ({ name: g.name, tags: g.tags.filter(match) })).filter((g) => g.tags.length);
  $('tagSummary').textContent = d.total
    ? `本地 ${d.total.toLocaleString()} 个素材里，${d.tagged.toLocaleString()} 个有整理过的标签（来自 BOOTH 标签和商品名、介绍里的关键词）`
    : '还没有素材';
  $('tagNav').innerHTML = (q ? '' : '<button type="button" data-tag-jump="featured">热门</button>')
    + groups.map((g) => `<button type="button" data-tag-jump="${esc(g.name)}">${esc(g.name)}<span>${g.tags.length}</span></button>`).join('');
  const featured = !q && d.featured.length
    ? `<section class="tag-sec" id="tagSec-featured"><h3>热门标签</h3><div class="tag-cards">${d.featured.map((t) => `
        <button class="tag-card" type="button" data-ctag="${esc(t.key)}" data-name="${esc(t.name)}" title="${esc(t.hint || '')}">
          <img src="${thumbURL({ id: t.coverId }, t.cover, 480)}" alt="" loading="lazy">
          <span class="tag-card-text"><small>${esc(t.key.split('/')[0])}</small><b>${esc(t.name)}</b><em>${t.count.toLocaleString()}</em></span>
        </button>`).join('')}</div></section>`
    : '';
  const sections = groups.map((g) => `<section class="tag-sec" id="tagSec-${esc(g.name)}">
      <h3>${esc(g.name)}<small>${g.tags.length}</small></h3>
      ${g.name === '其他' ? '<p class="set-help">还没整理进上面分组的 BOOTH 原始标签（本地至少 3 个素材在用的）。</p>' : ''}
      <div class="tag-pills">${g.tags.map(tagPill).join('')}</div>
    </section>`).join('');
  $('tagBody').innerHTML = featured + sections || '<p class="set-help">没有符合的标签。</p>';
}

// 点标签：回到全部素材，按这个标签筛选（和适配模型、类型等筛选叠加）
function pickCanonTag(key, name) {
  closeTagPage();
  state.ctags = [{ key, name }];
  state.tag = '';
  state.shop = '';
  renderRelChip();
  go('');
}

// 列表上方的标签条：已选的标签（可逐个取消）、常一起出现的标签（点一下再缩小一层）、
// 这批素材主要是哪类、常适配哪些模型（点模型名按它筛选）。facets 来自 api/items 的第一页。
function renderCtagBar(facets) {
  const bar = $('ctagBar');
  if (!state.ctags.length) { bar.hidden = true; bar.innerHTML = ''; return; }
  const x = '<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>';
  const f = facets || { types: [], avatars: [], paired: [] };
  const chosen = state.ctags.map((t, i) => `<button class="filter-chip" type="button" data-ctag-del="${i}" aria-label="取消标签 ${esc(t.name)}">${esc(t.name)}${x}</button>`).join('');
  const paired = (f.paired || []).map((p) => `<button class="tag-pill" type="button" data-ctag-add="${esc(p.key)}" data-name="${esc(p.name)}" title="再加上「${esc(p.name)}」：剩 ${p.count} 个">+ ${esc(p.name)}<span>${p.count.toLocaleString()}</span></button>`).join('');
  const types = (f.types || []).map((t) => `${esc(t.name)} ${t.count.toLocaleString()}`).join('、');
  const avatars = state.avatar ? '' : (f.avatars || []).map((a) => `<button class="text-btn" type="button" data-facet-avatar="${esc(a.name)}" title="只看适配 ${esc(a.name)} 的">${esc(a.name)} ${a.count.toLocaleString()}</button>`).join('');
  bar.hidden = false;
  bar.innerHTML = `
    <div class="ctag-row"><span class="ctag-label">标签</span>${chosen}${state.ctags.length > 1 ? '<button class="text-btn" type="button" data-ctag-clear>全部取消</button>' : ''}</div>
    ${paired ? `<div class="ctag-row"><span class="ctag-label">再加一个</span><div class="ctag-pills">${paired}</div></div>` : ''}
    ${types || avatars ? `<div class="ctag-row ctag-facts">${types ? `<span>多为 ${types}</span>` : ''}${avatars ? `<span class="ctag-avatars">常配 ${avatars}</span>` : ''}</div>` : ''}`;
}

function bindCtagBar() {
  $('ctagBar').addEventListener('click', (event) => {
    const add = event.target.closest('[data-ctag-add]');
    const del = event.target.closest('[data-ctag-del]');
    const av = event.target.closest('[data-facet-avatar]');
    if (add) state.ctags = [...state.ctags, { key: add.dataset.ctagAdd, name: add.dataset.name }];
    else if (del) state.ctags = state.ctags.filter((_, i) => i !== Number(del.dataset.ctagDel));
    else if (event.target.closest('[data-ctag-clear]')) state.ctags = [];
    else if (av) { setAvatar(av.dataset.facetAvatar); return; }
    else return;
    if (!state.ctags.length) renderCtagBar(null);
    reload();
  });
}

function bindTagPage() {
  bindCtagBar();
  $('tagPageBtn').addEventListener('click', openTagPage);
  $('tagPage').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-tags]')) { closeTagPage(); return; }
    const jump = event.target.closest('[data-tag-jump]');
    if (jump) {
      const sec = document.getElementById('tagSec-' + jump.dataset.tagJump);
      if (sec) sec.scrollIntoView({ behavior: 'smooth', block: 'start' });
      return;
    }
    const pick = event.target.closest('[data-ctag]');
    if (pick) pickCanonTag(pick.dataset.ctag, pick.dataset.name);
  });
  $('tagSearch').addEventListener('input', () => { tagPage.filter = $('tagSearch').value; renderTagPage(); });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !$('tagPage').hidden) { event.stopImmediatePropagation(); closeTagPage(); }
  }, true);
}
