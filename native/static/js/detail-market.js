'use strict';

// 闲鱼找相似：把当前素材的封面全屏放大，让手机闲鱼的识图功能对着屏幕扫。只用本机封面，不请求外部服务。
function bindMaterialMarket() {
  $('detailActions').addEventListener('click', (e) => {
    if (e.target.closest('[data-xianyu-similar]') && state.detail) openXianyuSimilar(state.detail);
  });
}

function openXianyuSimilar(item) {
  if (!item?.cover) {
    toast('这件素材没有封面，无法展示大图');
    return;
  }
  if (state.detail !== item) return;
  const index = item.images.indexOf(item.cover);
  if (index >= 0) {
    // 封面在图片列表里：切到那张，用正常的看大图
    state.imageIndex = index;
    renderStage();
    $('viewer').hidden = false;
    renderViewer();
  } else {
    $('viewer').hidden = false;
    $('viewerImg').src = thumbURL(item, item.cover, 1600);
    $('viewerImg').alt = item.cover;
    $('viewer').classList.remove('actual');
  }
  $('viewer').classList.add('scan-mode');
  $('viewerScanGuide').hidden = false;
  $('viewerPrev').hidden = true;
  $('viewerNext').hidden = true;
  $('viewerIndex').textContent = '点击图片可切换原始大小';
  $('viewerClose').focus();
}
