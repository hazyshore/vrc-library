'use strict';

const guideSteps = { language: uiText('界面语言'), display: uiText('卡片显示'), library: uiText('素材库设置'), categories: uiText('分类方式'), basics: uiText('浏览与搭配'), desktop: uiText('桌面工具') };
const guideLanguageReturn = STORE_PREFIX + 'guideLanguageReturn';
const guideDisplayInputs = { cleanTitle: 'guideCleanTitle', showDir: 'guideShowDir' };
const guideLibraryInputs = { boothEnabled: 'guideBooth', allowDelete: 'guideDelete' };
const guideDesktopPath = '/api/start-guide';
let startGuide = null;
let guideDesktopStatus = null;
let guideSettingsReturn = null;

function guideTimeout(ms) {
  if (AbortSignal.timeout) return AbortSignal.timeout(ms);
  const controller = new AbortController();
  setTimeout(() => controller.abort(), ms);
  return controller.signal;
}

function readDesktopGuide() {
  if (!inDesktop) return Promise.resolve(false);
  if (!guideDesktopStatus) {
    guideDesktopStatus = deskFetch(guideDesktopPath, undefined, guideTimeout(2500))
      .then(data => data.pending === true)
      .catch(() => { guideDesktopStatus = null; return false; });
  }
  return guideDesktopStatus;
}

async function maybeOpenStartGuide() {
  let reopen = false;
  try {
    reopen = sessionStorage.getItem(guideLanguageReturn) === '1';
    sessionStorage.removeItem(guideLanguageReturn);
  } catch { /* 首次引导仍由账号状态控制 */ }
  if (isGuestUser() || (!me.guidePending && !inDesktop && !reopen)) return;
  const desktopPending = await readDesktopGuide();
  if (!me.guidePending && !desktopPending && !reopen) return;
  try {
    if (location.hash.includes('open=board') || Number(sessionStorage.getItem('vrc-tray-board')) > Date.now()) return;
  } catch { /* 无法访问会话存储时仍允许打开引导 */ }
  if ([...document.querySelectorAll('[role="dialog"]:not([hidden]), dialog[open]')].some(el => el.getClientRects().length)) return;
  openStartGuide(desktopPending, false, !reopen && uiLocale.configured);
}

function openStartGuide(desktopPending, onlyCategories = false, skipLanguage = false) {
  if (guideSettingsReturn) { resumeGuideFromSettings(); return; }
  const dialog = $('startGuide');
  if (dialog.open) return;
  const admin = isAdminUser();
  if (onlyCategories && !admin) return;
  const desktop = inDesktop;
  const categorySetup = admin && me.categorySetupPending;
  const steps = onlyCategories ? ['categories'] : [
    ...(skipLanguage ? [] : ['language']), 'display', ...(admin ? ['library'] : []), ...(categorySetup ? ['categories'] : []), 'basics', ...(desktop ? ['desktop'] : []),
  ];
  startGuide = { steps, index: 0, desktopPending, onlyCategories, categorySetup, display: {}, library: null, loading: false, busy: false, saved: new Set() };
  $('guideTitle').textContent = onlyCategories ? uiText('使用分类模板') : uiText('开始使用 VRC 素材库');
  for (const [key, id] of Object.entries(guideDisplayInputs)) {
    $(id).checked = startGuide.display[key] = Boolean(prefs[key]);
  }
  $('guideBoard').hidden = isGuestUser();
  const server = { docker: uiText('Docker 素材库'), fnos: uiText('飞牛素材库') }[me.deployment];
  const client = inDesktop ? uiText('Windows 桌面版') : window.webkit?.messageHandlers?.vrcLanguage ? uiText('Mac 桌面版') : '';
  $('guidePlatform').textContent = [client, server].filter(Boolean).join(' · ') || uiText('浏览器版');
  $('guideMountHint').textContent = me.deployment === 'docker' ? uiText('Docker 中要整理或删除素材，请确保素材挂载可写，容器用户对该目录有写入权限。') : '';
  $('guideMountHint').hidden = me.deployment !== 'docker';
  const hints = {
    docker: uiText('素材来自容器挂载的目录。添加文件后，可以在「设置 → 常规」立即重新扫描，或启用自动同步。'),
    fnos: uiText('素材来自飞牛为应用授权的目录。可以在「设置 → 常规」立即重新扫描。'),
  };
  $('guideLibraryHint').textContent = admin ? hints[me.deployment] || uiText('把新素材放进资源库目录后，可在「设置 → 常规」立即重新扫描。') : '';
  $('guideLibraryHint').hidden = !admin;
  $('guideLibraryOptions').disabled = true;
  $('guideLoad').hidden = true;
  $('guideError').hidden = true;
  $('guideSteps').innerHTML = steps.map((step, index) =>
    `<li><span aria-hidden="true">${index + 1}</span>${guideSteps[step]}</li>`).join('');
  renderGuidePreview();
  renderGuideStep();
  dialog.showModal();
  $('guideBody').querySelector('section:not([hidden]) h3').focus({ preventScroll: true });
}

function renderGuideButtons() {
  const { steps, index, busy, desktopPending, onlyCategories } = startGuide;
  const last = index === steps.length - 1;
  const creating = selectedGuideCategories(startGuide).length > 0;
  let label = uiText('下一步');
  if (last) {
    label = onlyCategories ? uiText('完成') : uiText('完成并进入素材库');
    if (creating) label = onlyCategories ? uiText('创建所选文件夹') : uiText('创建分类并进入素材库');
  }
  $('guideBack').hidden = index === 0;
  $('guideNext').textContent = busy ? uiText('正在保存…') : label;
  $('guideSkip').textContent = !onlyCategories && (me.guidePending || desktopPending) ? uiText('跳过引导') : uiText('关闭');
  for (const id of ['guideBack', 'guideNext', 'guideSkip']) $(id).disabled = busy;
  $('guideOpenMigration').disabled = busy;
  if (steps[index] === 'categories' && (startGuide.categoryLoading || categoryDraft(startGuide)?.mode === 'template' && !creating)) {
    $('guideNext').disabled = true;
  }
}

function renderGuideStep() {
  const { steps, index, busy } = startGuide;
  const step = steps[index];
  for (const panel of $('guideBody').children) panel.hidden = panel.dataset.guide !== step;
  [...$('guideSteps').children].forEach((item, i) => {
    if (i === index) item.setAttribute('aria-current', 'step');
    else item.removeAttribute('aria-current');
  });
  renderGuideButtons();
  $('guideLibraryOptions').disabled = busy || !startGuide.library;
  $('guideLanguages').inert = busy;
  $('guideCategoryContent').inert = busy;
  $('guideBody').scrollTop = 0;
  if ($('startGuide').open) $('guideBody').querySelector('section:not([hidden]) h3').focus({ preventScroll: true });
  const image = $('guideExampleImage');
  if (step === 'display' && !image.hasAttribute('src')) image.src = image.dataset.src;
  if (step === 'library' && !startGuide.library && !startGuide.loading) void loadGuideLibrary(startGuide);
  if (step === 'categories' && !startGuide.category && !startGuide.categoryLoading) {
    void loadGuideCategories(startGuide);
    renderGuideButtons();
  }
}

function renderGuidePreview() {
  $('guidePreviewTitle').textContent = shownTitle($('guideExample').dataset, $('guideCleanTitle').checked);
  $('guidePreviewDir').hidden = !$('guideShowDir').checked;
}

async function loadGuideLibrary(run) {
  run.loading = true;
  $('guideLoad').hidden = false;
  $('guideRetry').hidden = true;
  $('guideLoadStatus').textContent = uiText('正在读取素材库设置…');
  try {
    const data = await api('api/settings', { signal: guideTimeout(8000) });
    if (startGuide !== run) return;
    run.library = {};
    for (const [key, id] of Object.entries(guideLibraryInputs)) {
      $(id).checked = run.library[key] = Boolean(data[key]);
    }
    $('guideLibraryOptions').disabled = run.busy;
    $('guideLoad').hidden = true;
  } catch {
    if (startGuide !== run) return;
    $('guideLoadStatus').textContent = uiText('未能读取素材库设置。可以重试，或继续完成其他步骤。');
    $('guideRetry').hidden = false;
  } finally {
    run.loading = false;
  }
}

async function finishStartGuide(save) {
  const run = startGuide;
  if (!run || run.busy) return;
  const jsonPost = (body, timeout = 12000) => ({ method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: guideTimeout(timeout) });
  run.busy = true;
  $('guideError').hidden = true;
  renderGuideStep();
  let stage = uiText('素材库设置');
  try {
    const paths = save ? selectedGuideCategories(run) : [];
    const finishCategories = run.categorySetup && (!run.onlyCategories || save);
    if (paths.length || finishCategories) {
      stage = uiText('分类模板');
      const body = { root: run.category?.root, language: uiLanguage, paths, finish: finishCategories };
      const data = await api('api/category-template', jsonPost(body, 45000));
      if (finishCategories) run.categorySetup = me.categorySetupPending = false;
      if (data.created.length) {
        run.saved.add(uiText('分类模板'));
        await loadTree().catch(() => {});
        renderTree();
        toast(uiText`已创建 ${data.created.length} 个分类文件夹`);
      }
    }
    if (run.onlyCategories) {
      $('startGuide').close();
      return;
    }
    stage = uiText('素材库设置');
    if (save && run.library && isAdminUser()) {
      const patch = {};
      for (const [key, id] of Object.entries(guideLibraryInputs)) {
        if ($(id).checked !== run.library[key]) patch[key] = $(id).checked;
      }
      if (Object.keys(patch).length) {
        const saved = await api('api/settings', jsonPost(patch));
        run.saved.add(stage);
        settingsData = saved;
        for (const key of Object.keys(patch)) run.library[key] = saved[key];
        if (lastState) lastState.allowDelete = saved.allowDelete;
        $('boothToggle').checked = saved.boothEnabled;
        $('allowDeleteToggle').checked = saved.allowDelete;
        renderSettingsExtras();
        applyDeleteUI();
        void refreshState();
      }
    }
    stage = uiText('账号设置');
    const changed = {};
    if (save) {
      for (const [key, id] of Object.entries(guideDisplayInputs)) {
        if ($(id).checked !== run.display[key]) changed[key] = $(id).checked;
      }
    }
    if (me.guidePending || Object.keys(changed).length) {
      await flushAccountPrefs();
      const done = await api('api/me', jsonPost({ guideDone: true, prefs: changed }));
      if (Object.keys(changed).length) run.saved.add(stage);
      me.guidePending = Boolean(done.guidePending);
      for (const key of Object.keys(changed)) {
        prefs[key] = run.display[key] = done.prefs[key];
        store.set(key, prefs[key], true);
      }
      applyPrefs();
      renderSettingsExtras();
      if ('cleanTitle' in changed) void softReload();
    }
    stage = uiText('桌面版引导状态');
    if (run.desktopPending) {
      await deskFetch(guideDesktopPath, {}, guideTimeout(5000));
      run.desktopPending = false;
      guideDesktopStatus = Promise.resolve(false);
    }
    $('startGuide').close();
    if (save) {
      if (!$('settings').hidden) closeSettings();
      $('searchInput').focus({ preventScroll: true });
    }
  } catch (error) {
    if (stage === uiText('分类模板')) run.index = run.steps.indexOf('categories');
    const applied = run.saved.size ? uiText` ${[...run.saved].join(uiText('和'))}已保存并生效。` : '';
    $('guideError').textContent = uiText`${stage}保存失败，请重试。${applied} ${error.message}`;
    $('guideError').hidden = false;
  } finally {
    run.busy = false;
    if ($('startGuide').open) renderGuideStep();
  }
}

function resumeGuideFromSettings() {
  if (!guideSettingsReturn) return;
  const { wasOpen, tab } = guideSettingsReturn;
  guideSettingsReturn = null;
  $('settingsReturnGuide').hidden = true;
  if (wasOpen) showSettingsTab(tab);
  else closeSettings();
  $('startGuide').showModal();
  renderGuideStep();
  $('guideOpenMigration').focus({ preventScroll: true });
}

function bindStartGuide() {
  bindGuideCategories();
  // 首次引导和设置共用选项、设备偏好以及跟随系统逻辑。
  const select = $('languageSelect');
  const options = [...select.options];
  const currentName = options.find(option => option.value === uiLanguage)?.textContent || uiLanguage;
  $('guideLanguages').innerHTML = options.map(option =>
    `<label><input type="radio" name="guideLanguage" value="${esc(option.value)}"${option.selected ? ' checked' : ''}>
      <span lang="${esc(option.lang || uiLanguage)}">${esc(option.textContent)}</span>
      ${!option.value && option.selected ? `<small>${esc(currentName)}</small>` : ''}
    </label>`).join('');
  $('guideLanguages').addEventListener('change', event => {
    if (!startGuide || startGuide.busy) return;
    try { sessionStorage.setItem(guideLanguageReturn, '1'); } catch { /* 存储禁用时仍可尝试保存偏好 */ }
    select.value = event.target.value;
    select.dispatchEvent(new Event('change'));
    for (const input of $('guideLanguages').querySelectorAll('input')) input.checked = input.value === select.value;
  });
  $('guideExampleImage').addEventListener('load', event => { event.currentTarget.hidden = false; });
  $('startGuideBtn').addEventListener('click', async () => {
    const desktopPending = await readDesktopGuide();
    if (!$('settings').hidden) openStartGuide(desktopPending);
  });
  for (const icon of $('guideBody').querySelectorAll('[data-guide-icon]')) {
    icon.innerHTML = icon.dataset.guideIcon === 'favorite' ? STAR : ICON[icon.dataset.guideIcon];
  }
  for (const id of Object.values(guideDisplayInputs)) $(id).addEventListener('change', renderGuidePreview);
  $('guideRetry').addEventListener('click', () => loadGuideLibrary(startGuide));
  $('guideOpenMigration').addEventListener('click', async () => {
    if (!isAdminUser() || !startGuide || startGuide.busy) return;
    const origin = { wasOpen: !$('settings').hidden, tab: store.get('settingsTab', 'general') };
    guideSettingsReturn = origin;
    $('startGuide').close();
    $('settingsReturnGuide').hidden = false;
    if (await openSettings() && guideSettingsReturn === origin) {
      showSettingsTab('migration-preview');
      $('sourcePreviewFile').focus({ preventScroll: true });
    }
  });
  $('settingsReturnGuide').addEventListener('click', resumeGuideFromSettings);
  $('guideSkip').addEventListener('click', () => finishStartGuide(false));
  $('guideBack').addEventListener('click', () => { startGuide.index--; renderGuideStep(); });
  $('guideNext').addEventListener('click', () => {
    if (startGuide.index === startGuide.steps.length - 1) void finishStartGuide(true);
    else { startGuide.index++; renderGuideStep(); }
  });
  $('startGuide').addEventListener('cancel', event => { if (startGuide?.busy) event.preventDefault(); });
  $('startGuide').addEventListener('close', () => { if (!$('startGuide').open && !guideSettingsReturn) startGuide = null; });
}
