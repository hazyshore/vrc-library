'use strict';
// 在 BOOTH 上找 / 绑定、从 BOOTH 重新获取、详情里的更新 / 压缩包检查 / 重复 / 相关素材。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// 在 BOOTH 上找：按标题搜索，比对封面后由用户确认绑定；也可以粘贴链接或商品号
const findState = { item: null, seq: 0 };

function openBoothFind() {
  const item = state.detail;
  if (!item) return;
  findState.item = item;
  $('findQuery').value = '';
  $('findRef').value = '';
  $('findTitle').textContent = item.booth ? uiText('管理商品来源') : uiText('关联商品');
  // 换绑时总是先勾上「绑定后重命名」：不然文件名里还是旧的商品号（上次取消勾选也不沿用）
  if (item.booth) $('findRename').checked = true;
  $('findRebind').hidden = !item.booth;
  $('findSyncName').hidden = !item.booth || !can('organize');
  $('findNoSourceRow').hidden = Boolean(item.booth || item.source); // 换绑时不需要
  $('findOtherForm').querySelector('button').textContent = item.booth || item.source ? uiText('替换来源') : uiText('保存来源');
  $('findOther').value = '';
  $('findOtherForm').hidden = false;
  $('findRebind').innerHTML = item.booth
    ? uiMarkup`现在是 <b>Booth #${esc(item.booth)}</b>。换成别的商品后，按 #${esc(item.booth)} 下载的商品图和写进下载说明的旧资料会删掉，再按新的商品重新补；自己放的图片、自己写的说明不动。${can('organize') ? uiText('下面的「绑定后重命名」已勾上，文件名也会换成新的商品号和商品名。') : uiText('这个账号没有「整理」权限，文件名不会改（里面还是旧的商品号），需要的话请管理员来换。')}`
    : '';
  renderFindLocal(item);
  $('findCompare').hidden = true;
  $('findCompareTip').hidden = false;
  $('boothFindDialog').hidden = false;
  suggestBoothQuery(item);
}

// 打开时不自动搜索：先把清理过的标题填进搜索框，用户确认或修改（比如拆开连写的词）后再点「搜索」
async function suggestBoothQuery(item) {
  const seq = ++findState.seq;
  $('findResults').innerHTML = '';
  $('findStatus').textContent = '';
  try {
    const data = await api(`api/booth-search?id=${encodeURIComponent(item.id)}&suggest=1`);
    if (seq !== findState.seq) return;
    $('findQuery').value = data.query || '';
  } catch {
    if (seq !== findState.seq) return;
    $('findQuery').value = item.display || item.title;
  }
  $('findStatus').textContent = uiText('确认或修改搜索词后点「搜索」。连在一起的词（如 LeatherSetup）可以点「拆分词语」，或直接删掉不需要的部分。');
  $('findRef').focus(); // 光标默认在「粘贴 BOOTH 商品链接 / 商品号」：多数时候是去 BOOTH 找到后把链接贴回来
}

// 「拆分词语」：LeatherSetup → Leather Setup，KAWAIIHoodie → KAWAII Hoodie，
// 英文 / 数字和日文、中文连在一起的地方也拆开；_ - · 等连接符换成空格
function splitQueryWords(s) {
  return s
    .replace(/[_·・|/]+/g, ' ')
    .replace(/([a-z])([A-Z])/g, '$1 $2')
    .replace(/([A-Z]+)([A-Z][a-z])/g, '$1 $2')
    .replace(/([A-Za-z0-9])([぀-ヿ㐀-鿿])/g, '$1 $2')
    .replace(/([぀-ヿ㐀-鿿])([A-Za-z0-9])/g, '$1 $2')
    .replace(/\s+/g, ' ')
    .trim();
}

// 左边：本地预览图（有几张就能切换），下面放鼠标指着的 BOOTH 商品图对比
function renderFindLocal(item, index = 0) {
  const images = item.images || [];
  const name = images[index];
  $('findLocalImg').innerHTML = name
    ? `<img src="${thumbURL(item, name, 600)}" alt="">`
    : uiMarkup('没有本地预览图<br>只能看标题和店铺判断');
  $('findLocal').querySelector('figcaption').textContent = name ? uiText`本地预览图 · ${name}` : uiText('本地预览图');
  $('findLocalThumbs').innerHTML = images.length > 1
    ? images.slice(0, 12).map((n, i) => `<button type="button" data-local-img="${i}" class="${i === index ? 'on' : ''}" title="${esc(n)}"><img src="${thumbURL(item, n, 120)}" alt="" loading="lazy"></button>`).join('')
    : '';
}

function showFindCompare(card) {
  const img = card && card.querySelector('img');
  if (!img) return;
  document.querySelectorAll('#findResults .find-card.comparing').forEach((c) => c.classList.remove('comparing'));
  card.classList.add('comparing');
  $('findCompareImg').src = img.src;
  $('findCompareCap').textContent = `BOOTH · ${card.querySelector('.t')?.textContent || ''}`;
  $('findCompare').hidden = false;
  $('findCompareTip').hidden = true;
}

function closeBoothFind() {
  findState.seq++;
  findState.item = null;
  $('boothFindDialog').hidden = true;
}

async function searchBoothFor(query) {
  const item = findState.item;
  if (!item) return;
  const seq = ++findState.seq;
  $('findStatus').textContent = uiText('正在搜索 BOOTH，并比对封面…');
  $('findResults').innerHTML = '';
  $('findSearch').disabled = true;
  try {
    const data = await api(`api/booth-search?id=${encodeURIComponent(item.id)}${query ? '&q=' + encodeURIComponent(query) : ''}`);
    if (seq !== findState.seq) return;
    $('findQuery').value = data.query;
    const results = data.results || [];
    const matched = results.filter((c) => c.coverMatch).length;
    $('findStatus').textContent = !results.length
      ? uiText('没有搜到。可以把搜索词改短一点（比如只留商品名的主要部分）再搜，或者直接在下面粘贴商品链接。')
      : uiText`搜到 ${results.length} 个结果。` + (!data.hasCover ? uiText('这个素材没有预览图，只能按标题判断，请点开商品页确认。')
        : matched ? uiText`其中 ${matched} 个封面和本地预览图一致，排在最前。` : uiText('没有封面一致的，请点开商品页仔细确认，或换个搜索词。'));
    $('findResults').innerHTML = results.map((c) => {
      const tags = [];
      if (c.current) tags.push(uiMarkup('<b class="cur">当前</b>'));
      if (c.coverMatch) tags.push(uiMarkup('<b class="ok">封面一致</b>'));
      else if (c.coverDist >= 0) tags.push(uiMarkup('<b>封面不同</b>'));
      if (c.titleScore >= 0.8) tags.push(uiMarkup('<b class="ok">标题相符</b>'));
      return uiMarkup`<li class="find-card${c.coverMatch ? ' match' : ''}">
        ${c.thumb ? `<img src="${esc(c.thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer">` : '<div class="noimg"></div>'}
        <div class="find-info">
          <a class="t" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 打开">${esc(c.name || '#' + c.id)}</a>
          <small>${esc(c.shop || '')}${c.price ? ' · ' + esc(c.price) : ''} · #${esc(c.id)}</small>
          <span class="find-tags">${tags.join('')}</span>
        </div>
        <button class="btn${c.coverMatch ? ' primary' : ''}" type="button" data-bind-booth="${esc(c.id)}"${c.current ? ' disabled' : ''}>选择</button>
      </li>`;
    }).join('');
  } catch (error) {
    if (seq === findState.seq) $('findStatus').textContent = error.message;
  } finally {
    if (seq === findState.seq) $('findSearch').disabled = false;
  }
}

async function bindBooth(ref, syncName = false) {
  const item = findState.item;
  if (!item) return;
  $('findStatus').textContent = ref ? uiText('正在绑定并从 BOOTH 读取资料…') : uiText('正在解除绑定…');
  const buttons = [...$('boothFindDialog').querySelectorAll('button')];
  buttons.forEach((b) => { b.disabled = true; });
  try {
    const rename = can('organize') && $('findRename').checked && Boolean(ref);
    const data = await api('api/booth-bind', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id, booth: ref, rename, syncName }) });
    closeBoothFind();
    if (data.unbound) {
      toast(uiText('已解除绑定，正在重新扫描'));
      closeDetail();
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
      return;
    }
    item.booth = data.booth;
    if (!syncName) item.bound = true;
    const p = data.purged || {};
    const cleaned = p.images || p.note ? uiText`；已删掉旧的${p.images ? uiText` ${p.images} 张商品图` : ''}${p.images && p.note ? uiText('和') : ''}${p.note ? uiText('下载说明里的旧资料') : ''}` : '';
    const say = (message) => toast(message + cleaned);
    if (data.renamed) {
      // 改了名：素材在重新扫描后以新名字出现，详情先关上
      say(uiText`已绑定 Booth #${data.booth}，文件改名为「${data.renamed}」，资料和商品图随后补上`);
      closeDetail();
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 4000);
      return;
    }
    if (data.nameInSync) say(uiText('文件名已与当前 BOOTH 商品一致'));
    else if (data.renameError) say(uiText`已绑定 Booth #${data.booth}，但没有改名：${data.renameError}`);
    else say(data.fetchError ? uiText`已绑定 Booth #${data.booth}，这次没能读到资料：${data.fetchError}（之后会自动重试）`
      : data.gone ? uiText`已绑定 Booth #${data.booth}，但这个商品已经下架`
        : uiText`已绑定 Booth #${data.booth}，资料已补上${data.coverError ? uiText`；补预览图失败：${data.coverError}` : uiText('，商品图在后台下载')}`);
    if (state.detail === item) await openDetail(item, 1);
    refreshCard(item);
    for (const wait of [6000, 15000]) {
      setTimeout(async () => { if (state.detail === item) { await openDetail(item, 9); refreshCard(item); } }, wait);
    }
  } catch (error) {
    $('findStatus').textContent = error.message;
  } finally {
    buttons.forEach((b) => { b.disabled = false; });
  }
}

// 手动补全单个素材的 BOOTH 资料与商品图
async function refreshFromBooth() {
  const item = state.detail;
  const button = $('boothRefresh');
  if (!item || !button) return;
  button.disabled = true;
  button.classList.add('refreshing');
  button.lastChild.textContent = uiText('获取中…');
  try {
    const data = await api('api/booth-refresh', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: item.id }) });
    toast(data.gone ? uiText('BOOTH 商品已下架，保留之前的资料') : uiText`已从 BOOTH 重新获取资料${data.coverError ? uiText`；补预览图失败：${data.coverError}` : uiText('，商品图在后台下载，几秒后出现')}`);
    if (state.detail === item) await openDetail(item, 1);
    refreshCard(item);
    // 后台下载商品图：稍后再刷新两次
    for (const wait of [6000, 15000]) {
      setTimeout(async () => { if (state.detail === item) { await openDetail(item, 9); refreshCard(item); } }, wait);
    }
  } catch (error) {
    toast(error.message);
    if ($('boothRefresh')) {
      $('boothRefresh').disabled = false;
      $('boothRefresh').classList.remove('refreshing');
      $('boothRefresh').lastChild.textContent = uiText('从 BOOTH 重新获取');
    }
  }
}

function renderUpdate(item) {
  const block = $('updateBlock');
  block.hidden = !item.update && !item.gone;
  if (block.hidden) return;
  block.classList.toggle('gone', Boolean(item.gone));
  const external = !item.booth && item.source;
  const store = external ? sourcePlatform(item.source.platform) : 'BOOTH';
  $('updateTitle').textContent = store + (item.gone ? uiText(' 已下架') : item.update.remote ? uiText(' 可能有新版本') : uiText(' 商品资料有更新'));
  $('updateNote').textContent = item.gone
    ? uiText('商品页已不可用，已保留本地资料和素材文件。')
    : item.update.note + (item.update.remote ? uiText('。请核对本地文件版本。') : '。');
  $('updateOpen').href = external ? item.source.url : boothURL(item.booth);
  $('updateOpen').textContent = uiText('在 ') + store + uiText(' 查看');
  $('updateOpen').hidden = Boolean(item.gone);
  $('updateIgnore').hidden = Boolean(item.gone);
  $('updateReplace').hidden = Boolean(item.gone) || !canUploadVersion(item);
}

function renderHealth(item) {
  const list = item.health || [];
  $('healthBlock').hidden = list.length === 0;
  $('healthList').innerHTML = list.map((h) => `<li class="${esc(h.kind)}"><b>${esc(h.file)}</b><span>${esc(h.msg)}</span></li>`).join('');
}

function renderDups(item, data) {
  const others = (data && data.dups) || [];
  state.detailDups = others;
  $('dupBlock').hidden = !item.dup || others.length === 0;
  if ($('dupBlock').hidden) return;
  $('dupTitle').textContent = item.dup.kind === 'merge' ? uiText`可合并补全 · 共 ${item.dup.count} 份` : item.dup.kind === 'unzip' ? uiText`已解压的另一份 · 共 ${item.dup.count} 处` : uiText`疑似重复 · 共 ${item.dup.count} 处`;
  $('dupNote').textContent = {
    file: uiText('同名、同大小的压缩包也在下面这些位置。'),
    booth: uiText('同一个 BOOTH 商品也在下面这些位置（可能是不同版本，或者模型都已经有了）。可以「合并补全」到一个商品文件夹，顺便清理多余的包。'),
    merge: uiText('同一个 BOOTH 商品分几次下载，各份装了不同的模型。「合并补全」把它们放进一个商品文件夹，变成一个素材。'),
    unzip: uiText('这是同一个东西的压缩包和解压出来的文件夹（名字一样、大小差不多），各算了一个素材。移动或删除时记得两个一起处理，或者只留一份。'),
  }[item.dup.kind] || '';
  $('dupMergeWrap').hidden = !item.booth || item.dup.kind === 'unzip';
  $('dupList').innerHTML = others.map((o, i) => `<li><button type="button" data-dup-index="${i}" title="${esc(o.title)}">
    ${o.cover ? `<img src="${thumbURL(o, o.cover, 120)}" alt="" loading="lazy">` : '<div class="noimg"></div>'}
    <span class="t"><b>${esc(shownTitle(o))}</b><small>${esc(pathLabel(o.path))}</small></span>
    <span class="size">${formatSize(o.size)}</span></button></li>`).join('');
}

function boothTagURL(t) {
  return `https://booth.pm/ja/items?tags%5B%5D=${encodeURIComponent(t)}`;
}

// 商品介绍下方：每个标签一张本地素材的封面 + 本地数量；同店铺的其他商品
function renderRelated(item, data) {
  const cards = (data && data.tagCards) || [];
  $('tagSection').hidden = cards.length === 0;
  $('tagStrip').innerHTML = cards.map((c) => {
    if (detailProduct.active && !c.count) return `<span class="tag-tile is-empty"><span class="name">${esc(c.tag)}</span><span class="num">${esc(sourcePlatform(detailProduct.active.platform))}</span></span>`;
    const bg = c.coverId ? ` style="background-image:url('${thumbURL({ id: c.coverId }, c.cover, 240)}')"` : '';
    return `<button class="tag-tile${c.count ? '' : ' is-empty'}" type="button" data-tag="${esc(c.tag)}"${bg} title="${c.count ? uiText`本地还有 ${c.count} 个带「${esc(c.tag)}」标签的素材，点一下筛选` : uiText`本地没有其他带「${esc(c.tag)}」的素材，点一下在 BOOTH 搜索`}">
      <span class="name">${esc(c.tag)}</span><span class="num">${c.count ? uiText`本地 ${c.count} 个` : uiText('在 BOOTH 搜索')}</span>
      ${detailProduct.active ? '' : uiMarkup`<a class="ext-link" href="${boothTagURL(c.tag)}" target="_blank" rel="noopener noreferrer" title="在 BOOTH 搜索「${esc(c.tag)}」" aria-label="在 BOOTH 搜索 ${esc(c.tag)}">${ICON.open}</a>`}
    </button>`;
  }).join('');
  const shopItems = (data && data.shopItems) || [];
  const shopName = data?.booth?.shop || detailProduct.active?.shop;
  $('shopSection').hidden = !shopName || shopItems.length === 0;
  if (!$('shopSection').hidden) {
    state.shopItems = shopItems;
    $('shopTitle').innerHTML = uiMarkup`${esc(shopName)} <small>同店铺 · 本地 ${data.shopTotal} 个商品</small>`;
    $('shopAll').textContent = uiText('查看全部');
    $('shopAll').dataset.shop = shopName;
    $('shopStrip').innerHTML = shopItems.map((o, i) => `<button class="shop-card" type="button" data-shop-index="${i}" title="${esc(o.title)}">
      <div class="img">${o.cover ? `<img src="${thumbURL(o, o.cover, 360)}" alt="" loading="lazy">` : ''}</div>
      <span class="t">${esc(shownTitle(o))}</span><span class="d">${esc(pathLabel(o.path))}</span></button>`).join('');
  }
  requestAnimationFrame(updateRelArrows);
}

function updateRelArrows() {
  document.querySelectorAll('.rel-scroller').forEach((box) => {
    const strip = box.querySelector('.tag-strip, .shop-strip');
    const max = strip.scrollWidth - strip.clientWidth;
    box.querySelector('.prev').disabled = strip.scrollLeft <= 2;
    box.querySelector('.next').disabled = strip.scrollLeft >= max - 2;
  });
}

// 按标签 / 店铺筛选全部素材
function setRelFilter(kind, value) {
  state.tag = kind === 'tag' ? value : '';
  state.shop = kind === 'shop' ? value : '';
  state.ctags = [];
  state.cat = '';
  closeDetail();
  renderRelChip();
  go('');
}

function renderRelChip() {
  const chip = $('tagChip');
  const label = state.tag ? uiText`标签 ${state.tag}` : state.shop ? uiText`店铺 ${state.shop}` : '';
  chip.hidden = !label;
  chip.innerHTML = label ? `${esc(label)}<svg viewBox="0 0 24 24" aria-hidden="true"><path d="M7 7l10 10M17 7 7 17"/></svg>` : '';
  chip.setAttribute('aria-label', label ? uiText`取消筛选：${label}` : '');
}

function bindRelated() {
  $('tagStrip').addEventListener('click', (event) => {
    if (event.target.closest('.ext-link')) return; // 角上的 ↗ 直接去 BOOTH
    const tile = event.target.closest('[data-tag]');
    if (!tile) return;
    if (tile.classList.contains('is-empty')) window.open(boothTagURL(tile.dataset.tag), '_blank', 'noopener');
    else setRelFilter('tag', tile.dataset.tag);
  });
  $('shopStrip').addEventListener('click', (event) => {
    const card = event.target.closest('[data-shop-index]');
    if (card) openDetail(state.shopItems[Number(card.dataset.shopIndex)]);
  });
  $('shopAll').addEventListener('click', (event) => setRelFilter('shop', event.currentTarget.dataset.shop));
  $('tagChip').addEventListener('click', () => { state.tag = ''; state.shop = ''; renderRelChip(); reload(); });
  document.querySelectorAll('.rel-scroller').forEach((box) => {
    const strip = box.querySelector('.tag-strip, .shop-strip');
    strip.addEventListener('scroll', updateRelArrows, { passive: true });
    box.addEventListener('click', (event) => {
      const arrow = event.target.closest('[data-scroll]');
      if (arrow) strip.scrollBy({ left: Number(arrow.dataset.scroll) * strip.clientWidth * 0.8 });
    });
  });
}
