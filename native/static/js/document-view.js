'use strict';

let documentSession = null;
let pdfRuntime = null;
const PDF_RUNTIME_PATH = 'pdfjs/6.5.438/';

function documentKind(name) {
  return /\.(txt|pdf)$/i.exec(name)?.[1].toLowerCase() || '';
}

function closeDocumentViewer() {
  const session = documentSession;
  documentSession = null;
  if (session) {
    session.request.abort();
    session.render?.cancel();
    session.task?.destroy().catch(() => {});
  }
  $('documentPasswordInput').value = '';
  $('documentText').textContent = '';
  $('documentPdfPage').replaceChildren();
  if ($('documentViewer').open) $('documentViewer').close();
}

function renderDocumentText(session) {
  const bytes = session.bytes;
  if (!bytes) return;
  let encoding = $('documentEncoding').value;
  if (encoding === 'auto') {
    if (bytes[0] === 0xff && bytes[1] === 0xfe) encoding = 'utf-16le';
    else if (bytes[0] === 0xfe && bytes[1] === 0xff) encoding = 'utf-16be';
    else {
      try {
        new TextDecoder('utf-8', { fatal: true }).decode(bytes);
        encoding = 'utf-8';
      } catch {
        encoding = 'shift_jis';
      }
    }
  }
  const text = new TextDecoder(encoding).decode(bytes);
  $('documentText').textContent = text;
  $('documentText').hidden = !text;
  $('documentStatus').textContent = text ? '' : uiText('这个 TXT 文件没有内容');
}

async function loadDocumentText(session, url) {
  const response = await fetch(url, { signal: session.request.signal, cache: 'no-store' });
  if (!response.ok) throw Object.assign(new Error(uiText('TXT 读取失败')), { status: response.status });
  const bytes = new Uint8Array(await response.arrayBuffer());
  if (documentSession === session) {
    session.bytes = bytes;
    renderDocumentText(session);
  }
}

function setDocumentPage(session, number) {
  if (!session?.pdf || !Number.isInteger(number)) return;
  const total = session.pdf.numPages;
  const page = Math.min(total, Math.max(1, number));
  const changed = session.page !== page;
  session.page = page;
  $('documentPageNumber').value = page;
  $('documentPageNumber').max = total;
  $('documentPageTotal').textContent = '/ ' + total;
  $('documentPrev').disabled = page <= 1;
  $('documentNext').disabled = page >= total;
  if (changed) $('documentBody').scrollTop = 0;
  renderDocumentPage(session);
}

async function renderDocumentPage(session) {
  const holder = $('documentPdfPage');
  const body = $('documentBody');
  const sequence = ++session.pageSequence;
  session.render?.cancel();
  session.render = null;
  const current = () => documentSession === session && sequence === session.pageSequence;
  const zoom = $('documentZoom').value;
  session.width = body.clientWidth;
  try {
    const page = await session.pdf.getPage(session.page);
    if (!current()) return;
    const original = page.getViewport({ scale: 1 });
    const scale = zoom === 'fit' ? Math.max(1, session.width - 32) / original.width : Number(zoom);
    const viewport = page.getViewport({ scale });
    const ratio = Math.min(devicePixelRatio || 1, 2, 4096 / viewport.width, 4096 / viewport.height,
      Math.sqrt(8000000 / (viewport.width * viewport.height)));
    const canvas = document.createElement('canvas');
    canvas.width = Math.max(1, Math.floor(viewport.width * ratio));
    canvas.height = Math.max(1, Math.floor(viewport.height * ratio));
    canvas.style.width = viewport.width + 'px';
    canvas.style.height = viewport.height + 'px';
    canvas.setAttribute('role', 'img');
    canvas.setAttribute('aria-label', uiText('PDF 第 ') + session.page + uiText(' 页'));
    const task = page.render({ canvas, viewport, transform: [ratio, 0, 0, ratio, 0, 0] });
    session.render = task;
    await task.promise;
    if (!current()) return;
    page.cleanup();
    holder.replaceChildren(canvas);
    holder.hidden = false;
    $('documentStatus').textContent = '';
  } catch (error) {
    if (current() && error.name !== 'RenderingCancelledException') {
      holder.hidden = true;
      $('documentStatus').textContent = uiText('这一页无法显示，可以切换其他页或下载原文件。');
    }
  } finally {
    if (current()) session.render = null;
  }
}

async function loadDocumentPdf(session, url) {
  const base = new URL(PDF_RUNTIME_PATH, document.baseURI);
  pdfRuntime ||= import(new URL('pdf.min.mjs', base)).catch(error => {
    pdfRuntime = null;
    throw error;
  });
  const pdfjs = await pdfRuntime;
  if (documentSession !== session) return;
  pdfjs.GlobalWorkerOptions.workerSrc = new URL('pdf.worker.min.mjs', base).href;
  const task = pdfjs.getDocument({
    url: new URL(url, document.baseURI),
    cMapUrl: new URL('cmaps/', base).href,
    standardFontDataUrl: new URL('standard_fonts/', base).href,
    iccUrl: new URL('iccs/', base).href,
    wasmUrl: new URL('wasm/', base).href,
    enableXfa: false,
    enableWorkerRendering: false,
    maxImageSize: 32000000,
    canvasMaxAreaInBytes: 32000000,
  });
  session.task = task;
  task.onPassword = (provide, reason) => {
    if (documentSession !== session) return;
    session.password = provide;
    $('documentStatus').textContent = reason === pdfjs.PasswordResponses.INCORRECT_PASSWORD ? uiText('密码不正确，请重新输入。') : uiText('此 PDF 需要密码。');
    $('documentPassword').hidden = false;
    $('documentPasswordInput').focus();
  };
  const pdf = await task.promise;
  if (documentSession !== session) return;
  session.pdf = pdf;
  $('documentPdfTools').hidden = false;
  setDocumentPage(session, 1);
}

async function openDocumentViewer(item, name) {
  const kind = documentKind(name);
  if (!kind || !canDownload(item)) return;
  closeDocumentViewer();
  const session = { request: new AbortController(), pageSequence: 0 };
  documentSession = session;
  $('documentTitle').textContent = name.split('/').pop();
  $('documentTitle').title = name;
  $('documentDownload').href = rawURL(item, name, true);
  $('documentTextTools').hidden = kind !== 'txt';
  $('documentEncoding').value = 'auto';
  $('documentPdfTools').hidden = true;
  $('documentZoom').value = 'fit';
  $('documentText').hidden = true;
  $('documentPdfPage').hidden = true;
  $('documentPassword').hidden = true;
  $('documentStatus').textContent = uiText('正在读取文档…');
  $('documentViewer').showModal();
  $('documentBody').scrollTo(0, 0);
  try {
    const url = rawURL(item, name) + '&view=1';
    await (kind === 'pdf' ? loadDocumentPdf(session, url) : loadDocumentText(session, url));
  } catch (error) {
    if (documentSession !== session) return;
    $('documentPassword').hidden = true;
    $('documentStatus').textContent = {
      403: uiText('当前账号没有查看此文件的权限。'),
      404: uiText('找不到此文档，可能已被移动。'),
      413: uiText('TXT 超过 4 MB，可以下载原文件查看。'),
    }[error.status] || uiText('无法打开此文档，可以下载原文件查看。');
  }
}

function bindDocumentViewer() {
  const dialog = $('documentViewer');
  $('detailFiles').addEventListener('click', (event) => {
    const button = event.target.closest('[data-document]');
    if (button && state.detail) openDocumentViewer(state.detail, button.dataset.document);
  });
  $('documentClose').addEventListener('click', closeDocumentViewer);
  dialog.addEventListener('cancel', (event) => {
    event.preventDefault();
    closeDocumentViewer();
  });
  $('documentEncoding').addEventListener('change', () => {
    if (documentSession) renderDocumentText(documentSession);
  });
  const step = (offset) => setDocumentPage(documentSession, documentSession?.page + offset);
  $('documentPrev').addEventListener('click', () => step(-1));
  $('documentNext').addEventListener('click', () => step(1));
  $('documentPageNumber').addEventListener('change', (event) => {
    setDocumentPage(documentSession, event.target.valueAsNumber || documentSession?.page);
  });
  $('documentPageNumber').addEventListener('keydown', (event) => {
    if (event.key === 'Enter') event.target.blur();
  });
  $('documentZoom').addEventListener('change', () => {
    if (documentSession?.pdf) renderDocumentPage(documentSession);
  });
  dialog.addEventListener('keydown', (event) => {
    if (!documentSession?.pdf || event.target.closest('input, select, button, a') ||
        (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight')) return;
    event.preventDefault();
    step(event.key === 'ArrowLeft' ? -1 : 1);
  });
  $('documentPassword').addEventListener('submit', (event) => {
    event.preventDefault();
    if (!documentSession?.password) return;
    const input = $('documentPasswordInput');
    documentSession.password(input.value);
    documentSession.password = null;
    input.value = '';
    $('documentPassword').hidden = true;
    $('documentStatus').textContent = uiText('正在打开 PDF…');
  });
  new ResizeObserver(() => {
    const session = documentSession;
    if (session?.pdf && $('documentZoom').value === 'fit' && session.width !== $('documentBody').clientWidth) {
      renderDocumentPage(session);
    }
  }).observe($('documentBody'));
}
