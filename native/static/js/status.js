'use strict';
// 扫描状态条、适配模型筛选。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 扫描状态 ---------- */

let lastState = null;
let pollTimer = 0;
let displayedRevision = '';
let stateRequest = null;
let lastListRefresh = 0;

function refreshState(mode) {
  clearTimeout(pollTimer);
  if (stateRequest) {
    return mode === 'manual' ? stateRequest.then(() => refreshState('manual')) : stateRequest;
  }
  stateRequest = readLibraryState(mode).catch(() => false).finally(() => {
    stateRequest = null;
    clearTimeout(pollTimer);
    if (document.hidden) return;
    const s = lastState || {};
    const busy = s.scanning || s.settling || s.pending;
    const analyzing = s.analysis?.running || s.analysis?.booth?.running;
    const delay = busy ? 1500 : analyzing && !$('settings').hidden ? 3000 : 6000;
    pollTimer = setTimeout(() => refreshState(busy || analyzing ? undefined : 'idle'), delay);
  });
  return stateRequest;
}

async function readLibraryState(mode) {
  const since = mode === 'idle' && displayedRevision ? '?since=' + encodeURIComponent(displayedRevision) : '';
  const s = await api('api/state' + since);
  if (s.unchanged) return true;
  // pending：移动后等着的延迟扫描（连续移动只扫一次）。这期间不提示扫描、不刷新列表，只继续轮询
  const wasScanning = lastState && (lastState.scanning || lastState.settling || lastState.pending);
  // 短扫描可能在两次轮询之间完成，首次打开时不重播旧结果。
  const newSummary = lastState && s.lastScan?.at && s.lastScan.at !== lastState.lastScan?.at;
  const wasAnalyzing = lastState && lastState.analysis && (lastState.analysis.running || (lastState.analysis.booth && lastState.analysis.booth.running));
  const deleteChanged = Boolean(lastState && lastState.allowDelete) !== Boolean(s.allowDelete);
  const changed = displayedRevision && displayedRevision !== s.revision;
  lastState = s;
  if (deleteChanged) applyDeleteUI();
  noticeTick(s);
  companionBusy(Boolean(s.scanning || s.settling));
  const analyzing = s.analysis && (s.analysis.running || (s.analysis.booth && s.analysis.booth.running));
  renderProgress();
  if (wasAnalyzing && !analyzing) {
    if (!$('settings').hidden && !isGuestUser()) api('api/insights').then((d) => { insightsData = d; renderInsights(); }).catch(() => {});
  }
  updateCheckCounts(s);
  $('scanState').textContent = s.scanning ? uiText`扫描中 · ${s.walked} 个文件夹` : s.settling ? uiText('等待导入完成') : '';
  const notice = $('notice');
  const errors = s.errors || [];
  notice.hidden = !errors.length && !s.error;
  notice.className = 'notice warn';
  notice.textContent = [s.error, errors.length ? uiText`有 ${errors.length} 个目录无法读取：${errors.slice(0, 3).join('；')}` : ''].filter(Boolean).join('；');
  const busy = s.scanning || s.settling || s.pending;
  renderScanBar();
  if (!busy && (wasScanning || newSummary && (s.lastScan.added || s.lastScan.removed))) {
    const ls = s.lastScan;
    const changes = ls && (ls.added || ls.removed)
      ? uiText`新增 ${ls.added.toLocaleString(uiLanguage)} 个、移走 ${ls.removed.toLocaleString(uiLanguage)} 个`
      : uiText`共 ${(s.count || 0).toLocaleString(uiLanguage)} 项`;
    toast(`${notice.hidden ? uiText('扫描完成') : uiText('扫描有异常')}，${changes}`, true);
    if (!$('settings').hidden) loadMergePreview();
  }
  if (state.started && (mode === 'manual' || (changed && (!busy || Date.now() - lastListRefresh >= 6000)))) {
    if (drag.ids || drag.touching || document.hidden || (mode !== 'manual' && state.loading)) return false;
    applyAccountAccess(await api('api/me'));
    await loadTree();
    if (!await softReload(mode !== 'manual')) return false;
    await loadAvatars(mode !== 'manual');
    await refreshOpenDetail();
    if (!$('settings').hidden) renderLibraryStats();
    if (!$('settings').hidden && !$('aboutPage').hidden) loadAboutSupport();
    if (!$('dupReviewDialog').hidden) loadDupReview();
    displayedRevision = s.revision;
    lastListRefresh = Date.now();
  } else if (!state.started || !displayedRevision) {
    if (!state.tree && s.ready) await loadTree();
    displayedRevision = s.revision;
  }
  return true;
}

// 扫描状态条：扫描中、等待导入完成、后台为新素材补资料
function renderScanBar() {
  const s = lastState || {};
  const bar = $('scanBar');
  const action = $('scanBarAction');
  const refresh = $('refreshLibraryBtn');
  clearInterval(renderScanBar.timer);
  const fresh = s.fresh;
  const booth = s.analysis?.booth;
  const freshBooth = fresh && booth?.enabled && fresh.booth > fresh.boothDone;
  const listing = s.analysis?.running;
  let title = '';
  let detail = () => '';
  let mode = '';
  action.hidden = true;
  if (s.scanning || s.settling) {
    // 本地时钟走秒，只有和服务器差得较多时才校正，避免每次轮询时数字来回跳
    const now = Date.now();
    const start = now - (s.elapsed || 0) * 1000;
    if (!renderScanBar.start || Math.abs(renderScanBar.start - start) > 2500) renderScanBar.start = start;
    const until = now + (s.settleIn || 0) * 1000;
    if (s.scanning || !renderScanBar.until || Math.abs(renderScanBar.until - until) > 2500) renderScanBar.until = until;
    const clock = (sec) => { const t = Math.max(0, Math.round(sec)); return t >= 60 ? uiText`${Math.floor(t / 60)} 分 ${t % 60} 秒` : uiText`${t} 秒`; };
    const added = s.freshCount ? uiText`新增 ${s.freshCount.toLocaleString(uiLanguage)} 个` : '';
    if (s.scanning) {
      mode = 'scanning';
      title = uiText`正在扫描资源库（第 ${s.round || 1} 轮）`;
      detail = () => [uiText`已读 ${(s.walked || 0).toLocaleString(uiLanguage)} 个文件夹`, added, uiText`用时 ${clock((Date.now() - renderScanBar.start) / 1000)}`].filter(Boolean).join(' · ');
    } else {
      mode = 'settling';
      title = uiText('资源库还在变化，等文件写完再扫一遍');
      detail = () => [added, uiText`${clock((renderScanBar.until - Date.now()) / 1000)}后第 ${(s.round || 1) + 1} 轮`].filter(Boolean).join(' · ');
      action.textContent = uiText('立即扫描');
      action.hidden = false;
      action.dataset.act = 'rescan';
    }
  } else if (freshBooth || (fresh && listing)) {
    mode = 'background';
    title = uiText`后台为 ${fresh.total.toLocaleString(uiLanguage)} 个新素材补充资料`;
    const parts = [];
    if (freshBooth) parts.push(uiText`BOOTH 介绍 ${fresh.boothDone}/${fresh.booth}`);
    if (listing) parts.push(uiText('读取压缩包内文件'));
    if (booth?.pausedUntil && new Date(booth.pausedUntil) > new Date()) parts.push(uiText('BOOTH 暂停中'));
    detail = () => parts.join(' · ');
    action.textContent = uiText('查看进度');
    action.hidden = false;
    action.dataset.act = 'settings';
  }
  const timed = mode === 'scanning' || mode === 'settling';
  if (!timed) renderScanBar.start = renderScanBar.until = 0;
  bar.hidden = !mode;
  bar.className = `scanbar ${mode}`;
  $('scanBarTitle').textContent = title;
  // 刷新按钮只展示进度，点击仍刷新当前页面；和手动刷新的 spinning 状态相互独立。
  if (!mode) {
    delete refresh.dataset.scan;
    delete refresh.dataset.scanTip;
    refresh.removeAttribute('aria-describedby');
    refresh.title = refresh.getAttribute('aria-label');
    return;
  }
  refresh.dataset.scan = mode;
  refresh.removeAttribute('title');
  refresh.setAttribute('aria-describedby', 'scanBarTitle scanBarDetail');
  const update = () => {
    const text = detail();
    $('scanBarDetail').textContent = text;
    refresh.dataset.scanTip = [title, text].filter(Boolean).join('\n');
  };
  update();
  if (timed) renderScanBar.timer = setInterval(update, 1000);
}

// 从文件管理切回来时比对分类文件夹，有改动就自动重新扫描（10 秒内最多一次）
async function checkDiskChanges() {
  if (isGuestUser() || Date.now() - (checkDiskChanges.last || 0) < 10000) return; // 访客不能触发扫描
  checkDiskChanges.last = Date.now();
  try {
    const data = await api('api/check', { method: 'POST' });
    if (data.changed) {
      toast(uiText('发现资源库有改动，正在重新扫描'), true);
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    }
  } catch { /* 忽略 */ }
}

async function loadTree() {
  state.tree = sortTree(await api('api/tree'));
  renderTree();
}

// 文件夹名按 A–Z 排：中文取拼音首字母、英文取首字母，同一个字母里中英文混排（按拼音 / 字母）；
// 数字开头的排最前，日文等其他文字排最后。
const zhCollator = new Intl.Collator('zh-Hans-CN', { numeric: true, sensitivity: 'base' });
const PINYIN_LETTERS = 'ABCDEFGHJKLMNOPQRSTWXYZ';
const PINYIN_BOUNDS = uiText('阿八嚓哒妸发旮哈讥咔垃妈拏噢妑七呥仨他屲夕丫帀'); // 各拼音首字母的第一个字
function nameInitial(name) {
  const ch = String(name).trim().charAt(0);
  if (/[0-9]/.test(ch)) return '0';
  if (/[a-z]/i.test(ch)) return ch.toUpperCase();
  if (/\p{Script=Han}/u.test(ch)) {
    let letter = '';
    for (let i = 0; i < PINYIN_BOUNDS.length; i++) {
      if (zhCollator.compare(ch, PINYIN_BOUNDS[i]) >= 0) letter = PINYIN_LETTERS[i];
    }
    if (letter) return letter;
  }
  return '~';
}
function nameCompare(a, b) {
  const ia = nameInitial(a), ib = nameInitial(b);
  return ia === ib ? zhCollator.compare(a, b) : ia < ib ? -1 : 1;
}
function sortTree(node) {
  if (node && node.children && node.children.length) {
    node.children.sort((a, b) => nameCompare(a.name, b.name));
    node.children.forEach(sortTree);
  }
  return node;
}


/* ---------- 适配模型 ---------- */

const SRC_LABEL = { folder: uiText('单模型文件夹'), name: uiText('素材名'), archive: uiText('压缩包内文件'), booth: 'BOOTH' };

async function loadAvatars(onlyChanged = false) {
  try {
    const avatars = await api('api/avatars');
    if (onlyChanged === true && JSON.stringify(avatars) === JSON.stringify(state.avatars)) return;
    state.avatars = avatars;
  } catch (error) {
    if (onlyChanged === true) throw error;
    state.avatars = [];
  }
  renderAvatarList();
  renderAvatarChip();
  if (!$('storeCatalogDialog').hidden) refreshCatalogModels();
  if (typeof deskRender === 'function' && inDesktop) deskRender(); // 桌面版「适配 …」按钮要认模型名
  renderTree(); // 模型文件夹配上头像
  if (state.lastSubdirs) renderLocation(state.lastSubdirs);
  // 有「我的模型」时给已显示的卡片补上「✓ 模型」标记
  if (mineSet().size) document.querySelectorAll('.card[data-index]').forEach((card) => refreshCard(state.items[Number(card.dataset.index)]));
}

function avatarLabel(name) {
  return name === '@mine' ? uiText('我的模型') : name;
}

async function toggleMine(name) {
  const mine = new Set((state.avatars || []).filter((a) => a.mine).map((a) => a.name));
  if (mine.has(name)) mine.delete(name); else mine.add(name);
  try {
    await api('api/me', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ myAvatars: [...mine] }) }); // 我的模型每人一份
    await loadAvatars();
    if (state.avatar === '@mine' && mine.size === 0) setAvatar('');
    else if (state.avatar === '@mine') reload();
    else document.querySelectorAll('.card[data-index]').forEach((card) => refreshCard(state.items[Number(card.dataset.index)]));
    toast(mine.has(name) ? uiText`已把 ${name} 加入「我的模型」` : uiText`已把 ${name} 移出「我的模型」`);
  } catch (error) { toast(error.message); }
}

function mineSet() {
  return new Set((state.avatars || []).filter((a) => a.mine).map((a) => a.name));
}

function setAvatar(name) {
  state.avatar = name;
  store.set('avatar', name);
  $('avatarLabel').textContent = avatarLabel(name) || uiText('适配模型');
  $('avatarBtn').classList.toggle('active', Boolean(name));
  renderAvatarChip();
  closeAvatarPop();
  if (typeof deskRender === 'function' && inDesktop) deskRender(); // 桌面版顶栏的「适配 …」按钮跟着亮 / 灭
  reload();
}

function renderAvatarList() {
  const list = $('avatarList');
  if (!list) return;
  const q = $('avatarSearch').value.trim().toLowerCase();
  const rows = (state.avatars || []).filter((a) => !q || a.name.toLowerCase().includes(q) || (a.ja || '').toLowerCase().includes(q));
  const byCount = [...rows].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name));
  const item = (a) => `<li class="row"><button type="button" role="option" data-avatar="${esc(a.name)}" aria-selected="${a.name === state.avatar}">
      ${avatarFace(a, 80)}<span class="name">${esc(a.name)}${a.ja ? `<span class="ja">${esc(a.ja)}</span>` : ''}</span><span class="num">${a.count}</span></button><button class="star${a.mine ? ' on' : ''}" type="button" data-star="${esc(a.name)}" title="${a.mine ? uiText('从「我的模型」移除') : uiText('加入「我的模型」')}" aria-label="${a.mine ? uiText('从我的模型移除') : uiText('加入我的模型')} ${esc(a.name)}">${a.mine ? '★' : '☆'}</button></li>`;
  const html = [];
  const mine = (state.avatars || []).filter((a) => a.mine).map((a) => a.name);
  if (!q && mine.length) {
    // 我的模型：一排大头像，常用的一下就点到
    html.push(`<li class="ava-mine">${(state.avatars || []).filter((a) => a.mine).map((a) => `<button type="button" data-avatar="${esc(a.name)}" aria-selected="${a.name === state.avatar}" title="${esc(a.name)}${a.ja ? ' ' + esc(a.ja) : ''} · ${a.count}">${avatarFace(a, 160, 'lg')}<span>${esc(a.name)}</span></button>`).join('')}</li>`);
    html.push(uiMarkup`<li><button class="mine-all" type="button" role="option" data-avatar="@mine" aria-selected="${state.avatar === '@mine'}"><span class="name">只看我的模型能用的<small>${esc(mine.join('、'))}</small></span></button></li>`);
  }
  if (!q) html.push(uiMarkup`<li><button type="button" role="option" data-avatar="" aria-selected="${!state.avatar}"><span class="name">全部模型（不筛选）</span></button></li>`);
  if (!q && !mine.length) html.push(uiMarkup('<li class="hint">点模型右边的 ☆ 加入「我的模型」，就能一键只看你能用的素材，卡片上也会标出来。</li>'));
  html.push(...byCount.map(item));
  if (!rows.length) html.push(uiMarkup('<li class="group">没有匹配的模型</li>'));
  list.innerHTML = html.join('');
}

function openAvatarPop() {
  $('avatarPop').hidden = false;
  $('avatarBtn').setAttribute('aria-expanded', 'true');
  $('avatarSearch').value = '';
  renderAvatarList();
  const first = state.avatar && state.avatar !== '@mine' ? state.avatar : ((state.avatars || []).find((a) => a.mine) || [...(state.avatars || [])].sort((a, b) => b.count - a.count)[0] || {}).name;
  $('avatarPreview').dataset.name = '';
  renderAvatarPreview(first);
  $('avatarSearch').focus();
}

function closeAvatarPop() {
  $('avatarPop').hidden = true;
  $('avatarBtn').setAttribute('aria-expanded', 'false');
}

function avatarJa(name) {
  return ((state.avatars || []).find((a) => a.name === name) || {}).ja || '';
}

function renderFit(item) {
  const refs = item.avatars || [];
  const declared = avatarSupport(item.title);
  $('fitTitle').textContent = refs.length ? uiText`适配模型 · ${refs.length}` : uiText('适配模型');
  const mine = mineSet();
  $('fitChips').innerHTML = refs.map((r) => uiMarkup`<button type="button" data-fit="${esc(r.name)}"${mine.has(r.name) ? ' class="mine"' : ''} title="${mine.has(r.name) ? uiText('你的模型。') : ''}来源：${r.src.map((s) => SRC_LABEL[s] || s).join('、')}。点击只看适配 ${esc(r.name)} 的素材">
      <span class="src-dots">${r.src.map((s) => `<i class="src-dot ${esc(s)}"></i>`).join('')}</span>${esc(r.name)}${avatarJa(r.name) ? `<span class="ja">${esc(avatarJa(r.name))}</span>` : ''}</button>`).join('');
  const used = [...new Set(refs.flatMap((r) => r.src))];
  const notes = [];
  if (item.sameBody) notes.push(uiMarkup`<span class="warn">这件是给 ${esc(item.sameBody.from)} 的，和当前模型同素体${item.sameBody.scale ? uiText`，缩放 ${esc(item.sameBody.scale)}` : ''}。不是正式适配，作者不保证能穿${item.sameBody.note ? `。${esc(item.sameBody.note)}` : ''}。</span><br>`);
  if (!refs.length) {
    notes.push(item.kind === 'image' ? uiText('仅图片，没有可识别的压缩包。') : item.source && !item.booth ? uiText('还没识别到适配模型。可在设置里给模型补充别名。') : uiText('还没识别到适配模型。压缩包读取或 BOOTH 补充完成后会更新；也可以在设置里给模型补充别名。'));
  } else {
    notes.push(used.map((s) => `<span class="legend"><i class="src-dot ${esc(s)}"></i>${SRC_LABEL[s] || s}</span>`).join(''));
  }
  if (declared && declared > refs.length) notes.push(uiMarkup`<span class="warn">标题写 ${declared} 个模型适配，已识别 ${refs.length} 个，可能不全。</span>`);
  $('fitNote').innerHTML = notes.join('<br>');
}
