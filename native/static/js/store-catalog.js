'use strict';

// 原生商店页（store_catalog.go）：BOOTH 仿商城（左边筛选、右边商品网格、选中看详情和库内对应）。
// 每次搜索 / 看详情都带序号和 AbortController：新搜索、关闭时取消旧请求，旧结果不会盖掉新的。
// （RipperStore、闲鱼按用户要求在 0.94.0 完全删除。）
// feed=follow 时读「关注店铺新品」（带这个账号在「BOOTH 已购」填的登录）；「最近浏览」只存在本机浏览器。

const catalog = { seq: 0, detailSeq: 0, controller: null, detailController: null, query: '', page: 1, more: false, filters: {}, total: null, rows: [], selected: null, detailRow: null, feed: '', priorOverflow: '', focus: null };

function catalogLabel() {
  return 'BOOTH';
}

const CATALOG_RECENT_KEY = 'vrc-catalog-recent';

function catalogRecent() {
  try {
    const rows = JSON.parse(localStorage.getItem(CATALOG_RECENT_KEY) || '[]');
    return Array.isArray(rows) ? rows.filter((r) => r && /^\d{1,20}$/.test(r.id)) : [];
  } catch {
    return [];
  }
}

// rememberCatalogRecent：看过详情的商品放到「最近浏览」最前面（同一件只留一条，最多 30 件）
function rememberCatalogRecent(row) {
  const id = String(row.id || row.url?.match(/items\/(\d+)/)?.[1] || '');
  if (!/^\d{1,20}$/.test(id)) return;
  const entry = { id, name: row.name || '', url: 'https://booth.pm/ja/items/' + id, thumb: row.thumb || row.images?.[0] || '', shop: row.shop || '', price: row.price || '' };
  try {
    localStorage.setItem(CATALOG_RECENT_KEY, JSON.stringify([entry, ...catalogRecent().filter((r) => r.id !== id)].slice(0, 30)));
  } catch {}
  renderCatalogRecent();
}

function renderCatalogRecent() {
  const rows = catalogRecent();
  $('catalogRecent').hidden = !rows.length;
  $('catalogRecentRow').innerHTML = rows.map((r, i) => `<button type="button" class="catalog-recent-item" data-catalog-recent="${i}" title="${esc(r.name)}${r.price ? ' · ' + esc(r.price) : ''}">${r.thumb ? catalogImageHTML(r.thumb, r.name) : `<span>${esc(r.name.slice(0, 12))}</span>`}</button>`).join('');
}

// setCatalogFeed：「全部商品 / 关注新品」切换按钮的状态；关注新品时筛选条件不起作用，筛选栏变淡
function setCatalogFeed(feed) {
  catalog.feed = feed;
  for (const b of document.querySelectorAll('[data-catalog-feed]')) b.setAttribute('aria-pressed', String(b.dataset.catalogFeed === feed));
  $('storeCatalogDialog').querySelector('.catalog-body').classList.toggle('is-follow', feed === 'follow');
}

function closeCatalog() {
  catalog.seq++;
  catalog.detailSeq++;
  catalog.controller?.abort();
  catalog.detailController?.abort();
  $('storeCatalogDialog').hidden = true;
  $('catalogResults').replaceChildren();
  $('catalogDetail').replaceChildren();
  catalog.rows = [];
  catalog.selected = null;
  catalog.detailRow = null;
  document.body.style.overflow = catalog.priorOverflow;
  catalog.focus?.focus?.({ preventScroll: true });
}

// catalogLink：只放行 https 和本站链接，其他一律换成 #
function catalogLink(raw) {
  try {
    const u = new URL(raw, location.href);
    return u.protocol === 'https:' || u.origin === location.origin ? u.href : '#';
  } catch {
    return '#';
  }
}

function catalogImageHTML(src, name = '') {
  return src ? `<img src="${esc(catalogLink(src))}" alt="${esc(name)}" loading="lazy" referrerpolicy="no-referrer">` : '<span class="catalog-noimage">暂无商品图</span>';
}

function catalogLibraryHTML(lib) {
  if (!lib) return '<span class="catalog-match">尚未查库</span>';
  const labels = { confirmed_match: '库里已有 · 来源一致', candidate_match: '来源候选 · 待核对', name_match: '名称相似 · 待核对', no_visible_match: '库里未找到' };
  const tone = lib.status === 'confirmed_match' ? ' is-owned' : lib.status === 'no_visible_match' ? ' is-none' : '';
  return `<span class="catalog-match${tone}">${esc(labels[lib.status] || '待核对')}</span>`;
}

// catalogReadFilters：筛选栏里填了的条件（空的不带）
function catalogReadFilters() {
  const out = { category: $('catalogCategory').value, tag: $('catalogTag').value.trim(), sort: $('catalogSort').value, min_price: $('catalogMin').value, max_price: $('catalogMax').value, type: $('catalogType').value };
  if ($('catalogVRChat').checked) out.vrchat = '1';
  if ($('catalogStock').checked) out.in_stock = 'true';
  if ($('catalogAdult').checked) out.adult = 'include';
  return Object.fromEntries(Object.entries(out).filter(([, v]) => v !== ''));
}

// catalogFilterSummary：结果上方的已选条件标签和标题
function catalogFilterSummary() {
  const f = catalog.filters, labels = [];
  if (f.category) labels.push($('catalogCategory').selectedOptions[0]?.textContent || f.category);
  if (f.vrchat) labels.push('VRChat');
  if (f.tag) labels.push('#' + f.tag);
  if (f.min_price !== undefined || f.max_price !== undefined) labels.push('¥ ' + (f.min_price || '0') + ' — ' + (f.max_price ?? '不限'));
  if (f.type) labels.push('下载商品');
  if (f.in_stock) labels.push('仅有货');
  if (f.adult) labels.push('含 R18');
  $('catalogActiveFilters').innerHTML = labels.map((v) => `<span>${esc(v)}</span>`).join('');
  if (catalog.feed === 'follow') labels.length = 0;
  $('catalogActiveFilters').innerHTML = labels.map((v) => `<span>${esc(v)}</span>`).join('');
  $('catalogResultTitle').textContent = catalog.feed === 'follow' ? '关注店铺新品' : catalog.query
    ? catalog.query + ' · 搜索结果'
    : f.category ? $('catalogCategory').selectedOptions[0].textContent + ' · 商品' : f.vrchat ? 'VRChat 商品' : '全部商品';
}

// catalogShopLayout：选中商品时右边留出详情栏
function catalogShopLayout() {
  $('storeCatalogDialog').querySelector('.catalog-workspace').classList.toggle('has-detail', catalog.selected !== null);
}

function catalogResetFilters(vrchat = false) {
  $('catalogFilters').reset();
  $('catalogVRChat').checked = vrchat;
  $('catalogSort').value = 'popularity';
}

async function catalogRequest(params, signal) {
  const response = await fetch('api/store-catalog?' + new URLSearchParams(params), { signal, credentials: 'same-origin' });
  const data = await response.json();
  if (!response.ok) throw new Error(data.error || '商店读取失败');
  return data;
}

function renderCatalogRows() {
  $('catalogResults').innerHTML = catalog.rows.map((row, i) => [
    `<button class="catalog-card${catalog.selected === i ? ' selected' : ''}" type="button" data-catalog-card="${i}" aria-pressed="${catalog.selected === i}">`,
    `<div class="catalog-cover">${catalogImageHTML(row.thumb)}${catalogLibraryHTML(row.library)}</div>`,
    `<div class="catalog-card-body"><strong>${esc(row.name)}</strong><span class="catalog-card-meta"><span class="catalog-shop">${esc(row.shop || catalogLabel())}</span><span class="catalog-price">${esc(row.price || '详情')}</span></span></div>`,
    '</button>',
  ].join('')).join('');
  catalogShopLayout();
  $('catalogPrev').disabled = catalog.page <= 1;
  $('catalogNext').disabled = !catalog.more || catalog.page >= 100;
  $('catalogPage').textContent = '第 ' + catalog.page + ' 页';
  $('storeCatalogDialog').querySelector('.catalog-pagination').hidden = !catalog.rows.length;
}

// catalogSkeleton：读取中先摆满一屏灰色占位卡片（按窗口大小估算列数和行数），不让页面看起来像空的
function catalogSkeleton() {
  const count = Math.max(12, Math.ceil(innerWidth / 170) * Math.ceil(innerHeight / 260));
  $('catalogResults').innerHTML = '<div class="catalog-card is-skeleton" aria-hidden="true"><div class="catalog-cover"></div><div class="catalog-card-body"><i></i><i></i></div></div>'.repeat(count);
  $('storeCatalogDialog').querySelector('.catalog-pagination').hidden = true;
}

// renderCatalogDetail：照 BOOTH 商品页的顺序排——大图 + 缩略图、分类、商品名、店铺、价格，
// 再是库内对应、购买选项、标签和商品介绍。标签多时先显示 12 个。
function renderCatalogDetail(row, loading = false) {
  const imgs = row.images?.length ? row.images : row.thumb ? [row.thumb] : [];
  const tags = row.tags || [];
  const matches = row.library?.matches || [];
  const shop = row.shop || '';
  const price = (v) => (v.soldOut ? '<b class="cd-sold">售罄</b>' : v.price ? `<b>¥ ${esc(Number(v.price).toLocaleString())}</b>` : '<b class="cd-free">免费</b>');
  $('catalogDetail').innerHTML = [
    '<div class="cd-bar"><button type="button" class="text-btn catalog-detail-close" data-catalog-detail-close>× 收起</button>',
    `<a class="btn" target="_blank" rel="noopener noreferrer" href="${esc(catalogLink(row.url))}">在 BOOTH 打开 ↗</a></div>`,
    `<div class="cd-gallery"><div class="cd-main">${catalogImageHTML(imgs[0] || '', row.name)}</div>`,
    imgs.length > 1 ? `<div class="cd-thumbs">${imgs.map((src, i) => `<button type="button" class="${i ? '' : 'on'}" data-catalog-shot="${i}" aria-label="第 ${i + 1} 张图">${catalogImageHTML(src)}</button>`).join('')}</div>` : '',
    '</div>',
    row.category ? `<p class="cd-cat">${esc(row.category)}</p>` : '',
    `<h3 class="cd-title">${esc(row.name)}</h3>`,
    shop ? `<p class="cd-shop"><span class="cd-shop-icon" aria-hidden="true">${esc([...shop][0])}</span><span class="catalog-shop">${esc(shop)}</span></p>` : '',
    row.price ? `<p class="cd-price">${esc(row.price)}</p>` : '',
    loading ? '<p class="cd-loading" role="status">正在读取商品详情…</p>' : '',
    `<section class="cd-lib">${catalogLibraryHTML(row.library)}${matches.map((m) => `<a href="${esc(m.libraryUrl)}" target="_blank" rel="noopener">${esc(m.name)}</a>`).join('') || (row.library ? '<p>当前可见素材中未找到对应项。</p>' : '')}<small>名称相似不代表同一商品；版本与来源由你核对。</small></section>`,
    (row.variants || []).length ? `<section class="cd-section"><h4>购买选项 <small>${row.variants.length}</small></h4><div class="catalog-variants">${row.variants.map((v) => `<div class="cd-var"><span>${esc(v.name)}</span>${price(v)}</div>`).join('')}</div></section>` : '',
    tags.length ? `<section class="cd-section"><h4>标签</h4><div class="catalog-detail-tags${tags.length > 12 ? ' is-collapsed' : ''}">${tags.map((t) => `<button type="button" data-catalog-tag="${esc(t)}"># ${esc(t)}</button>`).join('')}${tags.length > 12 ? `<button type="button" class="cd-more" data-catalog-moretags>+${tags.length - 12} 个</button>` : ''}</div></section>` : '',
    row.desc ? `<section class="cd-section"><h4>商品介绍</h4><p class="catalog-description">${esc(row.desc)}</p></section>` : '',
    '<p class="catalog-detail-message" role="status"></p>',
  ].join('');
}

// selectCatalogCard：选中一个商品，先用卡片上已有的内容画详情，再读完整资料（读过的不再读）
async function selectCatalogCard(index) {
  if (catalog.rows[index]) await selectCatalogRow(catalog.rows[index], index);
}

// selectCatalogRow：index 为 -1 时是网格外的商品（最近浏览），读到的详情存在 catalog.detailRow
async function selectCatalogRow(row, index) {
  catalog.detailController?.abort();
  catalog.detailController = new AbortController();
  const signal = catalog.detailController.signal, seq = ++catalog.detailSeq, parent = catalog.seq;
  catalog.selected = index;
  catalog.detailRow = row;
  renderCatalogRows();
  renderCatalogDetail(row, true);
  rememberCatalogRecent(row);
  if (innerWidth <= 700) $('catalogDetail').scrollIntoView({ block: 'start' });
  if (row.detailLoaded) {
    renderCatalogDetail(row);
    return;
  }
  try {
    const d = await catalogRequest({ platform: 'booth', url: row.url }, signal);
    if (seq !== catalog.detailSeq || parent !== catalog.seq) return;
    if (d.status === 'ok' && d.cards?.length) {
      const merged = { ...row, ...d.cards[0], detailLoaded: true };
      if (index >= 0) catalog.rows[index] = merged;
      catalog.detailRow = merged;
      renderCatalogDetail(merged);
      rememberCatalogRecent(merged);
    } else {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = d.notice || '详情暂时无法读取，请在原站查看';
      $('catalogRetry').hidden = d.status !== 'unavailable';
    }
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.detailSeq && parent === catalog.seq) {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = e.message;
    }
  }
}

// searchCatalog：retain 为真时沿用上次的搜索词和筛选（翻页、重试），否则从表单重新读
async function searchCatalog(page = 1, retain = false) {
  $('catalogExternal').textContent = '原站搜索 ↗';
  if (!retain) {
    $('catalogMax').setCustomValidity('');
    if (!$('catalogFilters').reportValidity()) return;
    if ($('catalogMin').value !== '' && $('catalogMax').value !== '' && Number($('catalogMin').value) > Number($('catalogMax').value)) {
      $('catalogMax').setCustomValidity('最高价格不能低于最低价格');
      $('catalogMax').reportValidity();
      return;
    }
  }
  catalog.controller?.abort();
  catalog.detailController?.abort();
  catalog.detailSeq++;
  catalog.controller = new AbortController();
  const signal = catalog.controller.signal, seq = ++catalog.seq;
  if (!retain) {
    catalog.query = $('catalogQuery').value.trim();
    catalog.filters = catalogReadFilters();
    setCatalogFeed('');
  }
  const follow = catalog.feed === 'follow';
  catalog.page = page;
  catalog.total = null;
  catalog.more = false;
  catalog.selected = null;
  catalog.rows = [];
  catalogShopLayout();
  catalogFilterSummary();
  $('catalogCount').textContent = '';
  $('catalogBusy').hidden = false;
  $('catalogStatus').textContent = follow ? '正在读取关注店铺的新品…' : '正在搜索 ' + catalogLabel() + '…';
  catalogSkeleton();
  $('catalogDetail').innerHTML = '<p class="catalog-placeholder">选择商品，查看图片、介绍和库里是否已有。</p>';
  $('catalogExternal').removeAttribute('href');
  $('catalogRetry').hidden = true;
  $('catalogPrev').disabled = true;
  $('catalogNext').disabled = true;
  try {
    const d = await catalogRequest(follow ? { platform: 'booth', feed: 'follow', page } : { platform: 'booth', q: catalog.query, page, ...catalog.filters }, signal);
    if (seq !== catalog.seq || $('storeCatalogDialog').hidden) return;
    catalog.rows = d.cards || [];
    catalog.more = !!d.more;
    catalog.total = Number.isInteger(d.total) && d.total >= 0 ? d.total : null;
    if (d.url) $('catalogExternal').href = catalogLink(d.url);
    if (follow) $('catalogExternal').textContent = '原站新品 ↗';
    $('catalogCount').textContent = catalog.total !== null ? '共 ' + catalog.total.toLocaleString() + ' 件 · 本页 ' + catalog.rows.length + ' 件' : '本页 ' + catalog.rows.length + ' 件';
    renderCatalogRows();
    $('catalogRetry').hidden = d.status !== 'unavailable';
    $('catalogStatus').textContent = d.notice || (catalog.rows.length ? '点击商品查看详情与库内对应；价格以商品页各档位为准' : '没有找到匹配结果');
    if (d.status === 'need_login') {
      $('catalogStatus').textContent = '';
      $('catalogCount').textContent = '';
    }
    if (d.status === 'need_login') $('catalogResults').innerHTML = `<div class="catalog-empty">${esc(d.notice)}<br><button class="btn" type="button" data-catalog-owned>打开「BOOTH 已购」</button></div>`;
    else if (!catalog.rows.length) $('catalogResults').innerHTML = `<div class="catalog-empty">${esc(d.notice || (follow ? '关注的店铺最近没有新品。' : '试试商品名、作者或商品号。'))}</div>`;
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.seq) {
      $('catalogResults').replaceChildren();
      $('catalogStatus').textContent = e.message;
      $('catalogRetry').hidden = false;
    }
  } finally {
    if (seq === catalog.seq) $('catalogBusy').hidden = true;
  }
}

// openStoreBrowser：商店的入口（侧栏「BOOTH 商店」、素材详情「在 BOOTH 查找」）。素材已确认 BOOTH 号时直接打开那件商品的详情，不先搜索
async function openStoreBrowser(item = null) {
  if (!can('booth') || isGuestUser()) {
    toast('需要商品来源与 BOOTH 权限');
    return;
  }
  if (!$('storeBrowserDialog').hidden) closeStoreBrowser();
  if ($('storeCatalogDialog').hidden) {
    catalog.priorOverflow = document.body.style.overflow;
    catalog.focus = document.activeElement;
  }
  $('storeCatalogDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  catalogResetFilters(true);
  setCatalogFeed('');
  renderCatalogRecent();
  $('catalogQuery').value = item ? shopMaterialQuery(item) : '';
  $('catalogMaterial').textContent = item ? '当前素材：' + shownTitle(item) : '搜索商品，核对图片与素材库对应';
  if (item?.booth) {
    catalog.controller?.abort();
    catalog.detailController?.abort();
    catalog.seq++;
    catalog.query = $('catalogQuery').value;
    catalog.filters = catalogReadFilters();
    catalog.total = null;
    catalogFilterSummary();
    $('catalogCount').textContent = '';
    catalog.page = 1;
    catalog.more = false;
    catalog.rows = [{ id: String(item.booth), name: item.boothName || shownTitle(item), url: boothURL(item.booth) }];
    $('catalogExternal').href = boothURL(item.booth);
    $('catalogStatus').textContent = '已确认的 BOOTH 商品';
    $('catalogBusy').hidden = true;
    $('catalogRetry').hidden = true;
    await selectCatalogCard(0);
  } else await searchCatalog();
}

function bindStoreCatalog() {
  $('storeCatalogDialog').addEventListener('error', (e) => {
    if (e.target.tagName !== 'IMG') return;
    const span = document.createElement('span');
    span.className = 'catalog-noimage';
    span.textContent = '图片暂时无法加载';
    e.target.replaceWith(span);
  }, true);
  $('catalogClose').addEventListener('click', closeCatalog);
  $('catalogFilterToggle').addEventListener('click', () => {
    const open = $('catalogFilters').classList.toggle('is-open');
    $('catalogFilterToggle').setAttribute('aria-expanded', String(open));
    $('catalogFilterToggle').textContent = open ? '收起商品筛选' : '展开商品筛选';
  });
  $('catalogSearch').addEventListener('submit', (e) => {
    e.preventDefault();
    searchCatalog();
  });
  $('catalogFilters').addEventListener('submit', (e) => {
    e.preventDefault();
    searchCatalog();
  });
  $('catalogMin').addEventListener('input', () => $('catalogMax').setCustomValidity(''));
  $('catalogMax').addEventListener('input', () => $('catalogMax').setCustomValidity(''));
  $('catalogSort').addEventListener('change', () => searchCatalog());
  $('catalogCategory').addEventListener('change', () => searchCatalog());
  $('catalogReset').addEventListener('click', () => {
    catalogResetFilters();
    searchCatalog();
  });
  $('catalogFree').addEventListener('click', () => {
    $('catalogMin').value = '';
    $('catalogMax').value = '0';
    $('catalogMax').setCustomValidity('');
    searchCatalog();
  });
  $('storeCatalogDialog').addEventListener('click', (e) => {
    const tag = e.target.closest('[data-catalog-tag]');
    if (tag) {
      $('catalogTag').value = tag.dataset.catalogTag;
      searchCatalog();
    }
    const shot = e.target.closest('[data-catalog-shot]');
    if (shot) {
      const img = shot.querySelector('img'), main = $('catalogDetail').querySelector('.cd-main');
      if (img && main) main.innerHTML = catalogImageHTML(img.getAttribute('src'));
      for (const b of shot.parentElement.children) b.classList.toggle('on', b === shot);
    }
    if (e.target.closest('[data-catalog-moretags]')) {
      const box = e.target.closest('.catalog-detail-tags');
      box.classList.remove('is-collapsed');
      e.target.closest('[data-catalog-moretags]').remove();
    }
    const feed = e.target.closest('[data-catalog-feed]');
    if (feed && feed.dataset.catalogFeed !== catalog.feed) {
      if (feed.dataset.catalogFeed) {
        setCatalogFeed(feed.dataset.catalogFeed);
        searchCatalog(1, true);
      } else searchCatalog();
    }
    const recent = e.target.closest('[data-catalog-recent]');
    if (recent) {
      const row = catalogRecent()[Number(recent.dataset.catalogRecent)];
      const index = row ? catalog.rows.findIndex((r) => String(r.id) === row.id) : -1;
      if (row) selectCatalogRow(index >= 0 ? catalog.rows[index] : { ...row }, index);
    }
    if (e.target.closest('[data-catalog-owned]')) {
      closeCatalog();
      openOwned();
    }
    if (e.target.closest('[data-catalog-detail-close]')) {
      catalog.detailSeq++;
      catalog.detailController?.abort();
      catalog.detailRow = null;
      catalog.selected = null;
      renderCatalogRows();
      $('catalogDetail').replaceChildren();
    }
  });
  $('catalogRecentClear').addEventListener('click', () => {
    try {
      localStorage.removeItem(CATALOG_RECENT_KEY);
    } catch {}
    renderCatalogRecent();
  });
  $('catalogPrev').addEventListener('click', () => searchCatalog(catalog.page - 1, true));
  $('catalogNext').addEventListener('click', () => searchCatalog(catalog.page + 1, true));
  $('catalogRetry').addEventListener('click', () => searchCatalog(catalog.page, true));
  $('catalogResults').addEventListener('click', (e) => {
    const card = e.target.closest('[data-catalog-card]');
    if (card) selectCatalogCard(Number(card.dataset.catalogCard));
  });
}
