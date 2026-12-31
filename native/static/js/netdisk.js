'use strict';

const netdisk = { timer: 0, generation: 0 };
const netdiskStages = {
  transfer: uiText('转存到百度网盘'),
  download: uiText('下载到素材库'),
  commit: uiText('移入分类'),
};

function netdiskRequest(body) {
  return api('api/netdisk', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
}

function netdiskFields() {
  return {
    text: $('netdiskText').value.trim(),
    code: $('netdiskCode').value.trim(),
    name: $('netdiskName').value.trim(),
    target: upload.target || uploadDefaultTarget(),
  };
}

function netdiskMessage(message, error = false) {
  const status = $('netdiskMessage');
  status.textContent = message;
  status.classList.toggle('move-error', error);
}

function drawNetdiskJobs(jobs) {
  $('netdiskTasks').hidden = jobs.length === 0;
  $('netdiskJobList').innerHTML = jobs.map(job => {
    const name = job.folder || job.name || uiText('百度网盘素材');
    const phase = netdiskStages[job.stage] || '';
    const status = job.status === 'done' ? uiText('已保存') :
      job.status === 'queued' ? uiText('排队中') : job.status === 'running' ? phase + uiText('中…') :
        job.status === 'pending' ? uiText('待核对') : uiText('需要处理');
    const stateClass = job.status === 'done' ? ' done' : job.status === 'failed' ? ' error' : '';
    const detail = job.error || (job.status === 'done' ? uiText('素材库会自动扫描。') : '');
    return `<li class="upload-row netdisk-job${stateClass}">
      <b class="name" title="${esc(name)}">${esc(name)}</b><span class="state">${esc(status)}</span>
      ${job.retry ? uiMarkup`<button class="text-btn" type="button" data-netdisk-retry="${esc(job.id)}">继续任务</button>` : ''}
      ${detail ? `<p class="set-help">${esc(detail)}</p>` : ''}</li>`;
  }).join('');
}

async function refreshNetdisk(generation, first = false) {
  clearTimeout(netdisk.timer);
  try {
    const data = await api('api/netdisk');
    if (generation !== netdisk.generation || $('netdiskPanel').hidden) return;
    $('netdiskOptions').hidden = $('netdiskSubmit').hidden = $('netdiskCheck').hidden = !data.enabled;
    $('netdiskSetup').hidden = !data.setupAvailable;
    if (first) {
      if (data.enabled) {
        await checkNetdiskAuthorization(generation);
        if (generation !== netdisk.generation) return;
      } else {
        netdiskMessage(data.setupAvailable
          ? uiText('首次启用时，素材库会准备百度网盘下载组件。完成一次百度授权后，就能直接入库。')
          : uiText('可打开百度分享下载，再把文件上传到这个分类。自动导入由素材库管理员发起。'));
      }
    }
    drawNetdiskJobs(data.jobs || []);
    if (data.jobs?.some(job => job.status === 'queued' || job.status === 'running')) {
      netdisk.timer = setTimeout(() => refreshNetdisk(generation), 2000);
    }
  } catch (error) {
    if (generation === netdisk.generation) netdiskMessage(error.message, true);
  }
}

function forgetNetdiskLink() {
  $('netdiskOfficial').hidden = true;
  $('netdiskOfficial').removeAttribute('href');
}

function clearNetdiskAuth() {
  $('netdiskAuth').reset();
  $('netdiskAuth').hidden = true;
  $('netdiskAuthLink').hidden = true;
  $('netdiskAuthLink').removeAttribute('href');
  $('netdiskExchange').hidden = true;
}

async function checkNetdiskAuthorization(generation) {
  const button = $('netdiskCheck');
  button.disabled = true;
  try {
    const data = await api('api/netdisk?check=1');
    if (generation !== netdisk.generation) return;
    $('netdiskAuth').hidden = !data.canAuthorize;
    if (data.authorized) clearNetdiskAuth();
    $('netdiskSubmit').disabled = !data.authorized;
    netdiskMessage(data.error || (data.authorized
      ? uiText('百度网盘已授权。下载会先转存，再写入所选分类。')
      : uiText('自动下载未配置。')), Boolean(data.error));
  } catch (error) {
    if (generation === netdisk.generation) netdiskMessage(error.message, true);
  } finally { button.disabled = false; }
}

async function submitNetdiskAuthorization(action, button, fields) {
  const generation = netdisk.generation;
  button.disabled = true;
  try {
    const data = await netdiskRequest({ action, ...fields });
    if (generation !== netdisk.generation) return;
    if (data.authorized) {
      await checkNetdiskAuthorization(generation);
      if (generation === netdisk.generation) $('netdiskText').focus();
      return;
    }
    const link = $('netdiskAuthLink');
    link.href = data.url;
    link.hidden = false;
    $('netdiskExchange').hidden = false;
    link.focus();
    netdiskMessage(uiText('打开百度官方页面授权，然后将授权码填在下方。'));
  } catch (error) {
    if (generation === netdisk.generation) netdiskMessage(error.message, true);
  } finally { button.disabled = false; }
}

function showNetdiskPane(visible) {
  $('uploadFilePane').hidden = $('uploadFileActions').hidden = visible;
  $('netdiskPanel').hidden = $('netdiskFooter').hidden = !visible;
  $('uploadTitle').textContent = visible ? uiText('从百度网盘导入') : uiText('上传素材');
}

function closeNetdisk(focus = 'netdiskOpen') {
  if ($('netdiskPanel').hidden) return;
  netdisk.generation++;
  clearTimeout(netdisk.timer);
  $('netdiskForm').reset();
  forgetNetdiskLink();
  clearNetdiskAuth();
  drawNetdiskJobs([]);
  $('uploadPicker').hidden = true;
  showNetdiskPane(false);
  if (focus) $(focus).focus();
}

function netdiskKey(event) {
  if (event.key === 'Escape') {
    event.preventDefault();
    if (!$('uploadPicker').hidden) {
      $('uploadPicker').hidden = true;
      $('uploadTargetChange').focus();
    } else {
      closeNetdisk();
    }
  }
  if (event.key !== 'Tab') return;
  const focusable = [...$('uploadDialog').querySelectorAll('button, a[href], input, textarea')]
    .filter(el => !el.disabled && el.tabIndex >= 0 && el.getClientRects().length);
  const first = focusable[0], last = focusable.at(-1);
  const active = document.activeElement;
  if (!focusable.includes(active) || (event.shiftKey ? active === first : active === last)) {
    event.preventDefault();
    (event.shiftKey ? last : first)?.focus();
  }
}

function openNetdiskPane(share) {
  $('netdiskOptions').hidden = $('netdiskSubmit').hidden = $('netdiskCheck').hidden = $('netdiskSetup').hidden = true;
  $('netdiskSubmit').disabled = true;
  $('uploadPicker').hidden = true;
  if (share) {
    $('netdiskText').value = share.url;
    $('netdiskCode').value = share.code || '';
  }
  netdiskMessage(uiText('正在读取网盘导入设置…'));
  showNetdiskPane(true);
  $('netdiskText').focus();
  refreshNetdisk(++netdisk.generation, true);
}

function bindNetdisk() {
  $('netdiskOpen').addEventListener('click', () => openNetdiskPane());
  $('netdiskUpload').addEventListener('click', () => closeNetdisk('uploadPick'));
  $('netdiskText').addEventListener('input', forgetNetdiskLink);
  $('netdiskCode').addEventListener('input', forgetNetdiskLink);
  $('netdiskRecognize').addEventListener('click', async () => {
    const generation = netdisk.generation, fields = netdiskFields();
    forgetNetdiskLink();
    try {
      const data = await netdiskRequest({ text: fields.text, code: fields.code, action: 'open' });
      if (generation !== netdisk.generation || fields.text !== netdiskFields().text || fields.code !== netdiskFields().code) return;
      $('netdiskOfficial').href = data.url;
      $('netdiskOfficial').hidden = false;
      $('netdiskOfficial').focus();
      netdiskMessage(uiText('已识别百度网盘分享。'));
    } catch (error) {
      if (generation === netdisk.generation) netdiskMessage(error.message, true);
    }
  });
  $('netdiskSetup').addEventListener('click', async event => {
    const generation = netdisk.generation, button = event.currentTarget;
    button.disabled = true;
    button.textContent = uiText('正在准备…');
    netdiskMessage(uiText('正在下载并校验百度网盘组件。'));
    try {
      await netdiskRequest({ action: 'setup' });
      if (generation !== netdisk.generation) return;
      await refreshNetdisk(generation, true);
      if (generation === netdisk.generation) {
        ($('netdiskAuth').hidden ? $('netdiskText') : $('netdiskAccept')).focus();
      }
    } catch (error) {
      if (generation === netdisk.generation) netdiskMessage(error.message, true);
    } finally {
      button.disabled = false;
      button.textContent = uiText('启用自动导入');
    }
  });
  $('netdiskCheck').addEventListener('click', () => checkNetdiskAuthorization(netdisk.generation));
  $('netdiskAuthStart').addEventListener('click', event => {
    submitNetdiskAuthorization('login', event.currentTarget, { accept: $('netdiskAccept').checked });
  });
  $('netdiskAuth').addEventListener('submit', event => {
    event.preventDefault();
    const input = $('netdiskAuthCode'), code = input.value.trim();
    input.value = '';
    submitNetdiskAuthorization('exchange', $('netdiskAuthFinish'), { code });
  });
  $('netdiskForm').addEventListener('submit', async event => {
    event.preventDefault();
    const generation = netdisk.generation, button = $('netdiskSubmit');
    if (button.hidden || button.disabled) return;
    button.disabled = true;
    try {
      await netdiskRequest(netdiskFields());
      if (generation !== netdisk.generation) return;
      $('netdiskForm').reset();
      forgetNetdiskLink();
      netdiskMessage(uiText('已加入网盘导入队列。'));
      await refreshNetdisk(generation);
    } catch (error) {
      if (generation === netdisk.generation) netdiskMessage(error.message, true);
    } finally { button.disabled = false; }
  });
  $('netdiskJobList').addEventListener('click', async event => {
    const button = event.target.closest('[data-netdisk-retry]');
    if (!button) return;
    const generation = netdisk.generation;
    button.disabled = true;
    try {
      await netdiskRequest({ retry: button.dataset.netdiskRetry });
      await refreshNetdisk(generation);
    } catch (error) {
      if (generation === netdisk.generation) netdiskMessage(error.message, true);
    } finally { button.disabled = false; }
  });
}

const panClipboardPattern = /(^|[^\w./@-])(?:https?:\/\/)?(?:pan|yun)\.baidu\.com\/(?:(?:share|wap)\/init\?surl=|s\/)[\w-]+/i;

function clipboardShareText(text) {
  const share = String(text || '').trim();
  if (share.length > 6000) return '';
  const normalized = share.replace(/[！-～]/g, c => String.fromCharCode(c.charCodeAt(0) - 0xfee0));
  return panClipboardPattern.test(normalized) ? share : '';
}

// 桌面接口只提供提示状态。网页要在真正的点击中向 WebView 请求粘贴权限。
function bindNetdiskClipboard() {
  const banner = $('netdiskOffer');
  let id = '', pasted = '', dismissed = '', busy = false, pending = '';

  function show() {
    banner.hidden = !can('upload') || !(id || pasted);
  }

  function dismiss() {
    const selected = id;
    dismissed = selected;
    id = pasted = '';
    show();
    if (selected) void deskFetch('/api/netdisk-clipboard', { action: 'dismiss', id: selected }).catch(() => {});
  }

  function importShare(share) {
    if (!can('upload')) return;
    if ($('uploadDialog').hidden) openUpload();
    openNetdiskPane(share);
  }

  async function refresh() {
    if (!inDesktop || document.hidden || !document.hasFocus() || busy || !can('upload')) return;
    busy = true;
    try {
      if (pending) {
        const token = pending;
        const share = await deskFetch('/api/netdisk-clipboard', { action: 'claim', token });
        if (share.url) {
          pending = '';
          importShare(share);
        }
      }
      const result = await deskFetch('/api/netdisk-clipboard');
      id = result.id === dismissed ? '' : result.id || '';
      show();
    } catch {
      if (pending) {
        pending = '';
        importShare();
        toast(uiText('请按 Ctrl+V 粘贴百度网盘分享'));
      }
    } finally { busy = false; }
  }

  $('netdiskOfferOpen').addEventListener('click', async event => {
    if (!event.isTrusted || !can('upload')) return;
    let text = pasted;
    dismiss();
    if (!text && navigator.clipboard?.readText) {
      try { text = clipboardShareText(await navigator.clipboard.readText()); } catch { /* 可在表单里手动粘贴 */ }
    }
    importShare(text ? { url: text } : undefined);
    if (!text) toast(uiText('请按 Ctrl+V 粘贴百度网盘分享'));
  });
  $('netdiskOfferDismiss').addEventListener('click', dismiss);
  document.addEventListener('paste', event => {
    if (!event.isTrusted || !can('upload') || event.target.closest?.('input, textarea, [contenteditable]:not([contenteditable="false"])') ||
        document.querySelector('.detail:not([hidden]):not(.dialog-ghost)')) return;
    const text = clipboardShareText(event.clipboardData?.getData('text/plain'));
    if (!text) return;
    event.preventDefault();
    pasted = text;
    show();
  });
  if (inDesktop) {
    try {
      pending = sessionStorage.getItem('vrc-netdisk-token') || '';
      sessionStorage.removeItem('vrc-netdisk-token');
    } catch { /* 不保留跨页面导入请求 */ }
    addEventListener('focus', refresh);
    document.addEventListener('visibilitychange', refresh);
    setInterval(refresh, 800);
    refresh();
  }
}
