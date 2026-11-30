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
  console.log('PASS: line visibility and rendering, PNG round trip, save and export, gallery search, paging and renaming, mobile layout, and native unload warning');
} finally {
  page?.close();
  if (browser) await browser.close();
  server.kill(); await exited;
  if (dirname(work) === resolve(tmpdir())) rmSync(work, { recursive: true, force: true });
}
