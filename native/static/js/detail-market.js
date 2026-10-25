'use strict';

// Show the local cover for phone scanning; no external service request.
function bindMaterialMarket(){
  $('detailActions').addEventListener('click',e=>{if(e.target.closest('[data-xianyu-similar]')&&state.detail)openXianyuSimilar(state.detail);});
}

function openXianyuSimilar(item){
  if(!item?.cover){toast('这件素材没有封面，无法展示大图');return;}
  if(state.detail!==item)return;
  const index=item.images.indexOf(item.cover);
  if(index>=0){state.imageIndex=index;renderStage();$('viewer').hidden=false;renderViewer();}
  else{$('viewer').hidden=false;$('viewerImg').src=thumbURL(item,item.cover,1600);$('viewerImg').alt=item.cover;$('viewer').classList.remove('actual');}
  $('viewer').classList.add('scan-mode');$('viewerScanGuide').hidden=false;
  $('viewerPrev').hidden=true;$('viewerNext').hidden=true;$('viewerIndex').textContent='点击图片可切换原始大小';$('viewerClose').focus();
}
