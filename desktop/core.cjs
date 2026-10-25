'use strict';
const {URL}=require('node:url');
const DEFAULT_LIBRARY='https://vrc-library.hazyshore.5ddd.com/';
const PLATFORMS=['booth','ripper','xianyu'];
function webURL(raw,{library=false}={}){
  if(typeof raw!=='string'||raw.length>4096)return '';
  try{
    const u=new URL(raw);
    if(u.username||u.password)return '';
    if(u.protocol!=='https:'&&!(library&&u.protocol==='http:'))return '';
    return u.href;
  }catch{return '';}
}
function libraryURL(raw){
  const value=webURL(raw,{library:true});if(!value)return '';
  const u=new URL(value);if(u.search||u.hash)return '';return u.href;
}
function proxyURL(raw){
  if(raw==='')return '';
  if(typeof raw!=='string'||raw.length>250)throw Error('代理地址过长');
  let u;try{u=new URL(raw);}catch{throw Error('请输入 http://127.0.0.1:端口 或 socks5://地址:端口');}
  if(!['http:','https:','socks5:'].includes(u.protocol)||u.username||u.password||u.search||u.hash||(u.pathname&&u.pathname!=='/')||!u.port)throw Error('代理只填协议、地址和端口，不带密码或路径');
  return u.origin==='null'?u.protocol+'//'+u.host:u.origin;
}
function cleanConfig(input={}){
  const home=libraryURL(input.libraryURL||DEFAULT_LIBRARY);
  if(!home)throw Error('素材库地址需要 HTTP/HTTPS，不带账号、密码、查询参数');
  const mode=input.proxyMode||'system';if(!['system','direct','manual'].includes(mode))throw Error('代理方式无效');
  const proxy=proxyURL(input.proxyURL||'');if(mode==='manual'&&!proxy)throw Error('请填写商店代理地址');
  return {libraryURL:home,proxyMode:mode,proxyURL:proxy,split:input.split!==false};
}
function searchURL(platform,query=''){
  if(!PLATFORMS.includes(platform))throw Error('商店无效');
  if(typeof query!=='string'||[...query].length>500)throw Error('搜索词最多 500 字');
  const q=query.trim();
  if(platform==='booth')return q?'https://booth.pm/ja/search/'+encodeURIComponent(q):'https://booth.pm/ja/';
  if(platform==='ripper')return q?'https://forum.ripper.store/search?'+new URLSearchParams({term:q,in:'posts',showAs:'topics'}):'https://forum.ripper.store/';
  return q?'https://www.goofish.com/search?'+new URLSearchParams({q}):'https://www.goofish.com/';
}
function materialURL(platform,item={}){
  let q=item.title||'';
  const id=typeof item.booth==='string'&&/^\d{4,9}$/.test(item.booth)?item.booth:'';
  if(platform==='booth'&&id)return 'https://booth.pm/ja/items/'+id;
  if(platform==='ripper')q=id||item.source||q;
  return searchURL(platform,q);
}
function shopFor(raw){
  const s=webURL(raw);if(!s)return '';
  const h=new URL(s).hostname;
  for(const [name,domain]of [['booth','booth.pm'],['ripper','ripper.store'],['xianyu','goofish.com']])if(h===domain||h.endsWith('.'+domain))return name;
  return '';
}
function trustedLibrary(raw,configured){
  const s=webURL(raw,{library:true});if(!s)return false;
  const actual=new URL(s),base=new URL(configured);
  const root=base.pathname.endsWith('/')?base.pathname:base.pathname+'/';
  return actual.origin===base.origin&&(actual.pathname===base.pathname||actual.pathname.startsWith(root));
}
function safeFilename(raw){
  const s=String(raw||'download').split(/[\\/]/).pop().replace(/[<>:"|?*\x00-\x1f]/g,'_').replace(/[. ]+$/,'').slice(0,180);
  return !s||/^(?:CON|PRN|AUX|NUL|COM\d|LPT\d)(?:\.|$)/i.test(s)?'download_'+s:s;
}
function bounds(width,height,split,active){
  const top=104,h=Math.max(0,height-top);
  if(!split||active==='library')return {library:active==='library'?{x:0,y:top,width,height:h}:null,shop:active==='library'?null:{x:0,y:top,width,height:h}};
  const left=Math.round(width*.45);
  return {library:{x:0,y:top,width:left-2,height:h},shop:{x:left+2,y:top,width:width-left-2,height:h}};
}
module.exports={DEFAULT_LIBRARY,PLATFORMS,webURL,libraryURL,proxyURL,cleanConfig,searchURL,materialURL,shopFor,trustedLibrary,safeFilename,bounds};
