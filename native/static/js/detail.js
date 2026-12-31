'use strict';
// 素材详情。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 详情 ---------- */

let detailRequest = 0;

async function loadStreamPreview(id, request) {
  try {
    const data = await api('api/item?preview=1&id=' + encodeURIComponent(id));
    if (request !== detailRequest || $('detailPending').hidden || data.id !== id) return;
    $('detailPendingTitle').textContent = data.title;
    if (data.cover) {
      $('detailPreviewImg').src = thumbURL(data, data.cover, 1600);
      $('detailPreviewImg').hidden = false;
    }
  } catch { /* The full detail request handles errors and visibility changes. */ }
}

async function openDetail(item, attempt) {
  if (!item) return;
  const request = ++detailRequest;
  updateItemNav(item);
  if (!me.streamer && !attempt && state.detail?.id !== item.id) companionViewing(item);
  item.images = item.images || [];
  item.files = item.files || [];
  state.detail = item;
  markItemSeen(item);
  if (!attempt) {
    resetDetailProduct();
    state.imageIndex = Math.max(0, item.images.indexOf(item.cover));
    $('detailPanel').hidden = me.streamer;
    $('detailPending').hidden = !me.streamer;
    $('detail').setAttribute('aria-labelledby', me.streamer ? 'detailPendingTitle' : 'detailTitle');
    if (me.streamer) {
      $('detailPendingTitle').textContent = uiText('正在读取素材…');
      $('detailPreviewImg').hidden = true;
      $('detailPreviewImg').removeAttribute('src');
      void loadStreamPreview(item.id, request);
    }
    $('detail').hidden = false;
    if (me.streamer) $('detailPending').querySelector('[data-close]').focus({ preventScroll: true });
    document.body.style.overflow = 'hidden';
    $('detailPanel').scrollTop = 0;
    $('productScroll').scrollTop = 0;
    $('detailPanel').querySelector('.info').scrollTop = 0;
    if (!me.streamer) renderDetail(item, null);
  }
  try {
    const data = await api('api/item?id=' + encodeURIComponent(item.id));
    if (state.detail !== item || detailRequest !== request) return;
    // 打开时刚从 BOOTH 补了图：更新这条素材和列表里的卡片
    const gotCover = !item.cover && data.item.cover;
    const denied = !!data.item.previewWriteDenied;
    const packagePreviewChanged = item.packagePreview !== data.item.packagePreview || !!item.archiveCover !== !!data.item.archiveCover;
    const permissionChanged = !!item.previewWriteDenied !== denied;
    const purchaseChanged = item.boothPurchase !== data.item.boothPurchase;
    const nameChanged = (item.customName || '') !== (data.item.customName || '');
    const suggestionsChanged = JSON.stringify(item.suggest) !== JSON.stringify(data.item.suggest);
    if (me.streamer) {
      // Optional fields omitted by the visibility filter must not survive from a cached card.
      for (const key of Object.keys(item)) {
        if (key !== 'sameBody' && !Object.hasOwn(data.item, key)) delete item[key];
      }
    }
    Object.assign(item, data.item, { images: data.item.images || [], files: data.item.files || [], deletableImages: data.item.deletableImages || [], previewWriteDenied: denied, packagePreview: data.item.packagePreview, archiveCover: !!data.item.archiveCover, boothPurchase: data.item.boothPurchase, suggest: data.item.suggest });
    item.booth = data.item.booth;
    item.source = data.item.source;
    item.gone = Boolean(data.item.gone);
    item.update = data.item.update;
    item.storeCoverOff = Boolean(data.item.storeCoverOff);
    item.storeCoverVersion = data.item.storeCoverVersion;
    item.confirmableCover = data.item.confirmableCover || '';
    item.customName = data.item.customName || '';
    if (gotCover || permissionChanged || packagePreviewChanged || purchaseChanged || suggestionsChanged || nameChanged) refreshCard(item);
    if (gotCover) {
      state.imageIndex = 0;
      toast(uiText('已从 BOOTH 补上预览图，存进了素材文件夹'));
    }
    const focusedPreview = $('detailPending').contains(document.activeElement);
    $('detailPending').hidden = true;
    $('detailPanel').hidden = false;
    if (focusedPreview) $('detailPanel').querySelector('[data-close]').focus({ preventScroll: true });
    $('detail').setAttribute('aria-labelledby', 'detailTitle');
    $('detail').hidden = false;
    renderDetail(item, data);
    if (me.streamer && !attempt) companionViewing(data.item);
    // 后台正好在补这一个时，隔几秒再查，补好就显示
    if (((!item.cover && item.booth && data.boothEnabled) || data.galleryPending) && (attempt || 0) < 4) {
      setTimeout(() => { if (state.detail === item) openDetail(item, (attempt || 0) + 1); }, 5000);
    }
  } catch (error) {
    if (state.detail === item && request === detailRequest) {
      if (me.streamer) { closeDetail(); toast(error.message); return; }
      $('detailPath').textContent = error.message;
      $('introBody').innerHTML = `<p class="intro-empty">${esc(error.message)}</p>`;
    }
  }
}

async function refreshOpenDetail() {
  const current = state.detail;
  const request = detailRequest;
  if (!current || $('detail').hidden || !$('detailPending').hidden) return;
  let data;
  try {
    data = await api('api/item?passive=1&id=' + encodeURIComponent(current.id));
  } catch (error) {
    if (state.detail !== current || request !== detailRequest) return;
    if (error.status !== 404 && error.status !== 403) throw error;
    closeDetail();
    toast(uiText('这件素材已移走或已不可见'));
    return;
  }
  if (state.detail !== current || request !== detailRequest) return;
  const image = current.images?.[state.imageIndex];
  const priorIndex = state.imageIndex;
  const item = data.item;
  const at = state.items.findIndex(row => row.id === item.id);
  if (at >= 0) {
    item.sameBody = state.items[at].sameBody;
    state.items[at] = item;
  }
  state.imageIndex = image ? Math.max(0, item.images.indexOf(image)) : priorIndex;
  state.detail = item;
  updateItemNav(item);
  renderDetail(item, data);
}

const INTRO_SOURCE = { note: uiText('来自下载说明'), 'note-booth': uiText('来自下载说明（BOOTH 补充）'), page: uiText('来自保存的 BOOTH 网页'), booth: uiText('BOOTH 补充（暂存在应用里，尚未写进下载说明）') };

// 介绍原文按空行分段；单独一行的「【标题】」作为小标题；网址转成链接（只认 http / https）。
function linkify(text) {
  const parts = String(text).split(/(https?:\/\/[^\s<>"'（）「」]+)/g);
  return parts.map((part, i) => (i % 2
    ? `<a href="${esc(part)}" target="_blank" rel="noopener noreferrer">${esc(part)}</a>`
    : esc(part))).join('');
}

function introHTML(text) {
  return String(text).split(/\n{2,}/).map((block) => {
    const lines = block.split('\n');
    let head = '';
    if (/^\s*【[^】]{1,40}】\s*$/.test(lines[0]) || /^\s*[■◆◇●★☆▼▽]\s*\S.{0,38}$/.test(lines[0]) && lines.length > 1) {
      head = `<h4>${esc(lines.shift().trim())}</h4>`;
    }
    const body = lines.join('\n').trim();
    return head + (body ? `<p>${linkify(body)}</p>` : '');
  }).join('');
}

function renderIntro(item, data) {
  const body = $('introBody');
  const source = $('introSource');
  $('introTabs').hidden = true;
  source.textContent = '';
  if (!data) {
    clearProductBody(body);
    body.innerHTML = uiMarkup('<p class="intro-loading">正在读取商品介绍…</p>');
    return;
  }
  const intros = productIntros(data);
  if (!intros[0]?.body?.nodes?.length) clearProductBody(body);
  if (detailProduct.active && !intros.length) {
    const c = detailProduct.active;
    source.textContent = sourcePlatform(c.platform);
    body.innerHTML = uiMarkup`<div class="intro-empty">${c.details?.fetched ? uiText('原站没有提供可读取的文字介绍。') : uiText('尚未取得商品介绍，可刷新资料或用浏览器扩展补全。')}<br><a class="btn" href="${esc(c.url)}" target="_blank" rel="noopener noreferrer">查看原站商品 ↗</a></div>`;
    return;
  }
  if (intros.length) {
    const kinds = [...new Set(intros.map((b) => INTRO_SOURCE[b.source] || sourcePlatform(b.source)))];
    source.textContent = kinds.join('、');
    if (intros[0].body?.nodes?.length) {
      renderProductBody(body, intros[0].body, detailProduct.active);
      return;
    }
    body.innerHTML = intros.map((b) => `<div class="intro-part">
        ${intros.length > 1 && b.url ? `<a class="part-link" href="${esc(b.url)}" target="_blank" rel="noopener noreferrer">${esc(b.url)}</a>` : ''}
        ${introHTML(b.text)}
      </div>`).join('');
    return;
  }
  if (!item.booth) {
    if (item.source) {
      body.innerHTML = uiMarkup`<div class="intro-empty">已确认 ${esc(sourcePlatform(item.source.platform))} 来源：${esc(item.source.name || item.source.url)}。<br><a class="btn" href="${esc(item.source.url)}" target="_blank" rel="noopener noreferrer">打开商品页查看介绍 ↗</a></div>`;
      return;
    }
    if (item.noSource) {
      body.innerHTML = uiMarkup`<div class="intro-empty">已标记为无公开来源（${esc(NO_SOURCE_LABEL[item.noSource] || item.noSource)}），不会出现在「没有商品来源」、批量找 Booth 号和自动搜图里。<br>
        <button class="btn" type="button" data-nosource-clear>撤销标记</button></div>`;
      return;
    }
    body.innerHTML = uiMarkup`<div class="intro-empty">关联商品后可查看商店提供的介绍。<br>
      <button class="btn" type="button" data-booth-find>${ICON.search}关联商品</button></div>`;
  } else if (!data.boothEnabled) {
    body.innerHTML = uiMarkup`<div class="intro-empty">这个素材的下载说明里还没有商品介绍。打开「自动补充商品资料」后，应用会按 Booth #${esc(item.booth)} 自动补上，以后打开就能看到。<br>
      <button class="btn" type="button" data-open-settings>打开适配识别设置</button></div>`;
  } else if (data.booth && data.booth.status === 'gone') {
    body.innerHTML = uiMarkup('<p class="intro-empty">BOOTH 上这个商品已经下架或删除，读不到商品介绍。</p>');
  } else {
    body.innerHTML = uiMarkup('<p class="intro-empty">暂时没能从 BOOTH 读到商品介绍（可能被暂停或网络不通），后台会稍后重试。</p>');
  }
}

const KIND_LABEL = { folder: uiText('素材文件夹'), pair: uiText('同名配对'), image: uiText('仅图片'), extracted: uiText('解压文件夹'), pack: uiText('图片素材包') };

// 详情里的手动纠正：解压文件夹 / 图片包可以拆开；其他素材可以把所在文件夹整体当作一个素材。
function renderFix(item, data) {
  const modes = (data && data.folderModes) || {};
  const box = $('fixActions');
  const last = (p) => (p || '').split('/').pop();
  const rows = [];
  if (modes.base) {
    rows.push(uiMarkup`<button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(modes.basePath)}">恢复自动判断「${esc(last(item.base))}」</button>`);
    if (modes.notes) {
      const restore = modes.notes === 'restore';
      rows.push(`<button class="text-btn" type="button" data-folder-mode="item" data-folder-path="${esc(modes.basePath)}" data-folder-notes="${esc(modes.notes)}">${restore ? uiText('还原各版本下载说明') : uiText('合并下载说明')}</button>`);
      rows.push(restore ? uiMarkup('<small>原件保存在 @下载说明备份.zip。恢复自动判断时也会还原说明。</small>') : uiMarkup('<small>先备份原件，再把各版本的下载说明合并为一份「下载说明.txt」。</small>'));
    }
  } else if (item.kind === 'extracted' || item.kind === 'pack' || item.kind === 'folder') {
    rows.push(uiMarkup`<button class="text-btn" type="button" data-folder-mode="category" data-folder-path="${esc(modes.basePath)}">将「${esc(last(item.base))}」识别为分类文件夹</button>`);
  }
  const canGroup = item.dir && (item.kind === 'pair' || item.kind === 'image');
  if (canGroup) {
    rows.push(modes.dir
      ? uiMarkup`<button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(modes.dirPath)}">恢复自动判断「${esc(last(item.dir))}」</button>`
      : uiMarkup`<button class="text-btn" type="button" data-folder-mode="item" data-folder-path="${esc(modes.dirPath)}">将文件夹「${esc(last(item.dir))}」识别为单个素材</button>`);
  }
  const folderRows = rows.length;
  if (item.booth) rows.push(`<button class="text-btn" type="button" data-booth-find>${item.bound ? uiText`Booth #${esc(item.booth)} 是手动绑定的，不对？重新绑定` : uiText('Booth 号不对？重新绑定')}</button>`);
  // 「识别不对？」只给管理员看：拆开 / 整体当作一个素材会改全局的识别规则（后端也只认管理员）
  $('fixBlock').hidden = !data || rows.length === 0 || !isAdminUser();
  box.innerHTML = rows.join('') + (folderRows ? uiMarkup`<small>修改后会重新扫描资源库，记录在应用设置里。${canGroup && !modes.dir ? uiText('设为单个素材时会先备份再合并下载说明。') : ''}</small>` : '');
}

async function setFolderMode(folderPath, mode, notes = '') {
  try {
    const result = await api('api/folder-mode', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ path: folderPath, mode, notes }) });
    toast(result.message || (mode === 'item' ? uiText('已设为整体一个素材，正在重新扫描') : mode === 'category' ? uiText('已设为分类文件夹，正在重新扫描') : uiText('已恢复自动判断，正在重新扫描')));
    closeDetail();
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
    if (!$('settings').hidden) loadMergePreview();
  } catch (error) {
    toast(error.message);
  }
}

function renderDetailTitle(item) {
  const title = shownTitle(item);
  $('detailTitle').textContent = title;
  if (item.adult) $('detailTitle').insertAdjacentHTML('afterbegin', adultBadge(item));
  const raw = title !== item.title;
  $('detailRaw').hidden = !raw;
  $('detailRaw').textContent = raw ? item.title : '';
  $('itemNameEdit').hidden = !can('organize') || isGuestUser();
  return title;
}

function bindItemName() {
  const dialog = $('itemNameDialog');
  const form = $('itemNameForm');
  const input = $('itemNameInput');
  const reset = $('itemNameReset');
  const status = $('itemNameStatus');
  const save = $('itemNameSave');
  const cancel = $('itemNameCancel');
  $('itemNameEdit').addEventListener('click', () => {
    const item = state.detail;
    if (!item || !can('organize') || isGuestUser()) return;
    form.dataset.id = item.id;
    input.value = shownTitle(item);
    reset.hidden = !item.customName;
    status.textContent = '';
    dialog.showModal();
    input.select();
  });
  cancel.addEventListener('click', () => dialog.close());
  dialog.addEventListener('cancel', (event) => { if (save.disabled) event.preventDefault(); });
  async function saveName(restoring) {
    if (save.disabled) return;
    const name = restoring ? '' : input.value.trim();
    if (!restoring && !name) {
      status.textContent = uiText('请输入素材名称。');
      input.focus();
      return;
    }
    const id = form.dataset.id;
    status.textContent = '';
    for (const control of [save, reset, cancel, input]) control.disabled = true;
    try {
      const data = await api('api/item-name', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id, name }) });
      const card = state.items.find((item) => item.id === id);
      if (card) {
        card.customName = data.customName;
        refreshCard(card);
      }
      if (state.detail?.id === id) {
        state.detail.customName = data.customName;
        renderDetailTitle(state.detail);
      }
      dialog.close();
      toast(restoring ? uiText('已恢复自动名称') : uiText('素材名称已保存'));
      refreshState();
    } catch (error) {
      status.textContent = error.message;
    } finally {
      for (const control of [save, reset, cancel, input]) control.disabled = false;
      if (dialog.open) input.focus();
    }
  }
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    saveName(false);
  });
  reset.addEventListener('click', () => saveName(true));
}

function renderDetail(item, data) {
  // 同一件素材的后台更新会重绘文件和侧栏，保留桌面双栏或手机整页的阅读位置。
  const keep = data && detailProduct.data && detailProduct.itemId === item.id;
  const positions = keep ? [$('productScroll'), $('detailPanel').querySelector('.info'), $('detailPanel')]
    .map(el => [el, el.scrollTop]) : [];
  renderProductSources(item, data);
  const booth = !detailProduct.active && data?.booth;
  const title = renderDetailTitle(item);
  $('detail').classList.toggle('unlocked', Boolean(item.unlocked)); // 念咒语解锁了：下载按钮照常显示
  $('detailPath').textContent = data ? data.nasPath : uiText('读取中…');

  const shop = [];
  $('shopLine').hidden = Boolean(detailProduct.active);
  if (booth && booth.shop) shop.push(booth.shopUrl ? `<a href="${esc(booth.shopUrl)}" target="_blank" rel="noopener noreferrer">${esc(booth.shop)}</a>` : `<span>${esc(booth.shop)}</span>`);
  if (booth && booth.category) shop.push(`<span class="dot">·</span><span class="cat">${esc(booth.category)}</span>`);
  $('shopLine').innerHTML = shop.join('');

  const boothName = booth && booth.name && booth.name.trim() !== item.title.trim() && booth.name.trim() !== title ? booth.name : '';
  $('boothName').hidden = !boothName;
  $('boothName').textContent = boothName ? 'BOOTH：' + boothName : '';

  const price = $('priceRow');
  if (booth && booth.status === 'gone') {
    price.hidden = false;
    price.innerHTML = uiMarkup('<span class="gone">BOOTH 商品已下架</span>');
  } else if (booth && booth.price) {
    price.hidden = false;
    price.innerHTML = uiMarkup`${esc(booth.price)}<small>BOOTH 售价${booth.adult ? ' · R18' : ''}</small>`;
  } else {
    price.hidden = true;
  }

  const chips = [];
  if (item.source?.platform === 'booth') chips.push(uiMarkup`<span class="chip accent">${esc(sourcePlatform(item.source.platform))} · 来源已核对</span>`);
  if (item.noSource) chips.push(uiMarkup`<span class="chip">无公开来源 · ${esc(NO_SOURCE_LABEL[item.noSource] || item.noSource)}<button class="chip-btn" type="button" data-nosource-clear title="撤销后重新算作「没有商品来源」">撤销</button></span>`);
  if (item.booth) chips.push(uiMarkup`<span class="chip accent">Booth #${esc(item.booth)}<button class="chip-btn" type="button" data-booth-find title="绑错了？换成正确的商品号：旧的商品图和下载说明里的旧资料会删掉，按新的重新补">更换</button></span>`);
  const declared = avatarSupport(item.title);
  if (declared) chips.push(uiMarkup`<span class="chip">标题：${declared} 个模型适配</span>`);
  chips.push(`<span class="chip">${KIND_LABEL[item.kind] || item.kind}</span>`);
  if (item.added || item.mtime) chips.push(uiMarkup`<span class="chip">入库 ${formatDate(item.added || item.mtime)}</span>`);
  if (booth && booth.published) chips.push(uiMarkup`<span class="chip">发售 ${esc(booth.published.slice(0, 10))}</span>`);
  $('detailChips').innerHTML = chips.join('');

  const actions = [];
  if (!item.booth && !item.source) actions.push(uiMarkup`<button class="btn" type="button" data-source-find>以图搜源</button>`); // 已绑定商店的不用再找
  if (item.booth && !detailProduct.active) actions.push(uiMarkup`<a class="btn primary" href="${boothURL(item.booth)}" target="_blank" rel="noopener">${ICON.open}在 BOOTH 打开</a>`);
  // 没绑 BOOTH 号的素材已有「关联商品」，不再放这个重复的入口；绑了的用它在商店里直接看那件商品
  if (item.booth && !detailProduct.active && can('booth') && !isGuestUser()) {
    actions.push(uiMarkup('<button class="btn" type="button" data-shop-search="booth">在 BOOTH 查找</button>'));
  }
  actions.push(favDetailButton(item));
  if (!(item.parts && item.parts.length)) actions.push(uiMarkup`<button class="btn" type="button" data-move-one>${MOVE_ICON}移动到…</button>`);
  if (!item.booth && !item.noSource) actions.push(uiMarkup`<button class="btn" type="button" data-booth-find title="粘贴商品链接，或按标题搜索 BOOTH">${ICON.search}关联商品</button>`);
  if (item.booth && !detailProduct.active) actions.push(uiMarkup`<button class="btn" type="button" id="boothRefresh" title="立即重新获取这个商品的 BOOTH 资料与介绍、写回下载说明、补预览图，并下载全部商品图">${REFRESH_ICON}从 BOOTH 重新获取</button>`);
  if (canUploadVersion(item)) actions.push(uiMarkup`<button class="btn" type="button" data-upload-version aria-haspopup="menu">${REFRESH_ICON}上传新版本</button>`);
  if (deleteOn() && !(item.parts && item.parts.length)) actions.push(uiMarkup`<button class="btn danger" type="button" data-delete-one title="移进回收站（Delete 键），可以在 设置 → 记录与恢复 → 回收站 里恢复">${ICON.trash}删除</button>`);
  if (typeof deskModActions === 'function') actions.push(deskModActions(item)); // 桌面版：用它开始改模、导入到当前工程（desktop.js）
  if (can('download') && !isGuestUser() && item.files && item.files.length) actions.push(uiMarkup`<button class="btn" type="button" data-spell-make title="生成一句咒语发给访客，访客念对后就能下载这个素材">✨ 魔法咒语</button>`);
  $('detailActions').innerHTML = actions.join('');

  const options = (booth && booth.options) || [];
  $('optionsBlock').hidden = options.length < 2;
  $('optionList').innerHTML = options.slice(0, 14).map((o) => `<li><span class="opt-name">${esc(o.name || uiText('（未命名）'))}</span><span class="opt-price">${o.price ? '¥ ' + o.price.toLocaleString(uiLanguage) : uiText('免费')}</span></li>`).join('')
    + (options.length > 14 ? uiMarkup`<li class="more">还有 ${options.length - 14} 个选项，见 BOOTH 页面</li>` : '');

  const passwords = (data && data.passwords) || [];
  $('passwordBlock').hidden = !passwords.length;
  $('passwordList').innerHTML = passwords.map((p) => uiMarkup`<li><code>${esc(p)}</code><button class="text-btn" type="button" data-copy="${esc(p)}">复制</button></li>`).join('');

  const extracted = item.kind === 'extracted' || item.kind === 'pack';
  // 旧索引和混合工程仍可能标为解压文件夹，实际存在的安装包和压缩包照常下载。
  const downloadable = f => isProductImage(f) || /\.(?:zip|rar|7z|unitypackage|vrca|vrcw|tar|gz|tgz|xz|(?:zip|rar|7z)\.\d{3})$/i.test(f.n);
  const files = (item.files || []).map((f) => extracted && !downloadable(f)
    ? `<li class="file plain">
      <span class="ext ${esc(f.e.toLowerCase())}">${esc(f.e)}</span>
      <span class="file-name">${esc(f.n)}</span>
      <span class="file-size">${formatSize(f.s)}</span>
    </li>`
    : uiMarkup`<li class="file">
      <span class="ext ${esc(f.e.toLowerCase())}">${esc(f.e)}</span>
      <span class="file-name">${esc(f.n)}</span>
      <span class="file-size">${formatSize(f.s)}</span>
      ${canReplace(item) && !isProductImage(f) && item.files.length >= 2 ? uiMarkup`<button class="file-swap" type="button" data-replace-file="${esc(f.n)}" title="上传新版本替换这个文件（旧文件进回收站）" aria-label="上传新版本替换 ${esc(f.n)}">${REFRESH_ICON}</button>` : ''}
      ${!extracted && deleteOn() && item.files.length >= 2 ? uiMarkup`<button class="file-del" type="button" data-del-file="${esc(f.n)}" title="只删除这个文件（移进回收站）" aria-label="删除 ${esc(f.n)}">${ICON.trash}</button>` : ''}
      <a href="${rawURL(item, f.n, true)}" download title="下载 ${esc(f.n)}" aria-label="下载 ${esc(f.n)}">${ICON.download}</a>
    </li>`);
  const notes = [...new Set([...(item.notes || []), ...(item.documents || [])])].map((n) => uiMarkup`<li class="file">
      <span class="ext">${esc(n.split('.').pop())}</span>
      <span class="file-name">${esc(n)}</span>
      <span class="file-size">说明</span>
      ${documentKind(n)
        ? (canDownload(item) ? uiMarkup`<button class="btn file-preview" type="button" data-document="${esc(n)}" title="查看 ${esc(n)}" aria-label="查看 ${esc(n)}">查看</button>` : '')
        : uiMarkup`<a href="${rawURL(item, n)}" target="_blank" rel="noopener" title="打开 ${esc(n)}" aria-label="打开 ${esc(n)}">${ICON.open}</a>`}
    </li>`);
  setTimeout(renderQuotaNote);
  $('filesTitle').textContent = extracted && !(item.files || []).some(downloadable)
    ? uiText`${KIND_LABEL[item.kind]} · ${item.count || 0} 个文件 · ${formatSize(item.size)}（不提供下载，可复制 NAS 位置到文件管理打开）`
    : item.files && item.files.length ? uiText`文件 · ${item.files.length} 个 · ${formatSize(item.size)}` : uiText('文件');
  $('detailFiles').innerHTML = files.concat(notes).join('') || uiMarkup('<li class="file-size">只有图片，没有压缩包</li>');

  $('tagBlock').hidden = true; // 标签改在左侧商品介绍下方显示
  renderRelated(item, data);

  renderFit(item);
  renderUpdate(item);
  renderHealth(item);
  renderDups(item, data);
  renderItemSuggestions(item);
  renderRename(item);
  renderFix(item, data);
  const imported = data?.item?.imported;
  const info = $('importedInfo');
  info.hidden = !imported;
  info.querySelector('p').textContent = [imported?.category, imported?.creator, imported?.tags?.join('、'), imported?.note].filter(Boolean).join('\n');
  renderIntro(item, data);
  renderStage();
  for (const [el, top] of positions) {
    if (el.scrollTop !== top) el.scrollTop = top;
  }
}

// 复制文字（原样，不合并空格）。用 http 访问 NAS 时浏览器不提供剪贴板接口，退回到隐藏文本框 + 复制命令。
async function copyText(text, label, container = document.body) {
  let ok = false;
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      ok = true;
    }
  } catch { /* 改用下面的方法 */ }
  if (!ok) {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.cssText = 'position:fixed;top:0;left:0;width:1px;height:1px;opacity:0;';
    container.appendChild(area);
    area.select();
    try { ok = document.execCommand('copy'); } catch { ok = false; }
    area.remove();
  }
  toast(ok ? uiText`已复制${label}` : uiText`浏览器不允许直接复制，请手动选中${label}`);
  if (ok) copiedFx();
  return ok;
}

function detailPreviews(item) {
  const images = item.images || [];
  const local = images.map(name => ({ name, thumb: thumbURL(item, name, 360), src: thumbURL(item, name, 1600) }));
  if (!images.length && item.importCover) {
    const src = importCoverURL(item);
    local.push({ name: uiText('旧库封面'), package: true, src, thumb: src });
  } else if (!images.length && item.packagePreview) {
    local.push({ name: packagePreviewLabel(item), package: true, src: packagePreviewURL(item), thumb: packagePreviewURL(item, 360) });
  }
  const remote = productShots(item).map((src, i) => ({
    name: sourcePlatform(detailProduct.active.platform) + uiText(' 商品图 ') + (i + 1), thumb: src, src, remote: true, index: i,
  }));
  return local.concat(remote);
}

function renderStage() {
  const item = state.detail;
  const images = detailPreviews(item);
  if (!images[state.imageIndex]) state.imageIndex = 0;
  const shot = images[state.imageIndex];
  const img = $('stageImg');
  const many = images.length > 1;
  img.classList.toggle('package-preview-image', Boolean(shot?.package) && !item.archiveCover);
  $('prevImg').hidden = $('nextImg').hidden = !many;
  const where = images[images.length - 1]?.remote ? (shot.remote ? sourcePlatform(detailProduct.active.platform) : uiText('本地')) + ' · ' : '';
  $('stageIndex').textContent = many ? `${where}${state.imageIndex + 1} / ${images.length}` : shot?.package ? shot.name : '';
  const strip = $('strip');
  if (!shot) {
    closeViewer();
    $('stageBg').style.backgroundImage = 'none';
    img.onerror = null;
    img.hidden = true;
    $('stageEmpty').hidden = false;
    $('stageEmpty').innerHTML = `<span>${esc((uniqueExts(item)[0] || '').toUpperCase() || uiText('无图'))}<small>${item.booth ? (lastState?.analysis?.booth?.enabled ? uiText('正在从 BOOTH 补预览图…') : uiText('打开「自动补充商品资料」后可补预览图')) : uiText('没有预览图')}</small></span>`;
    strip.replaceChildren();
    strip.dataset.key = '';
    return;
  }
  img.hidden = false;
  $('stageEmpty').hidden = true;
  img.alt = shot.name;
  img.onerror = () => {
    if (shot.remote && fallbackProductImage(img, shot.index)) return;
    img.onerror = null;
    if (!shot.remote && !shot.package) { img.src = rawURL(item, shot.name); return; }
    img.hidden = true;
    $('stageEmpty').hidden = false;
    $('stageEmpty').innerHTML = uiMarkup('<span><small>预览图暂时无法读取</small></span>');
  };
  if (img.getAttribute('src') !== shot.src) img.src = shot.src;
  $('stageBg').style.backgroundImage = `url("${shot.thumb}")`;
  if (!$('viewer').hidden) renderViewer();
  const stripKey = many ? JSON.stringify([item.id, images.map(x => x.thumb)]) : '';
  if (strip.dataset.key !== stripKey) {
    strip.dataset.key = stripKey;
    strip.innerHTML = many ? images.map((image, i) => {
      const divider = i && image.remote && !images[i - 1].remote ? '<span class="strip-source" aria-hidden="true"></span>' : '';
      return uiMarkup`${divider}<button type="button" data-image="${i}" aria-current="false" aria-label="第 ${i + 1} 张" title="${esc(image.name)}"><img ${image.remote ? `data-remote="${image.index}"` : ''} src="${esc(image.thumb)}" alt="" loading="lazy"></button>`;
    }).join('') : '';
  }
  strip.querySelectorAll('img[data-remote]').forEach(thumb => {
    thumb.onerror = () => fallbackProductImage(thumb, Number(thumb.dataset.remote));
  });
  const active = strip.querySelector('[aria-current="true"]');
  const current = strip.querySelector('[data-image="' + state.imageIndex + '"]');
  if (current && current !== active) {
    active?.setAttribute('aria-current', 'false');
    current.setAttribute('aria-current', 'true');
    // scrollIntoView 会同时滚动介绍栏和手机详情页。只移动缩略图条本身。
    const rect = current.getBoundingClientRect();
    strip.scrollLeft += rect.left - strip.getBoundingClientRect().left + (rect.width - strip.clientWidth) / 2;
  }
}

// 切换预览图的左右滑动：当前图朝反方向滑出淡去，新图解码完成后从行进方向滑入。
// direction：1 = 下一张（新图从右边进来），-1 = 上一张。
function slideStage(direction, apply) {
  const img = $('stageImg');
  const reduce = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
  document.querySelectorAll('.stage-ghost').forEach((g) => g.remove());
  if (img.getAnimations) img.getAnimations().forEach((a) => a.cancel());
  img.style.opacity = '';
  if (!direction || reduce || !prefs.slide || img.hidden || !img.getAttribute('src') || !img.animate) {
    apply();
    return;
  }
  const distance = Math.min(140, img.offsetWidth * 0.12);
  const ghost = img.cloneNode(false);
  ghost.removeAttribute('id');
  ghost.className = 'stage-ghost';
  ghost.setAttribute('aria-hidden', 'true');
  ghost.style.top = img.offsetTop + 'px';
  ghost.style.height = img.offsetHeight + 'px';
  img.after(ghost);
  ghost.animate([{ transform: 'translateX(0)', opacity: 1 }, { transform: `translateX(${-direction * distance}px)`, opacity: 0 }],
    { duration: 240, easing: 'cubic-bezier(.4, 0, .2, 1)', fill: 'forwards' })
    .finished.then(() => ghost.remove(), () => ghost.remove());
  img.style.opacity = '0';
  apply();
  const enter = () => {
    if (!img.isConnected) return;
    img.style.opacity = '';
    img.animate([{ transform: `translateX(${direction * distance}px)`, opacity: 0 }, { transform: 'translateX(0)', opacity: 1 }],
      { duration: 300, easing: 'cubic-bezier(.2, .8, .2, 1)' });
  };
  const ready = img.decode ? img.decode() : Promise.resolve();
  ready.then(enter, enter);
  // 保险：页面在后台时动画不推进；到时间强制收尾，保证新图显示、旧图移除
  clearTimeout(slideStage.timer);
  slideStage.timer = setTimeout(() => {
    ghost.remove();
    img.style.opacity = '';
    if (img.getAnimations) img.getAnimations().forEach((a) => a.finish());
  }, 1200);
}

function stepImage(delta) {
  const images = state.detail ? detailPreviews(state.detail) : [];
  if (images.length < 2) return;
  state.imageIndex = (state.imageIndex + delta + images.length) % images.length;
  slideStage(Math.sign(delta), renderStage);
}

/* ---------- 全屏看图 ---------- */

// 先放已经加载好的 1600 宽预览，能下载原文件的再换成原图（加载好才换，不闪白）
function renderViewer() {
  const item = state.detail;
  const images = item ? detailPreviews(item) : [];
  const shot = images[state.imageIndex];
  if (!shot) { closeViewer(); return; }
  const img = $('viewerImg');
  img.alt = shot.name;
  img.onerror = shot.remote ? () => fallbackProductImage(img, shot.index) : null;
  img.src = shot.src;
  $('viewer').classList.remove('actual');
  $('viewerIndex').textContent = images.length > 1 ? `${state.imageIndex + 1} / ${images.length}` : shot.package ? shot.name : '';
  $('viewerPrev').hidden = $('viewerNext').hidden = images.length < 2;
  if (!shot.remote && !shot.package && canDownload(item)) {
    const full = new Image();
    full.onload = () => { if (img.src.endsWith(shot.src) && img.alt === shot.name) img.src = full.src; };
    full.src = rawURL(item, shot.name);
  }
}
function openViewer() {
  if (!state.detail || !detailPreviews(state.detail).length || $('stageImg').hidden) return;
  $('viewer').hidden = false;
  renderViewer();
  $('viewerClose').focus();
}
function closeViewer() {
  if ($('viewer').hidden) return;
  $('viewer').hidden = true;
  $('viewerImg').removeAttribute('src');
}
function bindViewer() {
  $('stageImg').addEventListener('click', openViewer);
  $('viewerClose').addEventListener('click', closeViewer);
  $('viewerPrev').addEventListener('click', () => stepImage(-1));
  $('viewerNext').addEventListener('click', () => stepImage(1));
  // 点图：适应屏幕 ↔ 原始大小（大图可拖滚动条看细节）；点空白处关闭
  $('viewer').addEventListener('click', (event) => {
    if (event.target === $('viewerImg')) $('viewer').classList.toggle('actual');
    else if (event.target === $('viewer')) closeViewer();
  });
  let touchX = null;
  $('viewer').addEventListener('touchstart', (e) => { touchX = e.touches.length === 1 ? e.touches[0].clientX : null; }, { passive: true });
  $('viewer').addEventListener('touchend', (e) => {
    if (touchX === null || $('viewer').classList.contains('actual')) return;
    const dx = e.changedTouches[0].clientX - touchX;
    touchX = null;
    if (Math.abs(dx) > 50) stepImage(dx < 0 ? 1 : -1);
  }, { passive: true });
}

function showImage(index) {
  const direction = Math.sign(index - state.imageIndex);
  if (!direction) return;
  state.imageIndex = index;
  slideStage(direction, renderStage);
}

function closeDetail() {
  detailRequest++;
  companionViewing(null);
  closeViewer();
  closeDocumentViewer();
  clearProductBody($('introBody'));
  resetDetailProduct();
  $('detail').hidden = true;
  document.body.style.overflow = '';
  $('stageImg').removeAttribute('src');
  const at = state.detail ? state.items.findIndex((i) => i.id === state.detail.id) : -1;
  const card = document.querySelector(`.card[data-index="${at}"]`);
  state.detail = null;
  if (card) card.focus({ preventScroll: true });
}

async function copyPath() {
  const box = $('detailPath');
  if (await copyText(box.textContent, uiText(' NAS 路径'))) return;
  const range = document.createRange();
  range.selectNodeContents(box);
  const selection = getSelection();
  selection.removeAllRanges();
  selection.addRange(range);
}
