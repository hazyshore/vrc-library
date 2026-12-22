// Run with the preview server binary. All data and passwords are disposable.
import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { launchBrowser, openPage, sleep } from './cdp.mjs';
import { makeZip } from './fixture.mjs';

const dir = mkdtempSync(join(tmpdir(), 'vrc-migration-'));
const root = join(dir, 'library');
mkdirSync(root);
writeFileSync(join(root, 'Manuka.zip'), makeZip([]));
const port = 19300 + Math.floor(Math.random() * 100);
const base = 'http://127.0.0.1:' + port + '/';
const server = spawn(resolve(process.argv[2]), ['-listen', '127.0.0.1:' + port, '-data', join(dir, 'data'), '-roots', root, '-admin', 'tester:fixture-password'], {windowsHide:true,stdio:'ignore'});
const exited = new Promise(resolve => {server.once('error',resolve);server.once('exit',resolve);});
let browser, page;
try {
  for (let i=0;i<80;i++) {
    try { if ((await fetch(base+'healthz')).ok) break; } catch {}
    await sleep(100);
  }
  browser = await launchBrowser(port+100);
  page = await openPage(browser.port);
  await page.goto(base+'login');
  await page.eval("await fetch('api/login',{method:'POST',headers:{'Content-Type':'application/json','X-VRC-Request':'1'},body:JSON.stringify({name:'tester',password:'fixture-password'})});");
  await page.goto(base);
  await page.eval(`
    async function wait(fn) { for (let i=0;i<200;i++){ if(fn())return; await new Promise(r=>setTimeout(r,50)); } throw Error('timeout '+fn); }
    await wait(()=>state.started);
    if ($('startGuide').open) { $('guideSkip').click(); await wait(()=>!$('startGuide').open); }
    await openSettings(); showSettingsTab('backup');
    let blob;
    document.addEventListener('click', async e=>{
      const a=e.target.closest('a[download]');
      if(a && a.href.includes('api/migration')) {e.preventDefault();blob=await (await fetch(a.href)).blob();}
    });
    $('migrationToggleGroups').click();
    if (!$('migrationExport').disabled) throw Error('empty export enabled');
    document.querySelector('#migrationGroups input[value="boards"]').click();
    $('migrationExport').click();
    await wait(()=>blob);
    const partial=new DataTransfer();partial.items.add(new File([blob],'boards.zip'));
    $('migrationFile').files=partial.files;
    $('migrationFile').dispatchEvent(new Event('change'));
    if ($('migrationFileName').textContent !== 'boards.zip') throw Error('missing selected ZIP name');
    $('migrationPreview').click();
    await wait(()=>!$('migrationConfirm').hidden);
    const scope=$('migrationSummary').textContent;
    if (!scope.includes('已保存搭配') || scope.includes('来源账号') || scope.includes('本地公告')) throw Error('incorrect partial preview');
    blob=null;
    $('migrationFile').dispatchEvent(new Event('change'));
    $('migrationSecrets').click();
    if (!document.querySelector('#migrationGroups input[value="accounts"]').checked) throw Error('missing credential owner');
    $('migrationPassword').value='fixture-pass';
    $('migrationExport').click();
    await wait(()=>blob);
    const transfer=new DataTransfer();transfer.items.add(new File([blob],'transfer.zip',{type:'application/zip'}));
    $('migrationFile').files=transfer.files;
    $('migrationFile').dispatchEvent(new Event('change'));
    if ($('migrationFileName').textContent !== 'transfer.zip' || !$('migrationConfirm').hidden) throw Error('ZIP selection did not invalidate the previous preview');
    $('migrationUnlock').value='wrong-password'; $('migrationPreview').click();
    await wait(()=>!$('migrationPreview').disabled);
    if(!$('migrationConfirm').hidden || !$('migrationStatus').textContent.includes('口令'))throw Error('wrong password allowed');
    $('migrationUnlock').value='fixture-pass'; $('migrationPreview').click();
    await wait(()=>!$('migrationConfirm').hidden);
    if(!$('migrationSummary').textContent.includes('账号 1 个'))throw Error('missing account count');
    $('migrationConfirm').click(); await wait(()=>!$('migrationCancel').hidden);
    if ($('migrationFile').files.length || $('migrationFileName').textContent !== '未选择文件') throw Error('ZIP name not cleared after confirmation');
    if(!(await api('api/migration?action=status')).pending)throw Error('confirmation failed');
    $('migrationCancel').click(); await wait(()=>$('migrationCancel').hidden);
    if((await api('api/migration?action=status')).pending)throw Error('cancel failed');
  `,45000);
  const old = 'D:/old';
  const url = 'https://booth.pm/ja/items/123456';
  const mioFiles = {
    'manifest.json': JSON.stringify({ app: 'MioVRCA', kind: 'library-export', format: 1, roots: [old] }),
    'library.json': JSON.stringify({ assets: [{ key: 'hair', name: 'Hair', archives: [old + '/Manuka.zip', old + '/Shinra.zip'] }],
      user: { hair: { boothUrl: url } } }),
  };
  const vrcal = { format: 'vrchat-asset-library', version: 2, settings: { roots: [old] },
    assets: [{ name: 'Hair', kind: 'archive', path: old + '/Manuka.zip', manual: { sourceUrl: url },
      localEvidence: [{ files: [old + '/Manuka.zip!/Assets/Manuka.prefab', old + '/Shinra.zip'] }] }] };
  async function confirmAsset(assetName, expected) {
    await page.eval(`
      const row = [...$('sourcePreviewRows').children].find(el=>el.querySelector('strong')?.textContent === ${JSON.stringify(assetName)});
      row.querySelector('input[type=checkbox]').click();
      row.querySelector('details').open=true;
      for(let i=0;i<80 && !row.querySelector('input[type=radio][value="123456"]');i++) await new Promise(r=>setTimeout(r,25));
      row.querySelector('input[value="123456"]').click();
      $('sourceImportReview').click();
      if ($('sourceImportConfirmBox').hidden || !$('sourceImportSummary').textContent.includes('1 个 BOOTH')) throw Error('missing confirmation');
      $('sourceImportConfirm').click();
      for(let i=0;i<400 && $('sourcePreviewFile').disabled;i++) await new Promise(r=>setTimeout(r,50));
      const summary=$('sourceImportProgress').textContent;
      if (!summary.includes(${JSON.stringify(expected)}) || !summary.includes('绑定 1 件') || $('sourceImportReport').children.length) throw Error(summary+' '+$('sourceImportReport').textContent);
    `,25000);
  }
  for (const [name, bytes] of [['old.vrclib.json', Buffer.from(JSON.stringify(vrcal))],
    ['MioVRCA.zip', makeZip(Object.keys(mioFiles), mioFiles)]]) {
    await page.eval(`
      function wait(fn) { return new Promise((ok, fail) => {
        const started = Date.now(), timer = setInterval(() => {
          if (fn()) { clearInterval(timer); ok(); }
          else if (Date.now() - started > 8000) { clearInterval(timer); fail(Error('timeout: '+fn)); }
        }, 40);
      }); }
      showSettingsTab('migration-preview');
      const transfer = new DataTransfer();
      transfer.items.add(new File([Uint8Array.from(atob(${JSON.stringify(bytes.toString('base64'))}), c=>c.charCodeAt(0))], ${JSON.stringify(name)}));
      $('sourcePreviewFile').files = transfer.files;
      $('sourcePreviewFile').dispatchEvent(new Event('change'));
      await wait(()=>!$('sourcePreviewMapping').hidden);
      if (!$('sourcePreviewRows').textContent.includes('待核对')) throw Error('unmapped paths marked missing');
      const select = $('sourcePreviewRoot0');
      select.value = ${JSON.stringify(root)};
      select.dispatchEvent(new Event('change'));
      $('sourcePreviewCheck').click();
      await wait(()=>$('sourcePreviewStatus').textContent.includes('核对完成'));
      const details = $('sourcePreviewRows').querySelector('details');
      details.open = true;
      await wait(()=>details.querySelector('a'));
      if (details.querySelector('a').href !== ${JSON.stringify(url)} ||
          !details.textContent.includes('已找到 · Manuka.zip') || !details.textContent.includes('缺失 · Shinra.zip') ||
          !$('sourcePreviewTotals').textContent.includes('缺失文件 1 项')) throw Error(details.textContent);
    `, 15000);
    await confirmAsset('Hair','原位复用 1 件素材');
  }
  const vault = { version: 1, collections: [], items: [
    { id: 'abc', name: 'Manuka', storedPath: 'orig/abc/Manuka.zip', notes: url + '/。' },
    { id: 'def', name: 'Shinra', storedPath: 'orig/def/Shinra.zip' },
    { id: 'ref', name: 'World', refOnly: true, originPath: old + '/World' },
  ] };
  const itemManager = [
    { id: 'one', title: 'Manuka', localPath: old + '/Manuka.zip', url },
    { id: 'two', title: 'Shinra', localPath: old + '/Shinra.zip' },
  ];
  const vaultZip = { 'backup/index.json': JSON.stringify(vault), 'backup/orig/abc/Manuka.zip': 'fixture' };
  mkdirSync(join(root, 'orig', 'abc'), { recursive: true });
  writeFileSync(join(root, 'orig', 'abc', 'Manuka.zip'), makeZip([]));
  for (const [file, bytes] of [['items.json', Buffer.from(JSON.stringify(itemManager))],
    ['index.json', Buffer.from(JSON.stringify(vault))], ['vault.zip', makeZip(Object.keys(vaultZip), vaultZip)]]) {
    await page.eval(`
      const until = async fn => {
        for (let i = 0; i < 160; i++) { if (fn()) return; await new Promise(r => setTimeout(r, 50)); }
        throw Error('Timed out: ' + fn);
      };
      const dt = new DataTransfer(), file = ${JSON.stringify(file)};
      dt.items.add(new File([Uint8Array.from(atob(${JSON.stringify(bytes.toString('base64'))}), c => c.charCodeAt(0))], file));
      $('sourcePreviewFile').files = dt.files; $('sourcePreviewFile').dispatchEvent(new Event('change'));
      await until(() => !$('sourcePreviewMapping').hidden);
      if (file !== 'vault.zip') {
        const root = $('sourcePreviewRoot0');
        root.value = ${JSON.stringify(root)}; root.dispatchEvent(new Event('change'));
        $('sourcePreviewCheck').click();
        await until(() => $('sourcePreviewStatus').textContent.includes('核对完成'));
      }
      if (!$('sourcePreviewTotals').textContent.includes('缺失文件 1 项')) throw Error($('sourcePreviewTotals').textContent);
      const all = [...$('sourcePreviewRows').querySelectorAll('details')];
      const hair = all.find(d => d.querySelector('strong').textContent === 'Manuka');
      hair.open = true;
      await until(() => hair.querySelector('a'));
      if (hair.querySelector('a').href !== ${JSON.stringify(url)} ||
          !hair.textContent.includes(file === 'vault.zip' ? 'ZIP 内已找到' : '已找到')) throw Error(hair.textContent);
      if (file !== 'items.json' && !all.some(d => d.textContent.includes('World') && d.textContent.includes('待核对'))) throw Error('external ref incorrectly resolved');
      if (!$('sourcePreviewPage').querySelector('.source-preview-guide').textContent.includes('ItemManager')) throw Error('missing instructions');
    `, 15000);
    await confirmAsset('Manuka',file === 'vault.zip' ? '新复制 1 个文件' : '原位复用 1 件素材');
    if (file === 'vault.zip') {
      await confirmAsset('Manuka','新复制 0 个文件');
      if (readFileSync(join(root,'迁入素材','Manuka','Manuka.zip'),'utf8')!=='fixture' ||
          existsSync(join(root,'迁入素材','Manuka (2)'))) throw Error('archive import or retry failed');
    }
  }
  if (!readFileSync(join(root,'Manuka.zip')).equals(makeZip([])) || existsSync(join(root,'Shinra.zip'))) throw Error('original changed or missing file was created');
  if(page.errors.length)throw Error(page.errors.join('\n'));
  console.log('PASS: preview and confirmed import from all four sources, in-place linking, archive copy, missing files and repeat import');
  console.log('PASS: encrypted export, wrong password, preview, confirmation and cancellation through the backup UI');
} finally {page?.close();if(browser)await browser.close();server.kill();await exited;rmSync(dir,{recursive:true,force:true});}
