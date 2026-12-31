'use strict';
// 备份与恢复。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 备份 ---------- */

let backupInfo = null;

async function loadBackupInfo() {
  void loadMigrationStatus();
  try { backupInfo = await api('api/backup?info=1'); } catch { return; }
  $('autoBackupToggle').checked = backupInfo.auto;
  $('backupWhere').textContent = uiText`写进 ${backupInfo.dir}（隐藏文件夹，扫描时不显示）。保留最新一份，另有 4 份按周轮换。需要授权目录为「读写」。`;
  $('backupStatus').textContent = backupInfo.error || (backupInfo.last ? uiText`上次备份：${new Date(backupInfo.last).toLocaleString(uiLanguage)}` : uiText('还没有备份过。'));
  const lib = backupInfo.library;
  $('libraryBackupBlock').hidden = !lib;
  if (lib) $('libraryBackupInfo').textContent = uiText`${new Date(lib.created).toLocaleString(uiLanguage)} 备份，记录了 ${lib.items.toLocaleString(uiLanguage)} 个素材（应用版本 ${lib.version}）。恢复会把设置换成备份里的，入库时间和 BOOTH 资料只补回、不覆盖较新的。`;
}

async function restoreFrom(body, query) {
  if (!confirm(uiText('恢复会把当前设置换成备份里的，入库时间和 BOOTH 资料只补回、不覆盖较新的。素材文件不受影响。继续吗？'))) return;
  try {
    const data = await api('api/backup' + query, { method: 'POST', body });
    const r = data.result;
    toast(uiText`已恢复 ${new Date(data.created).toLocaleDateString(uiLanguage)} 的备份：入库时间 ${r.added} 个、BOOTH 资料 ${r.booth} 个${r.moves ? uiText`、移动记录 ${r.moves} 批` : ''}`);
    $('restoreNotice').hidden = true;
    settingsData = await api('api/settings');
    applyPrefs();
    await loadAvatars();
    softReload();
    if (!$('settings').hidden) { renderSettingsExtras(); loadBackupInfo(); }
  } catch (error) { toast(error.message); }
}

// 新装或应用数据丢失、但资源库里有之前的备份：提示一键恢复
async function checkRestoreOffer() {
  try { backupInfo = await api('api/backup?info=1'); } catch { return; }
  const lib = backupInfo.library;
  const box = $('restoreNotice');
  box.hidden = !(backupInfo.fresh && lib);
  if (box.hidden) return;
  box.innerHTML = uiMarkup`<span>资源库里有之前的应用数据备份（${esc(new Date(lib.created).toLocaleString(uiLanguage))}，${lib.items.toLocaleString(uiLanguage)} 个素材的入库时间、设置和 BOOTH 资料）。看起来应用是新装的，要恢复吗？</span><button class="btn primary" type="button" id="restoreOffer">恢复</button><button class="text-btn" type="button" id="restoreDismiss">不用了</button>`;
  $('restoreOffer').addEventListener('click', () => restoreFrom(null, '?source=library'));
  $('restoreDismiss').addEventListener('click', () => { box.hidden = true; });
}

function bindSettingsPages() {
  $('productCheckAll').onclick = () => {
    if (confirm(uiText('按顺序检查五家商店所有已绑定商品的公开资料？可能需要较长时间并消耗网络流量。不会下载已购安装包。'))) refreshStoreArchive('check');
  };
  $('productRetry').onclick = () => refreshStoreArchive('retry');
  $('storeOffline').onchange = async () => {
    const on = $('storeOffline').checked;
    await saveSettings({ storeOffline: on }, on ? uiText('已开启离线保存') : uiText('已停止自动保存，已有资料会保留'));
    $('storeOffline').checked = settingsData.storeOffline !== false;
    refreshStoreArchive();
  };
  $('storeOfflineFill').onclick = () => {
    if (confirm(uiText('为已绑定的其他商店商品补齐离线说明和缺失图片？会使用网络流量和素材目录空间，已有图片会复用。'))) refreshStoreArchive('fill');
  };
  $('storeOfflineStop').onclick = () => refreshStoreArchive('stop');
  $('storeCacheClean').onclick = () => {
    if (confirm(uiText('清空临时商品图？素材旁的 Markdown 和图片会保留。未离线保存的图片需要联网重新加载。'))) refreshStoreArchive('clean');
  };
  $('storeCacheSave').onclick = async () => {
    const input = $('storeCacheMiB');
    if (!input.value || !input.reportValidity()) { toast(uiText('请填写 64 至 65536 之间的整数')); return; }
    await saveSettings({ storeCacheMiB: input.valueAsNumber }, uiText('已保存图片缓存上限'));
    setTimeout(() => refreshStoreArchive(), 4000);
  };
  bindMigrationBackup();
  bindSourceMigrationPreview();
  $('appUpdateCheck').hidden = isGuestUser();
  $('appUpdateCheck').addEventListener('click', () => checkAppUpdate(true));
  $('aboutReleases').addEventListener('toggle', loadAboutReleases);
  $('aboutExportSupport').addEventListener('click', exportSupportLog);
  $('aboutCopySupport').addEventListener('click', copyAboutSupport);
  bindAboutFeedback();
  $('autoBackupToggle').addEventListener('change', (e) => saveSettings({ autoBackup: e.target.checked }, e.target.checked ? uiText('已开启每天自动备份') : uiText('已关闭自动备份')));
  $('backupNow').addEventListener('click', async () => {
    try { await api('api/backup?now=1', { method: 'POST' }); toast(uiText('已备份到资源库')); loadBackupInfo(); } catch (error) { toast(error.message); }
  });
  $('backupImport').addEventListener('change', async (event) => {
    const file = event.target.files[0];
    event.target.value = '';
    if (file) await restoreFrom(file, '');
  });
  $('restoreLibrary').addEventListener('click', () => restoreFrom(null, '?source=library'));
  bindSettingsNavigation();
  $('themeSelect').addEventListener('change', (e) => setPref('theme', e.target.value));
  $('slideToggle').addEventListener('change', (e) => setPref('slide', e.target.checked));
  $('showDirToggle').addEventListener('change', (e) => setPref('showDir', e.target.checked));
  $('showFitToggle').addEventListener('change', (e) => setPref('showFit', e.target.checked));
  $('showTagsToggle').addEventListener('change', (e) => setPref('showTags', e.target.checked));
  $('moveCatToggle').addEventListener('change', (e) => setPref('moveCategories', e.target.checked));
  $('showSuggestToggle').addEventListener('change', (e) => setPref('showSuggest', e.target.checked));
  $('noSuggestDirsPick').addEventListener('click', async () => {
    try {
      const tree = await api('api/tree?destinations=1');
      const dirs = await pickDirs({ tree, showCounts: false, title: uiText('不参与整理建议的分类'),
        help: uiText('勾选的分类及其子分类会从整理建议和 AI 分类中排除。'), selected: settingsData.noSuggestDirs });
      if (dirs) await saveSettings({ noSuggestDirs: dirs }, uiText('已保存不参与整理建议的分类'));
    } catch (error) { toast(error.message); }
  });
  $('suggestLevelSelect').addEventListener('change', async (e) => {
    const label = e.target.selectedOptions[0].textContent;
    await saveSettings({ suggestLevel: e.target.value }, uiText`推荐力度改为「${label}」，正在重新计算建议，稍后刷新列表`);
    // 重新计算要几秒到几十秒：之后刷新一次列表和回测结果
    setTimeout(async () => { await refreshState(); renderSettingsExtras(); reload(); }, 15000);
  });
  $('cleanTitleToggle').addEventListener('change', (e) => { setPref('cleanTitle', e.target.checked); softReload(); });
  $('autoSyncToggle').addEventListener('change', (e) => saveSettings({ autoSync: e.target.checked }, e.target.checked ? uiText('已开启自动同步') : uiText('已关闭自动同步，改动后请手动重新扫描')));
  $('noteWriteToggle').addEventListener('change', (e) => saveSettings({ noteWrite: e.target.checked }, e.target.checked ? uiText('已开启写回下载说明') : uiText('已关闭写回下载说明，BOOTH 资料只存在应用里')));
  $('coverFillToggle').addEventListener('change', (e) => saveSettings({ coverFill: e.target.checked }, e.target.checked ? uiText('已开启补预览图') : uiText('已关闭补预览图')));
  $('noBoothPick').addEventListener('click', async () => {
    try {
      const [tree, configured] = await Promise.all([api('api/tree?destinations=1'), api('api/settings')]);
      const dirs = await pickDirs({ tree, showCounts: false, title: uiText('不需要 Booth 号的分类'),
        help: uiText('勾选的分类及其子分类会跳过 BOOTH 号检查。'), selected: configured.noBoothFolderPaths });
      if (dirs) await saveSettings({ noBoothFolderPaths: dirs }, uiText('已保存跳过 BOOTH 号检查的分类'));
    } catch (error) { toast(error.message); }
  });
  $('recheckToggle').addEventListener('change', (e) => saveSettings({ recheck: e.target.checked }, e.target.checked ? uiText('已开启定期检查商品更新与下架') : uiText('已关闭定期检查')));
  $('galleryToggle').addEventListener('change', (e) => saveSettings({ boothGallery: e.target.checked }, e.target.checked ? uiText('已开启下载全部商品图，后台开始下载') : uiText('已关闭下载全部商品图')));
  $('rescanNow').addEventListener('click', async () => {
    try {
      await api('api/rescan', { method: 'POST' });
      toast(uiText('开始重新扫描资源库'));
      lastState = { ...(lastState || {}), scanning: true };
      setTimeout(refreshState, 400);
    } catch (error) { toast(error.message); }
  });
}
