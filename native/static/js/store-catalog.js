'use strict';

// 原生商店页（store_catalog.go）：BOOTH 仿商城（左边筛选、右边商品网格、选中看详情和库内对应），
// RipperStore / 闲鱼只列搜索结果（经 NAS Chrome 后台标签读取，仅管理员）。
// 每次搜索 / 看详情都带序号和 AbortController：新搜索、换站、关闭时取消旧请求，旧结果不会盖掉新的。

const catalog = { seq: 0, detailSeq: 0, controller: null, detailController: null, platform: 'booth', query: '', page: 1, more: false, filters: {}, total: null, rows: [], selected: null, priorOverflow: '', focus: null };

function catalogLabel() {
  return { booth: 'BOOTH', ripper: 'RipperStore', xianyu: '闲鱼' }[catalog.platform];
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
  return `<span class="catalog-match${lib.status === 'confirmed_match' ? ' is-owned' : ''}">${esc(labels[lib.status] || '待核对')}</span>`;
}

// catalogReadFilters：BOOTH 筛选栏里填了的条件（空的不带）；其他商店没有筛选
function catalogReadFilters() {
  if ($('catalogPlatform').value !== 'booth') return {};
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
  $('catalogResultTitle').textContent = catalog.query
    ? catalog.query + ' · 搜索结果'
    : catalog.platform === 'booth'
      ? (f.category ? $('catalogCategory').selectedOptions[0].textContent + ' · 商品' : f.vrchat ? 'VRChat 商品' : '全部商品')
      : '搜索结果';
}

// catalogShopLayout：BOOTH 显示筛选栏和排序，其他商店只有搜索框
function catalogShopLayout() {
  const booth = catalog.platform === 'booth';
  $('catalogFilterToggle').hidden = !booth;
  $('catalogFilters').hidden = !booth;
  $('catalogSortLabel').hidden = !booth;
  $('storeCatalogDialog').classList.toggle('catalog-booth', booth);
  $('catalogTitle').textContent = booth ? '商品浏览' : catalogLabel() + ' 搜索';
  $('storeCatalogDialog').querySelector('.catalog-wordmark').textContent = booth ? 'BOOTH' : '商店';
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

// catalogLoginState：需要登录 / 验证 / 连接 Chrome 时给管理员显示入口；读不到时给重试
function catalogLoginState(d) {
  const need = ['login_required', 'verification_required', 'setup_required'].includes(d.status);
  $('catalogLogin').hidden = !(need || (d.status === 'unavailable' && catalog.platform !== 'booth')) || !isAdminUser();
  $('catalogLogin').textContent = d.status === 'setup_required' ? '连接 NAS Chrome' : '打开登录 / 验证';
  $('catalogLogin').dataset.setup = d.status === 'setup_required' ? '1' : '';
  $('catalogRetry').hidden = !need && d.status !== 'unavailable';
}

function renderCatalogRows() {
  $('catalogResults').innerHTML = catalog.rows.map((row, i) => [
    `<button class="catalog-card${catalog.selected === i ? ' selected' : ''}" type="button" data-catalog-card="${i}" aria-pressed="${catalog.selected === i}">`,
    `<div class="catalog-cover">${catalogImageHTML(row.thumb)}</div>`,
    `<div class="catalog-card-body">${catalogLibraryHTML(row.library)}<strong>${esc(row.name)}</strong><span class="catalog-shop">${esc(row.shop || catalogLabel())}</span><span class="catalog-price">${esc(row.price || '查看详情')}</span></div>`,
    '</button>',
  ].join('')).join('');
  catalogShopLayout();
  $('catalogPrev').disabled = catalog.page <= 1;
  $('catalogNext').disabled = !catalog.more || catalog.page >= 100;
  $('catalogPage').textContent = '第 ' + catalog.page + ' 页';
}

function renderCatalogDetail(row, loading = false) {
  const imgs = row.images?.length ? row.images : row.thumb ? [row.thumb] : [];
  $('catalogDetail').innerHTML = [
    '<button type="button" class="text-btn catalog-detail-close" data-catalog-detail-close>收起详情 ×</button>',
    `<div class="catalog-detail-top"><span>${esc(catalogLabel())}</span><a class="btn" target="_blank" rel="noopener noreferrer" href="${esc(catalogLink(row.url))}">原站打开 ↗</a></div>`,
    `<h3>${esc(row.name)}</h3>`,
    `<p class="catalog-shop">${esc(row.shop || '')}</p>`,
    catalogLibraryHTML(row.library),
    `<strong class="catalog-price">${esc(row.price || '')}</strong>`,
    `<div class="catalog-gallery">${imgs.map((src) => catalogImageHTML(src)).join('') || catalogImageHTML('')}</div>`,
    loading ? '<p role="status">正在读取商品详情…</p>' : '',
    `<div class="catalog-detail-tags">${(row.tags || []).map((t) => `<button type="button" data-catalog-tag="${esc(t)}"># ${esc(t)}</button>`).join('')}</div>`,
    `<p class="catalog-description">${esc(row.desc || '')}</p>`,
    (row.variants || []).length ? `<div class="catalog-variants">${row.variants.map((v) => `<p><span>${esc(v.name)}</span><strong>${v.soldOut ? '售罄' : v.price ? '¥ ' + v.price : '免费'}</strong></p>`).join('')}</div>` : '',
    `<div class="catalog-library"><h4>素材库对应</h4>${(row.library?.matches || []).map((m) => `<a href="${esc(m.libraryUrl)}" target="_blank" rel="noopener">${esc(m.name)}</a>`).join('') || '<p>当前可见素材中未找到对应项。</p>'}<small>名称相似不代表同一商品；版本与来源由你核对。</small></div>`,
    '<p class="catalog-detail-message" role="status"></p>',
  ].join('');
}

// selectCatalogCard：选中一个商品，先用卡片上已有的内容画详情，再读完整资料（读过的不再读）
async function selectCatalogCard(index) {
  const row = catalog.rows[index];
  if (!row) return;
  catalog.detailController?.abort();
  catalog.detailController = new AbortController();
  const signal = catalog.detailController.signal, seq = ++catalog.detailSeq, parent = catalog.seq;
  catalog.selected = index;
  renderCatalogRows();
  renderCatalogDetail(row, true);
  if (innerWidth <= 700) $('catalogDetail').scrollIntoView({ block: 'start' });
  if (row.detailLoaded) {
    renderCatalogDetail(row);
    return;
  }
  try {
    const d = await catalogRequest({ platform: catalog.platform, url: row.url }, signal);
    if (seq !== catalog.detailSeq || parent !== catalog.seq) return;
    if (d.status === 'ok' && d.cards?.length) {
      const merged = { ...row, ...d.cards[0], detailLoaded: true };
      catalog.rows[index] = merged;
      renderCatalogDetail(merged);
    } else {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = d.notice || '详情暂时无法读取，请在原站查看';
      catalogLoginState(d);
    }
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.detailSeq && parent === catalog.seq) {
      renderCatalogDetail(row);
      $('catalogDetail').querySelector('.catalog-detail-message').textContent = e.message;
    }
  }
}

// searchCatalog：retain 为真时沿用上次的商店、搜索词和筛选（翻页、重试），否则从表单重新读
async function searchCatalog(page = 1, retain = false) {
  $('catalogExternal').textContent = '原站搜索 ↗';
  if (!retain && $('catalogPlatform').value === 'booth') {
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
    catalog.platform = $('catalogPlatform').value;
    catalog.query = $('catalogQuery').value.trim();
    catalog.filters = catalogReadFilters();
  }
  catalog.page = page;
  catalog.total = null;
  catalog.more = false;
  catalog.selected = null;
  catalog.rows = [];
  catalogShopLayout();
  catalogFilterSummary();
  $('catalogCount').textContent = '';
  $('catalogBusy').hidden = false;
  $('catalogStatus').textContent = '正在搜索 ' + catalogLabel() + '…';
  $('catalogResults').replaceChildren();
  $('catalogDetail').innerHTML = '<p class="catalog-placeholder">选择商品，查看图片、介绍和库里是否已有。</p>';
  $('catalogExternal').removeAttribute('href');
  $('catalogLogin').hidden = true;
  $('catalogRetry').hidden = true;
  $('catalogPrev').disabled = true;
  $('catalogNext').disabled = true;
  try {
    const d = await catalogRequest({ platform: catalog.platform, q: catalog.query, page, ...catalog.filters }, signal);
    if (seq !== catalog.seq || $('storeCatalogDialog').hidden) return;
    catalog.rows = d.cards || [];
    catalog.more = !!d.more;
    catalog.total = Number.isInteger(d.total) && d.total >= 0 ? d.total : null;
    if (d.url) $('catalogExternal').href = catalogLink(d.url);
    $('catalogCount').textContent = catalog.total !== null ? '共 ' + catalog.total.toLocaleString() + ' 件 · 本页 ' + catalog.rows.length + ' 件' : '本页 ' + catalog.rows.length + ' 件';
    renderCatalogRows();
    catalogLoginState(d);
    $('catalogStatus').textContent = d.notice || (catalog.rows.length ? '点击商品查看详情与库内对应；价格以商品页各档位为准' : '没有找到匹配结果');
    if (!catalog.rows.length) $('catalogResults').innerHTML = `<div class="catalog-empty">${esc(d.notice || '试试商品名、作者或商品号。')}</div>`;
  } catch (e) {
    if (e.name !== 'AbortError' && seq === catalog.seq) {
      $('catalogStatus').textContent = e.message;
      $('catalogRetry').hidden = false;
    }
  } finally {
    if (seq === catalog.seq) $('catalogBusy').hidden = true;
  }
}

// openStoreBrowser：商店的默认入口。素材已确认 BOOTH 号时直接打开那件商品的详情，不先搜索
async function openStoreBrowser(platform = 'booth', item = null) {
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
  catalogResetFilters(platform === 'booth');
  $('catalogPlatform').value = platform;
  $('catalogQuery').value = item ? shopMaterialQuery(item, platform) : '';
  $('catalogMaterial').textContent = item ? '当前素材：' + shownTitle(item) : '搜索商品，核对图片与素材库对应';
  if (item?.booth && platform === 'booth') {
    catalog.controller?.abort();
    catalog.detailController?.abort();
    catalog.seq++;
    catalog.platform = platform;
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
    $('catalogLogin').hidden = true;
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
  $('catalogPlatform').addEventListener('change', () => searchCatalog());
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
    if (e.target.closest('[data-catalog-detail-close]')) {
      catalog.detailSeq++;
      catalog.detailController?.abort();
      catalog.selected = null;
      renderCatalogRows();
      $('catalogDetail').replaceChildren();
    }
  });
  $('catalogPrev').addEventListener('click', () => searchCatalog(catalog.page - 1, true));
  $('catalogNext').addEventListener('click', () => searchCatalog(catalog.page + 1, true));
  $('catalogRetry').addEventListener('click', () => searchCatalog(catalog.page, true));
  $('catalogResults').addEventListener('click', (e) => {
    const card = e.target.closest('[data-catalog-card]');
    if (card) selectCatalogCard(Number(card.dataset.catalogCard));
  });
  $('catalogLogin').addEventListener('click', async () => {
    if ($('catalogLogin').dataset.setup) {
      const p = catalog.platform, q = catalog.query;
      closeCatalog();
      openLegacyStoreBrowser(p, { title: q });
      return;
    }
    // 只有点了「登录 / 验证」才打开完整浏览器；平常的原生搜索不建 iframe、不截图、不轮询
    const win = window.open('about:blank', '_blank');
    if (win) win.opener = null;
    try {
      const d = await api('api/store-browser', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'navigate', url: shopSearchURL(catalog.platform, catalog.query) }) });
      if (win) win.location.href = d.viewURL;
      else toast('请允许弹窗打开 NAS Chrome');
    } catch (e) {
      win?.close();
      $('catalogStatus').textContent = e.message;
    }
  });
}
