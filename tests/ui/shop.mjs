// 积分商店的独立浏览器验证；只使用临时库和测试账号。
import { spawn } from 'node:child_process';
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';
import { launchBrowser, openPage, sleep } from './cdp.mjs';
import { makeZip } from './fixture.mjs';

export async function runShopTests({ page, test, expect, login, load, ADMIN, MEMBER, screenshots = false }) {
  const open = `await openSettings();showSettingsTab('pointshop');await loadPointShop();`;
  await page.device({ width: 1440, height: 1000 });
  await test('积分商店：裁剪上传、上架限时称号及两种交付商品', async () => {
    const data = await page.eval(`
      ${open}
      const ids=[...document.querySelectorAll('[id]')].map(e=>e.id);if(new Set(ids).size!==ids.length)throw Error('页面存在重复 ID，可能导致按钮串绑');
      await api('api/contrib',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'adjust',user:${JSON.stringify(MEMBER.name)},points:500,reason:'积分商店回归测试'})});
      $('pointShopNew').click();
      $('shopName').value='星光收藏家 · 30 天';$('shopTitleText').value='星光收藏家';$('shopPrice').value=80;$('shopDays').value=30;
      $('shopDescription').value='把喜欢的素材好好收藏。限时称号，可续期。';
      const source=document.createElement('canvas');source.width=1600;source.height=800;const ctx=source.getContext('2d');
      ctx.fillStyle='#173a59';ctx.fillRect(0,0,800,800);ctx.fillStyle='#8dc8ed';ctx.fillRect(800,0,800,800);
      ctx.fillStyle='#ffffff';ctx.font='bold 90px sans-serif';ctx.fillText('COLLECTOR',180,440);
      const blob=await new Promise(resolve=>source.toBlob(resolve,'image/png'));
      await selectShopImage(new File([blob],'cover.png',{type:'image/png'}));
      const before=$('shopCropCanvas').toDataURL();
      $('shopCropZoom').value='1.4';$('shopCropZoom').dispatchEvent(new Event('input'));
      $('shopCropCanvas').dispatchEvent(new KeyboardEvent('keydown',{key:'ArrowRight',bubbles:true}));
      const changed=before!==$('shopCropCanvas').toDataURL();
      $('pointShopSave').click();await __t.until(()=>!pointShop.busy&&!pointShop.editing,10000,'商品保存');
      const title=pointShop.data.products.find(p=>p.name.startsWith('星光收藏家'));
      const response=await fetch(shopImageURL(title.image)), imageBlob=await response.blob(), image=await createImageBitmap(imageBlob);
      const imageOK=image.width===640&&image.height===640&&imageBlob.type==='image/jpeg'&&imageBlob.size<200000;image.close();
      $('pointShopNew').click();$('shopKind').value='custom';$('shopKind').dispatchEvent(new Event('change'));
      $('shopName').value='素材整理小册';$('shopDescription').value='兑换后获取整理指南和领取链接。';$('shopPrice').value=25;$('shopContent').value='私密领取内容 SHOP-SECRET\\nhttps://example.org/guide';
      $('pointShopEditor').requestSubmit();await __t.until(()=>!pointShop.busy&&!pointShop.editing);
      $('pointShopNew').click();$('shopKind').value='custom';$('shopKind').dispatchEvent(new Event('change'));
      $('shopName').value='专属素材整理';$('shopDescription').value='兑换后由管理员联系并安排发放。';$('shopPrice').value=40;$('shopStock').value=3;
      $('shopDelivery').value='manual';$('shopDelivery').dispatchEvent(new Event('change'));
      $('pointShopEditor').requestSubmit();await __t.until(()=>!pointShop.busy&&!pointShop.editing);
      pointShop.view='all';renderPointShop();return {changed,imageOK,count:pointShop.data.products.length};
    `);
    expect(data.changed && data.imageOK && data.count >= 3, JSON.stringify(data));
    if (screenshots) await capture(page, 'shop-desktop');
  });
  await test('积分商店：成员兑换、刷新重试不重复扣款、续期与佩戴', async () => {
    await login(MEMBER); await load(page);
    const result = await page.eval(`
      ${open}
      const p=pointShop.data.products.find(p=>p.kind==='title'&&p.days===30),before=pointShop.data.balance;
      const original=window.fetch;let dropped=false;
      window.fetch=async (url,opts)=>{const result=await original(url,opts);if(!dropped&&String(url)==='api/shop'&&opts?.method==='POST'&&JSON.parse(opts.body).action==='buy'){dropped=true;throw Error('模拟兑换响应丢失');}return result;};
      openShopPurchase(p);await buyShopProduct();window.fetch=original;
      if(!shopPending())throw Error('响应丢失时应保留请求');
      window.__shopBefore=before;return dropped;
    `);
    expect(result, '应模拟到响应丢失');
    await load(page);
    const state = await page.eval(`
      ${open}
      if(!shopPending())throw Error('刷新后丢失原请求');
      await buyShopProduct(true);await __t.until(()=>$('pointShopContent').textContent.includes('本次兑换有效至'));
      const first=pointShop.data.titles.find(t=>t.title==='星光收藏家'),balance=pointShop.data.balance;
      const p=pointShop.data.products.find(p=>p.id===first.id);openShopPurchase(p);await buyShopProduct();
      const renewed=pointShop.data.titles.find(t=>t.id===first.id);
      pointShop.view='owned';renderPointShop();$('pointShopContent').querySelector('[data-shop-equip]').click();await __t.until(()=>!pointShop.busy);
      const removed=!pointShop.data.title;
      $('pointShopContent').querySelector('[data-shop-equip]').click();await __t.until(()=>!pointShop.busy);
      await loadContrib();return {renewed:renewed.expires-first.expires===30*86400,balanceOK:pointShop.data.balance===balance-80,removed,board:contribView.data.board.find(r=>r.user===me.name).title==='星光收藏家',owned:pointShop.data.titles.length};
    `);
    expect(state.renewed && state.balanceOK && state.removed && state.board && state.owned === 1, JSON.stringify(state));
  });
  await test('积分商店：自动交付保密、手动发放和退款', async () => {
    let result = await page.eval(`
      const automatic=pointShop.data.products.find(p=>p.name==='素材整理小册');
      if(automatic.content)throw Error('商品列表泄露领取内容');
      openShopPurchase(automatic);await buyShopProduct();await __t.until(()=>$('pointShopContent').textContent.includes('SHOP-SECRET'));
      const link=$('pointShopContent').querySelector('.shop-delivery a');
      const safe=link?.getAttribute('href')==='https://example.org/guide'&&link.rel.includes('noopener');
      const manual=pointShop.data.products.find(p=>p.name==='专属素材整理');openShopPurchase(manual);await buyShopProduct();
      await __t.until(()=>$('pointShopContent').textContent.includes('待发放'));return safe;
    `);
    expect(result, '自动交付应显示安全链接');
    await login(ADMIN); await load(page);
    result = await page.eval(`
      ${open}pointShop.view='fulfill';renderPointShop();await __t.until(()=>$('pointShopContent').querySelector('[data-shop-order]'));
      let f=$('pointShopContent').querySelector('[data-shop-order]');f.querySelector('textarea').value='已通过约定方式发放';f.requestSubmit(f.querySelector('[value="fulfill"]'));
      await __t.until(()=>!pointShop.busy&&!$('pointShopContent').querySelector('[data-shop-order]'));
      return true;
    `);
    expect(result, '手动发放成功');
    await login(MEMBER); await load(page);
    await page.eval(`${open}pointShop.view='orders';renderPointShop();await __t.until(()=>$('pointShopContent').textContent.includes('已通过约定方式发放'));openShopPurchase(pointShop.data.products.find(p=>p.name==='专属素材整理'));await buyShopProduct();return true;`);
    await login(ADMIN); await load(page);
    await page.eval(`${open}pointShop.view='fulfill';renderPointShop();await __t.until(()=>$('pointShopContent').querySelector('[data-shop-order]'));const f=$('pointShopContent').querySelector('[data-shop-order]');f.querySelector('textarea').value='测试退款';f.requestSubmit(f.querySelector('[value="refund"]'));await __t.until(()=>!pointShop.busy&&!$('pointShopContent').querySelector('[data-shop-order]'));return true;`);
    await login(MEMBER); await load(page);
    result = await page.eval(`${open}pointShop.view='orders';renderPointShop();await __t.until(()=>$('pointShopContent').textContent.includes('已退款'));return $('pointShopContent').textContent.includes('测试退款');`);
    expect(result, '成员应看到退款结果');
  });
  await test('积分商店：手机、深色主题及编辑裁剪布局', async () => {
    await page.device({ width: 402, height: 874, mobile: true, touch: true });
    await page.eval(`pointShop.view='all';renderPointShop();return true;`);
    expect(await page.eval(`const b=document.querySelector('.settings-body');return b.scrollWidth<=b.clientWidth+1;`), '手机商品页横向溢出');
    if (screenshots) await capture(page, 'shop-mobile');
    await page.eval(`prefs.theme='dark';applyPrefs();return true;`);
    if (screenshots) await capture(page, 'shop-dark');
    await login(ADMIN);await load(page);
    await page.eval(`${open}openShopEditor(pointShop.data.products.find(p=>p.kind==='title'));return true;`);
    expect(await page.eval(`const b=document.querySelector('.settings-body');return b.scrollWidth<=b.clientWidth+1;`), '手机编辑表单横向溢出');
    if (screenshots) await capture(page, 'shop-editor-mobile');
    await page.eval(`const p=pointShop.editing;const blob=await (await fetch(shopImageURL(p.image))).blob();await selectShopImage(new File([blob],'cover.jpg',{type:'image/jpeg'}));$('shopCropCanvas').scrollIntoView({block:'center'});return true;`);
    if (screenshots) await capture(page, 'shop-crop-mobile');
    await page.device({ width: 1440, height: 1000 });
    await page.eval(`$('shopCropCanvas').scrollIntoView({block:'center'});return true;`);
    if (screenshots) await capture(page, 'shop-crop-desktop');
    await page.device({ width: 402, height: 874, mobile: true, touch: true });
    await page.eval(`const saved=window.fetch;window.fetch=async(url,opts)=>{if(String(url)==='api/shop'&&opts?.method==='POST')return new Response(JSON.stringify({error:'保存失败，请重试'}),{status:500,headers:{'Content-Type':'application/json'}});return saved(url,opts);};try{$('pointShopSave').click();await __t.until(()=>!pointShop.busy&&$('shopEditorStatus').textContent.includes('保存失败'));}finally{window.fetch=saved;}$('pointShopSave').scrollIntoView({block:'end'});return true;`);
    expect(await page.eval(`return !!pointShop.editing&&$('shopName').value.length>0&&$('shopEditorStatus').getBoundingClientRect().top>=document.querySelector('.settings-body').getBoundingClientRect().top;`), '保存失败应保留内容并在操作位置显示错误');
    if (screenshots) await capture(page, 'shop-editor-error-mobile');
    await page.eval(`closeShopEditor();closeSettings();return true;`);
    expect(!page.errors.length, '页面脚本错误：' + page.errors.join('\n'));
  });
  await test('积分商店：访客可浏览，不能兑换或读取订单', async () => {
    const visitor={name:'shop-visitor',password:'visitor-pass'};
    await page.eval(`await api('api/accounts',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'create',name:'shop-visitor',password:'visitor-pass',role:'guest'})});return true;`);
    await login(visitor);await load(page);
    const ok=await page.eval(`${open}const cards=$('pointShopContent').querySelectorAll('[data-shop-buy]');const response=await fetch('api/shop',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'buy'})});const orders=await fetch('api/shop/orders?all=1');return cards.length>0&&[...cards].every(b=>b.disabled)&&response.status===403&&orders.status===403&&!JSON.stringify(pointShop.data).includes('SHOP-SECRET');`);
    expect(ok,'访客商店权限不正确');
    await login(ADMIN);await load(page);
  });
}

async function capture(page, name) {
  await sleep(250);
  const result = await page.send('Page.captureScreenshot', { format: 'png' });
  mkdirSync('build/shop-qa', { recursive: true });
  writeFileSync('build/shop-qa/' + name + '.png', Buffer.from(result.data, 'base64'));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const work = mkdtempSync(join(tmpdir(), 'vrc-shop-test-'));
  const roots = join(work, 'library'); mkdirSync(roots);
  writeFileSync(join(roots, 'Sample.zip'), makeZip(['readme.txt']));
  const port = 19060 + Math.floor(Math.random() * 100), debug = 9500 + Math.floor(Math.random() * 100);
  const base = `http://127.0.0.1:${port}/`;
  const ADMIN = { name: 'tester', password: 'tester-pass' }, MEMBER = { name: 'shop-member', password: 'member-pass' };
  const proc = spawn(resolve(process.argv[2] || 'build/vrc-library-shop-preview.exe'), ['-listen', `127.0.0.1:${port}`, '-data', join(work, 'data'), '-roots', roots, '-admin', ADMIN.name + ':' + ADMIN.password], { stdio: 'ignore' });
  let browser, page, failed = 0;
  const expect = (v, msg) => { if (!v) throw Error(msg); };
  const test = async (name, fn) => { try { await fn();console.log('PASS '+name); } catch (error) {failed++;console.error('FAIL '+name+'\n'+error.stack);} };
  try {
    for (let i = 0; i < 100; i++) { try { if ((await fetch(base+'healthz')).ok) break; } catch {} await sleep(100); }
    browser = await launchBrowser(debug);page = await openPage(debug);await page.goto(base+'login');
    const login = async who => {
      const code = await page.eval(`const r=await fetch('api/login',{method:'POST',headers:{'Content-Type':'application/json','X-VRC-Request':'1'},body:JSON.stringify(${JSON.stringify(who)})});return r.status;`);
      expect(code===200,'登录失败');
    };
    const load = async page => {
      await page.goto(base);
      await page.eval(`window.__t={until:async(fn,ms=15000,what='条件')=>{for(let end=Date.now()+ms;Date.now()<end;){if(await fn())return;await new Promise(r=>setTimeout(r,50));}throw Error('等待超时 '+what);}};await __t.until(()=>typeof me!=='undefined'&&me.name&&typeof bindPointShop==='function');return true;`);
    };
    await login(ADMIN);await load(page);
    await page.eval(`await api('api/accounts',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({action:'create',name:${JSON.stringify(MEMBER.name)},password:${JSON.stringify(MEMBER.password)},role:'member'})});return true;`);
    await runShopTests({page,test,expect,login,load,ADMIN,MEMBER,screenshots:true});
  } finally {
    page?.close();if(browser)await browser.close();proc.kill();await sleep(500);
    if(dirname(resolve(work))===resolve(tmpdir()))try{rmSync(work,{recursive:true,force:true});}catch{}
  }
  if(failed)process.exitCode=1;
}
