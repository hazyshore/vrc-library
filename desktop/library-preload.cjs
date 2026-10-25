'use strict';
// This bridge is attached only to the configured NAS view. It reads visible
// material labels, never app stores/cookies/passwords, and has no filesystem API.
const {ipcRenderer}=require('electron');
const originArg=process.argv.find(a=>a.startsWith('--vrc-library-origin='));
const allowed=originArg?.slice('--vrc-library-origin='.length);
window.addEventListener('DOMContentLoaded',()=>{
  if(location.origin!==allowed)return;
  document.addEventListener('click',event=>{
    const target=event.target.closest?.('[data-shop-search],#storeBrowserBtn,a[href]');
    if(!target)return;
    let payload;
    if(target.id==='storeBrowserBtn')payload={platform:'booth',title:''};
    else if(target.dataset.shopSearch){
      const title=document.getElementById('detailTitle')?.innerText?.trim()||'';
      const booth=document.getElementById('detailChips')?.innerText?.match(/Booth\s*#(\d{4,9})/)?.[1]||'';
      const source=document.querySelector('#detailActions a[href]')?.getAttribute('href')||'';
      payload={platform:target.dataset.shopSearch,title,booth,source};
    }else{
      try{const u=new URL(target.href);if(u.protocol!=='https:')return;const h=u.hostname;const platform=h==='booth.pm'||h.endsWith('.booth.pm')?'booth':h==='forum.ripper.store'?'ripper':h==='www.goofish.com'?'xianyu':'';if(!platform)return;payload={platform,url:u.href};}catch{return;}
    }
    event.preventDefault();event.stopImmediatePropagation();
    ipcRenderer.invoke('library-open-shop',payload).catch(()=>{});
  },true);
});
