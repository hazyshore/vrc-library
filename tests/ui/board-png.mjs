// Exercise PNG export/import and a server save with an isolated account and library.
import { spawn } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync } from 'node:fs';
import { join, resolve, dirname } from 'node:path';
import { tmpdir } from 'node:os';
import { launchBrowser, openPage, sleep } from './cdp.mjs';

const work = mkdtempSync(join(tmpdir(), 'vrc-board-png-'));
const port = 19600 + Math.floor(Math.random() * 100);
const base = 'http://127.0.0.1:' + port + '/';
mkdirSync(join(work, 'library'));
const server = spawn(resolve(process.argv[2] || 'build/board-png-test-server.exe'), [
  '-listen', '127.0.0.1:' + port, '-data', join(work, 'data'), '-roots', join(work, 'library'), '-admin', 'tester:test-password',
], { windowsHide: true, stdio: 'ignore' });
const exited = new Promise(resolve => { server.once('exit', resolve); server.once('error', resolve); });
let browser, page;
try {
  for (let i = 0; i < 100; i++) {
    try { if ((await fetch(base + 'healthz')).ok) break; } catch { /* starting */ }
    await sleep(100);
  }
  browser = await launchBrowser(port + 100);
  page = await openPage(browser.port);
  await page.goto(base + 'login');
  await page.eval(`const r = await fetch('api/login', { method: 'POST', headers: {'Content-Type':'application/json','X-VRC-Request':'1'},
    body: JSON.stringify({name:'tester',password:'test-password'}) }); if (!r.ok) throw Error('fixture login');`);
  await page.goto(base);
  // Keep this test offline. Only the link in the legacy fixture resolves.
  const linkedPNG = await page.eval(`
    const c = document.createElement('canvas'); c.width = 960; c.height = 800;
    const ctx = c.getContext('2d'), pixels = ctx.createImageData(c.width, c.height);
    let seed = 37;
    for (let i = 0; i < pixels.data.length; i += 4) {
      seed = (Math.imul(seed, 1664525) + 1013904223) >>> 0;
      pixels.data[i] = (i / 4) % 256; pixels.data[i + 1] = seed >>> 25;
      pixels.data[i + 2] = seed >>> 24; pixels.data[i + 3] = 255;
    }
    ctx.putImageData(pixels, 0, 0); return c.toDataURL().split(',')[1];
  `);
  await page.send('Fetch.enable', {patterns:[{urlPattern:'*api/board-image?booth=*'}]});
  const pendingCovers = [];
  let holdCovers = true;
  page.on(msg => {
    if (msg.method !== 'Fetch.requestPaused') return;
    const {requestId, request} = msg.params;
    const booth = new URL(request.url).searchParams.get('booth');
    if (holdCovers && booth.startsWith('888000')) {
      pendingCovers.push(requestId);
      return;
    }
    const ok = booth === '7654321';
    void page.send('Fetch.fulfillRequest', {requestId, responseCode: ok ? 200 : 404,
      responseHeaders:[{name:'Content-Type',value:'image/png'}],body:ok ? linkedPNG : ''});
  });
  await page.eval(`
    const check = (ok, message) => { if (!ok) throw Error(message); };
    const wait = async fn => {
      for (let i = 0; i < 150; i++) { if (fn()) return; await new Promise(r => setTimeout(r, 25)); }
      throw Error('timeout: ' + fn);
    };
    await wait(() => typeof state !== 'undefined' && state.started);
    $('boardBtn').click(); await board.draftReady;
    const warnsBeforeLeaving = () => !window.dispatchEvent(new Event('beforeunload', {cancelable: true}));
    check(!warnsBeforeLeaving(), 'empty board warns on unload');
    const canvas = document.createElement('canvas'); canvas.width = 90; canvas.height = 120;
    canvas.getContext('2d').fillRect(10, 10, 50, 50);
    await setBoardPhoto(await boardCanvasPNG(canvas), false);
    check(warnsBeforeLeaving(), 'unsaved photo does not warn on unload');
    addBoardCard({id:'booth:1234567', title:'素材 🧵', booth:'1234567', shop:'测试店铺', shopUrl:'https://example.booth.pm/', image:canvas.toDataURL()});
    board.name = $('boardName').value = '搭配 🪡'; board.sign.text = '摄影：测试';
    board.theme = 'magazine';
    const card = board.cards[0];
    Object.assign(card, {x:0.23, y:0.24, px:0.78, py:0.26, more:[{px:0.78,py:0.8}, {px:0.78,py:0.53}]});
    board.qr = 'one'; board.qrOne.link = 'https://example.com/look'; board.qrOne.content = 'link';
    renderBoardSide();
    const line = index => $('boardCards').querySelector('[data-board-line="' + index + '"]');
    const sampleLines = (time = null) => {
      const w = 360, h = 480;
      const size = boardCanvasSize(w, h), target = document.createElement('canvas');
      target.width = size.w; target.height = size.h;
      const ctx = target.getContext('2d');
      drawBoard(ctx, w, h, false, time);
      return boardPins(card).map(pin => ctx.getImageData(Math.round(pin.px * w) - 4, Math.round(pin.py * h) - 4, 9, 9).data.join(','));
    };
    check(line(0).checked && line(1).checked && line(2).checked && $('boardShowAllLines').disabled, 'old card should start with all lines visible');
    const allVisible = sampleLines();
    line(0).click();
    const partlyHidden = sampleLines();
    check(partlyHidden[0] !== allVisible[0] && partlyHidden[1] === allVisible[1] && partlyHidden[2] === allVisible[2], 'toggle should affect only the specified line');
    layoutBoard();
    const view = boardView(), box = $('boardCanvas').getBoundingClientRect();
    const hitPin = pin => boardHit({clientX:box.left + view.x + pin.px * view.w, clientY:box.top + view.y + pin.py * view.h, pointerType:'mouse'});
    check(hitPin(card)?.kind !== 'pin' && hitPin(card.more[0])?.j === 0, 'hidden line should not intercept dragging or shift the other pin index');
    $('boardHideAllLines').click();
    check(board.cards[0] === card && [0,1,2].every(i => !line(i).checked) && $('boardHideAllLines').disabled, 'hide all should keep the card and hide every line');
    check(sampleLines(10).every((value, i) => value !== allVisible[i]), 'animation should respect all line toggles');
    $('boardShowAllLines').click();
    check(sampleLines().every((value, i) => value === allVisible[i]), 'show all should restore the original endpoints and rendering');
    line(0).click(); line(1).click();
    const draft = JSON.parse(localStorage.getItem(BOARD_KEY)).cards[0];
    check(draft.lineHidden === true && draft.more[0].lineHidden === true && !draft.more[1].lineHidden, 'draft did not preserve independent line toggles');
    let downloaded;
    document.addEventListener('click', async event => {
      const anchor = event.target.closest('a[download]');
      if (anchor) { event.preventDefault(); downloaded = await (await fetch(anchor.href)).blob(); }
    });
    const download = async () => { downloaded = null; $('boardExport').click(); await wait(() => downloaded); return downloaded; };
    check(!$('boardEmbed').checked, 'attachment must be opt-in');
    const plain = await download(); $('boardEmbed').click(); const editable = await download();
    const bytes = new Uint8Array(await editable.arrayBuffer());
    const snapshot = () => JSON.stringify(boardMetadata());
    async function rejectFile(file, message) {
      const before = snapshot();
      let reason; try { await importPortableBoard(file); } catch (error) { reason = error.message; }
      check(reason && before === snapshot(), message);
    }
    await rejectFile(plain, 'ordinary PNG changed current board');
    const damaged = bytes.slice(); readBoardChunk(damaged)[10] ^= 1;
    await rejectFile(new Blob([damaged]), 'corrupt PNG changed current board');
    const flat = await createImageBitmap(plain), rich = await createImageBitmap(editable);
    const pixels = img => boardRaster(img, img.width, img.height).toDataURL();
    check(pixels(flat) === pixels(rich), 'visible PNG changed');
    window.confirm = () => false; await importPortableBoard(editable);
    check(board.cards[0].image === canvas.toDataURL(), 'discard cancellation lost the original');
    window.confirm = () => true;
    newBoard();
    const transfer = new DataTransfer(); transfer.items.add(new File([editable], 'share.png', {type:'image/png'}));
    $('boardImportInput').files = transfer.files; $('boardImportInput').dispatchEvent(new Event('change'));
    await wait(() => !$('boardImport').disabled && board.cards.length === 1);
    check(!board.savedId && board.dirty && board.name === '搭配 🪡' && board.sign.text === '摄影：测试'
      && board.photo.naturalWidth === 90 && board.theme === 'magazine' && board.qrOne.link === 'https://example.com/look', 'editable layout or photo lost');
    check(board.cards[0].shop === '测试店铺' && board.cards[0].x === 0.23 && board.cards[0].more[0].py === 0.8
      && board.cards[0].link.endsWith('1234567') && board.cards[0].image.startsWith('data:image/png;base64,'), 'card not portable');
    check(board.cards[0].lineHidden === true && board.cards[0].more[0].lineHidden === true && line(2).checked, 'PNG import lost line visibility');
    await boardCoversReady();
    check(pixels(await createImageBitmap(await boardBlob())) === pixels(flat), 'round trip changed rendering');
    await saveBoard(false); const id = board.savedId; check(id, 'save failed'); newBoard(); await openSavedBoard(id);
    await boardCoversReady(); check(boardCover(board.cards[0]) && board.sign.text === '摄影：测试'
      && board.cards[0].shopUrl === 'https://example.booth.pm/' && $('boardCards').querySelector('a[href="https://example.booth.pm/"]'), 'saved board lost thumbnail, shop link or signature');
    check(!line(0).checked && !line(1).checked && line(2).checked && board.cards[0].more[0].py === 0.8, 'saved board lost visibility or pin position');
    newBoard();
    await setBoardPhoto(new File([await boardCanvasPNG(canvas)], '冬日外套.png', {type:'image/png'}), false);
    check($('boardName').value === '冬日外套', 'photo filename was not suggested');
    downloaded = null;
    const originalFetch = window.fetch;
    try {
      window.fetch = (url, init) => String(url).endsWith('api/boards') && init?.method === 'POST'
        ? Promise.resolve(new Response('{"error":"模拟保存失败"}', {status:503})) : originalFetch(url, init);
      $('boardSaveExport').click();
      await wait(() => !$('boardSaveExport').disabled);
      check(!downloaded && !board.savedId && board.dirty, 'failed save must keep the draft and avoid reporting an archived export');
      check(warnsBeforeLeaving(), 'failed save removed the unload warning');
    } finally { window.fetch = originalFetch; }
    $('boardSaveExport').click();
    await wait(() => downloaded && board.savedId && !$('boardSaveExport').disabled);
    const winter = board.savedId;
    check(!board.dirty && board.saves.length === 2 && board.saveLimit === 300, 'combined action did not save an editable copy');
    downloaded = null; $('boardSaveExport').click(); await wait(() => downloaded);
    check(board.saves.length === 2, 'repeat export duplicated the board');
    for (let n=0; n<11; n++) {
      board.name = $('boardName').value = '测试套装 ' + n;
      check(await saveBoard(true), 'fixture save failed');
    }
    check(!$('boardPages').hidden && $('boardSaveGrid').querySelectorAll('[data-board-open]').length === 12, 'first gallery page incorrect');
    $('boardNext').click();
    check($('boardNext').disabled && $('boardSaveGrid').querySelectorAll('[data-board-open]').length === 1, 'last gallery page incorrect');
    $('boardSaveQuery').value='冬日'; $('boardSaveQuery').dispatchEvent(new Event('input'));
    check($('boardPages').hidden && $('boardSaveGrid').querySelector('[data-board-open]').dataset.boardOpen === winter, 'gallery search missed another page');
    const current = board.savedId;
    $('boardSaveGrid').querySelector('[data-board-rename]').click();
    $('boardRenameName').value = '冬日搭配'; $('boardRenameForm').requestSubmit();
    await wait(() => ! $('boardRename').open && board.saves.some(s => s.id === winter && s.name === '冬日搭配'));
    check(board.savedId === current && board.name === '测试套装 10', 'renaming another board replaced current draft');
    await openSavedBoard(winter); check(board.name === '冬日搭配' && board.photo.naturalWidth === 90, 'renamed board could not reopen');
    check(!warnsBeforeLeaving(), 'saved board warns on unload');
    const size = $('boardSize');
    size.value = Number(size.value) + 1;
    size.dispatchEvent(new Event('input'));
    check(warnsBeforeLeaving(), 'slider preview did not activate unload warning');
    size.dispatchEvent(new Event('change'));
    check(warnsBeforeLeaving(), 'committing slider change removed unload warning');
    closeBoard();
    check(warnsBeforeLeaving(), 'closing the board editor removed unload warning');
    openBoard();
    check(await saveBoard(false) && !warnsBeforeLeaving(), 'successful save did not remove unload warning');
  `);
  await page.eval(`
    const check = (ok, message) => { if (!ok) throw Error(message); };
    const c = document.createElement('canvas'); c.width = c.height = 64;
    const small = c.toDataURL();
    // Construct a v1 file as written by the old exporter, without using the new encoder.
    const data = {format:'vrc-library.board',version:1,name:'旧图',cards:[{id:'old-local-id',title:'衣装',
      image:small,link:'https://fixture.booth.pm/ja/items/7654321',x:.25,y:.5,px:.5,py:.5}]};
    const photo = await boardCanvasPNG(c);
    async function legacyPNG(meta) {
      const json = new TextEncoder().encode(JSON.stringify(meta));
      const size = 4 + json.length + photo.size;
      const chunk = new Uint8Array(size + 12), view = new DataView(chunk.buffer);
      view.setUint32(0,size); view.setUint32(4,BOARD_PNG_TYPE); view.setUint32(8,json.length);
      chunk.set(json,12); chunk.set(new Uint8Array(await photo.arrayBuffer()),12 + json.length);
      view.setUint32(size+8,boardCRC(chunk.subarray(4,size+8)));
      return new Blob([photo.slice(0,-12),chunk,photo.slice(-12)]);
    }
    await importPortableBoard(await legacyPNG(data));
    const card = board.cards[0];
    await boardCoverEntry(card).linked.decode();
    check(boardCover(card).naturalWidth===960 && card.image===small,'old PNG failed to restore BOOTH cover from link');
    check(await saveBoard(true), 'failed to save restored legacy board');
    const restored=await api('api/boards?id='+board.savedId);
    const offline=new Image(); offline.src=restored.cards[0].image; await offline.decode();
    check(offline.naturalWidth>=512,'saved legacy board kept only its tiny thumbnail');
    c.width=3200; c.height=900; await setBoardPhoto(await boardCanvasPNG(c),false);
    const png=await boardBlob(true), payload=readBoardChunk(new Uint8Array(await png.arrayBuffer()));
    const len=new DataView(payload.buffer,payload.byteOffset,4).getUint32(0);
    const meta=JSON.parse(new TextDecoder().decode(payload.subarray(4,4+len)));
    const embedded=new Image(); embedded.src=meta.cards[0].image; await embedded.decode();
    check(meta.version===2 && embedded.naturalWidth>=512 && validPortableCover(embedded.src,2),'export embedded a low-resolution cover');
    check(meta.cards[0].link===data.cards[0].link && card.x===.25,'lost original product link or placement');
    await importPortableBoard(png);
    check(board.photo.naturalWidth===3200,'clean base photo lost resolution');
    board.cards[0].link='https://booth.pm/items/9999999';
    const entry=boardCoverEntry(board.cards[0]); await entry.linked.decode().catch(()=>{}); await boardCoversReady();
    check(boardCover(board.cards[0]).naturalWidth===embedded.naturalWidth,'offline fallback is missing');
    check(await saveBoard(true),'high resolution board failed to save');
    const saved=await api('api/boards?id='+board.savedId);
    check(saved.cards[0].image===meta.cards[0].image,'server dropped the embedded cover');
    const cards = Array.from({length:8}, (_, i) => ({
      ...data.cards[0], id:'old-' + i, link:'https://booth.pm/items/888000' + i,
    }));
    await importPortableBoard(await legacyPNG({...data, cards}));
    $('boardSave').click();
    while ($('boardSave').disabled) await new Promise(resolve => setTimeout(resolve, 20));
    check(board.savedId, 'immediate save after PNG import failed');
    const immediate = await api('api/boards?id=' + board.savedId);
    check(immediate.cards.length === 8 && immediate.cards.every(card => card.image === small), 'embedded covers lost on immediate save');
    check((await boardBlob(true)).size > 0, 'editable export with pending BOOTH covers failed');
  `);
  if (pendingCovers.length !== 2) throw Error('Expected two pending background cover requests, got ' + pendingCovers.length);
  holdCovers = false;
  await Promise.all(pendingCovers.map(requestId => page.send('Fetch.fulfillRequest', {requestId, responseCode:404})));
  await page.device({ width: 390, height: 844, mobile: true, touch: true });
  await page.eval(`
    for (const id of ['boardImport', 'boardEmbed', 'boardExport', 'boardSaveExport', 'boardSaveQuery', 'boardName']) {
      const box = $(id).getBoundingClientRect();
      if (!box.width || box.left < 0 || box.right > innerWidth + 1) throw Error('Mobile toolbar overflow: ' + id);
    }
  `);
  let reloadPrompts = 0, handledDialog;
  const prompted = new Promise(resolve => {
    page.on(event => {
      if (event.method !== 'Page.javascriptDialogOpening') return;
      unloadType = event.params.type;
      reloadPrompts++;
      handledDialog = page.send('Page.handleJavaScriptDialog', {accept: false});
      resolve();
    });
  });
  let unloadType;
  await page.send('Runtime.evaluate', { userGesture: true, expression: `
    $('boardName').value += '（未保存）';
    $('boardName').dispatchEvent(new Event('input'));
  ` });
  const reload = page.send('Page.reload');
  await Promise.race([prompted, sleep(3000).then(() => { throw Error('Missing native unload dialog'); })]);
  await handledDialog;
  await reload;
  if (unloadType !== 'beforeunload' || !await page.eval('return board.name.endsWith("（未保存）");')) throw Error('Canceling reload did not keep the draft');
  await page.eval('if (!await saveBoard(false)) throw Error("Save before navigation failed");');
  await page.goto(base + '?after-save=1');
  if (reloadPrompts !== 1) throw Error('Saved board blocked navigation');
  if (page.errors.length) throw Error(page.errors.join('\n'));
  console.log('PASS: legacy BOOTH cover recovery, high-resolution PNG and offline covers, saved boards, mobile layout and native unload warning');
} finally {
  page?.close();
  if (browser) await browser.close();
  server.kill(); await exited;
  if (dirname(work) === resolve(tmpdir())) rmSync(work, { recursive: true, force: true });
}
