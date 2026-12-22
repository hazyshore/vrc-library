// Run with the preview server binary. All data and passwords are disposable.
import { spawn } from 'node:child_process';
import { DatabaseSync } from 'node:sqlite';
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { launchBrowser, openPage, sleep } from './cdp.mjs';
import { makePng, makeZip } from './fixture.mjs';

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
  function database(sql) {
    const path = join(dir, 'test.sqlite');
    const db = new DatabaseSync(path);
    try { db.exec(sql); } finally { db.close(); }
    const bytes = readFileSync(path);
    rmSync(path);
    return bytes;
  }
  async function preview(source, filename, data, title, expectedPath, local = null, found = Array.isArray(local) ? local.length : 1) {
    const bytes = Buffer.isBuffer(data) ? data : Buffer.from(JSON.stringify(data));
    await page.eval(`
      const until = async fn => {
        for (let i = 0; i < 200; i++) { if (fn()) return; await new Promise(r => setTimeout(r, 50)); }
        throw Error('Timed out: ' + fn + ' ' + $('sourcePreviewStatus').textContent);
      };
      const dt = new DataTransfer();
      dt.items.add(new File([Uint8Array.from(atob(${JSON.stringify(bytes.toString('base64'))}), c => c.charCodeAt(0))], ${JSON.stringify(filename)}));
      $('sourceBackupDrop').dispatchEvent(new DragEvent('drop', { dataTransfer: dt }));
      await until(() => ['error','ready'].includes($('sourceBackupDrop').dataset.state));
      const status = $('sourcePreviewStatus').textContent;
      if (!status.startsWith(${JSON.stringify(source)} + ' · ')) throw Error(status);
      const select = $('sourcePreviewRoot0');
      const local = ${JSON.stringify(local)};
      if (select.value !== '@archive') {
        if (local) {
          select.value = '@local';
          select.dispatchEvent(new Event('change'));
          const input = select.parentElement.querySelector('input[type=file]');
          const transfer = new DataTransfer();
          for (const { path, content } of [local].flat()) {
            const file = new File([content], path.split('/').pop());
            Object.defineProperty(file, 'webkitRelativePath', { value: 'root/' + path });
            transfer.items.add(file);
          }
          input.files = transfer.files;
          input.dispatchEvent(new Event('change'));
        } else {
          select.value = ${JSON.stringify(root)};
          select.dispatchEvent(new Event('change'));
        }
        $('sourcePreviewCheck').click();
        await until(() => $('sourcePreviewStatus').textContent.includes('核对完成'));
      }
      const details = [...$('sourcePreviewRows').querySelectorAll('details')].find(d => d.querySelector('strong').textContent === ${JSON.stringify(title)});
      if (!details) throw Error($('sourcePreviewRows').textContent);
      details.open = true;
      await until(() => details.querySelector('a'));
      if (details.querySelector('a').href !== ${JSON.stringify(url)} || details.querySelectorAll('a').length !== 1 ||
          !details.textContent.includes('已找到 ' + ${found}) ||
          !details.textContent.includes(${JSON.stringify(expectedPath)}) ||
          details.textContent.includes('outside')) throw Error(details.textContent);
    `, 15000);
  }
  const id = '72e89e43-2d29-4910-b24e-9550a6ea7152';
  const metadata = { version: 3, data: [{ id, description: { name: 'Kono', boothItemId: 123456 } }] };
  Object.assign(metadata.data[0].description, { imageFilename: 'cover.png', memo: 'Kono memo', tags: ['KonoTag'], creator: 'Blue Shop' });
  const kono = {
    'metadata/avatars.json': JSON.stringify(metadata),
    'metadata/worldObjects.json': '{"version":3,"data":[]}',
    ['data/' + id + '/Sub/Model.zip']: 'original-kono',
    'images/cover.png': makePng(25, 65, 150),
  };
  await preview('KonoAsset', 'KonoAsset-exported.zip', makeZip(Object.keys(kono), kono), 'Kono', 'Sub/Model.zip');
  await confirmAsset('Kono', '新复制 1 个文件');
  await page.eval(`
    const [card] = (await api('api/items?q=KonoTag')).items;
    if (card?.shop !== 'Blue Shop' || !card.importCover || card.imported) throw Error('cover, tags or creator missing');
    const d = (await api('api/item?passive=1&id=' + card.id)).item;
    if (d.imported?.note !== 'Kono memo' || !(await fetch(importCoverURL(d))).ok) throw Error('missing private notes or preview');
  `);
  if (readFileSync(join(root, '迁入素材/Kono/Sub/Model.zip'), 'utf8') !== 'original-kono') throw Error('KonoAsset layout lost');
  await preview('KonoAsset', 'avatars.json', metadata, 'Kono', 'data/' + id, { path: 'data/' + id + '/Sub/Model.zip', content: 'original-kono' });
  await confirmAsset('Kono', '新复制 0 个文件');
  const readable = { 'AvatarWearables/Hair/Readable/BOOTH.url': '[InternetShortcut]\nURL=' + url + '/\n',
    'AvatarWearables/Hair/Readable/Original.zip': 'readable-asset' };
  await preview('KonoAsset', 'Readable.zip', makeZip(Object.keys(readable), readable), 'Readable', 'Original.zip');
  await confirmAsset('Readable', '新复制 1 个文件');
  if (existsSync(join(root, '迁入素材/Readable/BOOTH.url'))) throw Error('shortcut copied');

  const hoard = { name: 'Hoard', folder: 'Booth/Shop/Hair', files: ['Hair.zip', '../outside.zip'], page: url, url: 'https://evil.test/items/111' };
  await preview('Hoard Asset Manager', 'catalog.json', { format: 'hoard-catalog', version: 4, assets: [hoard] },
    'Hoard', 'Booth/Shop/Hair/Hair.zip', { path: 'Booth/Shop/Hair/Hair.zip', content: 'original-hoard' });
  await confirmAsset('Hoard', '新复制 1 个文件');
  await preview('Hoard Asset Manager', 'asset.json', { ...hoard, format: 'hoard-asset', version: 3, files: ['Manuka.zip'] }, 'Hoard', 'Manuka.zip');
  await confirmAsset('Hoard', '原位复用 1 件素材');
  const legacyHoard = { ...hoard, store: 'Booth', tags: ['Legacy'], suggested_tags: [], files: ['Hair.zip'] };
  for (const header of [{ generated_at: '2024-01-01' }, { format: 'hoard-catalog', version: 2 }]) {
    await preview('Hoard Asset Manager', 'catalog.json', { ...header, assets: [legacyHoard] }, 'Hoard',
      'Booth/Shop/Hair/Hair.zip', { path: 'Booth/Shop/Hair/Hair.zip', content: 'original-hoard' });
    await confirmAsset('Hoard', '新复制 0 个文件');
  }

  const unity = { schemaVersion: 1, groups: [{ id: 'g', url }], entries: [
    { nickname: 'Unity', cachedPath: 'Assets/Model.prefab', groupId: 'g', links: [{ url: 'https://booth.pm.evil.test/items/2' }] },
    { cachedName: 'Unsafe', cachedPath: 'Assets/../outside' },
  ] };
  await preview('AssetsManagerForVRChat', 'library.json', unity, 'Unity', 'Assets/Model.prefab',
    { path: 'Assets/Model.prefab', content: 'original-unity' });
  await confirmAsset('Unity', '新复制 1 个文件');
  const guid = 'a'.repeat(32), mat = 'b'.repeat(32), tex = 'c'.repeat(32);
  const linked = { ...unity, entries: [{ ...unity.entries[0], nickname: 'Moved', guid, favorite: true, tags: ['GuidFixture'] }] };
  const project = [
    { path: 'Assets/Model.prefab', content: 'wrong cached path' },
    { path: 'Assets/Moved.prefab', content: 'guid: ' + mat },
    { path: 'Assets/Moved.prefab.meta', content: 'guid: ' + guid },
    { path: 'Assets/Sub/Material.mat', content: 'guid: ' + tex },
    { path: 'Assets/Sub/Material.mat.meta', content: 'guid: ' + mat },
    { path: 'Assets/T.png', content: 'pixels' },
    { path: 'Assets/T.png.meta', content: 'guid: ' + tex },
    { path: 'Library/Other.meta', content: 'guid: ' + mat },
  ];
  await preview('AssetsManagerForVRChat', 'library.json', linked, 'Moved', 'Assets/Moved.prefab', project, 6);
  await confirmAsset('Moved', '新复制 6 个文件');
  const moved = join(root, '迁入素材/Moved/Assets');
  if (readFileSync(join(moved, 'T.png'), 'utf8') !== 'pixels' || existsSync(join(moved, 'Model.prefab')) ||
      !existsSync(join(moved, 'Sub/Material.mat.meta'))) throw Error('invalid Unity closure');
  await page.eval(`if (!(await api('api/items?q=GuidFixture')).items[0]?.fav) throw Error('favorite not migrated');`);

  const product = { id: '123456', provider: 'booth', title: 'Neko', sourceUrl: url };
  const artifact = { productId: product.id, rootId: 'r', relativePath: 'Shop/Neko.zip', originalAvailable: true };
  const records = { root: [{ id: 'r', label: 'main' }], product: [product], artifact: [artifact], overlay: [{ id: product.id, title: 'NekoCustom' }] };
  const catalogue = { format: 'NekoNekoAsset', version: 1, complete: true, records };
  const archivePath = 'payload/72/Shop/Neko.zip';
  const sha256 = text => createHash('sha256').update(text).digest('hex');
  const manifest = { format: 'NekoNekoAsset.full-backup', version: 1, catalogue,
    inventory: [{ ...artifact, archivePath, hash: sha256('original-neko') }] };
  const neko = { 'manifest.json': JSON.stringify(manifest), [archivePath]: 'original-neko' };
  await preview('NekoNekoAsset', 'full.zip', makeZip(Object.keys(neko), neko), 'NekoCustom', 'Shop/Neko.zip');
  await confirmAsset('NekoCustom', '新复制 1 个文件');
  await preview('NekoNekoAsset', 'catalogue.json', catalogue, 'NekoCustom', 'Shop/Neko.zip',
    { path: 'Shop/Neko.zip', content: 'original-neko' });
  await confirmAsset('NekoCustom', '新复制 0 个文件');
  const extracted = { ...artifact, originalAvailable: false, extractedPath: 'Shop/Extracted',
    extractedInventory: [{ relativePath: 'Sub/File.unitypackage' }, { relativePath: '../outside.zip' }] };
  const unpacked = { ...catalogue, records: { ...records, overlay: [], artifact: [extracted] } };
  await preview('NekoNekoAsset', 'catalogue.json', unpacked, 'Neko', 'Extracted/Sub/File.unitypackage',
    { path: 'Shop/Extracted/Sub/File.unitypackage', content: 'unpacked' });
  await confirmAsset('Neko', '新复制 1 个文件');
  const nekoDB = database(`
    CREATE TABLE entities(kind TEXT,body TEXT);
    INSERT INTO entities VALUES('root','${JSON.stringify(records.root[0])}');
    CREATE TABLE products(body TEXT);
    INSERT INTO products VALUES('${JSON.stringify({ ...product, files: [{ ...artifact, relativePath: 'Manuka.zip' }] })}');
  `);
  await preview('NekoNekoAsset', 'catalogue.sqlite3', nekoDB, 'Neko', 'Manuka.zip');
  await confirmAsset('Neko', '原位复用 1 件素材');

  const manorDB = database(`
    CREATE TABLE products(booth_id TEXT,title TEXT,url TEXT);
    INSERT INTO products VALUES('123456','Manor','${url}');
    CREATE TABLE local_files(path TEXT,filename TEXT,is_dir INTEGER,linked_product_id TEXT,candidate_product_id TEXT);
    INSERT INTO local_files VALUES('D:/old/Manuka.zip','Manuka.zip',0,'123456',NULL),('D:/old/Shinra.zip','Shinra.zip',0,NULL,'123456');
  `);
  await preview('LibManor', 'library.sqlite', manorDB, 'Manor', 'Manuka.zip');
  await confirmAsset('Manor', '原位复用 1 件素材');

  const hash = sha256('original-avatance');
  const avatanceDB = database(`
    PRAGMA journal_mode=WAL;
    CREATE TABLE products(id TEXT,name TEXT,booth_item_id TEXT,url TEXT,deleted_at TEXT);
    INSERT INTO products VALUES('product','Avatance','123456','',NULL),('idx','Indexed',NULL,'${url}',NULL);
    CREATE TABLE indexes(package_id TEXT,product_id TEXT);
    INSERT INTO indexes VALUES('source','idx');
    CREATE TABLE index_releases(package_id TEXT,files TEXT,removed INTEGER,blocked TEXT);
    INSERT INTO index_releases VALUES('source','[{"sha256":"${hash}"}]',0,NULL);
    CREATE TABLE packages(id TEXT,product_id TEXT);
    INSERT INTO packages VALUES('package','product');
    CREATE TABLE releases(id TEXT,package_id TEXT,deleted_at TEXT);
    INSERT INTO releases VALUES('one','package',NULL),('two','package',NULL);
    CREATE TABLE release_files(release_id TEXT,hash TEXT);
    INSERT INTO release_files VALUES('one','${hash}'),('two','${hash}');
    CREATE TABLE source_files(hash TEXT,name TEXT,booth_item_id TEXT,ignored INTEGER);
    INSERT INTO source_files VALUES('${hash}','Original.zip','123456',0);
  `);
  const blobPath = hash.slice(0, 2) + '/' + hash;
  await preview('Avatance', 'library.sqlite', avatanceDB, 'Indexed', 'Original.zip', { path: blobPath, content: 'original-avatance' });
  await confirmAsset('Avatance', '新复制 1 个文件');
  await confirmAsset('Indexed', '新复制 0 个文件');
  await preview('Avatance', 'library.sqlite', avatanceDB, 'Avatance', 'Original.zip', { path: blobPath, content: 'damaged' });
  await page.eval(`
    $('sourcePreviewRows').querySelector('input[type=checkbox]').click();
    $('sourceImportReview').click(); $('sourceImportConfirm').click();
    for (let i=0; i<100 && $('sourcePreviewFile').disabled; i++) await new Promise(r => setTimeout(r,50));
    if (!$('sourceImportReport').textContent.includes('校验值不符')) throw Error('corrupt blob accepted');
  `);
  if (readFileSync(join(root, '迁入素材/Avatance/Original.zip'), 'utf8') !== 'original-avatance') throw Error('Avatance filename lost');
  const versions = ['first version', 'second version'].map(content => {
    const hash = sha256(content);
    return { hash, path: hash.slice(0, 2) + '/' + hash, content };
  }).sort((a,b) => a.hash.localeCompare(b.hash));
  const sameName = database(`
    CREATE TABLE products(id TEXT,name TEXT,booth_item_id TEXT,url TEXT,deleted_at TEXT);
    INSERT INTO products VALUES('a','Versions','123456','',NULL);
    CREATE TABLE packages(id TEXT,product_id TEXT);
    INSERT INTO packages VALUES('p','a');
    CREATE TABLE releases(id TEXT,package_id TEXT,deleted_at TEXT);
    INSERT INTO releases VALUES('r','p',NULL);
    CREATE TABLE release_files(release_id TEXT,hash TEXT);
    CREATE TABLE source_files(hash TEXT,name TEXT,booth_item_id TEXT,ignored INTEGER);
    ${versions.map(v => `INSERT INTO release_files VALUES('r','${v.hash}');
      INSERT INTO source_files VALUES('${v.hash}','Suit.zip',NULL,0);`).join('')}
  `);
  await preview('Avatance', 'library.sqlite', sameName, 'Versions', 'Suit.zip', versions);
  await confirmAsset('Versions', '新复制 2 个文件');
  for (const [i, v] of versions.entries()) {
    const path = join(root, '迁入素材/Versions', i ? v.hash : '', 'Suit.zip');
    if (readFileSync(path, 'utf8') !== v.content) throw Error('overwrote a same-name version');
  }
  // Use the actual download URL so this also exercises the one-use admin
  // ticket, streamed ZIP and migration worker together.
  await page.eval(`
    const until = async fn => {
      for (let i = 0; i < 150; i++) { if (fn()) return; await new Promise(r => setTimeout(r, 50)); }
      throw Error('Timed out: ' + fn + ' ' + $('sourceExportStatus').textContent + ' ' + $('sourcePreviewStatus').textContent);
    };
    $('sourceExportTab').click();
    const rows = $('sourceExportRows'), search = $('sourceExportSearch');
    await until(() => rows.querySelector('input'));
    if ($('sourceExportNotes').checked || !$('sourceExportReview').disabled) throw Error('unsafe export defaults');
    search.value = 'Kono'; search.dispatchEvent(new Event('input'));
    if (rows.querySelectorAll('input').length !== 1) throw Error('export search: ' + rows.textContent);
    $('sourceExportSelect').click(); $('sourceExportReview').click();
    await until(() => !$('sourceExportConfirm').hidden);
    const summary = $('sourceExportSummary').textContent;
    if (!summary.includes('1 件素材') || !summary.includes('1 件有封面')) throw Error(summary);
    $('sourceExportNotes').click();
    if (!$('sourceExportConfirm').hidden || $('sourceExportDownload').hasAttribute('href')) throw Error('stale export plan');
    $('sourceExportReview').click();
    await until(() => !$('sourceExportConfirm').hidden);
    const link = $('sourceExportDownload');
    let url;
    link.addEventListener('click', e => { e.preventDefault(); url = link.href; }, {once:true});
    link.click();
    const res = await fetch(url);
    if (!res.ok || !res.headers.get('Content-Disposition')?.includes('attachment')) throw Error('missing ZIP');
    const archive = await res.blob();
    if ((await fetch(url)).status !== 410) throw Error('export ticket reusable');
    const { openModelZip } = await import('./live2d/model-zip-v1.js');
    const zip = await openModelZip(archive);
    try {
      const read = async name => (await zip.entries.get(name).read()).text();
      const manifest = JSON.parse(await read('manifest.json')), item = manifest.assets[0];
      if (manifest.assets.length !== 1 || item.note !== 'Kono memo' || item.creator !== 'Blue Shop' ||
          !item.tags.includes('KonoTag') || item.booth !== ${JSON.stringify(url)} || !zip.entries.has(item.cover) ||
          !(await read('素材清单.csv')).includes(item.booth) || (await read(item.folder + '/files/Sub/Model.zip')) !== 'original-kono') {
        throw Error('wrong export: ' + JSON.stringify(item));
      }
    } finally { await zip.close(); }
    const target = $('sourceExportTarget'), destination = $('sourceExportDestination');
    const profiles = {
      vrcal: 'VRCAL.vrclib.json', itemmanager: 'data/items.json', avatarvault: 'index.json',
      konoasset: 'metadata/otherAssets.json', hoard: 'Hoard-KonoAsset/metadata/otherAssets.json',
      miovrca: 'MioVRCA-KonoAsset/metadata/otherAssets.json', avatance: '登记参考.json',
      libmanor: 'booth-export.json', nekonekoasset: 'manifest.json',
    };
    if (target.options.length !== 10 || target.value !== 'portable') throw Error('wrong export targets');
    await until(() => $('sourceExportConfirm').hidden);
    for (const [id, index] of Object.entries(profiles)) {
      target.value = id; target.dispatchEvent(new Event('change'));
      const needsPath = ['itemmanager','vrcal'].includes(id);
      if (!target.value || destination.required !== needsPath || $('sourceExportDestinationBox').hidden === needsPath ||
          !$('sourceExportHelp').textContent || !$('sourceExportConfirm').hidden) throw Error('target settings: ' + id);
      if (needsPath) {
        destination.value = ''; destination.dispatchEvent(new Event('input'));
        if (!$('sourceExportReview').disabled) throw Error('missing destination allowed');
        destination.value = 'D:/Test'; destination.dispatchEvent(new Event('input'));
      }
      $('sourceExportReview').click();
      await until(() => !$('sourceExportConfirm').hidden);
      if (!link.textContent.includes(target.selectedOptions[0].text)) throw Error('wrong button for ' + id);
      const r = await fetch(link.href);
      if (!r.ok || !r.headers.get('Content-Disposition')?.includes('vrc-to-' + id + '-')) throw Error(id + ' download failed');
      const output = await openModelZip(await r.blob());
      try {
        const info = JSON.parse(await (await output.entries.get(index).read()).text());
        if (!JSON.stringify(info).includes('123456') || output.entries.has('素材清单.csv')) throw Error('incorrect layout: ' + id);
        if (id === 'nekonekoasset' && info.format !== 'NekoNekoAsset.full-backup') throw Error('missing Neko backup');
      } finally { await output.close(); }
    }
    $('sourcePreviewTab').click();
    const dt = new DataTransfer();
    dt.items.add(new File([archive], 'portable.zip'));
    $('sourceBackupDrop').dispatchEvent(new DragEvent('drop', {dataTransfer: dt}));
    await until(() => $('sourceBackupDrop').dataset.state === 'ready');
    if (!$('sourcePreviewRows').textContent.includes('已找到 1') ||
        !$('sourcePreviewStatus').textContent.startsWith('VRC 素材库')) throw Error('portable preview failed');
  `, 45000);
  await confirmAsset('Kono', '新复制 0 个文件');
  console.log('PASS: selected export with cover and metadata, CSV, original bytes and ZIP reimport');
  await page.device({ width: 360, height: 780, mobile: true, touch: true });
  await page.eval(`
    const guide = $('sourcePreviewPage').querySelector('.source-preview-guide');
    guide.open = true;
    if (!guide.clientWidth || guide.scrollWidth > guide.clientWidth + 1 || guide.querySelectorAll('dt').length !== 11) {
      throw Error('mobile migration guide overflow or missing sources');
    }
    const dt = new DataTransfer();
    dt.items.add(new File(['bad data'], 'library.sqlite'));
    $('sourceBackupDrop').dispatchEvent(new DragEvent('drop', {dataTransfer: dt}));
    for (let i=0; i<100 && $('sourceBackupDrop').dataset.state === 'reading'; i++) await new Promise(r => setTimeout(r,50));
    if ($('sourceBackupDrop').dataset.state !== 'error' || !$('sourcePreviewResults').hidden ||
        !$('sourcePreviewMapping').hidden || !$('sourceImportReview').disabled) throw Error('invalid database kept old preview');
    $('sourceExportTab').click();
    for (let i=0; i<100 && !$('sourceExportRows').querySelector('input'); i++) await new Promise(r => setTimeout(r,50));
    const panel = $('sourceExportPage');
    if (!panel.clientWidth || panel.scrollWidth > panel.clientWidth + 1) throw Error('mobile export overflow');
  `);
  if (!readFileSync(join(root,'Manuka.zip')).equals(makeZip([])) || existsSync(join(root,'Shinra.zip'))) throw Error('original changed or missing file was created');
  if(page.errors.length)throw Error(page.errors.join('\n'));
  console.log('PASS: preview and confirmed import from ten sources, in-place linking, archive copy, missing files and repeat import');
  console.log('PASS: encrypted export, wrong password, preview, confirmation and cancellation through the backup UI');
} finally {page?.close();if(browser)await browser.close();server.kill();await exited;rmSync(dir,{recursive:true,force:true});}
