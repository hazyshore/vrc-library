'use strict';
// 在桌面版（Wails 窗口，仓库里的 desktop/）里打开时：Wails 会在 User-Agent 末尾加「wails.io」。
// 桌面版的窗口是 Win11 的 Mica 背景，这里给页面加上 html.desktop，底色和侧栏改成半透明（styles.css 末尾）。
// 其余和浏览器里一样：登录、下载都直接连这台素材库。
if (/\bwails\.io\b/.test(navigator.userAgent)) document.documentElement.classList.add('desktop');
