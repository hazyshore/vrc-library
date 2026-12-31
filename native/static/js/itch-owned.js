'use strict';

const storeFiles = { gumroad: false, seq: 0, timer: 0, auto: false, target: '', running: false };

function showStoreFiles(on) {
  clearTimeout(storeFiles.timer);
  storeFiles.seq++;
  $('itchOwned').hidden = !on;
  $('itchPicker').hidden = true;
  $('itchChanges').hidden = true;
  $('storeTransferQueue').hidden = $('storeResume').hidden = true;
  $('storeTransferRows').replaceChildren();
  $('itchTask').textContent = '';
  $('itchFiles').replaceChildren();
  $('itchSync').reset();
  storeFiles.running = false;
  storeFiles.auto = false;
  storeFiles.gumroad = catalog.platform === 'gumroad';
  $('gumroadControls').hidden = !storeFiles.gumroad;
  $('itchSync').hidden = storeFiles.gumroad;
  if (on) readStoreTask();
}

async function readStoreTask(body) {
  const seq = ++storeFiles.seq;
  clearTimeout(storeFiles.timer);
  $('gumroadCheck').disabled = $('gumroadLogin').disabled = $('itchCheck').disabled = $('itchAuto').disabled = $('itchDownload').disabled = true;
  try {
    const endpoint = storeFiles.gumroad ? 'api/gumroad-owned' : 'api/itch-owned';
    const data = body ? await sourcePost(endpoint, body) : await api(endpoint);
    if (seq !== storeFiles.seq) return;
    const finished = !data.task.running && (storeFiles.running || body);
    storeFiles.auto = data.auto;
    storeFiles.running = data.task.running;
    if (data.auto || body?.action === 'disconnect') $('itchSync').reset();
    renderStoreTask(data.task);
    $('storeResume').hidden = data.task.running || !data.pending || !can('upload');
    $('storeResume').textContent = uiText('恢复上次下载（') + (data.pending || 0) + '）';
    if (storeFiles.gumroad) {
      $('gumroadDisconnect').hidden = !data.configured;
      $('gumroadCheck').disabled = data.task.running || !data.configured;
      $('itchAuto').disabled = data.task.running || (!data.configured && !data.auto);
      $('itchAuto').textContent = data.auto ? uiText('关闭每 6 小时同步') : uiText('开启每 6 小时同步');
      if (!data.configured) $('itchTask').textContent = uiText('登录同步需要独立浏览器组件。');
    }
    if (finished) searchCatalog(1, true);
  } catch (error) {
    if (seq !== storeFiles.seq) return;
    $('itchTask').textContent = error.message;
    $('gumroadLogin').disabled = $('gumroadCheck').disabled = $('itchAuto').disabled = $('itchCheck').disabled = false;
    $('itchDownload').disabled = !storeFiles.target;
  }
  if (storeFiles.running) storeFiles.timer = setTimeout(readStoreTask, 1800);
}

function renderStoreTask(task) {
  $('gumroadCheck').disabled = $('gumroadLogin').disabled = $('itchCheck').disabled = $('itchAuto').disabled = task.running;
  $('itchStop').hidden = !task.running;
  $('itchAuto').textContent = storeFiles.auto ? uiText('已开启每 6 小时同步 · 关闭并清除密钥') : uiText('保存密钥并每 6 小时同步');
  $('itchSync').querySelector('input').placeholder = storeFiles.auto ? uiText('已保存密钥，留空沿用') : uiText('itch.io API 密钥，仅本次使用');
  const info = [task.message];
  if (task.downloaded) info.push(uiText('已下载 ') + task.downloaded + uiText(' 个'));
  if (task.skipped) info.push(uiText('跳过 ') + task.skipped + uiText(' 个外部文件、程序或不支持的格式'));
  if (task.failed) info.push(task.failed + uiText(' 项失败，') + task.problem);
  if (task.checked && !task.running) info.push(timeAgo(task.checked));
  $('itchTask').textContent = info.filter(Boolean).join(' · ');
  $('itchPicker').hidden = true;
  const queue = task.queue || [];
  const panel = $('storeTransferQueue');
  if (panel.hidden && queue.length) panel.open = true;
  panel.hidden = !queue.length;
  if (queue.length) {
    const states = { queued: uiText('排队中'), downloading: uiText('下载中'), skipped: uiText('已跳过'), done: uiText('已下载'), failed: uiText('未完成'), stopped: uiText('已停止') };
    const done = queue.filter(item => ['done', 'skipped'].includes(item.state)).length;
    $('storeTransferTitle').textContent = uiText('下载队列 · ') + done + ' / ' + queue.length;
    $('storeTransferRows').innerHTML = queue.map(item => {
      const size = item.state === 'downloading' ? formatSize(item.received) + ' / ' + formatSize(item.size) : formatSize(item.size);
      return '<p><span>' + esc(item.product + ' · ' + item.name) + '</span><small>' + states[item.state] + ' · ' + size + '</small></p>';
    }).join('');
  }
  const files = task.changes || [];
  $('itchChanges').hidden = task.running || !files.length;
  if ($('itchChanges').hidden) return;
  $('itchChanges').open = true;
  const labels = { new: uiText('未下载'), updated: uiText('新版'), missing: uiText('本地缺失或有改动') };
  $('itchSummary').textContent = uiText('可增量下载 ') + files.length + uiText(' 个文件');
  $('itchActions').hidden = !can('upload');
  $('itchFiles').innerHTML = files.map(file => `<label>
    <input type="checkbox" value="${esc(file.key)}" ${can('upload') ? '' : 'disabled'}>
    <small>${labels[file.kind]}</small><span>${esc(file.product)} · ${esc(file.name)}</span>
    <small>${formatSize(file.size)}</small></label>`).join('');
  updateStoreSelection();
}

function updateStoreSelection() {
  const all = $('itchFiles').querySelectorAll('input');
  const count = $('itchFiles').querySelectorAll('input:checked').length;
  $('itchSelectAll').indeterminate = count > 0 && count !== all.length;
  $('itchSelectAll').checked = count > 0 && count === all.length;
  $('itchChoose').disabled = count === 0 || count > 500;
  $('itchChoose').textContent = count > 500 ? uiText('每批最多 500 个文件') : uiText('下载选中项（') + count + '）';
  $('itchPicker').hidden = true;
}

function bindStoreFiles() {
  const input = $('itchSync').querySelector('input');
  $('gumroadLogin').addEventListener('click', () => openLegacyStoreBrowser(null, 'gumroad'));
  $('gumroadFinish').addEventListener('click', async () => {
    await shopView.queue;
    const buyer = shopView.buyer;
    if (!buyer) return;
    closeStoreBrowser();
    if (buyer === 'payhip') {
      if (shopView.purchasePage) $('payhipSync').requestSubmit();
      else if (catalog.platform === 'payhip') searchCatalog(catalog.page, true);
    } else readStoreTask({ action: 'check' });
  });
  $('gumroadCheck').addEventListener('click', () => readStoreTask({ action: 'check' }));
  $('gumroadDisconnect').addEventListener('click', () => {
    if (confirm(uiText('断开当前账号的 Gumroad 登录并移除原站同步记录？手动标记、愿望单和已下载的文件会保留。'))) readStoreTask({ action: 'disconnect' });
  });
  const start = (action, options = {}) => {
    if (storeFiles.gumroad) return readStoreTask({ action, ...options });
    const token = input.value.trim();
    if (!token && !storeFiles.auto) {
      input.focus();
      toast(uiText('请先填写 itch.io API 密钥'));
      return;
    }
    readStoreTask({ action, token, ...options });
  };
  $('itchSync').addEventListener('submit', event => {
    event.preventDefault();
    start('check');
  });
  $('itchAuto').addEventListener('click', () => {
    if (storeFiles.auto) readStoreTask({ action: storeFiles.gumroad ? 'disable' : 'disconnect' });
    else start('enable');
  });
  $('storeResume').addEventListener('click', () => start('resume'));
  $('itchStop').addEventListener('click', () => readStoreTask({ action: 'stop' }));
  $('itchFiles').addEventListener('change', updateStoreSelection);
  $('itchSelectAll').addEventListener('change', event => {
    for (const input of $('itchFiles').querySelectorAll('input')) input.checked = event.target.checked;
    updateStoreSelection();
  });
  $('itchChoose').addEventListener('click', () => {
    $('itchPicker').hidden = false;
    loadCategoryDestination({
      list: $('itchDirList'), crumbs: $('itchCrumbs'), confirm: $('itchDownload'),
      attr: 'data-itch-dir', action: uiText('下载到这里'), select: path => { storeFiles.target = path; },
    }, storeFiles.target || uploadDefaultTarget() || '');
  });
  $('itchCancel').addEventListener('click', () => { $('itchPicker').hidden = true; });
  $('itchDownload').addEventListener('click', () => {
    const files = [...$('itchFiles').querySelectorAll('input:checked')].map(input => input.value);
    start('download', { target: storeFiles.target, files });
  });
}
