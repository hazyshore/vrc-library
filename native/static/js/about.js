'use strict';

const about = { desktopVersion: undefined, support: null, pending: null, releaseLoaded: false };

function aboutDate(value) {
  if (!value) return '—';
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '—' : date.toLocaleString();
}

function aboutDuration(seconds) {
  if (!Number.isFinite(seconds)) return '—';
  return `${Math.round(seconds * 10) / 10} 秒`;
}

function renderAboutInfo() {
  if (!settingsData) return;
  const s = lastState || {};
  const versions = [['服务端版本', settingsData.version || '—']];
  if (inDesktop) versions.push(['桌面客户端版本', about.desktopVersion ?? '正在读取…']);
  if (isAdminUser() && about.support) versions.push(['服务端环境', about.support.environment]);
  $('aboutVersions').innerHTML = versions.map(([label, value]) => `<dt>${esc(label)}</dt><dd>${esc(value)}</dd>`).join('');

  const rows = [
    ['素材', s.ready ? `${(s.count || 0).toLocaleString()} 项` : '扫描中'],
    ['素材总大小', s.ready ? formatBytes(s.totalSize) || '0 B' : '扫描中'],
    ['最近扫描', aboutDate(s.lastScan?.at || s.scanTime)],
  ];
  const seconds = s.lastScan?.took ?? s.took;
  if (Number.isFinite(seconds)) rows.push(['扫描耗时', aboutDuration(seconds)]);
  if (s.lastScan) rows.push(['本次新增', `${s.lastScan.added.toLocaleString()} 项`]);
  if (isAdminUser()) {
    const support = about.support;
    const backup = support ? (support.backupAt ? aboutDate(support.backupAt) : support.backupStatus) : '—';
    rows.push(
      ['最近应用数据备份', backup],
      ['模型名单', `${settingsData.avatarCount || 0} 个（取自「${settingsData.singleDir || '单模型适配 Single'}」）`],
      ['授权目录', (settingsData.roots || []).join('\n') || '未授权'],
      ['应用数据目录', settingsData.dataDir || '—'],
    );
  } else rows.push(['我的账号', `${me.name} · ${isGuestUser() ? '访客' : '成员'}`]);
  $('aboutInfo').innerHTML = rows.map(([label, value]) => `<dt>${esc(label)}</dt><dd>${esc(value)}</dd>`).join('');
}

function loadAboutSupport() {
  if (!isAdminUser() || about.pending) return;
  const button = $('aboutCopySupport');
  const status = $('aboutSupportStatus');
  status.textContent = '正在读取诊断信息…';
  button.disabled = true;
  about.pending = api('api/about/support').then(data => {
    about.support = data;
    status.textContent = '';
    button.disabled = false;
  }, () => {
    about.support = null;
    status.textContent = '暂时无法读取诊断信息。重新打开「关于」可重试。';
  }).finally(() => {
    about.pending = null;
    renderAboutInfo();
  });
}

function loadAbout() {
  renderAboutInfo();
  loadAboutSupport();
  if (inDesktop && about.desktopVersion === undefined) {
    deskFetch('/api/mod/state').then(data => {
      about.desktopVersion = typeof data.version === 'string' && /^(?:\d+\.\d+\.\d+|dev)$/.test(data.version)
        ? data.version : '无法读取';
    }, () => { about.desktopVersion = '无法读取'; }).finally(renderAboutInfo);
  }
}

async function loadAboutReleases() {
  const box = $('aboutReleaseList');
  if (!$('aboutReleases').open || about.releaseLoaded) return;
  box.textContent = '正在读取更新日志…';
  try {
    const { releases } = await api('api/about/releases');
    const changes = note => `<ul>${note.changes.map(text => `<li>${esc(text.replace(/\*\*|`/g, ''))}</li>`).join('')}</ul>`;
    const title = note => `${esc(note.version)} <time datetime="${esc(note.date)}">${esc(note.date)}</time>`;
    const [latest, ...previous] = releases;
    box.innerHTML = latest
      ? `<section class="about-release-entry"><h4>${title(latest)}</h4>${changes(latest)}</section>` + previous.map(note =>
        `<details class="about-release-entry"><summary>${title(note)}</summary>${changes(note)}</details>`).join('')
      : '<p class="set-help">本安装包暂无更新记录。</p>';
    about.releaseLoaded = true;
  } catch (error) {
    box.textContent = error.message;
  }
}

async function copyAboutSupport() {
  const data = about.support;
  if (!data || !isAdminUser()) return;
  const lines = [
    'VRC 素材库诊断信息',
    `服务端版本 ${data.version}`,
    `运行环境 ${data.environment}`,
  ];
  if (inDesktop && about.desktopVersion && about.desktopVersion !== '无法读取') lines.push(`桌面客户端版本 ${about.desktopVersion}`);
  lines.push(
    `扫描状态 ${data.scanState}`,
    `最近扫描 ${aboutDate(data.scanAt)}`,
    `扫描耗时 ${aboutDuration(data.scanSeconds)}`,
  );
  if (data.lastScan) lines.push(`本次新增 ${data.lastScan.added} 项`);
  lines.push(
    `最近应用数据备份 ${aboutDate(data.backupAt)}`,
    `备份状态 ${data.backupStatus}`,
    '最近错误摘要',
    ...data.issues.map(issue => '- ' + issue),
  );
  if (!data.issues.length) lines.push('无');
  const text = lines.join('\n');
  const fallback = $('aboutSupportText');
  fallback.hidden = true;
  if (!await copyText(text, '诊断信息')) {
    fallback.value = text;
    fallback.hidden = false;
    fallback.focus();
    fallback.select();
  }
}
