function(options) {
  // Read only rendered DOM. Never inspect app stores, cookies, storage or input
  // values; this fixed function is server-owned, not supplied by API callers.
  const visible=e=>!!e&&e.getClientRects().length>0&&getComputedStyle(e).visibility!=='hidden';
  const text=e=>visible(e)?(e.innerText||'').trim():'';
  const platform=options.platform;
  const result={status:'loading',cards:[],more:false};
  const host=location.hostname;
  if(location.href==='about:blank')return result;
  const correct=platform==='ripper'?host==='forum.ripper.store':host==='www.goofish.com';
  if(!correct){result.status='login_required';result.notice='原站跳转到了登录或验证页面，请先完成登录';return result;}
  const body=text(document.body);
  if(/Just a moment|Verify you are human|安全验证|拖动滑块|访问验证|验证码/.test(body.slice(0,5000))&&document.querySelector('iframe[src*="captcha"],iframe[src*="challenge"],[class*="captcha"],#challenge-running')){
    result.status='verification_required';result.notice='原站要求验证，请完成后重新搜索';return result;
  }
  // Goofish puts its login UI in a cross-origin iframe. Its parent modal has
  // no text; inspect only the visible iframe's public destination, never its
  // document, input values or URL query parameters.
  const loginFrame=[...document.querySelectorAll('iframe')].some(e=>{
    if(!visible(e))return false;
    try{const u=new URL(e.getAttribute('src'),location.href);return ['passport.goofish.com','login.taobao.com'].includes(u.hostname)&&/login/i.test(u.pathname);}catch{return false;}
  });
  const login=platform==='ripper'?/\/login(?:[/?#]|$)/.test(location.href):loginFrame||[...document.querySelectorAll('[role="dialog"],[class*="login"],[class*="Login"]')].some(e=>visible(e)&&/扫码登录|密码登录|短信登录|登录后/.test(text(e)));
  if(login){result.status='login_required';result.notice='请先在 NAS Chrome 登录此网站，再返回重试';return result;}
  const product=raw=>{
    try{const u=new URL(raw,location.href);
      if(u.protocol!=='https:')return '';
      if(platform==='ripper'&&u.hostname==='forum.ripper.store'&&/^\/topic\/\d+(?:\/[^?#]*)?$/.test(u.pathname))return u.origin+u.pathname;
      if(platform==='xianyu'&&u.hostname==='www.goofish.com'&&u.pathname==='/item'&&/^\d{1,20}$/.test(u.searchParams.get('id')||''))return u.origin+'/item?id='+u.searchParams.get('id');
    }catch{}return '';
  };
  const images=el=>[...el.querySelectorAll('img')].filter(visible).map(i=>i.currentSrc||i.src).filter(s=>s.startsWith('https://')).slice(0,12);
  if(options.detail){
    const title=document.querySelector('h1,[component="post/header"] [component="topic/title"]');
    const desc=platform==='ripper'?document.querySelector('[component="post/content"]'):document.querySelector('[class*="desc--"],[class*="descText"],article');
    const name=text(title)||document.querySelector('meta[property="og:title"]')?.content||'';
    if(name && visible(desc)){
      const pic=images(desc),og=document.querySelector('meta[property="og:image"]')?.content;
      if(og&&og.startsWith('https://'))pic.unshift(og);
      result.cards=[{url:product(location.href),name:name.slice(0,500),desc:text(desc).slice(0,6000),images:pic,thumb:pic[0]||''}];result.status='ok';return result;
    }
  }else{
    const seen=new Set();
    for(const anchor of document.querySelectorAll('a[href]')){
      const url=product(anchor.href);if(!url||seen.has(url)||!visible(anchor))continue;
      let box=anchor;
      if(platform==='ripper')box=anchor.closest('[component="search/result"],[component="category/topic"],li')||anchor;
      else if(!anchor.querySelector('img'))box=anchor.parentElement;
      const name=text(anchor)||text(box);if(!name)continue;
      const pic=images(box),price=text(box).match(/[¥￥]\s*[\d,.]+/);
      seen.add(url);result.cards.push({url,name:name.slice(0,500),thumb:pic[0]||'',price:price?price[0]:''});
      if(result.cards.length>=60)break;
    }
    if(result.cards.length){
      result.status='ok';result.more=[...document.querySelectorAll('a[rel="next"],[component="pagination/next"] a')].some(visible);
      if(platform==='xianyu')result.notice='显示原站当前加载的结果；商品、卖家与版本请人工核对';return result;
    }
    if(/No (?:results|matches)|没有找到|暂无搜索结果|没有搜索到|未找到相关/.test(body)){
      result.status='ok';result.notice='没有找到匹配结果';return result;
    }
  }
  if(document.readyState==='complete')result.notice='页面暂未提供可识别的内容，可能尚未登录或网站结构已变化';
  return result;
}
