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

function showSettingsTab(tab) {
  if (me.streamer && !['general', 'account', 'about'].includes(tab)) tab = 'general';
  document.querySelectorAll('.settings-nav [data-tab]').forEach((b) => b.setAttribute('aria-selected', String(b.dataset.tab === tab)));
  document.querySelectorAll('.set-page').forEach((p) => { p.hidden = p.dataset.page !== tab; });
  if (tab === 'account') renderAccountPage();
  if (tab === 'contrib') loadContrib();
  if (tab === 'pointshop') loadPointShop();
  document.querySelector('.settings-body').scrollTop = 0;
  store.set('settingsTab', tab);
  if (tab === 'merge') loadMergePreview();
  if (tab === 'moves') loadMoves();
  if (tab === 'trash') loadTrash();
  if (tab === 'backup') loadBackupInfo();
  if (tab === 'https') loadHTTPS();
  if (tab === 'booth') loadNetwork();
  if (tab === 'extension') loadExtensionSettings();
  if (tab === 'bot') loadBotAdmin();
  if (tab === 'assistant') loadAssistantAdmin();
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
  const st = (lastState || {}).suggestStats;
  $('suggestStatsText').textContent = st && st.tested
    ? `回测：把你已经分好的 ${st.tested.toLocaleString()} 个素材当成没分过来猜，给出建议的有 ${Math.round(st.coverage * 100)}%，其中猜对 ${Math.round(st.precision * 100)}%（只在把握够大时才给建议；不设门槛时第一名猜对 ${Math.round(st.top1 * 100)}%）。分好的越多越准。`
    : '已分好的素材还不够多，暂时没法回测。';
  $('autoSyncToggle').checked = settingsData.autoSync !== false;
  $('noteWriteToggle').checked = settingsData.noteWrite !== false;
  $('coverFillToggle').checked = settingsData.coverFill !== false;
  $('galleryToggle').checked = Boolean(settingsData.boothGallery);
  $('recheckToggle').checked = settingsData.recheck !== false;
  document.querySelector('.booth-sub').classList.toggle('off', !settingsData.boothEnabled);
  const skip = new Set((settingsData.noBoothDirs || []).map((n) => n.toLowerCase()));
  $('noBoothDirs').innerHTML = (settingsData.topDirs || []).map((n) => `<label><input type="checkbox" data-nobooth-dir="${esc(n)}"${skip.has(n.toLowerCase()) ? ' checked' : ''}>${esc(n)}</label>`).join('')
    || '<span class="set-help">扫描完成后显示各个分类。</span>';
  renderLibraryStats();
}

function renderLibraryStats() {
  if (!settingsData) return;
  const s = lastState || {};
  $('scanInfo').textContent = s.ready
    ? `共 ${(s.count || 0).toLocaleString()} 项，${new Date(s.scanTime).toLocaleString()} 扫描，用时 ${Math.max(1, Math.round(s.took || 0))} 秒。`
    : '正在建立索引…';
  // 管理员：版本、授权目录、数据目录等；成员：版本、素材数、自己的账号和能做什么
  const rows = isAdminUser() ? [
    ['版本', settingsData.version || ''],
    ['授权目录', (settingsData.roots || []).join('\n') || '未授权'],
    ['应用数据目录', settingsData.dataDir || ''],
    ['素材', s.ready ? `${(s.count || 0).toLocaleString()} 项` : '扫描中'],
    ['素材总大小', s.ready ? formatBytes(s.totalSize) || '0 B' : '扫描中'],
    ['模型名单', `${settingsData.avatarCount || 0} 个（取自「${settingsData.singleDir || '单模型适配 Single'}」）`],
  ] : [
    ['版本', settingsData.version || ''],
    ['素材', s.ready ? `${(s.count || 0).toLocaleString()} 项` : '扫描中'],
    ['素材总大小', s.ready ? formatBytes(s.totalSize) || '0 B' : '扫描中'],
    ['我的账号', `${me.name} · ${isGuestUser() ? '访客' : '成员'}`],
  ];
  $('aboutInfo').innerHTML = rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join('');
  if (!isAdminUser()) {
    $('aboutMember').innerHTML = `<h3>我能做什么</h3>
      <ul class="about-perms">
        <li class="yes"><span class="mark">✓</span><span>浏览、搜索、看详情和 BOOTH 介绍，收藏，按适配模型筛选</span></li>
        ${PERMS.map((p) => `<li class="${can(p.key) ? 'yes' : 'no'}"><span class="mark">${can(p.key) ? '✓' : '—'}</span><span>${esc(p.label)}<small> · ${esc(p.help)}</small></span></li>`).join('')}
      </ul>
      <p class="set-help">打 — 的需要的话请找管理员开通，开通后刷新页面生效。</p>
      <h3>小提示</h3>
      <p class="set-help">收藏（卡片右上角的星标、筛选里的「★ 收藏」）、我的模型（「适配模型」里点 ☆）和显示偏好（主题、卡片大小、精简标题等）都跟着你的账号走，换设备登录也一样。改密码、退出登录在「账号」页。</p>`;
  }
}
