import { account, api, product, config } from './common.js';
import { gumroadDownload } from './purchases.js';
import { upload } from './upload.js';

const $ = id => document.getElementById(id);
let jobs = [];
let running;
let base, me, categoryKey;

function chooseFiles(files, remote = false) {
  if (running) return;
  $('fileList').replaceChildren();
  jobs = [...files].map(file => {
    const row = document.createElement('div');
    row.className = 'entry';
    const check = document.createElement('input');
    check.type = 'checkbox';
    check.checked = !remote || files.length === 1;
    check.setAttribute('aria-label', file.name);
    check.onchange = update;
    const info = document.createElement('div');
    const name = document.createElement('b');
    name.textContent = (file.dir ? file.dir + '/' : '') + file.name;
    const state = document.createElement('small');
    state.textContent = (file.size / 1048576).toFixed(2) + ' MB';
    const bar = document.createElement('progress');
    bar.hidden = true;
    const action = document.createElement('button');
    action.hidden = true;
    info.append(name, state, bar);
    row.append(check, info, action);
    $('fileList').append(row);
    return { file, remote, check, state, action, bar, done: false };
  });
  update();
}

function update() {
  const count = jobs.filter(job => job.check.checked && !job.done).length;
  $('start').disabled = !count || !$('category').value;
  $('start').textContent = count ? '开始入库（' + count + '）' : '开始入库';
  $('start').hidden = Boolean(running);
  $('cancel').hidden = !running;
  for (const node of [$('product'), $('category'), $('files'), $('back')]) node.disabled = Boolean(running);
  for (const job of jobs) {
    job.check.disabled = Boolean(running || job.done);
    job.action.disabled = Boolean(running);
  }
}

function setStatus(text, kind = '') {
  $('progress').textContent = text;
  $('progress').className = kind;
}

async function start(single, keep = false) {
  if (running) return;
  const target = $('category').value;
  const item = product($('product').value.trim());
  if (!target) return setStatus('请选择目标分类', 'error');
  if ($('product').value.trim() && !item) return setStatus('请填写支持的商店公开商品链接', 'error');
  const pending = single ? [single] : jobs.filter(job => job.check.checked && !job.done);
  running = new AbortController();
  const { signal } = running;
  update();
  let failures = 0;
  try {
    await chrome.storage.local.set({ [categoryKey]: target });
    for (const job of pending) {
      if (signal.aborted) break;
      const { file, action, state, bar } = job;
      state.className = '';
      action.hidden = true;
      const report = (text, fraction) => {
        state.textContent = text;
        if (fraction !== undefined) {
          bar.hidden = false;
          bar.value = fraction;
          state.textContent += ' · ' + Math.floor(fraction * 100) + '%';
        }
      };
      try {
        if ((await config()).base !== base) throw new Error('素材库连接已改变，请重新打开入库页');
        await account(base, me.name);
        if (job.remote) report('正在从 Gumroad 获取文件…');
        const data = job.remote ? await gumroadDownload(file, signal) : file;
        signal.throwIfAborted();
        await account(base, me.name);
        const result = await upload(base, target, item, data, file.dir || '', signal, report, keep);
        state.textContent = result.text;
        state.className = result.warning || result.duplicate ? 'warn' : 'good';
        job.done = true;
        job.check.checked = false;
        if (result.duplicate) {
          action.hidden = false;
          action.textContent = '仍然上传';
          action.onclick = () => start(job, true);
        }
      } catch (error) {
        failures++;
        state.className = 'error';
        state.textContent = signal.aborted ? '已停止，可重新入库' : error.message;
        if (!signal.aborted) {
          action.hidden = false;
          action.textContent = error.origin ? '授权并重试' : '重试';
          action.onclick = async () => {
            if (error.origin && !await chrome.permissions.request({ origins: [error.origin] })) return;
            await start(job, keep);
          };
        }
      } finally { bar.hidden = true; }
    }
    setStatus(signal.aborted ? '已停止，已完成的文件已保留。' : failures ? failures + ' 项未完成，可单独重试。' : '已处理 ' + pending.length + ' 个文件，列表将在扫描后更新。', failures ? 'warn' : 'good');
  } catch (error) { setStatus(error.message, 'error'); }
  finally { running = null; update(); }
}

export async function showTransfer(address, user, item, remote = null, back = false) {
  base = address;
  me = user;
  categoryKey = 'category:' + JSON.stringify([base, me.name]);
  const tree = await api(base, 'tree?destinations=1');
  const choices = [];
  function append(nodes, prefix = '') {
    for (const node of nodes || []) {
      const title = prefix + node.name;
      choices.push(new Option(title, node.path));
      append(node.children, title + ' / ');
    }
  }
  append(tree.children);
  if (!choices.length) throw new Error('当前账号没有可上传的分类');
  $('category').replaceChildren(...choices);
  const last = (await chrome.storage.local.get(categoryKey))[categoryKey];
  const selected = choices.find(o => o.value === last) || choices.find(o => o.text.endsWith(' / 未整理'));
  if (selected) selected.selected = true;
  $('category').onchange = update;
  $('sync').hidden = true;
  $('transfer').hidden = false;
  $('back').hidden = !back;
  $('back').onclick = () => {
    $('transfer').hidden = true;
    $('sync').hidden = false;
    $('files').value = '';
    chooseFiles([]);
  };
  $('transferTitle').textContent = item?.name || '文件入库';
  $('product').value = item?.url || '';
  $('product').readOnly = Boolean(remote);
  $('drop').hidden = Boolean(remote);
  $('files').value = '';
  $('files').onchange = () => chooseFiles($('files').files);
  $('start').onclick = () => start();
  $('cancel').onclick = () => running?.abort();
  setStatus(remote ? '浏览器逐个下载并查重，授权文件域名后可继续。' : '每个文件上传前核对 SHA-256');
  chooseFiles(remote || [], Boolean(remote));
}

window.addEventListener('beforeunload', event => {
  if (running) { event.preventDefault(); event.returnValue = ''; }
});
