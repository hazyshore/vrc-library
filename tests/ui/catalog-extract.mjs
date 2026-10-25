import {readFileSync} from 'node:fs';
import {openPage} from './cdp.mjs';

// Synthetic pages, intercepted before network: exercise the actual server-owned
// DOM reader in Chromium, including hidden content and cross-site link rejection.
export async function verifyCatalogExtractor(port){
  const page=await openPage(port);
  const source=readFileSync(new URL('../../native/store_catalog_extract.js',import.meta.url),'utf8');
  let html='';
  page.on(msg=>{if(msg.method==='Fetch.requestPaused')page.send('Fetch.fulfillRequest',{requestId:msg.params.requestId,responseCode:200,responseHeaders:[{name:'Content-Type',value:'text/html; charset=utf-8'}],body:Buffer.from(html).toString('base64')}).catch(()=>{});});
  await page.send('Fetch.enable',{patterns:[{urlPattern:'*'}]});
  const read=async(url,body,options)=>{
    html='<!doctype html><meta charset="utf-8">'+body;
    await page.goto(url);
    return page.eval('return ('+source+')('+JSON.stringify(options)+');');
  };
  const assert=(ok,why)=>{if(!ok)throw new Error(why);};
  try{
    let d=await read('https://forum.ripper.store/search?term=hair','<ul><li component="search/result"><a href="/topic/123/hair">Hair for Kikyo</a></li><li style="display:none"><a href="/topic/999/secret">Hidden</a></li><li><a href="https://forum.ripper.store.evil/topic/44/fake">Fake</a></li></ul>',{platform:'ripper'});
    assert(d.status==='ok'&&d.cards.length===1&&d.cards[0].name==='Hair for Kikyo','论坛结果读取或可见性过滤失败');
    d=await read('https://forum.ripper.store/login','<h1>Login</h1><input value="private password">',{platform:'ripper'});
    assert(d.status==='login_required'&&!JSON.stringify(d).includes('private'),'论坛登录应明确提示，不能读输入值');
    d=await read('https://www.goofish.com/search?q=Hair','<a href="/item?id=123&tracking=x"><span>桔梗 Hair</span><span>¥ 15</span></a><a href="/item?id=123">Duplicate</a><a href="/item?id=invalid">Wrong</a>',{platform:'xianyu'});
    assert(d.cards.length===1&&d.cards[0].price==='¥ 15'&&d.cards[0].url==='https://www.goofish.com/item?id=123','闲鱼商品去重、价格或链接解析失败');
    d=await read('https://www.goofish.com/search?q=Hair','<div role="dialog">扫码登录</div>',{platform:'xianyu'});
    assert(d.status==='login_required','闲鱼登录弹窗未识别');
    d=await read('https://www.goofish.com/search?q=Hair','<div class="login-modal-wrap"><iframe id="alibaba-login-box" src="https://passport.goofish.com/mini_login.htm"></iframe></div><p>没有搜索到商品</p>',{platform:'xianyu'});
    assert(d.status==='login_required','真实结构的跨域登录框不能误判为空结果');
    d=await read('https://www.goofish.com/item?id=123','<h1>桔梗服装</h1><article>正版商品介绍</article><input value="private">',{platform:'xianyu',detail:true});
    assert(d.status==='ok'&&d.cards[0].desc==='正版商品介绍'&&!JSON.stringify(d).includes('private'),'商品详情应只读可见介绍');
    d=await read('https://www.goofish.com/search?q=Hair','<div>页面结构未知</div>',{platform:'xianyu'});
    assert(d.status==='loading'&&d.cards.length===0,'未知页面不能当成没有结果');
  }finally{await page.send('Page.close');page.close();}
}
