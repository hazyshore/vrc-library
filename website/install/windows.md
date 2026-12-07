# Windows 桌面版

一台 Windows x64 电脑就能建库。桌面版直接扫描已有的 VRChat 素材目录，沿用原文件。你可以看封面、查适配、核对 BOOTH 来源，再把选中的包导入 Unity 工程。

## 启动桌面版

1. 下载 [Windows x64 正式版 ZIP](https://github.com/hazyshore/vrc-library/releases/latest)，或从已有源码[本地编译](../development/build.md)。
2. 解压整个 ZIP，保留同目录的服务端、`vrc-get.exe` 和其他随附文件。
3. 运行 `vrc-library-desktop.exe`。

## 打开本地素材库

在起始页点「本地素材库」，选择存放素材的文件夹，再设置管理员账号。首次扫描完成后，从左侧分类树浏览素材。

素材分散在多个硬盘或文件夹时，可以试用 [Windows Preview](https://github.com/hazyshore/vrc-library/releases/tag/v1.0.7-preview.1)。解压 ZIP 后运行 `Start-Preview.cmd`，再到「设置 → 常规 → 素材目录」点「添加文件夹」。各目录分别出现在左侧分类树，「全部素材」可以跨目录搜索。

## 连接已有服务器

在起始页点「连接服务器」，填写可以访问的素材库服务地址，再使用该服务器上的账号登录。以后可在顶部点「切换」或按 **Ctrl+L** 切换素材库。

窗口关闭后可以留在托盘。右键托盘图标可重新打开窗口，也可直接退出应用。
