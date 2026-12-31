'use strict';

// 商店浏览器（store_browser.go / store_browser_fnos.go）：在素材库里操作原站页面。
// 两种接法：worker（独立 Playwright 组件，画面是截图，点击 / 滚动 / 输入转发过去）和 fnos（嵌入飞牛 Chrome 应用的完整窗口）。
// 原生商店里登录 Gumroad 时打开专用浏览器配置，关闭后回到已拥有列表。

const shopView = { buyer: '', timer: null, seq: 0, tab: '', hash: '', width: 1280, height: 900, queue: Promise.resolve(), pending: 0, scroll: null, priorOverflow: '', mode: 'worker' };

function shopSearchURL(query) {
  const q = encodeURIComponent(query.trim());
  return query.trim() ? 'https://booth.pm/ja/search/' + q : 'https://booth.pm/ja';
}

// shopMaterialQuery：从素材详情打开商店时带进去的搜索词（BOOTH 商品名，没有就用素材名）
function shopMaterialQuery(item) {
  return item.boothName || shownTitle(item) || item.title || '';
}

function closeStoreBrowser() {
  shopView.seq++;
  clearTimeout(shopView.timer);
  shopView.timer = null;
  clearTimeout(shopView.scroll);
  $('storeBrowserDialog').hidden = true;
  $('shopText').value = '';
  $('shopToken').value = '';
  $('shopImage').removeAttribute('src');
  shopView.hash = '';
  $('shopFnosFrame').removeAttribute('src');
  document.body.style.overflow = shopView.priorOverflow;
  if (shopView.buyer) {
    shopView.buyer = '';
    shopView.tab = '';
    $('storeCatalogDialog').hidden = false;
  }
}

function shopExternal(url) {
  try {
    return new URL(url).protocol === 'https:' ? url : '#';
  } catch {
    return '#';
  }
}

function renderShopFrame(d) {
  if (d.mode === 'fnos') {
    setShopMode('fnos');
    if ($('shopFnosFrame').getAttribute('src') !== d.viewURL) $('shopFnosFrame').src = d.viewURL;
    $('shopFnosExternal').href = d.viewURL;
    $('shopAddress').value = d.url || '';
    $('shopStatus').textContent = d.notice;
    return;
  }
  setShopMode('worker');
  if (d.selection !== undefined) {
    copyText(d.selection, uiText('网页选中文字'));
    return;
  }
  shopView.tab = d.tab;
  shopView.hash = d.hash || shopView.hash;
  shopView.width = d.width || 1280;
  shopView.height = d.height || 900;
  if (d.image) {
    $('shopImage').src = 'data:image/jpeg;base64,' + d.image;
    $('shopImage').hidden = false;
  }
  if (document.activeElement !== $('shopAddress')) $('shopAddress').value = d.url || '';
  $('shopExternal').href = shopExternal(d.url);
  $('shopTabs').innerHTML = (d.tabs || []).map((t) => `<button type="button" class="btn${t.id === d.tab ? ' primary' : ''}" data-shop-tab="${esc(t.id)}" title="${esc(t.url)}">${esc(t.title || uiText('新标签页'))}</button>`).join('');
  $('shopStatus').textContent = d.notice || uiText('网页在 NAS 浏览器运行；可点击、滚动、拖选或输入文字。登录与验证请亲自操作。');
  $('shopDownloads').innerHTML = (d.downloads || []).map((f) => `<li><span>${esc(f.name)}</span>${f.status === 'complete'
    ? uiMarkup`<a class="btn" href="api/store-browser?${shopView.buyer === 'payhip' ? 'platform=payhip&amp;' : ''}download=${encodeURIComponent(f.id)}&name=${encodeURIComponent(f.name)}">保存到电脑</a>`
    : `<small>${f.status === 'failed' ? uiText('下载失败') : uiText('下载中…')}</small>`}</li>`).join('');
  $('shopDownloadBox').hidden = !(d.downloads || []).length;
  const product = /^https:\/\/(?:[a-z0-9-]+\.)?booth\.pm\/(?:[a-z]{2}\/)?items\/\d{4,9}(?:[/?#]|$)/i.test(d.url || '');
  $('shopLookup').disabled = !product;
  if (d.dialog) {
    const accept = confirm(d.dialog.message || uiText('网页提示'));
    let text = '';
    if (accept && d.dialog.type === 'prompt') text = prompt(uiText('网页需要输入：'), '') || '';
    shopCommand({ action: 'dialog', accept, text });
  }
}

// shopCommand：操作排队一个一个发（截图模式下等上一张画面回来再发下一个），空闲 1.2 秒后刷新一次画面
function shopCommand(body) {
  const seq = shopView.seq;
  shopView.pending++;
  clearTimeout(shopView.timer);
  shopView.timer = null;
  shopView.queue = shopView.queue.catch(() => {}).then(async () => {
    if (seq !== shopView.seq || $('storeBrowserDialog').hidden) return;
    try {
      $('shopBusy').textContent = body.action === 'snapshot' ? '' : uiText('正在操作…');
      const d = await api(shopView.buyer ? 'api/store-browser?platform=' + shopView.buyer : 'api/store-browser', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ tab: shopView.tab, hash: shopView.hash, ...body }) });
      if (seq === shopView.seq && !$('storeBrowserDialog').hidden) renderShopFrame(d);
    } catch (e) {
      if (seq === shopView.seq) $('shopStatus').textContent = e.message;
    } finally {
      $('shopBusy').textContent = '';
    }
  }).finally(() => {
    shopView.pending--;
    if (!shopView.pending && shopView.mode !== 'fnos' && seq === shopView.seq && !$('storeBrowserDialog').hidden) {
      shopView.timer = setTimeout(() => {
        if (!document.hidden) shopCommand({ action: 'snapshot' });
        else shopView.timer = setTimeout(() => shopCommand({ action: 'snapshot' }), 3000);
      }, 1200);
    }
  });
  return shopView.queue;
}

async function openLegacyStoreBrowser(item = null, buyer = '', shopURL = '') {
  if (!can('booth') || isGuestUser()) {
    toast(uiText('需要商品来源与 BOOTH 权限'));
    return;
  }
  shopView.buyer = buyer;
  shopView.purchasePage = buyer === 'payhip' && shopURL.includes('/b-account') && !$('payhipAccount').hidden;
  const isolated = Boolean(buyer);
  $('gumroadFinish').textContent = buyer === 'payhip' && !shopView.purchasePage ? uiText('返回商店') : uiText('登录完成并同步');
  $('gumroadFinish').hidden = !isolated;
  $('shopSearch').hidden = $('shopLookup').hidden = $('shopMode').hidden = isolated;
  $('shopTabs').replaceChildren();
  $('shopDownloadBox').hidden = true;
  if (isolated) {
    $('storeCatalogDialog').hidden = true;
    shopView.tab = '';
    shopView.hash = '';
  }
  if ($('storeBrowserDialog').hidden) {
    shopView.priorOverflow = document.body.style.overflow;
    shopView.seq++;
  }
  clearTimeout(shopView.timer);
  shopView.timer = null;
  $('storeBrowserDialog').hidden = false;
  document.body.style.overflow = 'hidden';
  $('shopQuery').value = item ? shopMaterialQuery(item) : '';
  $('shopMaterial').textContent = item ? uiText('当前素材：') + shownTitle(item) : uiText('完整原站浏览 · 登录状态按素材库账号保留');
  if (isolated) $('shopMaterial').textContent = uiText('请在专用浏览器里登录 ') + sourcePlatform(buyer) + uiText(' 并完成原站验证。');
  $('shopText').value = '';
  $('shopToken').value = '';
  $('shopLookupResult').textContent = '';
  $('shopSetup').hidden = !isAdminUser();
  const seq = shopView.seq;
  try {
    const ready = await api(isolated ? 'api/store-browser?platform=' + shopView.buyer : 'api/store-browser');
    if (seq !== shopView.seq) return;
    setShopMode(ready.mode || 'worker');
    if (isAdminUser()) {
      const c = await api('api/store-browser-config');
      if (seq !== shopView.seq) return;
      $('shopWorkerURL').value = c.url || 'http://127.0.0.1:18894';
      $('shopMode').value = isolated ? 'worker' : c.mode || 'worker';
      $('shopCDPURL').value = c.cdpURL || 'http://127.0.0.1:16002';
      $('shopViewURL').value = c.viewURL || '';
      renderShopSetup();
      $('shopSetup').open = isolated ? !ready.configured : c.mode === 'fnos' ? !c.cdpURL : !c.hasToken;
    }
    const url = isolated ? (shopURL || 'https://gumroad.com/library') : item?.booth ? boothURL(item.booth) : shopSearchURL($('shopQuery').value);
    $('shopAddress').value = url;
    $('shopExternal').href = shopExternal(url);
    if (!ready.configured) {
      $('shopStatus').textContent = isolated ? uiText('请管理员先连接新版独立浏览器组件。') : uiText('首次使用请在下方选择飞牛 Chrome 或独立组件，连接后可在这里浏览原站。');
      return;
    }
    if (ready.mode === 'fnos') renderShopFrame({ mode: 'fnos', viewURL: ready.viewURL, url, notice: uiText('正在连接 NAS Chrome，完整窗口可用于登录和手动验证…') });
    await shopCommand({ action: 'navigate', url });
  } catch (e) {
    $('shopStatus').textContent = e.message;
  }
}

function setShopMode(mode) {
  if (mode !== shopView.mode) {
    shopView.tab = '';
    shopView.hash = '';
    if (mode !== 'fnos') $('shopFnosFrame').removeAttribute('src');
  }
  shopView.mode = mode;
  const fnos = mode === 'fnos';
  $('storeBrowserDialog').classList.toggle('store-fnos-active', fnos);
  $('shopFnosView').hidden = !fnos;
  for (const id of ['shopNavigation', 'shopTabs', 'shopViewport', 'shopTextSend']) $(id).hidden = fnos;
  $('shopImage').parentElement.hidden = fnos;
  if (fnos) $('shopDownloadBox').hidden = true;
}

function renderShopSetup() {
  const fnos = $('shopMode').value === 'fnos';
  $('shopFnosFields').hidden = !fnos;
  $('shopWorkerFields').hidden = fnos;
}

function bindStoreBrowser() {
  $('storeBrowserBtn').hidden = !can('booth') || isGuestUser();
  $('storeBrowserBtn').addEventListener('click', () => openStoreBrowser());
  bindStoreCatalog();
  $('shopClose').addEventListener('click', closeStoreBrowser);
  $('shopMode').addEventListener('change', renderShopSetup);
  $('detailActions').addEventListener('click', (e) => {
    const b = e.target.closest('[data-shop-search]');
    if (b) openStoreBrowser(state.detail);
  });
  $('shopSave').addEventListener('click', async () => {
    const mode = $('shopMode').value;
    const body = mode === 'fnos'
      ? { mode, cdpURL: $('shopCDPURL').value.trim(), viewURL: $('shopViewURL').value.trim() }
      : { mode, url: $('shopWorkerURL').value.trim(), token: $('shopToken').value.trim() };
    try {
      await api(shopView.buyer ? 'api/store-browser-config?platform=' + shopView.buyer : 'api/store-browser-config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
      $('shopToken').value = '';
      $('shopSetup').open = false;
      await shopCommand({ action: 'navigate', url: $('shopAddress').value });
    } catch (e) {
      $('shopStatus').textContent = e.message;
    }
  });
  $('shopSearch').addEventListener('submit', (e) => {
    e.preventDefault();
    shopCommand({ action: 'navigate', url: shopSearchURL($('shopQuery').value) });
  });
  $('shopNavigate').addEventListener('submit', (e) => {
    e.preventDefault();
    shopCommand({ action: 'navigate', url: $('shopAddress').value.trim() });
  });
  for (const action of ['back', 'forward', 'reload', 'new', 'close', 'selection']) {
    $('shop-' + action).addEventListener('click', () => shopCommand({ action, ...(action === 'new' ? { url: 'https://booth.pm/ja' } : {}) }));
  }
  $('shopRefresh').addEventListener('click', () => shopCommand({ action: 'snapshot' }));
  $('shopTabs').addEventListener('click', (e) => {
    const b = e.target.closest('[data-shop-tab]');
    if (b) shopCommand({ action: 'select', tab: b.dataset.shopTab });
  });
  $('shopTextSend').addEventListener('submit', (e) => {
    e.preventDefault();
    const text = $('shopText').value;
    $('shopText').value = '';
    if (text) shopCommand({ action: 'text', text });
  });
  $('shopViewport').addEventListener('change', () => shopCommand({ action: 'viewport', width: $('shopViewport').value === 'mobile' ? 390 : 1280, height: $('shopViewport').value === 'mobile' ? 640 : 720 }));

  // 截图画面上的鼠标：短按算点击，拖动超过 6 像素算拖选；滚轮攒 90 毫秒再发一次
  const image = $('shopImage');
  let start = null, wheel = 0, lastPos = null;
  const point = (e) => {
    const b = image.getBoundingClientRect();
    return {
      x: Math.max(0, Math.min(shopView.width - 1, (e.clientX - b.left) / b.width * shopView.width)),
      y: Math.max(0, Math.min(shopView.height - 1, (e.clientY - b.top) / b.height * shopView.height)),
    };
  };
  image.addEventListener('pointerdown', (e) => {
    if (e.button !== 0) return;
    start = point(e);
    image.setPointerCapture(e.pointerId);
    image.focus({ preventScroll: true });
    e.preventDefault();
  });
  image.addEventListener('pointerup', (e) => {
    if (!start) return;
    const end = point(e), from = start;
    start = null;
    shopCommand(Math.hypot(from.x - end.x, from.y - end.y) > 6 ? { action: 'drag', ...from, x2: end.x, y2: end.y } : { action: 'click', ...end });
  });
  image.addEventListener('pointercancel', () => { start = null; });
  image.addEventListener('wheel', (e) => {
    e.preventDefault();
    lastPos = point(e);
    wheel += e.deltaY;
    clearTimeout(shopView.scroll);
    shopView.scroll = setTimeout(() => {
      shopCommand({ action: 'scroll', ...lastPos, delta: Math.max(-1800, Math.min(1800, wheel)) });
      wheel = 0;
    }, 90);
  }, { passive: false });
  image.addEventListener('keydown', (e) => {
    if (e.ctrlKey && e.key.toLowerCase() === 'l') {
      e.preventDefault();
      $('shopAddress').focus();
      $('shopAddress').select();
      return;
    }
    const keys = { Escape: 'Escape', ArrowLeft: 'ArrowLeft', ArrowRight: 'ArrowRight', ArrowUp: 'ArrowUp', ArrowDown: 'ArrowDown', Enter: 'Enter', Tab: 'Tab', Backspace: 'Backspace', Delete: 'Delete', Home: 'Home', End: 'End', PageUp: 'PageUp', PageDown: 'PageDown' };
    if (keys[e.key] || (e.ctrlKey && /^[a-z0-9]$/i.test(e.key))) {
      e.preventDefault();
      shopCommand({ action: 'key', key: (e.ctrlKey ? 'Control+' : '') + (e.shiftKey ? 'Shift+' : '') + (keys[e.key] || e.key.toUpperCase()) });
    } else if (e.key.length === 1 && !e.metaKey && !e.ctrlKey && !e.altKey) {
      e.preventDefault();
      shopCommand({ action: 'text', text: e.key });
    }
  });

  // 当前是 BOOTH 商品页时，查素材库里有没有对应
  $('shopLookup').addEventListener('click', async () => {
    try {
      const d = await api('api/extension/lookup?url=' + encodeURIComponent($('shopAddress').value));
      $('shopLookupResult').textContent = ({ confirmed_match: uiText('库里有已确认来源'), candidate_match: uiText('库里有候选，需核对'), name_match: uiText('名称可能相同，需核对'), no_visible_match: uiText('当前可见素材中未找到') })[d.status] || d.status;
      for (const m of d.matches || []) {
        const a = document.createElement('a');
        a.href = m.libraryUrl;
        a.textContent = m.name;
        a.target = '_blank';
        a.rel = 'noopener';
        $('shopLookupResult').append(a);
      }
    } catch (e) {
      $('shopLookupResult').textContent = e.message;
    }
  });
}
