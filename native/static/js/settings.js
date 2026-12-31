'use strict';
// 设置窗口（适配识别、BOOTH 补充等）。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

/* ---------- 设置 ---------- */

let settingsData = null;
let insightsData = null;

async function openSettings(target) {
  $('settings').hidden = false;
  document.body.style.overflow = 'hidden';
  const guest = isGuestUser();
  try {
    [settingsData, insightsData] = await Promise.all([api('api/settings'), guest ? Promise.resolve(null) : api('api/insights')]);
  } catch (error) {
    toast(error.message);
    return;
  }
  $('boothToggle').checked = settingsData.boothEnabled;
  $('aliasText').value = settingsData.aliases || ''; // 成员拿不到别名表（适配识别页只给管理员）
  $('bodyGroupText').value = settingsData.bodyGroups || '';
  renderBodyTable(settingsData.bodyTable || []);
  $('singleDirName').textContent = settingsData.singleDir || '单模型适配 Single';
  $('boothStore').innerHTML = uiMarkup('补到的资料写进各素材自己的下载说明末尾（「BOOTH 资料」区块，原有内容不动；没有说明的素材新建 <code>包名-下载说明.txt</code> 或文件夹里的 <code>下载说明.txt</code>）。应用数据丢失或重装后，从说明里读回，不用重新访问 BOOTH。需要把授权目录设为「读写」。');
  $('mergeToggle').checked = Boolean(settingsData.mergeFolders);
  $('desktopRootsBlock').hidden = !(inDesktop && settingsData.desktopRootPicker);
  if (!$('desktopRootsBlock').hidden) renderDesktopRoots(settingsData.roots);
  renderSettingsExtras();
  if ($('settings').hidden) return;
  showSettingsTab(typeof target === 'string' ? target : store.get('settingsTab', 'general'));
  if (!guest) {
    renderInsights();
    renderProgress();
  }
  return true;
}

async function loadMergePreview() {
  const box = $('mergePreview');
  if (!isAdminUser() || box.closest('.set-page').hidden) return;
  let data;
  try {
    data = await api('api/preview');
  } catch (error) {
    box.textContent = error.message;
    return;
  }
  $('mergeToggle').checked = Boolean(data.enabled);
  const p = data.preview;
  if (!p) {
    box.innerHTML = uiMarkup('<p class="set-help">还没有对比数据，扫描完成后显示。</p>');
    return;
  }
  const stat = (n, label) => `<div class="merge-stat"><b>${n.toLocaleString(uiLanguage)}</b><span>${label}</span></div>`;
  const folder = (s) => {
    const parts = s.path.split('/');
    const name = parts.pop();
    return `<span class="path" title="${esc(s.path)}">${esc(parts.slice(-2).join(' / '))}${parts.length ? ' / ' : ''}<b>${esc(name)}</b></span>`;
  };
  const samples = p.samples.map((s) => `<li>${folder(s)}<span class="num">${s.kind === 'pack' ? uiText('图片包') : uiText('解压文件夹')} · ${s.merged ? uiText('合并 ') + s.merged + uiText(' 个') : uiText('新出现')}</span></li>`).join('');
  const kept = p.keptImages.map((s) => uiMarkup`<li>${folder({ path: s.path || uiText('（根目录）') })}<span class="num">${s.merged} 张</span></li>`).join('');
  const modes = data.folderModes.map((m) => uiMarkup`<li>${folder({ path: m.path.replace(/^\d+\//, '') })}<span class="num">${m.mode === 'item' ? uiText('整体一个素材') : uiText('当作分类')} · <button class="text-btn" type="button" data-folder-mode="" data-folder-path="${esc(m.path)}">取消</button></span></li>`).join('');
  box.innerHTML = uiMarkup`
    <div class="merge-stats">
      ${stat(p.extracted, uiText('个解压文件夹'))}
      ${stat(p.packs, uiText('个图片素材包'))}
      ${stat(p.mergedItems, uiText('个零散素材被合并'))}
      ${stat(p.imagesBefore - p.imagesAfter, uiText('个「仅图片」不再单独显示'))}
    </div>
    <p class="set-help">${data.enabled ? uiText('已启用') : uiText('未启用')}：素材总数 ${p.before.toLocaleString(uiLanguage)} → ${p.after.toLocaleString(uiLanguage)}；「仅图片」${p.imagesBefore.toLocaleString(uiLanguage)} → ${p.imagesAfter.toLocaleString(uiLanguage)}。${p.newItems ? uiText`另有 ${p.newItems} 个解压文件夹此前完全没显示，启用后会出现。` : ''}</p>
    ${samples ? uiMarkup`<h4>会合并的文件夹（按合并数量排序，最多 60 个）</h4><ul class="merge-list">${samples}</ul>` : ''}
    ${kept ? uiMarkup`<h4>启用后仍是「仅图片」最多的文件夹（检查有没有漏掉的贴图）</h4><ul class="merge-list">${kept}</ul>` : ''}
    ${modes ? uiMarkup`<h4>手动指定的文件夹</h4><ul class="merge-list">${modes}</ul>` : ''}`;
}

let archivePoll;
async function refreshStoreArchive(action = '') {
  clearTimeout(archivePoll);
  if (!isAdminUser() || $('settings').hidden) return;
  try {
    const info = action ? await sourcePost('api/product-archive', { action }) : await api('api/product-archive');
    $('storeOfflineFill').disabled = info.running || !$('storeOffline').checked;
    $('storeOfflineStop').hidden = !info.running;
    $('productCheckAll').disabled = info.running;
    $('productRetry').disabled = info.running;
    $('productRetry').textContent = info.retry ? uiText('重试失败项（') + info.retry + '）' : uiText('重试失败项');
    const stats = [info.active && uiText('正在处理 ') + info.active, info.checked && uiText('已检查 ') + info.checked, info.pending && uiText('等待 ') + info.pending,
      info.saved && uiText('已保存 ') + info.saved, info.retry && uiText('需重试 ') + info.retry, info.error].filter(Boolean);
    $('storeOfflineState').textContent = stats.join(' · ') || uiText('检查和补全按顺序进行。自动重试间隔 10 分钟，写入权限错误 30 分钟。');
    $('storeCacheState').textContent = uiText('临时商品图已用 ') + formatSize(info.bytes);
    if (action === 'clean') toast(uiText('临时商品图已清理，离线资料已保留'));
    if (!$('settings').hidden && !$('storeOfflinePanel').closest('.set-page').hidden) {
      archivePoll = setTimeout(() => refreshStoreArchive(), info.running ? 1500 : 10000);
    }
  } catch (error) {
    $('storeOfflineState').textContent = error.message;
  }
}

function closeSettings() {
  clearTimeout(archivePoll);
  stopStorage();
  leaveBoothNetwork();
  if (guideSettingsReturn) { resumeGuideFromSettings(); return; }
  renderDownloadInboxSettings('');
  $('settings').hidden = true;
  document.body.style.overflow = '';
}

function progressRow(label, done, total, extra) {
  const pct = total ? Math.min(100, Math.round((done / total) * 100)) : 0;
  return `<div class="progress"><span>${label}</span><span class="bar"><i style="width:${pct}%"></i></span><span class="num">${done.toLocaleString(uiLanguage)} / ${total.toLocaleString(uiLanguage)}${extra ? ' · ' + extra : ''}</span></div>`;
}

function renderProgress() {
  if ($('settings').hidden || !lastState || !lastState.analysis) return;
  const a = lastState.analysis;
  $('progressRows').innerHTML = progressRow(uiText('压缩包内文件'), a.listed, a.total, a.running ? uiText('读取中') : '');
  const b = a.booth;
  const rows = [];
  if (b) rows.push(progressRow(uiText('BOOTH 资料'), b.done, b.total, b.enabled ? (b.running ? uiText('获取中') : '') : uiText('未开启')));
  if (b && (b.noteWritten || b.notePending)) rows.push(progressRow(uiText('写进下载说明'), b.done - (b.notePending || 0), b.done, b.noteRetry ? uiText`${b.noteRetry} 项待重试` : ''));
  if (b && (b.coversAdded || b.coverPending)) rows.push(progressRow(uiText('补预览图'), b.coversAdded || 0, (b.coversAdded || 0) + (b.coverPending || 0), b.imagePaused ? uiText('已暂停') : b.coverRetry ? uiText`${b.coverRetry} 项待重试` : ''));
  $('boothProgress').innerHTML = rows.join('');
  if (b) {
    $('galleryStatus').textContent = b.gallery
      ? uiText`本次已下载 ${(b.galleryAdded || 0).toLocaleString(uiLanguage)} 张，还有 ${(b.galleryPending || 0).toLocaleString(uiLanguage)} 个素材待补。${b.galleryRetry ? uiText`其中 ${b.galleryRetry} 项待重试。` : ''}`
      : (b.galleryPending ? uiText`开启后约有 ${(b.galleryPending || 0).toLocaleString(uiLanguage)} 个素材可以补图。` : '');
  }
  const status = $('boothStatus');
  status.className = 'set-status';
  if (b && b.noteError) {
    status.className = 'set-status warn';
    status.textContent = b.noteError;
  } else if (b && b.error) {
    status.className = 'set-status warn';
    status.textContent = b.error;
  } else if (b && b.enabled) {
    status.textContent = b.done >= b.total ? uiText`已获取全部 ${b.total.toLocaleString(uiLanguage)} 个商品的资料。` : uiText`剩余约 ${(b.total - b.done).toLocaleString(uiLanguage)} 个商品，预计 ${Math.ceil(((b.total - b.done) * 3) / 60)} 分钟。关闭页面不影响后台获取。`;
  } else {
    status.textContent = '';
  }
}

function renderInsights() {
  if (!insightsData) return;
  const rows = insightsData.coverage || [];
  $('coverageTable').innerHTML = rows.length
    ? uiMarkup`<thead><tr><th>分类（不含单模型）</th><th class="num">已识别</th><th class="num">素材</th><th class="num">比例</th></tr></thead><tbody>${rows.map((r) =>
      `<tr><td><button type="button" data-cover-dir="${esc(r.path)}">${esc(r.dir)}</button></td><td class="num">${r.matched.toLocaleString(uiLanguage)}</td><td class="num">${r.total.toLocaleString(uiLanguage)}</td><td class="num">${r.total ? Math.round((r.matched / r.total) * 100) : 0}%</td></tr>`).join('')}</tbody>`
    : '';
  const options = [uiMarkup('<option value="">归入模型…</option>')].concat((insightsData.avatars || []).map((a) => `<option value="${esc(a)}">${esc(a)}</option>`)).join('');
  const list = insightsData.candidates || [];
  $('candidateList').innerHTML = list.length
    ? list.slice(0, 120).map((c) => uiMarkup`<li data-token="${esc(c.token)}">
        <span class="cand-token">${esc(c.token)}<small>${c.booth && c.count < 2 ? uiText('BOOTH 选项') : c.count + uiText(' 处')}</small><span class="cand-example" title="${esc(c.example)}">${esc(c.example)}</span></span>
        <select aria-label="把 ${esc(c.token)} 归入模型">${options}</select>
        <button class="text-btn" type="button" data-ignore>忽略</button>
      </li>`).join('')
    : `<li class="empty-row">${lastState && lastState.analysis && lastState.analysis.running ? uiText('压缩包还在读取中，读完后这里会列出候选名。') : uiText('没有需要处理的候选名。')}</li>`;
}

async function resolveCandidate(token, avatar) {
  try {
    await api('api/candidate', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ token, avatar }) });
    toast(avatar ? uiText`已把「${token}」归入 ${avatar}` : uiText`已忽略「${token}」`);
    [settingsData, insightsData] = await Promise.all([api('api/settings'), api('api/insights')]);
    $('aliasText').value = settingsData.aliases;
    renderInsights();
    loadAvatars();
  } catch (error) {
    toast(error.message);
  }
}

async function saveSettings(patch, message) {
  try {
    settingsData = await api('api/settings', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch) });
    renderSettingsExtras();
    if (message) toast(message);
    if ('aliases' in patch) {
      $('aliasText').value = settingsData.aliases;
      insightsData = await api('api/insights');
      renderInsights();
      loadAvatars();
      reload();
    }
    refreshState();
  } catch (error) {
    toast(error.message);
  }
}

function bindFit() {
  $('avatarBtn').addEventListener('click', () => ($('avatarPop').hidden ? openAvatarPop() : closeAvatarPop()));
  $('avatarSearch').addEventListener('input', renderAvatarList);
  $('avatarSearch').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') {
      const first = $('avatarList').querySelector('[data-avatar]');
      if (first) setAvatar(first.dataset.avatar);
    }
  });
  $('avatarList').addEventListener('click', (event) => {
    const star = event.target.closest('[data-star]');
    if (star) { event.stopPropagation(); toggleMine(star.dataset.star); return; }
    const button = event.target.closest('[data-avatar]');
    if (button) setAvatar(button.dataset.avatar);
  });
  document.addEventListener('click', (event) => {
    if (!$('avatarPop').hidden && !event.target.closest('.avatar-picker')) closeAvatarPop();
  });
  $('avatarChip').addEventListener('click', () => setAvatar(''));
  $('fitChips').addEventListener('click', (event) => {
    const chip = event.target.closest('[data-fit]');
    if (chip) { closeDetail(); setAvatar(chip.dataset.fit); }
  });

  $('settingsBtn').addEventListener('click', openSettings);
  $('settings').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-settings]')) closeSettings();
    const cover = event.target.closest('[data-cover-dir]');
    if (cover) { closeSettings(); go(cover.dataset.coverDir); }
    const ignore = event.target.closest('[data-ignore]');
    if (ignore) resolveCandidate(ignore.closest('li').dataset.token, '');
  });
  $('candidateList').addEventListener('change', (event) => {
    if (event.target.tagName === 'SELECT' && event.target.value) resolveCandidate(event.target.closest('li').dataset.token, event.target.value);
  });
  $('boothToggle').addEventListener('change', (event) => {
    saveSettings({ boothEnabled: event.target.checked }, event.target.checked ? uiText('已开启商品资料自动补充') : uiText('已关闭商品资料自动补充'));
  });
  $('aliasSave').addEventListener('click', () => saveSettings({ aliases: $('aliasText').value }, uiText('别名已保存，已重新匹配')));
  $('aliasReset').addEventListener('click', () => saveSettings({ aliases: '' }, uiText('已恢复内置别名')));
  $('bodyGroupSave').addEventListener('click', () => saveSettings({ bodyGroups: $('bodyGroupText').value }, uiText('共通素体表已保存')));
  $('bodyTable').addEventListener('change', (event) => {
    const box = event.target.closest('[data-body-group]');
    if (box) saveSettings({ bodyGroupOn: { id: box.dataset.bodyGroup, on: box.checked } }, box.checked ? uiText('已开启这组共通素体') : uiText('已关闭这组共通素体'));
  });
  $('mergeToggle').addEventListener('change', async (event) => {
    await saveSettings({ mergeFolders: event.target.checked }, event.target.checked ? uiText('商品文件夹将按单张卡片显示，正在重新扫描') : uiText('已关闭这项识别规则，正在重新扫描'));
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 400);
  });
  // 详情和设置里的「整体 / 拆开 / 恢复自动」按钮
  document.addEventListener('click', (event) => {
    const button = event.target.closest('[data-folder-mode]');
    if (button) setFolderMode(button.dataset.folderPath, button.dataset.folderMode, button.dataset.folderNotes);
  });
}

// 内置的共通素体表（native/bodygroups_builtin.go）：来源写清楚，素材库里有几个模型也写上
// 倍率表：行是衣服原本的模型，列是穿到的模型。放大、缩小、不用改用颜色分开，一眼能看出方向
function bodyScaleHTML(table) {
  if (!table) return '';
  const cell = (scale) => {
    if (!scale) return uiMarkup('<td class="same" aria-label="同一个模型">—</td>');
    const value = Number(scale.slice(1));
    return value === 1 ? uiMarkup('<td class="keep">不用改</td>') : `<td class="${value > 1 ? 'up' : 'down'}">${esc(scale)}</td>`;
  };
  return uiMarkup`<div class="body-scale"><table>
    <thead><tr><th scope="col"><span>衣服原本给</span><span>穿到 →</span></th>${table.names.map((n) => `<th scope="col">${esc(n)}</th>`).join('')}</tr></thead>
    <tbody>${table.cells.map((row, i) => `<tr><th scope="row">${esc(table.names[i])}</th>${row.map(cell).join('')}</tr>`).join('')}</tbody>
  </table><small>把左边模型的衣服穿到上面的模型时，整件衣服缩放到这个倍率。<i class="up">放大</i><i class="down">缩小</i></small></div>`;
}

function renderBodyTable(rows) {
  $('bodyTable').innerHTML = rows.map((g) => {
    const names = g.members.split('|').map((m) => m.split('/')[0].split('=')[0].trim());
    return uiMarkup`<div class="body-item"><label class="body-row">
      <input type="checkbox" data-body-group="${esc(g.id)}"${g.on ? ' checked' : ''} aria-label="启用 ${esc(g.name)}">
      <span class="body-main"><b>${esc(g.name)}</b><span class="body-source ${esc(g.source)}">${g.source === 'author' ? uiText('作者写明') : uiText('第三方整理')}</span>
        <small class="body-have">${g.have.length >= 2 ? uiText`素材库里有 ${g.have.length} 个：${esc(g.have.join('、'))}` : g.have.length ? uiText`素材库里只有 ${esc(g.have[0])}` : uiText('素材库里没有')}</small>
        ${g.scales ? '' : `<small title="${esc(names.join('、'))}">${esc(names.join('、'))}</small>`}
        ${g.note ? `<small class="body-note">${esc(g.note)}</small>` : ''}</span>
    </label>${bodyScaleHTML(g.scales)}</div>`;
  }).join('');
}
