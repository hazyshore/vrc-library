'use strict';
// 设置分页与外观偏好。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 设置分页与外观 ---------- */

// 外观设置只存在这个浏览器里
const prefs = {
  theme: store.get('theme', 'light'), // 默认浅色；'' = 跟随系统
  slide: store.get('slide', true),
  showDir: store.get('showDir', true),
  showFit: store.get('showFit', true),
  showTags: store.get('showTags', true),
  moveCategories: store.get('moveCategories', true),
  cleanTitle: store.get('cleanTitle', true),
  showSuggest: store.get('showSuggest', true),
};

function applyPrefs() {
  const glass = prefs.theme === 'glass-light' || prefs.theme === 'glass-dark';
  const theme = glass ? prefs.theme.slice(6) : prefs.theme;
  if (theme) document.documentElement.dataset.theme = theme;
  else delete document.documentElement.dataset.theme;
  if (glass) document.documentElement.dataset.material = 'glass';
  else delete document.documentElement.dataset.material;
  $('app').classList.toggle('hide-dir', !prefs.showDir);
  $('app').classList.toggle('hide-fit', !prefs.showFit);
  $('app').classList.toggle('hide-tags', !prefs.showTags);
  $('app').classList.toggle('hide-suggest', !prefs.showSuggest);
}

function setPref(key, value) {
  prefs[key] = value;
  store.set(key, value);
  applyPrefs();
}

const settingsGroups = [...document.querySelectorAll('.settings-nav [data-group]')];
const settingsSections = [...$('settingsSubnav').querySelectorAll('[data-tab]')];
const lastGroupSection = new Map();

function settingsAllowed(button) {
  return (!button.classList.contains('admin-only') || isAdminUser()) &&
    (!button.classList.contains('no-guest') || !isGuestUser());
}

function bindSettingsNavigation() {
  for (const panel of $('settingsGroupPanel').querySelectorAll('.set-page')) {
    const name = panel.dataset.page;
    const button = settingsSections.find(b => b.dataset.tab === name);
    if (button) {
      if (!panel.id) panel.id = 'settingsPage-' + name;
      button.setAttribute('aria-controls', panel.id);
      panel.setAttribute('aria-labelledby', button.id);
    } else {
      panel.setAttribute('role', 'region');
      panel.setAttribute('aria-labelledby', settingsGroups.find(b => b.dataset.group === name).id);
    }
  }
  for (const nav of [document.querySelector('.settings-nav'), $('settingsSubnav')]) {
    nav.addEventListener('click', event => {
      const button = event.target.closest('[role="tab"]');
      if (button) showSettingsTab(button.dataset.tab || button.dataset.group);
    });
    nav.addEventListener('keydown', event => {
      const tabs = [...nav.children].filter(b => b.getClientRects().length);
      const at = tabs.indexOf(event.target);
      if (at < 0) return;
      const positions = { Home: 0, End: tabs.length - 1, ArrowDown: at + 1, ArrowRight: at + 1, ArrowUp: at - 1, ArrowLeft: at - 1 };
      if (!Object.hasOwn(positions, event.key)) return;
      event.preventDefault();
      const next = tabs[(positions[event.key] + tabs.length) % tabs.length];
      next.focus();
      next.click();
    });
  }
}

function selectSettingsButton(button, selected) {
  if (!selected) button.classList.remove('settings-tab-moving');
  button.setAttribute('aria-selected', String(selected));
  button.tabIndex = selected ? 0 : -1;
}

// Move just the highlight; the tabs and their hit targets stay in place.
function moveSettingsHighlight(previous, next) {
  if (!previous || previous === next || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
  const a = previous.getBoundingClientRect(), b = next.getBoundingClientRect();
  if (!a.width || !b.width || !b.height) return;
  next.style.setProperty('--tab-from-x', (a.left - b.left) + 'px');
  next.style.setProperty('--tab-from-y', (a.top - b.top) + 'px');
  next.style.setProperty('--tab-from-scale', a.width / b.width);
  next.classList.add('settings-tab-moving');
}

// Store the leaf so saved preferences and shortcuts still open the exact setting.
function showSettingsTab(target) {
  const leaf = settingsSections.find(b => b.dataset.tab === target);
  let group = settingsGroups.find(b => b.dataset.group === (leaf?.dataset.owner || target));
  if (!group || group.hidden || !settingsAllowed(group) || (leaf && !settingsAllowed(leaf))) group = settingsGroups[0];
  const sections = settingsSections.filter(b => b.dataset.owner === group.dataset.group && settingsAllowed(b));
  const selected = sections.find(b => b === leaf) || sections.find(b => b.dataset.tab === lastGroupSection.get(group.dataset.group)) || sections[0] || group;
  const tab = selected.dataset.tab;
  const previousGroup = settingsGroups.find(b => b.getAttribute('aria-selected') === 'true');
  const previousSection = settingsSections.find(b => b.getAttribute('aria-selected') === 'true');
  lastGroupSection.set(group.dataset.group, tab);
  settingsGroups.forEach(b => selectSettingsButton(b, b === group));
  settingsSections.forEach(b => {
    b.hidden = !sections.includes(b);
    selectSettingsButton(b, b === selected);
  });
  $('settingsSubnav').hidden = sections.length < 2;
  moveSettingsHighlight(previousGroup, group);
  if (previousGroup === group && selected !== group) moveSettingsHighlight(previousSection, selected);
  $('settingsGroupName').textContent = group.textContent;
  $('settingsGroupPanel').setAttribute('aria-labelledby', group.id);
  for (const panel of $('settingsGroupPanel').querySelectorAll('.set-page')) panel.hidden = panel.dataset.page !== tab;
  if (tab === 'account') renderAccountPage();
  renderDownloadInboxSettings(tab);
  if (tab === 'contrib') loadContrib();
  if (tab === 'pointshop') loadPointShop();
  document.querySelector('.settings-body').scrollTop = 0;
  store.set('settingsTab', tab);
  if (tab === 'merge') loadMergePreview();
  if (tab === 'moves') loadMoves();
  if (tab === 'trash') loadTrash();
  if (tab === 'backup') loadBackupInfo();
  if (tab === 'migration-export') loadSourceExport();
  if (tab === 'https') loadHTTPS();
  if (tab === 'booth') { loadNetwork(); refreshStoreArchive(); }
  else leaveBoothNetwork();
  if (tab === 'extension') loadExtensionSettings();
  if (tab === 'bot') loadBotAdmin();
  if (tab === 'assistant') loadAssistantAdmin();
  if (tab === 'about') loadAbout();
  if (tab === 'storage') loadStorage();
  else stopStorage();
  if (tab === 'plan') { loadPlan(); showPlanView(store.get('planView', 'cloth')); if (store.get('planView', 'cloth') === 'sub') loadSubPlan(); }
}

function renderSettingsExtras() {
  if (!settingsData) return;
  $('themeSelect').value = prefs.theme;
  $('slideToggle').checked = prefs.slide;
  $('showDirToggle').checked = prefs.showDir;
  $('showFitToggle').checked = prefs.showFit;
  $('showTagsToggle').checked = prefs.showTags;
  $('moveCatToggle').checked = prefs.moveCategories;
  $('cleanTitleToggle').checked = prefs.cleanTitle;
  $('showSuggestToggle').checked = prefs.showSuggest;
  $('suggestLevelSelect').value = settingsData.suggestLevel || '';
  $('noSuggestDirsText').textContent = dirsText(settingsData.noSuggestDirs);
  const st = (lastState || {}).suggestStats;
  $('suggestStatsText').textContent = st && st.tested
    ? uiText`回测：把你已经分好的 ${st.tested.toLocaleString(uiLanguage)} 个素材当成没分过来猜，给出建议的有 ${Math.round(st.coverage * 100)}%，其中猜对 ${Math.round(st.precision * 100)}%（只在把握够大时才给建议；不设门槛时第一名猜对 ${Math.round(st.top1 * 100)}%）。分好的越多越准。`
    : uiText('已分好的素材还不够多，暂时没法回测。');
  $('autoSyncToggle').checked = settingsData.autoSync !== false;
  $('noteWriteToggle').checked = settingsData.noteWrite !== false;
  $('coverFillToggle').checked = settingsData.coverFill !== false;
  $('galleryToggle').checked = Boolean(settingsData.boothGallery);
  $('storeOffline').checked = settingsData.storeOffline !== false;
  if (document.activeElement !== $('storeCacheMiB')) $('storeCacheMiB').value = settingsData.storeCacheMiB || 1024;
  $('storeOfflineFill').disabled = !$('storeOffline').checked;
  $('recheckToggle').checked = settingsData.recheck !== false;
  document.querySelector('.booth-sub').classList.toggle('off', !settingsData.boothEnabled);
  const noBoothDirs = (settingsData.noBoothFolderPaths || []).map(pathLabel);
  $('noBoothDirs').textContent = [...noBoothDirs, ...(settingsData.noBoothUnmatched || [])].join('、') || uiText('未选择分类');
  renderLibraryStats();
}

function renderLibraryStats() {
  if (!settingsData) return;
  const s = lastState || {};
  $('scanInfo').textContent = s.ready
    ? uiText`共 ${(s.count || 0).toLocaleString(uiLanguage)} 项，${new Date(s.scanTime).toLocaleString(uiLanguage)} 扫描，用时 ${Math.max(1, Math.round(s.took || 0))} 秒。`
    : uiText('正在建立索引…');
  renderAboutInfo();
  if (!isAdminUser()) {
    $('aboutMember').innerHTML = uiMarkup`<h3>我能做什么</h3>
      <ul class="about-perms">
        <li class="yes"><span class="mark">✓</span><span>浏览、搜索、看详情和 BOOTH 介绍，收藏，按适配模型筛选</span></li>
        ${PERMS.map((p) => `<li class="${can(p.key) ? 'yes' : 'no'}"><span class="mark">${can(p.key) ? '✓' : '—'}</span><span>${esc(p.label)}<small> · ${esc(p.help)}</small></span></li>`).join('')}
      </ul>
      <p class="set-help">打 — 的需要的话请找管理员开通，开通后刷新页面生效。</p>
      <h3>小提示</h3>
      <p class="set-help">收藏（卡片右上角的星标、筛选里的「★ 收藏」）、我的模型（「适配模型」里点 ☆）和显示偏好（主题、卡片大小、精简标题等）都跟着你的账号走，换设备登录也一样。改密码、退出登录在「账号」页。</p>`;
  }
}
