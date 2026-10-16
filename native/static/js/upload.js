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

// 上传位置：显示成「多模型适配衣服 FullSet / 护士、警察」，点「更改」逐层选分类文件夹（和「移动到…」一样，不列商品文件夹）
function renderUploadTarget() {
  $('uploadTargetPath').textContent = pathLabel(upload.target);
  $('uploadTargetChange').hidden = upload.running;
}

async function loadUploadDir(path) {
  const list = $('uploadDirList');
  list.innerHTML = '<li class="move-empty">读取中…</li>';
  let data;
  try {
    data = await api('api/dirs?path=' + encodeURIComponent(path) + '&only=category');
  } catch (error) {
    list.innerHTML = `<li class="move-empty">${esc(error.message)}</li>`;
    return;
  }
  // 只有一个授权目录时直接从资源库里面开始
  if (!data.path && state.singleRoot && data.dirs.length === 1) return loadUploadDir(data.dirs[0].path);
  upload.picking = data.path;
  const parts = data.path ? data.path.split('/') : [];
  const crumbs = [];
  for (let i = state.singleRoot ? 1 : 0; i <= parts.length; i++) {
    const p = parts.slice(0, i).join('/');
    if (i === 0) { crumbs.push({ name: '授权目录', path: '' }); continue; }
    const node = findNode(p);
    crumbs.push({ name: i === 1 && state.singleRoot ? '资源库' : node ? node.name : parts[i - 1], path: p });
  }
  $('uploadCrumbs').innerHTML = crumbs.map((c, i) => i < crumbs.length - 1
    ? `<button type="button" data-upload-dir="${esc(c.path)}">${esc(c.name)}</button><span class="sep">/</span>`
    : `<span class="here">${esc(c.name)}</span>`).join('');
  data.dirs.sort((a, b) => nameCompare(a.name, b.name));
  list.innerHTML = data.dirs.length
    ? data.dirs.map((d) => `<li><button type="button" data-upload-dir="${esc(d.path)}"${d.path === upload.target ? ' class="current" aria-current="true"' : ''}>${ICON.folder}<span class="name">${esc(d.name)}</span>${d.count ? `<span class="num">${d.count}</span>` : ''}${ICON.chevron}</button></li>`).join('')
    : '<li class="move-empty">这里没有子分类，可以直接传到这里。</li>';
  $('uploadPickHere').disabled = !data.path;
  $('uploadPickHere').textContent = data.path ? `传到「${crumbs.at(-1).name}」` : '先选一个文件夹';
}

function openUpload(files, target) {
  if (!can('upload')) { toast('这个账号没有「上传」权限，请找管理员开通'); return; }
  if (!upload.running) upload.target = target || uploadDefaultTarget();
  $('uploadPicker').hidden = true;
  renderUploadTarget();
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
  const panel = $('uploadDialog').querySelector('.upload-panel');
  panel.classList.toggle('has-files', upload.files.length > 0);
  panel.classList.toggle('running', upload.running);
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
  const booth = $('uploadBooth').value.trim();
  upload.running = true;
  $('uploadPicker').hidden = true;
  renderUploadTarget();
  renderUploadList();
  $('uploadList').scrollIntoView({ block: 'nearest' }); // 窗口矮时也让队列露出来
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
  renderUploadTarget();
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
// 只认从页面外（电脑上）拖进来的文件：在页面里拖卡片时，Chrome / Edge 会把卡片的封面图也当成「文件」放进拖动数据，
// 不能当成上传。页面里开始的拖动从 dragstart 到 dragend 结束都记着（drag.inPage），放下时的处理顺序不影响判断。
function hasFiles(event) {
  return [...(event.dataTransfer?.types || [])].includes('Files') && !drag.inPage && !drag.ids;
}

function bindUpload() {
  document.addEventListener('dragstart', () => { drag.inPage = true; }, true);
  document.addEventListener('dragend', () => { setTimeout(() => { drag.inPage = false; }, 0); }, true);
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
  $('uploadTargetChange').addEventListener('click', () => {
    $('uploadPicker').hidden = false;
    // 从当前位置所在的那一层开始，当前位置高亮，同层的其他分类也能直接点
    const parent = upload.target.includes('/') ? upload.target.slice(0, upload.target.lastIndexOf('/')) : '';
    loadUploadDir(parent);
  });
  $('uploadPicker').addEventListener('click', (event) => {
    const dir = event.target.closest('[data-upload-dir]');
    if (dir) loadUploadDir(dir.dataset.uploadDir);
  });
  $('uploadPickCancel').addEventListener('click', () => { $('uploadPicker').hidden = true; });
  $('uploadPickHere').addEventListener('click', () => {
    if (!upload.picking) return;
    upload.target = upload.picking;
    $('uploadPicker').hidden = true;
    renderUploadTarget();
  });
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
