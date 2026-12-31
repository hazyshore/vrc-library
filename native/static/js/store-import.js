'use strict';

// 保存的购买页只在本机解析。提交时按用户核对过的链接取名称，不上传原文、订单或下载地址。
const libraryPageHints = {
  payhip: uiText('在各店铺的 /b-account 保存购买页，按商品代码生成 Payhip 公开链接，请核对后导入。'),
  gumroad: uiText('选择含商品数据的 Gumroad Library 网页。只识别有公开商品标识的记录。'),
  'itch.io': uiText('选择在 itch.io 的 My purchases 中保存的网页。'),
};
const libraryTitles = new Map();
let libraryImportSeq = 0;

function showLibraryImport(platform) {
  $('savedLibrary').hidden = !libraryPageHints[platform];
  $('libraryPageHelp').textContent = libraryPageHints[platform] || '';
}

function resetLibraryImport() {
  libraryImportSeq++;
  libraryTitles.clear();
  $('storeImport').querySelector('form').reset();
  $('libraryPages').value = '';
  $('libraryPageStatus').hidden = true;
  $('chooseLibraryPages').disabled = false;
  $('storeImport').querySelector('button[type="submit"]').disabled = false;
}

// Chrome / Edge 的单文件网页把正文和图片分成多个 MIME 段，只读取首个 HTML 正文。
function libraryPageHTML(raw) {
  const header = raw.split(/\r?\n\r?\n/, 1)[0];
  if (!/^Content-Type:\s*multipart\/related/im.test(header)) return raw;
  const boundary = header.match(/boundary\s*=\s*"?([^"\s;]+)/i)?.[1];
  if (!boundary) throw new Error(uiText('单文件网页缺少分隔符'));
  const marker = '--' + boundary;
  let start = raw.indexOf(marker);
  while (start >= 0) {
    start += marker.length;
    const end = raw.indexOf(marker, start);
    if (end < 0) break;
    const part = raw.slice(start, end).trimStart();
    const split = part.search(/\r?\n\r?\n/);
    const fields = part.slice(0, split);
    if (split >= 0 && /^Content-Type:\s*text\/html\b/im.test(fields)) {
      const body = part.slice(split).trimStart();
      let bytes;
      if (/^Content-Transfer-Encoding:\s*base64/im.test(fields)) {
        bytes = atob(body.replace(/\s/g, ''));
      } else if (/^Content-Transfer-Encoding:\s*quoted-printable/im.test(fields)) {
        bytes = body.replace(/=\r?\n/g, '').replace(/=([\da-f]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)));
      } else return body;
      return new TextDecoder().decode(Uint8Array.from(bytes, ch => ch.charCodeAt(0)));
    }
    start = end;
  }
  throw new Error(uiText('单文件网页缺少 HTML 正文'));
}

function savedProductURL(raw) {
  try {
    const url = new URL(raw);
    if (url.protocol === 'https:' && !url.username && !url.password && !url.port) return url;
  } catch {}
  return null;
}

function gumroadPurchases(root, add) {
  for (const node of root.querySelectorAll('[data-page]')) {
    const raw = node.matches('script[type="application/json"]') ? node.textContent : node.getAttribute('data-page');
    let page;
    try { page = JSON.parse(raw); } catch { continue; }
    if (!Array.isArray(page?.props?.results)) continue;
    for (const row of page.props.results) {
      const product = row?.product;
      if (!product || !row.purchase) continue;
      const url = savedProductURL(product.url || product.long_url);
      const code = url?.pathname.match(/^\/l\/([\w-]+)\/?$/)?.[1] || product.custom_permalink || product.permalink || product.unique_permalink;
      if (typeof code !== 'string' || !/^[\w-]{1,100}$/.test(code)) continue;
      const profile = savedProductURL(product.creator?.profile_url);
      const host = [url, profile].find(u => u && /^[\w-]+\.gumroad\.com$/.test(u.hostname))?.hostname || 'gumroad.com';
      add('https://' + host + '/l/' + code, product.name);
    }
  }
}

function readLibraryPage(raw, platform, add) {
  // template.content 保持离线，页面里的脚本、图片和 iframe 都不会挂载到文档。
  const template = document.createElement('template');
  template.innerHTML = libraryPageHTML(raw);
  const root = template.content;
  if (platform === 'gumroad') return gumroadPurchases(root, add);
  if (platform === 'payhip') {
    for (const a of root.querySelectorAll('a[href*="/b-account/"]')) {
      if (a.closest('header, nav, footer, aside')) continue;
      const href = a.getAttribute('href');
      const path = href.startsWith('/') ? href.split(/[?#]/)[0] : savedProductURL(href)?.pathname;
      const code = path?.match(/\/b-account\/(?:digital|products?|downloads?)\/([\w-]{1,100})\/?$/i)?.[1];
      if (!code) continue;
      const title = a.closest('.product-card-wrapper, .grid-item')?.querySelector('.product-name')?.textContent;
      add('https://payhip.com/b/' + code, title || a.textContent);
    }
  }
  if (platform === 'itch.io') {
    for (const cell of root.querySelectorAll('.game_cell[data-game_id]')) {
      if (!cell.closest('.user_game_grid') && !cell.querySelector('.download_btn')) continue;
      const a = cell.querySelector('a.game_link.title[href]') || cell.querySelector('a.game_link[href]');
      const url = savedProductURL(a?.getAttribute('href'));
      if (!url || !/^[\w-]+\.itch\.io$/.test(url.hostname) || !/^\/[\w-]+\/?$/.test(url.pathname)) continue;
      add(url.origin + url.pathname.replace(/\/$/, ''), a.textContent);
    }
  }
}

async function collectLibraryPages(files) {
  if (!files.length) return;
  const seq = ++libraryImportSeq;
  const platform = catalog.platform;
  const status = $('libraryPageStatus');
  const form = $('storeImport').querySelector('form');
  const field = form.querySelector('textarea');
  const submit = form.querySelector('button');
  const found = new Map();
  let failed = 0;
  status.hidden = false;
  status.textContent = uiText('正在本机读取购买页…');
  submit.disabled = $('chooseLibraryPages').disabled = true;
  try {
    for (const file of files) {
      if (file.size > 32 * 1024 * 1024) { failed++; continue; }
      try {
        const raw = await file.text();
        if (seq !== libraryImportSeq) return;
        let recognized = false;
        readLibraryPage(raw, platform, (url, title) => {
          recognized = true;
          const name = typeof title === 'string' ? title.replace(/\s+/g, ' ').trim().slice(0, 150) : '';
          if (!found.get(url)) found.set(url, name);
        });
        if (!recognized) failed++;
      } catch { failed++; }
    }
    const links = new Set(field.value.split(/\s+/).filter(Boolean));
    for (const [url, name] of found) {
      links.add(url);
      if (name) libraryTitles.set(url, name);
    }
    field.value = [...links].join('\n');
    status.textContent = uiText('识别到 ') + found.size + uiText(' 件商品。') +
      (failed ? failed + uiText(' 个文件未识别，请检查是否为当前商店的购买页且每个文件不超过 32 MB。') : '') +
      (links.size > 200 ? uiText('请分批导入，每批最多 200 件。') : uiText('核对下方链接后再导入。'));
  } finally {
    if (seq === libraryImportSeq) submit.disabled = $('chooseLibraryPages').disabled = false;
  }
}

async function importOwnedProducts(event) {
  event.preventDefault();
  const form = event.currentTarget;
  const links = [...new Set(form.querySelector('textarea').value.split(/\s+/).filter(Boolean))];
  if (!links.length || links.length > 200) return toast(uiText('每次可导入 1 至 200 个商品链接'));
  const titles = Object.fromEntries(links.filter(link => libraryTitles.has(link)).map(link => [link, libraryTitles.get(link)]));
  const seq = libraryImportSeq;
  const button = form.querySelector('button');
  button.disabled = $('chooseLibraryPages').disabled = true;
  try {
    const result = await sourcePost('api/store-shelf', { platform: catalog.platform, action: 'import', links, titles });
    if (seq !== libraryImportSeq) return;
    resetLibraryImport();
    $('storeImport').open = false;
    toast(uiText('已记录 ') + result.count + uiText(' 件商品'));
    await searchCatalog(1, true);
  } catch (error) { toast(error.message); }
  finally {
    if (seq === libraryImportSeq) button.disabled = $('chooseLibraryPages').disabled = false;
  }
}

function bindLibraryImport() {
  const input = $('libraryPages');
  $('chooseLibraryPages').addEventListener('click', () => input.click());
  input.addEventListener('change', () => {
    const files = [...input.files];
    input.value = '';
    collectLibraryPages(files);
  });
  $('storeImport').querySelector('form').addEventListener('submit', importOwnedProducts);
}
