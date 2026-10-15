'use strict';
// 设置分页与外观偏好。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 设置分页与外观 ---------- */

// 外观设置只存在这个浏览器里
const prefs = {
  theme: store.get('theme', ''),
  slide: store.get('slide', true),
  showDir: store.get('showDir', true),
  showFit: store.get('showFit', true),
  showTags: store.get('showTags', true),
  moveCategories: store.get('moveCategories', true),
  cleanTitle: store.get('cleanTitle', true),
  showSuggest: store.get('showSuggest', true),
};

function applyPrefs() {
  if (prefs.theme) document.documentElement.dataset.theme = prefs.theme;
  else delete document.documentElement.dataset.theme;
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
  document.querySelectorAll('.settings-nav [data-tab]').forEach((b) => b.setAttribute('aria-selected', String(b.dataset.tab === tab)));
  document.querySelectorAll('.set-page').forEach((p) => { p.hidden = p.dataset.page !== tab; });
  if (tab === 'account') renderAccountPage();
  document.querySelector('.settings-body').scrollTop = 0;
  store.set('settingsTab', tab);
  if (tab === 'merge') loadMergePreview();
  if (tab === 'moves') loadMoves();
  if (tab === 'trash') loadTrash();
  if (tab === 'backup') loadBackupInfo();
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
  const s = lastState || {};
  $('scanInfo').textContent = s.ready
    ? `共 ${(s.count || 0).toLocaleString()} 项，${new Date(s.scanTime).toLocaleString()} 扫描，用时 ${Math.max(1, Math.round(s.took || 0))} 秒。`
    : '正在建立索引…';
  const rows = [
    ['版本', settingsData.version || ''],
    ['授权目录', (settingsData.roots || []).join('\n') || '未授权'],
    ['应用数据目录', settingsData.dataDir || ''],
    ['素材', s.ready ? `${(s.count || 0).toLocaleString()} 项` : '扫描中'],
    ['模型名单', `${settingsData.avatarCount || 0} 个（取自「${settingsData.singleDir || '单模型适配 Single'}」）`],
  ];
  $('aboutInfo').innerHTML = rows.map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`).join('');
}
