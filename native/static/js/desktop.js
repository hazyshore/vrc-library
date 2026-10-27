'use strict';
// 在桌面版（Wails 窗口，仓库里的 desktop/）里打开时：桌面版打开素材库的地址带 #vrc-desktop，
// 记在这个窗口的 sessionStorage 里（登录页 login.go 也会记），刷新、登录后都认得。
// （不能看 User-Agent：Wails 只改发出去的请求头，页面里读到的 navigator.userAgent 不带它的标记。）
// 桌面版的窗口是 Win11 的 Mica 背景，这里给页面加上 html.desktop，底色和侧栏改成半透明（styles.css 末尾）；
// 顶栏显示「切换」，回到桌面版的起始页换素材库（Mica 窗口里看不到菜单栏，快捷键 Ctrl+L 也能回去）。
// 其余和浏览器里一样：登录、下载都直接连这台素材库。
const inDesktop = (() => {
  try {
    if (location.hash === '#vrc-desktop') {
      sessionStorage.setItem('vrc-desktop', '1');
      history.replaceState(null, '', location.pathname + location.search);
    }
    return sessionStorage.getItem('vrc-desktop') === '1';
  } catch { return false; }
})();
if (inDesktop) {
  document.documentElement.classList.add('desktop');
  $('desktopSwitchBtn').hidden = false;
}
