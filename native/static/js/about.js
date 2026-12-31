'use strict';

const about = { desktopVersion: undefined, support: null, pending: null, releaseLoaded: false };
const appUpdate = { checking: null, pending: [], timer: null };
const updateChannelLabels = { desktop: uiText('Windows 桌面版'), fnos: uiText('飞牛服务端'), docker: uiText('Docker 服务端'), windowsServer: uiText('Windows 服务端') };
const feedbackIssueURL = 'https://github.com/hazyshore/vrc-library/issues/new';
const feedbackTypes = {
  bug: { tag: 'Bug', heading: uiText('问题描述'), help: uiText('从哪个页面开始，点了什么？你预期会发生什么，实际又看到了什么？') },
  idea: { tag: uiText('建议'), heading: uiText('改进建议'), help: uiText('你希望哪里改一下？这样改能帮你解决什么问题？') },
};

function aboutDate(value) {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString(uiLanguage);
}

function aboutDuration(seconds) {
  if (!Number.isFinite(seconds)) return '—';
  return uiText`${Math.round(seconds * 10) / 10} 秒`;
}

function renderAboutInfo() {
  if (!settingsData) return;
  const s = lastState || {};
  const versions = [[uiText('服务端版本'), settingsData.version || '—']];
  if (inDesktop) versions.push([uiText('桌面客户端版本'), about.desktopVersion ?? uiText('正在读取…')]);
  if (isAdminUser() && about.support) versions.push([uiText('服务端环境'), about.support.environment]);
  $('aboutVersions').innerHTML = versions.map(([label, value]) => `<dt>${esc(label)}</dt><dd>${esc(value)}</dd>`).join('');

  const rows = [
    [uiText('素材'), s.ready ? uiText`${(s.count || 0).toLocaleString(uiLanguage)} 项` : uiText('扫描中')],
    [uiText('素材总大小'), s.ready ? formatBytes(s.totalSize) || '0 B' : uiText('扫描中')],
    [uiText('最近扫描'), aboutDate(s.lastScan?.at || s.scanTime)],
  ];
  const seconds = s.lastScan?.took ?? s.took;
  if (Number.isFinite(seconds)) rows.push([uiText('扫描耗时'), aboutDuration(seconds)]);
  if (s.lastScan) rows.push([uiText('本次新增'), uiText`${s.lastScan.added.toLocaleString(uiLanguage)} 项`]);
  if (isAdminUser()) {
    const support = about.support;
    const backup = support ? (support.backupAt ? aboutDate(support.backupAt) : support.backupStatus) : '—';
    rows.push(
      [uiText('最近应用数据备份'), backup],
      [uiText('模型名单'), uiText`${settingsData.avatarCount || 0} 个（取自「${settingsData.singleDir || '单模型适配 Single'}」）`],
      [uiText('授权目录'), (settingsData.roots || []).join('\n') || uiText('未授权')],
      [uiText('应用数据目录'), settingsData.dataDir || '—'],
    );
  } else rows.push([uiText('我的账号'), `${me.name} · ${isGuestUser() ? uiText('访客') : uiText('成员')}`]);
  $('aboutInfo').innerHTML = rows.map(([label, value]) => `<dt>${esc(label)}</dt><dd>${esc(value)}</dd>`).join('');
}

function loadAboutSupport() {
  if (!isAdminUser() || about.pending) return;
  const button = $('aboutCopySupport');
  const status = $('aboutSupportStatus');
  status.textContent = uiText('正在读取诊断信息…');
  button.disabled = true;
  about.pending = api('api/about/support').then(data => {
    about.support = data;
    status.textContent = '';
    button.disabled = false;
  }, () => {
    about.support = null;
    status.textContent = uiText('暂时无法读取诊断信息。重新打开「关于」可重试。');
  }).finally(() => {
    about.pending = null;
    renderAboutInfo();
  });
}

function loadAbout() {
  renderAboutInfo();
  loadAboutSupport();
  if (inDesktop) void loadAboutDesktopVersion();
}

function loadAboutDesktopVersion() {
  if (about.desktopVersion && about.desktopVersion !== uiText('无法读取')) return Promise.resolve(about.desktopVersion);
  if (!about.desktopRequest) {
    about.desktopRequest = deskFetch('/api/mod/state').then(data => {
      about.desktopVersion = typeof data.version === 'string' && /^(?:\d+\.\d+\.\d+|dev)$/.test(data.version)
        ? data.version : uiText('无法读取');
      return about.desktopVersion;
    }, () => (about.desktopVersion = uiText('无法读取'))).finally(() => {
      about.desktopRequest = null;
      renderAboutInfo();
    });
  }
  return about.desktopRequest;
}

function feedbackEnvironment() {
  const platform = navigator.userAgentData?.platform || navigator.platform || '';
  const userAgent = navigator.userAgent || '';
  let system = '';
  if (/Android/i.test(userAgent)) system = 'Android';
  else if (/iPhone|iPad|iPod/i.test(userAgent) || /Mac/i.test(platform) && navigator.maxTouchPoints > 1) system = 'iOS';
  else if (/Win/i.test(platform)) system = 'Windows';
  else if (/Mac/i.test(platform)) system = 'macOS';
  else if (/Linux/i.test(platform)) system = 'Linux';
  const version = settingsData?.version || lastState?.version;
  const info = [inDesktop ? uiText('Windows 桌面版') : system, version ? uiText`服务端 ${version}` : ''];
  if (inDesktop && /^(?:\d+\.\d+\.\d+|dev)$/.test(about.desktopVersion ?? '')) info.push(uiText`客户端 ${about.desktopVersion}`);
  if (isAdminUser() && about.support?.environment) info.push(uiText`服务端环境 ${about.support.environment}`);
  return info.filter(Boolean);
}

function feedbackDraft() {
  const field = $('feedbackDescription');
  const description = field.value.trim();
  field.setCustomValidity(description ? '' : uiText('请简单说说遇到的问题或改进想法。'));
  if (!field.reportValidity()) return null;
  const type = feedbackTypes[$('feedbackType').value];
  const firstLine = Array.from(description.split('\n')[0].trim());
  const title = `[${type.tag}] ${firstLine.slice(0, 60).join('')}${firstLine.length > 60 ? '…' : ''}`;
  const environment = feedbackEnvironment();
  const body = [`### ${type.heading}`, '', description];
  if (environment.length) body.push('', uiText('### 运行信息'), '', ...environment.map(value => '- ' + value));
  return { title, body: body.join('\n') };
}

function bindAboutFeedback() {
  const dialog = $('feedbackDialog'), field = $('feedbackDescription'), type = $('feedbackType');
  const status = $('feedbackStatus'), copyField = $('feedbackCopyText');
  const submit = $('feedbackSubmit'), link = $('feedbackGitHub');
  const showEnvironment = () => {
    $('feedbackEnvironment').textContent = feedbackEnvironment().join(' · ');
  };
  const resetActions = () => {
    field.setCustomValidity('');
    status.textContent = '';
    copyField.hidden = true;
    submit.hidden = false;
    link.hidden = true;
    link.removeAttribute('href');
  };
  const showType = () => { field.placeholder = feedbackTypes[type.value].help; };
  $('aboutFeedback').addEventListener('click', () => {
    resetActions();
    showType();
    showEnvironment();
    dialog.showModal();
    void Promise.all([about.pending, about.desktopRequest]).then(() => { if (dialog.open) showEnvironment(); });
  });
  $('feedbackClose').addEventListener('click', () => dialog.close());
  field.addEventListener('input', resetActions);
  type.addEventListener('change', () => { showType(); resetActions(); });
  $('feedbackCopy').addEventListener('click', async () => {
    const draft = feedbackDraft();
    if (!draft) return;
    const copied = await copyText(draft.body, uiText('反馈内容'), dialog);
    if (!dialog.open) return;
    if (copied) {
      status.textContent = submit.hidden ? uiText('已复制完整反馈，打开 GitHub 后粘贴到正文。') : uiText('已复制反馈内容。');
      return;
    }
    copyField.value = draft.body;
    copyField.hidden = false;
    status.textContent = uiText('已选中反馈内容，请手动复制。');
    copyField.focus();
    copyField.select();
  });
  $('feedbackForm').addEventListener('submit', event => {
    event.preventDefault();
    const draft = feedbackDraft();
    if (!draft) return;
    const url = new URL(feedbackIssueURL);
    url.searchParams.set('title', draft.title);
    url.searchParams.set('body', draft.body);
    // Long, encoded reports may exceed GitHub's URL limit, especially through login redirects.
    if (url.href.length > 4000) {
      url.searchParams.delete('body');
      link.href = url.href;
      link.hidden = false;
      submit.hidden = true;
      status.textContent = uiText('正文较长。请先复制反馈，再打开 GitHub 粘贴到正文。');
      $('feedbackCopy').focus();
      return;
    }
    link.href = url.href;
    link.click();
  });
}

const stableAppVersion = /^(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})\.(0|[1-9]\d{0,5})$/;

function isNewerAppVersion(latest, installed) {
  if (!stableAppVersion.test(latest) || !stableAppVersion.test(installed)) return false;
  const newer = latest.split('.').map(Number), older = installed.split('.').map(Number);
  const different = newer.findIndex((part, index) => part !== older[index]);
  return different >= 0 && newer[different] > older[different];
}

function showAppUpdates(automatic) {
  clearTimeout(appUpdate.timer);
  const dialog = $('appUpdateDialog');
  if (dialog.open || !appUpdate.pending.length) return;
  const seen = store.get('seenAppUpdates', {}) || {};
  const releases = automatic ? appUpdate.pending.filter(({ id, version }) => seen[id] !== version) : appUpdate.pending;
  if (!releases.length || automatic && document.hidden) return;
  if (automatic && [...document.querySelectorAll('[role="dialog"]:not([hidden]), dialog[open]')].some(el => el.getClientRects().length)) {
    appUpdate.timer = setTimeout(() => showAppUpdates(true), 8000);
    return;
  }
  $('appUpdateReleases').replaceChildren(...releases.map(release => {
    const row = document.createElement('div');
    row.className = 'app-update-release';
    const details = document.createElement('div');
    const name = document.createElement('strong');
    name.textContent = updateChannelLabels[release.id];
    const versions = document.createElement('p');
    versions.className = 'set-help';
    versions.textContent = `${release.installed} → ${release.version}`;
    details.append(name, versions);
    row.append(details);
    if (release.id === 'docker' && release.canInstall) {
      const button = document.createElement('button');
      button.id = 'appUpdateDockerInstall';
      button.type = 'button';
      button.className = 'btn primary';
      button.textContent = uiText('更新并重启');
      button.disabled = Boolean(appUpdate.installing);
      button.addEventListener('click', () => installDockerUpdate(release.version));
      row.append(button);
    } else if (release.url?.startsWith('https://')) {
      const link = document.createElement('a');
      link.className = 'btn primary';
      link.textContent = uiText('获取新版');
      link.setAttribute('aria-label', uiText`获取 ${updateChannelLabels[release.id]} ${release.version}`);
      link.href = release.url;
      link.target = '_blank';
      link.rel = 'noopener noreferrer';
      row.append(link);
    }
    const changes = (release.changes || []).map(change => change.trim()).filter(Boolean);
    if (changes.length) {
      const list = document.createElement('ul');
      list.className = 'app-update-changes';
      list.setAttribute('aria-label', uiText('更新内容'));
      for (const change of changes) {
        const item = document.createElement('li');
        item.textContent = change;
        list.append(item);
      }
      row.append(list);
    } else {
      const note = document.createElement('p');
      note.className = 'set-help app-update-changes';
      note.textContent = uiText('版本源暂未提供更新内容。');
      row.append(note);
    }
    return row;
  }));
  dialog.showModal();
  store.set('seenAppUpdates', { ...seen, ...Object.fromEntries(releases.map(({ id, version }) => [id, version])) }, true);
}

async function loadAppUpdate() {
  const { configured, channel, current, feed, dockerInstall } = await api('api/about/update');
  if (!configured) return { message: uiText('此安装尚未配置版本来源。'), releases: [] };
  const desktop = inDesktop && feed.desktop ? await loadAboutDesktopVersion() : '';
  const installed = [
    { id: channel === 'desktop' && inDesktop ? 'windowsServer' : channel, current, release: feed[channel] },
    { id: 'desktop', current: desktop, release: feed.desktop },
  ].filter(item => item.release && stableAppVersion.test(item.current) && !(item.id === 'windowsServer' && current === desktop));
  if (!installed.length) return { message: uiText('版本源没有可与此安装比较的版本。'), releases: [] };
  const releases = installed.filter(item => isNewerAppVersion(item.release.version, item.current))
    .map(({ id, current, release }) => ({ id, installed: current, canInstall: id === 'docker' && dockerInstall, ...release }));
  return { message: releases.length ? uiText('发现新版。') : uiText('已检查的组件均为最新版本。'), releases };
}

async function installDockerUpdate(version) {
  if (appUpdate.installing) return;
  const status = $('appUpdateInstallStatus');
  const button = $('appUpdateDockerInstall');
  button.disabled = true;
  appUpdate.installing = true;
  status.textContent = uiText('正在下载并校验新版程序…');
  try {
    try {
      await api('api/about/docker-update', {method: 'POST', headers: {'Content-Type': 'application/json'}, body: JSON.stringify({version})});
    } catch (error) {
      if (error.status !== 409) throw error;
    }
    const deadline = Date.now() + 5 * 60 * 1000;
    while (Date.now() < deadline) {
      await new Promise(resolve => setTimeout(resolve, 1800));
      const state = await api('api/about/docker-update').catch(() => null);
      if (state?.current === version && state.phase === 'idle') {
        status.textContent = uiText('更新完成，正在刷新…');
        location.reload();
        return;
      }
      if (state?.version === version && state.phase === 'failed') throw new Error(state.message || uiText('Docker 更新未完成'));
      if (!state || state.phase === 'restarting') status.textContent = uiText('正在重启容器并检查新版…');
    }
    status.textContent = uiText('暂时无法确认更新结果，可稍后在「关于」重新检查。');
  } catch (error) {
    status.textContent = error.message;
  } finally {
    appUpdate.installing = false;
    const current = $('appUpdateDockerInstall');
    if (current) current.disabled = false;
  }
}

async function checkAppUpdate(manual = false) {
  if (isGuestUser() || !manual && document.hidden) return;
  appUpdate.lastCheck = Date.now();
  const button = $('appUpdateCheck'), status = $('appUpdateStatus');
  if (manual) {
    button.disabled = true;
    status.textContent = uiText('正在检查更新…');
  }
  appUpdate.checking ??= loadAppUpdate().finally(() => { appUpdate.checking = null; });
  try {
    const result = await appUpdate.checking;
    appUpdate.pending = result.releases;
    if (manual) status.textContent = result.message;
    showAppUpdates(!manual);
  } catch (error) {
    if (manual) status.textContent = error.message;
  } finally {
    if (manual) button.disabled = false;
  }
}

function startAppUpdateChecks() {
  if (isGuestUser()) return;
  const whenDue = () => { if (Date.now() - (appUpdate.lastCheck || 0) >= 60 * 60 * 1000) void checkAppUpdate(); };
  setTimeout(whenDue, 1200);
  setInterval(whenDue, 5 * 60 * 1000);
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) { showAppUpdates(true); whenDue(); }
  });
}

async function loadAboutReleases() {
  const box = $('aboutReleaseList');
  if (!$('aboutReleases').open || about.releaseLoaded) return;
  box.textContent = uiText('正在读取更新日志…');
  try {
    const { releases } = await api('api/about/releases');
    const changes = note => `<ul>${note.changes.map(text => `<li>${esc(text.replace(/\*\*|`/g, ''))}</li>`).join('')}</ul>`;
    const title = note => `${esc(note.version)} <time datetime="${esc(note.date)}">${esc(note.date)}</time>`;
    const [latest, ...previous] = releases;
    box.innerHTML = latest
      ? `<section class="about-release-entry"><h4>${title(latest)}</h4>${changes(latest)}</section>` + previous.map(note =>
        `<details class="about-release-entry"><summary>${title(note)}</summary>${changes(note)}</details>`).join('')
      : uiMarkup('<p class="set-help">本安装包暂无更新记录。</p>');
    about.releaseLoaded = true;
  } catch (error) {
    box.textContent = error.message;
  }
}

async function copyAboutSupport() {
  const data = about.support;
  if (!data || !isAdminUser()) return;
  const lines = [
    uiText('VRC 素材库诊断信息'),
    uiText`服务端版本 ${data.version}`,
    uiText`运行环境 ${data.environment}`,
  ];
  if (inDesktop && about.desktopVersion && about.desktopVersion !== uiText('无法读取')) lines.push(uiText`桌面客户端版本 ${about.desktopVersion}`);
  lines.push(
    uiText`扫描状态 ${data.scanState}`,
    uiText`最近扫描 ${aboutDate(data.scanAt)}`,
    uiText`扫描耗时 ${aboutDuration(data.scanSeconds)}`,
  );
  if (data.lastScan) lines.push(uiText`本次新增 ${data.lastScan.added} 项`);
  lines.push(
    uiText`最近应用数据备份 ${aboutDate(data.backupAt)}`,
    uiText`备份状态 ${data.backupStatus}`,
    uiText('最近错误摘要'),
    ...data.issues.map(issue => '- ' + issue),
  );
  if (!data.issues.length) lines.push(uiText('无'));
  const text = lines.join('\n');
  const fallback = $('aboutSupportText');
  fallback.hidden = true;
  if (!await copyText(text, uiText('诊断信息'))) {
    fallback.value = text;
    fallback.hidden = false;
    fallback.focus();
    fallback.select();
  }
}
