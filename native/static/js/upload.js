'use strict';
// 上传素材：选文件或把文件拖进页面，分块传到当前分类（拖到左侧某个分类上就传到那里）。
// 每块默认 8 MB，被反向代理拒绝（413）时自动减半；网络断了重试，重新打开页面后同一个文件接着传。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

const upload = { files: [], target: '', running: false, chunk: 8 << 20 };

function uploadDefaultTarget() {
  if (state.dir) return state.dir;
  const root = state.singleRoot ? '0' : '';
  const inbox = (state.tree?.children || []).flatMap((n) => (state.singleRoot ? n.children || [] : [n])).find((n) => n.name === '未整理');
  return inbox ? inbox.path : root || '0';
}

// 分类树展开成下拉选项（带缩进）
function uploadTargetOptions() {
  const out = [];
  const walk = (nodes, depth) => {
    for (const n of nodes || []) {
      out.push(`<option value="${esc(n.path)}">${'　'.repeat(depth)}${esc(n.name)}</option>`);
      walk(n.children, depth + 1);
    }
  };
  if (state.singleRoot) {
    out.push('<option value="0">（资源库根目录）</option>');
    walk(state.tree?.children?.[0]?.children, 1);
  } else {
    walk(state.tree?.children, 0);
  }
  return out.join('');
}

function openUpload(files, target) {
  if (!can('upload')) { toast('这个账号没有「上传」权限，请找管理员开通'); return; }
  if (!upload.running) upload.target = target || uploadDefaultTarget();
  $('uploadTarget').innerHTML = uploadTargetOptions();
  $('uploadTarget').value = upload.target;
  $('uploadTarget').disabled = upload.running;
  $('uploadDialog').hidden = false;
  if (files && files.length) addUploadFiles(files);
  renderUploadList();
}

function closeUpload() {
  $('uploadDialog').hidden = true;
  if (!upload.running) { upload.files = upload.files.filter((f) => f.status !== 'done'); renderUploadList(); }
}

function addUploadFiles(fileList) {
  for (const file of fileList) {
    if (upload.files.some((f) => f.file.name === file.name && f.file.size === file.size && f.status !== 'done')) continue;
    upload.files.push({ file, status: 'wait', received: 0, error: '' });
  }
  renderUploadList();
}

function renderUploadList() {
  const list = $('uploadList');
  list.innerHTML = upload.files.map((f, i) => {
    const pct = f.file.size ? Math.floor((f.received / f.file.size) * 100) : 100;
    const label = { wait: '等待', run: `${pct}%`, done: f.renamed ? `完成（改名为 ${esc(f.renamed)}）` : '完成', error: esc(f.error), cancel: '已取消' }[f.status];
    return `<li class="upload-row ${f.status}">
      <span class="name" title="${esc(f.file.name)}">${esc(f.file.name)}</span>
      <span class="size">${formatSize(f.file.size)}</span>
      <span class="state">${label}</span>
      ${f.status === 'wait' || f.status === 'error' ? `<button class="text-btn" type="button" data-upload-remove="${i}">移除</button>` : ''}
      <span class="bar"><i style="width:${f.status === 'done' ? 100 : pct}%"></i></span>
    </li>`;
  }).join('') || '<li class="upload-empty">还没有选文件</li>';
  const waiting = upload.files.filter((f) => f.status === 'wait' || f.status === 'error').length;
  $('uploadStart').disabled = upload.running || !waiting;
  $('uploadStart').textContent = upload.running ? '上传中…' : waiting ? `开始上传 ${waiting} 个` : '开始上传';
}

async function uploadPost(path, body) {
  const response = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw Object.assign(new Error(data.error || `请求失败（${response.status}）`), { status: response.status, data });
  return data;
}

// 传一个文件：开始（或接着上次的进度）→ 分块 → 完成
async function uploadOne(f, booth) {
  const { file } = f;
  const begin = await uploadPost('api/upload/start', { target: upload.target, name: file.name, size: file.size, booth });
  f.id = begin.id;
  f.received = begin.received || 0;
  let failures = 0;
  while (f.received < file.size) {
    if (f.status === 'cancel') throw new Error('已取消');
    const end = Math.min(file.size, f.received + upload.chunk);
    try {
      const response = await fetch(`api/upload/chunk?id=${encodeURIComponent(f.id)}&offset=${f.received}`, { method: 'PUT', body: file.slice(f.received, end) });
      const data = await response.json().catch(() => ({}));
      if (response.status === 413 && upload.chunk > (512 << 10)) { upload.chunk = Math.floor(upload.chunk / 2); continue; } // 反向代理嫌块太大
      if (response.status === 409 && typeof data.received === 'number') { f.received = data.received; continue; } // 以服务器为准
      if (!response.ok) throw new Error(data.error || `上传失败（${response.status}）`);
      f.received = data.received;
      failures = 0;
    } catch (error) {
      if (++failures > 5) throw error;
      await new Promise((r) => setTimeout(r, 1000 * failures)); // 网络不稳：等一会儿接着传
    }
    renderUploadList();
  }
  const done = await uploadPost('api/upload/finish', { id: f.id });
  f.renamed = done.renamed ? done.name : '';
}

async function startUpload() {
  if (upload.running) return;
  upload.target = $('uploadTarget').value;
  const booth = $('uploadBooth').value.trim();
  upload.running = true;
  $('uploadTarget').disabled = true;
  renderUploadList();
  let ok = 0;
  for (const f of upload.files) {
    if (f.status !== 'wait' && f.status !== 'error') continue;
    f.status = 'run';
    f.error = '';
    renderUploadList();
    try {
      await uploadOne(f, booth);
      f.status = 'done';
      ok++;
    } catch (error) {
      if (f.status !== 'cancel') { f.status = 'error'; f.error = error.message; }
    }
    renderUploadList();
  }
  upload.running = false;
  $('uploadTarget').disabled = false;
  renderUploadList();
  if (ok) {
    $('uploadBooth').value = '';
    toast(`已上传 ${ok} 个文件，稍后出现在列表里${booth ? '，BOOTH 资料随后补上' : ''}`);
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 4000);
  }
}

async function cancelUploads() {
  for (const f of upload.files) {
    if (f.status === 'run' || f.status === 'wait') {
      const wasRunning = f.status === 'run';
      f.status = 'cancel';
      if (wasRunning && f.id) uploadPost('api/upload/cancel', { id: f.id }).catch(() => {});
    }
  }
  renderUploadList();
}

// 从电脑上拖文件进页面：拖到左侧某个分类上就传到那个分类，否则传到当前分类
function hasFiles(event) {
  return [...(event.dataTransfer?.types || [])].includes('Files') && !drag.ids;
}

function bindUpload() {
  $('uploadBtn').addEventListener('click', () => openUpload());
  $('uploadDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-upload]')) closeUpload();
    const remove = event.target.closest('[data-upload-remove]');
    if (remove) { upload.files.splice(Number(remove.dataset.uploadRemove), 1); renderUploadList(); }
  });
  $('uploadPick').addEventListener('click', () => $('uploadInput').click());
  $('uploadInput').addEventListener('change', (event) => { addUploadFiles(event.target.files); event.target.value = ''; });
  $('uploadStart').addEventListener('click', startUpload);
  $('uploadCancel').addEventListener('click', cancelUploads);
  $('uploadTarget').addEventListener('change', (event) => { upload.target = event.target.value; });
  const zone = $('uploadZone');
  zone.addEventListener('dragover', (event) => { if (hasFiles(event)) { event.preventDefault(); zone.classList.add('over'); } });
  zone.addEventListener('dragleave', () => zone.classList.remove('over'));
  zone.addEventListener('drop', (event) => {
    if (!hasFiles(event)) return;
    event.preventDefault();
    zone.classList.remove('over');
    addUploadFiles(event.dataTransfer.files);
  });
  // 整个页面：拖文件进来
  document.addEventListener('dragover', (event) => {
    if (!hasFiles(event) || !$('uploadDialog').hidden || !can('upload')) return;
    event.preventDefault();
    const node = event.target.closest?.('#tree [data-dir]');
    document.querySelectorAll('#tree .upload-over').forEach((n) => { if (n !== node) n.classList.remove('upload-over'); });
    if (node) node.classList.add('upload-over');
    document.body.classList.add('upload-dragging');
  });
  const clear = () => { document.body.classList.remove('upload-dragging'); document.querySelectorAll('#tree .upload-over').forEach((n) => n.classList.remove('upload-over')); };
  document.addEventListener('dragleave', (event) => { if (!event.relatedTarget) clear(); });
  document.addEventListener('drop', (event) => {
    if (!hasFiles(event) || !$('uploadDialog').hidden || !can('upload')) return;
    event.preventDefault();
    const node = event.target.closest?.('#tree [data-dir]');
    clear();
    openUpload(event.dataTransfer.files, node && node.dataset.dir ? node.dataset.dir : undefined);
  });
  window.addEventListener('beforeunload', (event) => { if (upload.running) { event.preventDefault(); event.returnValue = ''; } });
}
