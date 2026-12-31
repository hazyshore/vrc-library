'use strict';
// 上传素材：选文件或把文件拖进页面，分块传到当前分类（拖到左侧某个分类上就传到那里）。
// 每块默认 8 MB，被反向代理拒绝（413）时自动减半；网络断了重试，重新打开页面后同一个文件接着传。
// 页面按 index.html 里的顺序依次加载 js/ 下的各个文件，它们共用同一个全局作用域。

// 一次可以传很多个素材：选的散文件按名字配对（同名的压缩包、预览图、下载说明算一个素材，规则和扫描一样），
// 选的或拖进来的文件夹整个算一个素材（里面的子文件夹原样保留）；每个素材可以各填一个商品链接。
// 传的过程中还可以接着添加，排在后面。
const upload = { files: [], groups: [], target: '', running: false, chunk: 8 << 20, stallTimeout: 90000, controlTimeout: 30000, ackTimeout: 10000, cancelTimeout: 10000 };

// 散文件能传的类型（和服务器 uploadExts 一致）；文件夹里另外允许 Unity 工程文件和常见贴图（解压开的商品）
const UPLOAD_EXTS = new Set(['.zip', '.rar', '.7z', '.unitypackage', '.vrca', '.vrcw', '.gz', '.tgz', '.tar', '.xz',
  '.jpg', '.jpeg', '.png', '.webp', '.gif', '.txt', '.url', '.md', '.html', '.htm', '.pdf']);
const UPLOAD_FOLDER_EXTS = new Set([...UPLOAD_EXTS, '.prefab', '.fbx', '.mat', '.meta', '.unity', '.anim', '.controller',
  '.overridecontroller', '.shader', '.cginc', '.hlsl', '.shadergraph', '.blend', '.vrm', '.asset', '.physicmaterial', '.cs', '.dll', '.mesh',
  '.psd', '.tga', '.tif', '.tiff', '.bmp', '.exr', '.hdr', '.json']);

function uploadDefaultTarget() {
  if (state.dir) return state.dir;
  const root = state.singleRoot ? '0' : '';
  const inbox = (state.tree?.children || []).flatMap((n) => (state.singleRoot ? n.children || [] : [n])).find((n) => /^(未整理|unsorted)$/i.test(n.name));
  return inbox ? inbox.path : root || '0';
}

// 上传位置：显示成「多模型适配衣服 FullSet / 护士、警察」，点「更改」逐层选分类文件夹（和「移动到…」一样，不列商品文件夹）
function renderUploadTarget() {
  const pending = upload.files.filter(f => uploadCancelable(f));
  const group = pending[0]?.group;
  const itemTarget = group?.append && pending.every(f => f.group === group);
  $('uploadTargetPath').textContent = itemTarget ? group.title : pathLabel(upload.target);
  $('uploadTargetChange').hidden = upload.running || Boolean(itemTarget);
}

function loadUploadDir(path) {
  return loadCategoryDestination({list:$('uploadDirList'), crumbs:$('uploadCrumbs'), confirm:$('uploadPickHere'),
    attr:'data-upload-dir', action:uiText('确认上传位置'), select:p => { upload.picking = p; } }, path);
}

function openUpload(files, target) {
  if (!can('upload')) { toast(uiText('这个账号没有「上传」权限，请找管理员开通')); return; }
  closeNetdisk(null);
  if (!upload.running) upload.notice = false; // 看过了：按钮回到平常的样子
  if (!upload.running) upload.target = target || uploadDefaultTarget();
  $('uploadPicker').hidden = true;
  $('uploadDialog').hidden = false;
  if (files && files.length) addUploadFiles(files);
  renderUploadList();
}

// 上传新版本（replace.go）：只选一个压缩包，不能传文件夹；进上传队列，进度、取消、重试都和普通上传一样。
function canReplace(item) {
  return can('upload') && deleteOn() && !isGuestUser() && !(item.parts && item.parts.length) && !['extracted', 'pack', 'image'].includes(item.kind) && Boolean(item.files?.length);
}

function canAppendUpload(item) {
  return can('upload') && !isGuestUser() && !item.parts?.length && (!['pair', 'image'].includes(item.kind) || can('organize'));
}

function canUploadVersion(item) {
  return canAppendUpload(item) || (canReplace(item) && item.files.some(f => !isProductImage(f)));
}

function showUploadVersion(item, anchor) {
  const rect = anchor.getBoundingClientRect();
  const menu = rows => showMenu(rows, rect.left, rect.bottom + 4, anchor);
  const rows = [];
  if (canAppendUpload(item)) rows.push({ label: uiText('添加文件…'), icon: 'folderAdd', run: () => openAppendUpload(item) });
  const files = canReplace(item) ? item.files.filter(f => !isProductImage(f)) : [];
  if (files.length) rows.push({ label: uiText('替换旧文件…'), icon: 'replace', run: () => {
    if (files.length === 1) pickReplace(item, files[0].n);
    else menu(files.map(f => ({ label: f.n, icon: 'replace', run: () => pickReplace(item, f.n) })));
  } });
  if (rows.length) menu(rows);
}

// 补传先独立暂存，确认之前不影响正在运行的上传，也不改变普通上传的目标分类。
let appendDraft = null;

function openAppendUpload(item) {
  appendDraft = { id: item.id, files: [] };
  $('appendUploadTarget').textContent = shownTitle(item);
  $('appendUploadHelp').textContent = ['pair', 'image'].includes(item.kind)
    ? uiText('上传时会在当前分类下创建素材文件夹，将原有文件和新增文件放在一起，保留原文件。')
    : uiText('文件会添加到这个素材中，原有文件会保留。');
  $('appendUploadInput').value = '';
  renderAppendUpload();
  $('appendUploadDialog').showModal();
}

function renderAppendUpload(message = '') {
  const { files } = appendDraft;
  $('appendUploadStatus').textContent = message;
  $('appendUploadList').innerHTML = files.map((file, i) => uiMarkup`<li class="upload-row">
    <span class="name" title="${esc(file.name)}">${esc(file.name)}</span>
    <span class="size">${formatSize(file.size)}</span>
    <button type="button" class="text-btn" data-append-remove="${i}" aria-label="移除 ${esc(file.name)}">移除</button>
  </li>`).join('');
  $('appendUploadCount').textContent = files.length ? uiText`${files.length} 个文件 · ${formatSize(files.reduce((sum, f) => sum + f.size, 0))}` : '';
  $('appendUploadStart').disabled = !files.length;
  appendDraft.start = !upload.running && !upload.files.some(f => f.status === 'wait');
  $('appendUploadStart').textContent = appendDraft.start ? uiText('开始上传') : uiText('加入上传队列');
}

function addAppendFiles(files, folders = 0) {
  if (!appendDraft || !$('appendUploadDialog').open) return;
  const notes = [];
  if (folders) notes.push(uiText('请打开文件夹后拖入其中的文件'));
  let skipped = 0;
  for (const file of files) {
    if (!file.size || uploadSkipped(file.name) || !UPLOAD_EXTS.has(uploadExt(file.name))) {
      skipped++;
    } else if (!appendDraft.files.includes(file)) {
      appendDraft.files.push(file);
    }
  }
  if (skipped) notes.push(uiText`已跳过 ${skipped} 个空文件或不支持的文件`);
  renderAppendUpload(notes.join('。'));
}

function submitAppendUpload() {
  if (!appendDraft || !$('appendUploadDialog').open) return;
  const { id, files } = appendDraft;
  const item = state.detail;
  if (item?.id !== id || !canAppendUpload(item)) {
    $('appendUploadStatus').textContent = uiText('素材或上传权限已变化，请重新打开素材。');
    return;
  }
  const pending = upload.files.filter(f => f.group.append && f.item === item.id && uploadCancelable(f));
  const added = files.filter(file => !pending.some(f => f.file === file));
  if (!added.length) { $('appendUploadStatus').textContent = uiText('所选文件已经在上传队列里'); return; }
  const start = appendDraft.start && !upload.running && !upload.files.some(f => f.status === 'wait');
  const group = { title: shownTitle(item), append: true, booth: '', open: true, files: [] };
  for (const file of added) {
    const f = { file, dir: '', group, status: 'wait', received: 0, error: '', inRun: upload.running, item: item.id };
    group.files.push(f);
    upload.files.push(f);
  }
  upload.groups.push(group);
  $('appendUploadDialog').close();
  closeDetail();
  openUpload(null, upload.target);
  if (start) void startUpload(false);
}

function pickReplace(item, name) {
  if (!name) { toast(uiText('这个素材有多个压缩包：在下面的文件列表里点要换的那个')); return; }
  upload.replacing = { item, name };
  $('replaceInput').click();
}

function replaceProblem(file) {
  if (!file.size) return uiText('这是个空文件');
  if (/\.(part\d+\.rar|(7z|zip|rar)\.\d{3})$/i.test(file.name)) return uiText('分卷压缩包不能用「上传新版本」：请先合成一个文件，或走普通上传');
  if (!/\.(zip|rar|7z|unitypackage|vrca|vrcw|gz|tgz|tar|xz)$/i.test(file.name)) return uiText('新版本要是压缩包或 unitypackage');
  return '';
}

function startReplace(item, name, file) {
  const problem = replaceProblem(file);
  if (problem) { toast(problem); return; }
  const volume = /\.(part\d+\.rar|(7z|zip|rar)\.\d{3})$/i.test(name) ? uiText('（同一组分卷一起换）') : '';
  if (!confirm(uiText`用「${file.name}」替换「${name}」${volume}？\n\n旧文件进回收站，可以恢复。收藏和 BOOTH 绑定会保留，这个素材会排到最新入库。`)) return;
  closeDetail();
  openUpload();
  const group = { key: 'r:' + item.id, title: shownTitle(item), folder: false, booth: '', hint: '', replace: name, files: [] };
  const f = { file, dir: '', group, status: 'wait', received: 0, error: '', inRun: upload.running, item: item.id, oldFile: name };
  group.files.push(f);
  upload.groups.push(group);
  upload.files.push(f);
  renderUploadList();
  if (!upload.running) startUpload();
}

function closeUpload() {
  closeNetdisk(null);
  $('uploadDialog').hidden = true;
  if (!upload.running) {
    upload.files = upload.files.filter((f) => f.status !== 'done');
    upload.groups = upload.groups.filter((g) => upload.files.some((f) => f.group === g));
  }
  renderUploadList(); // 后台还在传时，右下角的进度跟着出现
}

// 扫描配对用的主体名（scan.go pairStem 的简化版）：「X.part1.rar」「X-下载说明.txt」「X [BOOTH-02].jpg」都归到 X
function uploadStem(name) {
  let stem = name.replace(/\.[^.]+$/, '');
  if (/\.(gz|xz)$/i.test(name)) stem = stem.replace(/\.tar$/i, '');
  stem = stem.replace(/-下载说明$/, '').replace(/\s\[BOOTH-\d+\]$/i, '').replace(/\s\(\d+\)$/, '');
  for (let i = 0; i < 2; i++) stem = stem.replace(/\.(part\d+|7z|zip|rar|\d{3})$/i, '');
  return stem.trim();
}

function uploadExt(name) {
  let ext = (name.match(/\.[^.]+$/) || [''])[0].toLowerCase();
  if (/^\.\d+$/.test(ext)) ext = (name.replace(/\.[^.]+$/, '').match(/\.[^.]+$/) || [''])[0].toLowerCase(); // 分卷 .7z.001
  return ext;
}

function uploadSkipped(name) {
  return /^[.@#]/.test(name) || ['thumbs.db', 'desktop.ini', '$recycle.bin'].includes(name.toLowerCase());
}

// 文件名里的 Booth 商品号（「8866539 VENUS2026」「Booth-8866539-01」「[8866539]」）：提示会自动识别
const uploadDateID = /^(19|20)\d\d(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])$/;
function uploadBoothHint(name) {
  const m = name.match(/^[\[【(（#]?(?:booth[-_ #]?)?(\d{5,8})(?:\D|$)/i) || name.match(/booth[-_ #]?(?:id)?[-_ #:]?(\d{4,9})(?:\D|$)/i);
  return m && !uploadDateID.test(m[1]) ? m[1] : '';
}

// 同一次选中的压缩包与纯商品号封面保留原文件名，用商品目录把对应关系带到 NAS。
function numberedCoverUploadDir(entries) {
  if (entries.length !== 2) return '';
  const files = entries.map(entry => entry instanceof File ? entry : entry.file);
  if (entries.some((entry, i) => entry.rel?.includes('/') || files[i].webkitRelativePath ||
      !files[i].size || uploadSkipped(files[i].name))) return '';
  const cover = files.find(f => /^\d{4,9}\.(png|jpe?g|webp|gif)$/i.test(f.name));
  if (!cover) return '';
  const archive = files.find(f => /\.(zip|rar|7z|unitypackage|vrca|vrcw|tar|gz|tgz|xz|(?:zip|rar|7z)\.\d{3})$/i.test(f.name));
  if (!archive) return '';
  const id = uploadStem(cover.name);
  if (uploadDateID.test(id)) return '';
  const title = uploadStem(archive.name);
  const archiveID = uploadBoothHint(title);
  if (archiveID && archiveID !== id) return '';
  if (title === id && archiveID === id) return ''; // 已是普通同名配对
  const prefix = 'BOOTH-' + id;
  const dir = (archiveID === id ? title : prefix + ' ' + title).replace(/[<>:"/\\|?*\x00-\x1f]/g, ' ').trim().replace(/[. ]+$/, '');
  return new TextEncoder().encode(dir).length <= 200 && !uploadSkipped(dir) ? dir : prefix;
}

// list：File，或 { file, rel }（rel 是从选的 / 拖进来的文件夹开始的相对路径「Folder/sub/x.png」）
function addUploadFiles(list) {
  const skipped = new Map();
  const entries = Array.from(list);
  const pairedDir = numberedCoverUploadDir(entries);
  for (const entry of entries) {
    const file = entry instanceof File ? entry : entry.file;
    const rel = pairedDir ? pairedDir + '/' + file.name : (entry instanceof File ? file.webkitRelativePath : entry.rel) || '';
    const parts = rel.split('/').filter(Boolean);
    const dir = parts.length > 1 ? parts.slice(0, -1).join('/') : '';
    if (uploadSkipped(file.name) || parts.slice(0, -1).some(uploadSkipped)) continue; // 系统文件、隐藏文件夹：不提示，直接略过
    const ext = uploadExt(file.name);
    if (!(dir ? UPLOAD_FOLDER_EXTS : UPLOAD_EXTS).has(ext) || !file.size) {
      const why = file.size ? ext || uiText('无扩展名') : uiText('空文件');
      skipped.set(why, (skipped.get(why) || 0) + 1);
      continue;
    }
    const same = (f) => f.dir === dir && f.file === file;
    if (upload.files.some((f) => same(f) && f.status !== 'done' && f.status !== 'cancel')) continue;
    if (upload.files.some((f) => same(f) && f.status === 'cancel' && (f.cancelPending || f.cancelError))) {
      toast(uiText`「${file.name}」仍在确认取消，请稍后添加；未确认时可点「重试取消」`);
      continue;
    }
    const key = dir ? 'd:' + parts[0] : 'f:' + uploadStem(file.name).toLowerCase();
    let group = upload.groups.find((g) => g.key === key && g.files.some((f) => f.status === 'wait' || f.status === 'error'));
    if (!group) {
      const title = dir ? parts[0] : uploadStem(file.name) || file.name;
      group = { key, title, folder: Boolean(dir), booth: '', hint: uploadBoothHint(title), files: [] };
      upload.groups.push(group);
    }
    const f = { file, dir, group, status: 'wait', received: 0, error: '', inRun: upload.running };
    group.files.push(f);
    upload.files.push(f);
  }
  if (skipped.size) {
    const n = [...skipped.values()].reduce((a, b) => a + b, 0);
    toast(uiText`跳过了 ${n} 个不能上传的文件（${[...skipped.keys()].slice(0, 5).join('、')}）`);
  }
  renderUploadList();
}

function groupStatus(g) {
  const files = g.files.filter((f) => f.status !== 'cancel');
  if (!files.length) return 'cancel';
  if (files.some((f) => f.status === 'run')) return 'run';
  if (files.some((f) => f.status === 'error')) return 'error';
  if (files.every((f) => f.status === 'done')) return 'done';
  return files.some((f) => f.status === 'done') ? 'run' : 'wait';
}

function groupProgress(g) {
  const files = g.files.filter((f) => f.status !== 'cancel');
  const total = files.reduce((sum, f) => sum + f.file.size, 0);
  const sent = files.reduce((sum, f) => sum + (f.status === 'done' ? f.file.size : Math.min(f.file.size, f.received + (f.sending || 0))), 0);
  return { total, sent, pct: total ? Math.min(files.every(f => f.status === 'done') ? 100 : 99, Math.floor((sent / total) * 100)) : 0 };
}

function groupStateLabel(g) {
  const st = groupStatus(g);
  const errors = g.files.filter((f) => f.status === 'error');
  if (st === 'run') return g.files.find(f => f.status === 'run')?.phase || `${groupProgress(g).pct}%`;
  if (st === 'error') return errors.length === 1 ? errors[0].error : uiText`${errors.length} 个文件失败：${errors[0].error}`;
  if (st === 'done') {
    if (g.files.some(f => f.cancelTooLate)) return uiText('完成（取消前已上传）');
    if (g.replace && !g.files.every(f => f.existed)) return uiText('完成，旧文件已进回收站');
    const renamed = g.files.filter((f) => f.renamed);
    const existed = g.files.filter((f) => f.existed).length;
    if (existed === g.files.length) return uiText('已存在，已跳过');
    return `${g.append ? uiText('已添加') : uiText('完成')}${existed ? uiText`（${existed} 个重复文件已跳过）` : ''}${renamed.length === 1 && g.files.length === 1 ? uiText`（改名为 ${renamed[0].renamed}）` : renamed.length ? uiText`（${renamed.length} 个同名改名）` : ''}`;
  }
  if (st === 'cancel' && g.files.some((f) => f.cancelPending)) return uiText('取消中…');
  if (st === 'cancel' && g.files.some((f) => f.cancelError)) return uiText('已停止，取消待确认');
  return { wait: uiText('等待'), cancel: uiText('已取消') }[st];
}

function fileStateLabel(f) {
  const pct = f.file.size ? Math.min(99, Math.floor(((f.received + (f.sending || 0)) / f.file.size) * 100)) : 0;
  if (f.status === 'cancel' && f.cancelPending) return uiText('取消中…');
  if (f.status === 'cancel' && f.cancelError) return uiText('已停止，取消待确认');
  if (f.status === 'done' && f.cancelTooLate) return uiText('已完成（取消前已上传）');
  return { wait: uiText('等待'), run: f.phase || `${pct}%`, done: f.existed ? uiText('已存在，跳过') : f.renamed ? uiText`完成（改名为 ${f.renamed}）` : uiText('完成'), error: f.error, cancel: uiText('已取消') }[f.status];
}

function renderUploadDuplicates(group) {
  const duplicates = group.files.filter(f => f.duplicate && upload.files.includes(f));
  if (!duplicates.length) return '';
  return `<ul class="upload-duplicates">${duplicates.map(f => {
    const { target, elsewhere } = f.duplicate;
    const locations = target ? [target] : elsewhere;
    const places = locations.map(m => `${pathLabel(m.path)} / ${m.name}`).join('、');
    return `<li><div><b>${esc(f.file.name)}</b><span>${target ? uiText('已存在') : uiText('其他位置已有副本')} · ${esc(places)}</span></div>
      ${target ? '' : uiMarkup`<button class="text-btn" type="button" data-upload-keep="${upload.files.indexOf(f)}">仍然上传</button>`}</li>`;
  }).join('')}</ul>`;
}

// 整个列表重画（加 / 删文件、状态变化时）；正在填的 BOOTH 链接输入框保持焦点
function renderUploadList() {
  renderUploadTarget();
  const list = $('uploadList');
  const panel = $('uploadDialog').querySelector('.upload-panel');
  panel.classList.toggle('has-files', upload.files.length > 0);
  panel.classList.toggle('running', upload.running);
  const active = document.activeElement;
  const focusKey = active && active.dataset && active.dataset.groupBooth !== undefined ? active.dataset.groupBooth : null;
  const caret = focusKey !== null ? active.selectionStart : 0;
  list.innerHTML = upload.groups.map((g, i) => {
    const st = groupStatus(g);
    const { total, pct } = groupProgress(g);
    const editable = st === 'wait' || st === 'error';
    const files = g.files;
    const many = files.length > 1;
    const displaySize = files.reduce((sum, f) => sum + f.file.size, 0);
    return `<li class="upload-row upload-group ${st}" data-group-index="${i}">
      <span class="name" title="${esc(g.folder ? g.title + '/' : g.title)}">${g.folder ? ICON.folder : ''}${esc(g.title)}</span>
      <span class="size">${many ? uiText`${files.length} 个文件 · ` : ''}${formatSize(displaySize)}</span>
      <span class="state" data-group-state="${i}">${esc(groupStateLabel(g))}</span>
      ${editable && !g.files.some((f) => f.status === 'run' || f.status === 'done') ? uiMarkup`<button class="text-btn" type="button" data-upload-remove="${i}">移除</button>` : files.some(f => uploadCancelable(f) || f.cancelError) ? `<button class="text-btn upload-stop" type="button" data-upload-cancel-group="${i}">${st === 'cancel' ? uiText('重试取消') : many ? uiText('取消此素材') : uiText('取消此项')}</button>` : ''}
      <span class="bar"><i data-group-bar="${i}" style="width:${st === 'done' ? 100 : pct}%"></i></span>
      ${g.inboxMatch ? `<span class="upload-gnote">${esc(g.inboxMatch)}</span>` : ''}
      ${renderUploadDuplicates(g)}
      ${g.append ? `<span class="upload-gnote">${many ? uiText('添加到此素材') : uiText`添加 ${esc(files[0].file.name)}`}</span>` : g.replace ? uiMarkup`<span class="upload-gnote" title="${esc(g.files[0].file.name)}">替换 ${esc(g.replace)}</span>` : editable && can('booth') ? `<input title="BOOTH、Gumroad、Payhip、Jinxxy、itch.io" class="upload-gbooth" data-group-booth="${i}" type="text" value="${esc(g.booth)}" placeholder="${g.hint ? uiText`商品链接（选填，名字里的 #${esc(g.hint)} 会自动识别）` : uiText('商品链接 / BOOTH 商品号（选填）')}" autocomplete="off" spellcheck="false">` : g.booth ? uiMarkup`<span class="upload-gnote">绑定 ${esc(g.booth)}</span>` : ''}
      ${many ? uiMarkup`<details class="upload-files"${g.open ? ' open' : ''} data-group-files="${i}"><summary>查看 ${files.length} 个文件</summary><ul>${files.map((f) => `<li class="${f.status}"><span class="name" title="${esc(f.dir ? f.dir + '/' + f.file.name : f.file.name)}">${esc(f.dir ? f.dir.split('/').slice(1).concat(f.file.name).join('/') : f.file.name)}</span><span class="size">${formatSize(f.file.size)}</span><span class="state" data-file-state="${upload.files.indexOf(f)}">${esc(fileStateLabel(f))}</span>${uploadCancelable(f) || f.cancelError ? uiMarkup`<button class="text-btn upload-stop" type="button" data-upload-cancel-file="${upload.files.indexOf(f)}" aria-label="取消 ${esc(f.file.name)}">${f.cancelError ? uiText('重试取消') : uiText('取消')}</button>` : '<span></span>'}</li>`).join('')}</ul></details>` : ''}
    </li>`;
  }).join('') || uiMarkup('<li class="upload-empty">还没有选文件</li>');
  if (focusKey !== null) {
    const input = list.querySelector(`[data-group-booth="${focusKey}"]`);
    if (input) { input.focus(); input.setSelectionRange(caret, caret); }
  }
  const waiting = upload.groups.filter((g) => ['wait', 'error'].includes(groupStatus(g))).length;
  $('uploadStart').disabled = upload.running || !waiting;
  $('uploadStart').textContent = upload.running ? uiText('上传中…') : waiting ? uiText`开始上传 ${waiting} 个素材` : uiText('开始上传');
  $('uploadCancel').disabled = !upload.files.some(f => uploadCancelable(f) || f.cancelError);
  renderUploadProgress();
}

// 传的过程中只更新进度数字和进度条（不重画列表，免得打断正在填的 BOOTH 链接）
function renderUploadRow(f) {
  const i = upload.groups.indexOf(f.group);
  const bar = document.querySelector(`[data-group-bar="${i}"]`);
  if (bar) bar.style.width = `${groupProgress(f.group).pct}%`;
  const state = document.querySelector(`[data-group-state="${i}"]`);
  if (state) state.textContent = groupStateLabel(f.group);
  const fileState = document.querySelector(`[data-file-state="${upload.files.indexOf(f)}"]`);
  if (fileState) fileState.textContent = fileStateLabel(f);
  renderUploadProgress();
}

// 窗口关着、在后台传的时候也看得到：「上传」按钮填进度条并显示百分比，右下角浮一个进度（按钮滚出视野时也在），
// 浏览器标签页标题前面也带上百分比。传完显示一会儿「已上传」，有失败的一直标红直到打开窗口看。
function renderUploadProgress() {
  const btn = $('uploadBtn');
  const float = $('uploadFloat');
  const batch = upload.files.filter((f) => f.inRun && f.status !== 'cancel');
  const total = batch.reduce((sum, f) => sum + f.file.size, 0);
  const sent = batch.reduce((sum, f) => sum + (f.status === 'done' ? f.file.size : Math.min(f.file.size, f.received + (f.sending || 0))), 0);
  const pct = total ? Math.min(batch.every(f => f.status === 'done') ? 100 : 99, Math.floor((sent / total) * 100)) : 0;
  const progressText = batch.find(f => f.status === 'run')?.phase || `${pct}%`;
  const failed = upload.files.filter((f) => f.status === 'error').length;
  const finished = batch.filter((f) => f.status === 'done').length;
  let text = uiText('上传');
  let mode = '';
  if (upload.running) {
    mode = 'uploading';
    text = uiText`上传中 · ${progressText}`;
  } else if (failed && upload.notice) {
    mode = 'failed';
    text = uiText`${failed} 个失败`;
  } else if (upload.notice) {
    mode = 'done';
    text = upload.skippedOnly ? uiText('已跳过重复项') : uiText('已上传');
  }
  btn.classList.toggle('uploading', mode === 'uploading');
  btn.classList.toggle('upload-done', mode === 'done');
  btn.classList.toggle('upload-failed', mode === 'failed');
  btn.style.setProperty('--p', `${pct}%`);
  $('uploadBtnText').textContent = text;
  btn.title = mode === 'uploading'
    ? uiText`${progressText} · 已完成 ${finished} / ${batch.length} 个文件，${formatSize(sent)} / ${formatSize(total)}。点开查看`
    : mode === 'failed' ? uiText('有文件没传成功，点开查看原因') : uiText('上传素材到当前分类（也可以直接把文件拖进页面）');
  float.hidden = !mode || !$('uploadDialog').hidden;
  float.className = `upload-float ${mode}`;
  float.style.setProperty('--p', `${pct * 3.6}deg`);
  $('uploadFloatText').textContent = mode === 'uploading' ? `${progressText} · ${Math.min(finished + 1, batch.length)}/${batch.length}` : text;
  float.title = btn.title;
  if (!renderUploadProgress.title) renderUploadProgress.title = document.title;
  document.title = mode === 'uploading' ? `↑${pct}% ${renderUploadProgress.title}` : renderUploadProgress.title;
}

function uploadCancelable(f) { return ['wait', 'run', 'error'].includes(f.status); }
function uploadAborted() { return new DOMException(uiText('已取消'), 'AbortError'); }
function uploadCheck(f) { if (f.status === 'cancel' || f.controller?.signal.aborted) throw uploadAborted(); }
function uploadAbortable(work, signal) {
  if (signal?.aborted) return Promise.reject(uploadAborted());
  if (!signal) return work;
  return new Promise((resolve, reject) => {
    const abort = () => reject(uploadAborted());
    signal.addEventListener('abort', abort, { once: true });
    Promise.resolve(work).then(resolve, reject).finally(() => signal.removeEventListener('abort', abort));
  });
}
function uploadDelay(ms, signal) {
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(uploadAborted()); return; }
    const abort = () => { clearTimeout(timer); signal.removeEventListener('abort', abort); reject(uploadAborted()); };
    const timer = setTimeout(() => { signal.removeEventListener('abort', abort); resolve(); }, ms);
    signal.addEventListener('abort', abort, { once: true });
  });
}
async function uploadPost(path, body, signal, timeout = upload.controlTimeout) {
  const controller = new AbortController();
  const abort = () => controller.abort();
  signal?.addEventListener('abort', abort, { once: true });
  let expired = false;
  const timer = setTimeout(() => { expired = true; controller.abort(); }, timeout);
  try {
    if (signal?.aborted) controller.abort();
    const work = (async () => {
      const response = await fetch(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body), signal: controller.signal });
      const data = await response.json().catch(() => ({}));
      if (!response.ok) throw Object.assign(new Error(data.error || uiText`请求失败（${response.status}）`), { status: response.status, data });
      return data;
    })();
    return await uploadAbortable(work, controller.signal);
  } catch (error) {
    if (signal?.aborted) throw uploadAborted();
    if (expired) throw new Error(uiText('上传请求长时间没有响应，稍后可重试'));
    throw error;
  } finally { clearTimeout(timer); signal?.removeEventListener('abort', abort); }
}
function uploadRetryable(error) { return error.data?.retryable !== false && (!error.status || error.status === 409 || error.status === 408 || error.status === 429 || (error.status >= 500 && error.status !== 507)); }

async function checkUploadReceipt(f) {
  f.phase = uiText('核对服务器回执');
  renderUploadRow(f);
  try {
    return await uploadPost('api/upload/status', { id: f.id }, f.controller.signal, upload.ackTimeout);
  } catch {
    uploadCheck(f);
    return null; // 查询也断线时，沿用原上传编号重试。
  }
}

async function uploadControl(f, path, body) {
  const finishing = path === 'api/upload/finish';
  for (let failures = 0; ; failures++) {
    uploadCheck(f);
    try {
      if (finishing) {
        f.phase = uiText('正在保存到素材库');
        renderUploadRow(f);
      }
      const reply = await uploadPost(path, body, f.controller.signal, finishing ? upload.ackTimeout : upload.controlTimeout);
      if (finishing && !reply.completed) throw new Error(uiText('未收到保存回执'));
      return reply;
    } catch (error) {
      uploadCheck(f);
      if (finishing && (error.status === 404 || (error.status === 409 && Number.isSafeInteger(error.data?.received)))) {
        f.finishing = false;
        throw error;
      }
      if (!uploadRetryable(error)) throw error;
      if (finishing) {
        const receipt = await checkUploadReceipt(f);
        if (receipt?.completed) return receipt;
      }
      if (failures >= 5) throw error;
      f.phase = uiText`等待重试（${failures + 1}/5）`;
      renderUploadRow(f);
      await uploadDelay(1000 * (failures + 1), f.controller.signal);
    }
  }
}

async function uploadDigest(f) {
  if (f.digest) return f.digest;
  const { file, controller } = f;
  const signal = controller.signal;
  const worker = new Worker('js/upload-hash.js');
  const hash = (message, transfer = []) => uploadAbortable(new Promise((resolve, reject) => {
    worker.onmessage = ({ data }) => {
      if (data.error) reject(new Error(data.error));
      else if (data.bytes !== undefined) {
        f.phase = uiText`正在核对文件内容 ${Math.floor(data.bytes * 100 / file.size)}%`;
        renderUploadRow(f);
      } else resolve(data);
    };
    worker.onerror = () => reject(new Error(uiText('无法核对文件内容')));
    worker.postMessage(message, transfer);
  }), signal);
  try {
    if (!file.inboxRead) {
      f.digest = (await hash({ file })).sha256;
    } else {
      const chunkSize = 4 << 20;
      for (let offset = 0; offset < file.size; offset += chunkSize) {
        uploadCheck(f);
        const end = Math.min(offset + chunkSize, file.size);
        const bytes = await (await file.inboxRead(offset, end, signal)).arrayBuffer();
        const data = await hash({ chunk: bytes, last: end === file.size }, [bytes]);
        if (data.sha256) f.digest = data.sha256;
        f.phase = uiText`正在核对文件内容 ${Math.floor(end * 100 / file.size)}%`;
        renderUploadRow(f);
      }
    }
    return f.digest;
  } finally {
    worker.terminate();
  }
}

async function checkUploadDuplicate(f, request) {
  f.phase = uiText('正在核对素材库中的副本');
  renderUploadRow(f);
  let pending = '';
  try {
    let reply = await uploadControl(f, 'api/upload/check', { ...request, keep: Boolean(f.keepDuplicate) });
    while (reply.id) {
      pending = reply.id;
      await uploadDelay(400, f.controller.signal);
      reply = await uploadControl(f, 'api/upload/check', { id: pending });
    }
    uploadCheck(f);
    if (reply.target || reply.elsewhere?.length) {
      f.duplicate = reply;
      f.existed = true;
      if (f.id) await cleanupCanceledUpload(f);
      return true;
    }
    return false;
  } finally {
    if (pending && f.controller.signal.aborted) {
      void uploadPost('api/upload/check', { id: pending, cancel: true }, null, upload.cancelTimeout).catch(() => {});
    }
  }
}
// 看实际上传进度判断卡住，而不是给慢速网络定一个总时限。
function uploadChunk(f, blob) {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest(), signal = f.controller.signal;
    let timer, settled = false, stalled = false;
    const cleanup = () => { clearTimeout(timer); signal.removeEventListener('abort', abort); f.sending = 0; };
    const end = (error, value) => { if (settled) return; settled = true; cleanup(); error ? reject(error) : resolve(value); };
    const abort = () => { xhr.abort(); end(uploadAborted()); };
    const activity = () => { clearTimeout(timer); timer = setTimeout(() => { stalled = true; xhr.abort(); end(new Error(uiText('上传长时间没有进展，稍后可重试'))); }, f.sending === blob.size ? upload.ackTimeout : upload.stallTimeout); };
    if (signal.aborted) { end(uploadAborted()); return; }
    xhr.open('PUT', `api/upload/chunk?id=${encodeURIComponent(f.id)}&offset=${f.received}`);
    xhr.setRequestHeader('X-VRC-Request', '1');
    f.phase = '';
    const sent = bytes => {
      if (settled || bytes <= (f.sending || 0)) return;
      f.sending = Math.min(blob.size, bytes);
      if (f.sending === blob.size && f.received + blob.size === f.file.size) f.phase = uiText('等待服务器确认接收');
      activity(); renderUploadRow(f);
    };
    xhr.upload.onprogress = event => sent(event.loaded);
    xhr.upload.onload = () => sent(blob.size);
    xhr.onprogress = activity;
    xhr.onload = () => {
      if (xhr.status === 401) location.href = 'login';
      let data = {}; try { data = JSON.parse(xhr.responseText); } catch {}
      end(null, { ok: xhr.status >= 200 && xhr.status < 300, status: xhr.status, data });
    };
    xhr.onerror = () => end(new Error(uiText('上传连接中断')));
    xhr.onabort = () => end(signal.aborted ? uploadAborted() : new Error(stalled ? uiText('上传长时间没有进展，稍后可重试') : uiText('上传连接中断')));
    signal.addEventListener('abort', abort, { once: true });
    activity(); xhr.send(blob);
  });
}

// 传一个文件：开始（或接着上次的进度）→ 分块 → 完成。开始、分块、完成和重试等待共用这个文件的取消信号。
async function uploadOne(f, product) {
  const { file } = f;
  if (!f.finishing) {
    f.phase = uiText('正在核对文件内容');
    renderUploadRow(f);
    const sha256 = await uploadDigest(f);
    uploadCheck(f);
    const request = { target: upload.target, dir: f.dir, name: file.name, size: file.size, sha256, product, item: f.item, file: f.oldFile, append: f.group.append };
    if (await checkUploadDuplicate(f, request)) return;
    f.phase = uiText('正在开始上传');
    renderUploadRow(f);
    const begin = await uploadControl(f, 'api/upload/start', request);
    if (begin.id) f.id = begin.id;
    uploadCheck(f);
    if (begin.exists) { f.existed = true; f.committed = true; return; }
    f.received = begin.received || 0;
  }
  let failures = 0;
  while (f.received < file.size) {
    uploadCheck(f);
    const end = Math.min(file.size, f.received + upload.chunk);
    try {
      const chunk = file.inboxRead ? await file.inboxRead(f.received, end, f.controller.signal) : file.slice(f.received, end);
      const response = await uploadChunk(f, chunk);
      uploadCheck(f);
      const data = response.data;
      if (response.status === 413 && upload.chunk > (512 << 10)) { upload.chunk = Math.floor(upload.chunk / 2); continue; }
      if (response.status === 409 && Number.isSafeInteger(data.received) && data.received >= 0 && data.received <= file.size && data.received !== f.received) { f.received = data.received; continue; }
      if (!response.ok) throw Object.assign(new Error(data.error || uiText`上传失败（${response.status}）`), { status: response.status });
      if (!Number.isSafeInteger(data.received) || data.received <= f.received || data.received > file.size) throw new Error(uiText('服务器没有确认上传进度'));
      f.received = data.received;
      failures = 0;
    } catch (error) {
      uploadCheck(f);
      if (!uploadRetryable(error)) throw error;
      if (end === file.size) {
        const status = await checkUploadReceipt(f);
        if (status?.received === end) { f.received = end; break; }
      }
      if (++failures > 5) throw error;
      f.phase = uiText`等待重试（${failures}/5）`;
      renderUploadRow(f);
      await uploadDelay(1000 * failures, f.controller.signal);
    }
    renderUploadRow(f);
  }
  uploadCheck(f);
  f.finishing = true;
  const done = await uploadControl(f, 'api/upload/finish', { id: f.id });
  f.committed = true;
  f.existed = Boolean(done.exists);
  f.sourceWarning = done.sourceWarning;
  f.renamed = done.renamed ? done.name : '';
}

async function cleanupCanceledUpload(f) {
  if (!f.id) { f.cancelPending = false; return; }
  f.cancelPending = true; f.cancelError = '';
  try {
    const result = await uploadPost('api/upload/cancel', { id: f.id }, null, upload.cancelTimeout);
    if (result.completed && f.status === 'cancel') {
      f.status = 'done'; f.committed = true; f.cancelTooLate = true; f.received = f.file.size;
      f.renamed = result.renamed ? result.name : '';
      lastState = { ...(lastState || {}), scanning: true }; // 没算进这批的完成数，单独刷新一次列表
      setTimeout(refreshState, 4000);
    }
  } catch (error) { f.cancelError = error.message; }
  finally { f.cancelPending = false; renderUploadList(); }
}
function cancelUploadFile(f) {
  if (!f || (!uploadCancelable(f) && !f.cancelError)) return;
  f.status = 'cancel'; f.error = ''; f.sending = 0;
  f.controller?.abort();
  if (!upload.running && !upload.files.some(x => x.status === 'error' || x.status === 'done')) upload.notice = false;
  void cleanupCanceledUpload(f); // 不等取消确认，后面的队列继续传
}
function cancelUploadGroup(group) { if (!group) return; for (const f of group.files) cancelUploadFile(f); renderUploadList(); }

async function startUpload(retryErrors = true) {
  if (upload.running) return;
  upload.running = true;
  upload.notice = false;
  clearTimeout(upload.noticeTimer);
  for (const f of upload.files) {
    if (retryErrors && f.status === 'error') { f.status = 'wait'; f.error = ''; }
    f.inRun = f.status === 'wait';
  }
  $('uploadPicker').hidden = true;
  renderUploadList();
  $('uploadList').scrollIntoView({ block: 'nearest' }); // 窗口矮时也让队列露出来
  let ok = 0;
  let skipped = 0;
  const groups = new Set();
  let sourceWarning = '';
  // 每次取下一个还在等的文件：传的过程中新加进来的也会接着传
  for (let f; (f = upload.files.find((x) => x.status === 'wait'));) {
    f.status = 'run';
    f.phase = '';
    f.error = '';
    f.controller = new AbortController();
    f.duplicate = null;
    f.existed = false;
    f.committed = false; f.cancelError = ''; f.cancelPending = false;
    renderUploadList();
    try {
      await uploadOne(f, f.group.booth.trim());
      if (f.status === 'cancel' && !f.committed) continue;
      f.status = 'done';
      if (f.file.inboxDone && !f.duplicate?.elsewhere?.length) {
        try { await f.file.inboxDone(); } catch { toast(uiText('素材已入库，待入库列表未能同步，可手动忽略该项')); }
      }
      if (f.existed) { skipped++; continue; }
      ok++;
      groups.add(f.group);
      if (f.sourceWarning) sourceWarning = uiText('，商品未关联：') + f.sourceWarning;
    } catch (error) {
      if (f.committed) f.status = 'done';
      else if (f.status !== 'cancel') { f.status = 'error'; f.error = error.message; }
    }
    renderUploadList();
  }
  upload.running = false;
  // 传完的状态在按钮上留一会儿；有失败的一直留着，直到打开窗口
  upload.notice = ok > 0 || skipped > 0 || upload.files.some((f) => f.status === 'error');
  upload.skippedOnly = skipped > 0 && ok === 0;
  clearTimeout(upload.noticeTimer);
  if (!upload.files.some((f) => f.status === 'error')) upload.noticeTimer = setTimeout(() => { upload.notice = false; renderUploadProgress(); }, 6000);
  renderUploadList();
  companionReact(upload.files.some((f) => f.status === 'error') ? 'uploadFail' : ok ? 'uploadDone' : '');
  if (ok) {
    const alsoSkipped = skipped ? uiText`，跳过 ${skipped} 个重复文件` : '';
    if ([...groups].every(g => g.append)) {
      const destination = groups.size === 1 ? `「${groups.values().next().value.title}」` : uiText`${groups.size} 个素材`;
      toast(uiText`已向${destination}添加 ${ok} 个文件${alsoSkipped}`);
    } else {
      toast(uiText`已上传 ${groups.size} 个素材（${ok} 个文件）${alsoSkipped}${sourceWarning}`);
    }
    lastState = { ...(lastState || {}), scanning: true };
    setTimeout(refreshState, 4000);
  } else if (skipped) toast(uiText`已跳过 ${skipped} 个重复文件`);
}

function cancelUploads() {
  for (const f of upload.files) cancelUploadFile(f);
  renderUploadList();
}

// 从电脑上拖文件进页面：拖到左侧某个分类上就传到那个分类，否则传到当前分类
// 只认从页面外（电脑上）拖进来的文件：在页面里拖卡片时，Chrome / Edge 会把卡片的封面图也当成「文件」放进拖动数据，
// 不能当成上传。页面里开始的拖动从 dragstart 到 dragend 结束都记着（drag.inPage），放下时的处理顺序不影响判断。
function hasFiles(event) {
  return [...(event.dataTransfer?.types || [])].includes('Files') && !drag.inPage && !drag.ids;
}

// 拖进来的东西里有文件夹时，逐层读出里面的文件（带相对路径）；只有文件时直接用。
// webkitGetAsEntry 只能在 drop 事件里同步取，之后再慢慢读。
function droppedFiles(dt) {
  const entries = [...(dt.items || [])].map((item) => (item.kind === 'file' && item.webkitGetAsEntry ? item.webkitGetAsEntry() : null)).filter(Boolean);
  const files = [...dt.files];
  if (!entries.some((e) => e.isDirectory)) return Promise.resolve(files);
  const out = [];
  const walk = async (entry, prefix) => {
    if (entry.isFile) {
      const file = await new Promise((ok, fail) => entry.file(ok, fail));
      out.push(prefix ? { file, rel: prefix + file.name } : file);
      return;
    }
    const reader = entry.createReader();
    for (;;) {
      const batch = await new Promise((ok, fail) => reader.readEntries(ok, fail));
      if (!batch.length) break;
      for (const child of batch) await walk(child, prefix + entry.name + '/');
    }
  };
  return (async () => {
    for (const entry of entries) {
      try { await walk(entry, ''); } catch { toast(uiText`读不了「${entry.name}」里的文件`); }
    }
    return out;
  })();
}

function bindAppendUpload() {
  const dialog = $('appendUploadDialog');
  const zone = $('appendUploadZone');
  const input = $('appendUploadInput');
  zone.addEventListener('click', () => input.click());
  input.addEventListener('change', () => {
    addAppendFiles(input.files);
    input.value = '';
  });
  dialog.addEventListener('click', event => {
    if (event.target.closest('[data-close-append]')) dialog.close();
    const remove = event.target.closest('[data-append-remove]');
    if (remove) {
      appendDraft.files.splice(Number(remove.dataset.appendRemove), 1);
      renderAppendUpload();
    }
  });
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    zone.classList.remove('over');
    appendDraft = null;
    $('appendUploadList').replaceChildren();
  });
  $('appendUploadStart').addEventListener('click', submitAppendUpload);
  dialog.addEventListener('dragover', event => {
    if (!hasFiles(event)) return;
    event.preventDefault();
    event.stopPropagation();
    event.dataTransfer.dropEffect = 'copy';
    zone.classList.add('over');
  });
  dialog.addEventListener('dragleave', event => {
    if (!dialog.contains(event.relatedTarget)) zone.classList.remove('over');
  });
  dialog.addEventListener('drop', event => {
    event.preventDefault();
    event.stopPropagation();
    zone.classList.remove('over');
    if (!hasFiles(event)) return;
    // 补传只收散文件，不能像普通上传一样把文件夹展开为新素材。
    const items = [...event.dataTransfer.items].filter(item => item.kind === 'file');
    if (!items.length) { addAppendFiles(event.dataTransfer.files); return; }
    const files = [];
    let folders = 0;
    for (const item of items) {
      if (item.webkitGetAsEntry?.()?.isDirectory) { folders++; continue; }
      const file = item.getAsFile();
      if (file) files.push(file);
    }
    addAppendFiles(files, folders);
  });
}

function bindUpload() {
  bindAppendUpload();
  document.addEventListener('dragstart', () => { drag.inPage = true; }, true);
  document.addEventListener('dragend', () => { setTimeout(() => { drag.inPage = false; }, 0); }, true);
  $('uploadBtn').addEventListener('click', () => openUpload());
  $('uploadFloat').addEventListener('click', () => openUpload());
  $('uploadDialog').addEventListener('click', (event) => {
    if (event.target.closest('[data-close-upload]')) {
      if ($('netdiskPanel').hidden) closeUpload();
      else closeNetdisk();
      return;
    }
    const keep = event.target.closest('[data-upload-keep]');
    if (keep) {
      const file = upload.files[Number(keep.dataset.uploadKeep)];
      if (!file?.duplicate?.elsewhere?.length) return;
      file.keepDuplicate = true;
      file.duplicate = null;
      file.status = 'wait';
      file.inRun = upload.running;
      renderUploadList();
      if (!upload.running) void startUpload(false);
      return;
    }
    const remove = event.target.closest('[data-upload-remove]');
    if (remove) {
      const g = upload.groups[Number(remove.dataset.uploadRemove)];
      cancelUploadGroup(g);
      upload.groups = upload.groups.filter((x) => x !== g);
      upload.files = upload.files.filter((f) => f.group !== g);
      renderUploadList();
    }
    const cancelFile = event.target.closest('[data-upload-cancel-file]');
    if (cancelFile) { cancelUploadFile(upload.files[Number(cancelFile.dataset.uploadCancelFile)]); renderUploadList(); }
    const cancelGroup = event.target.closest('[data-upload-cancel-group]');
    if (cancelGroup) cancelUploadGroup(upload.groups[Number(cancelGroup.dataset.uploadCancelGroup)]);
  });
  $('uploadList').addEventListener('input', (event) => {
    const input = event.target.closest('[data-group-booth]');
    if (input) upload.groups[Number(input.dataset.groupBooth)].booth = input.value;
  });
  $('uploadList').addEventListener('toggle', (event) => {
    const box = event.target.closest('[data-group-files]');
    if (box) upload.groups[Number(box.dataset.groupFiles)].open = box.open;
  }, true);
  $('uploadPick').addEventListener('click', () => $('uploadInput').click());
  $('uploadPickFolder').addEventListener('click', () => $('uploadFolderInput').click());
  $('uploadInput').addEventListener('change', (event) => { addUploadFiles(event.target.files); event.target.value = ''; });
  $('uploadFolderInput').addEventListener('change', (event) => { addUploadFiles(event.target.files); event.target.value = ''; });
  $('uploadStart').addEventListener('click', () => startUpload());
  $('detail').addEventListener('click', (event) => {
    const version = event.target.closest('[data-upload-version]');
    if (version && state.detail) showUploadVersion(state.detail, version);
    const btn = event.target.closest('[data-replace-file]');
    if (btn && state.detail) pickReplace(state.detail, btn.dataset.replaceFile);
  });
  $('replaceInput').addEventListener('change', (event) => {
    const file = event.target.files[0], pick = upload.replacing;
    event.target.value = '';
    upload.replacing = null;
    if (file && pick) startReplace(pick.item, pick.name, file);
  });
  $('replaceInput').addEventListener('cancel', () => { upload.replacing = null; });
  $('uploadCancel').addEventListener('click', cancelUploads);
  $('uploadTargetChange').addEventListener('click', () => {
    $('uploadPicker').hidden = false;
    loadUploadDir(upload.target);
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
    droppedFiles(event.dataTransfer).then(addUploadFiles);
  });
  // 专用拖放区已接收的文件不再入队。选图弹窗内即使没对准投放区，也不应触发页面上传。
  const pageUploadBlocked = (event) => event.defaultPrevented || !$('partFindDialog').hidden ||
    !$('sourceDialog').hidden || !$('boardDialog').hidden || !$('settings').hidden || $('appendUploadDialog').open;
  document.addEventListener('dragover', (event) => {
    if (!hasFiles(event) || pageUploadBlocked(event) || !$('uploadDialog').hidden || !can('upload')) return;
    event.preventDefault();
    const node = event.target.closest?.('#tree [data-dir]');
    document.querySelectorAll('#tree .upload-over').forEach((n) => { if (n !== node) n.classList.remove('upload-over'); });
    if (node) node.classList.add('upload-over');
    document.body.classList.add('upload-dragging');
  });
  const clear = () => { document.body.classList.remove('upload-dragging'); document.querySelectorAll('#tree .upload-over').forEach((n) => n.classList.remove('upload-over')); };
  document.addEventListener('dragleave', (event) => { if (!event.relatedTarget) clear(); });
  document.addEventListener('drop', (event) => {
    if (!hasFiles(event)) return;
    clear();
    if (pageUploadBlocked(event)) { event.preventDefault(); return; }
    if (!$('uploadDialog').hidden || !can('upload')) return;
    event.preventDefault();
    const node = event.target.closest?.('#tree [data-dir]');
    const target = node && node.dataset.dir ? node.dataset.dir : undefined;
    droppedFiles(event.dataTransfer).then((files) => openUpload(files, target));
  });
  window.addEventListener('beforeunload', (event) => { if (upload.running) { event.preventDefault(); event.returnValue = ''; } });
}
