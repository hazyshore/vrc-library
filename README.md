<p align="center">
  <img src="native/static/icon.svg" width="68" height="68" alt="">
</p>

<h1 align="center">VRC 素材库</h1>

<p align="center">
  把电脑或 NAS 上已有的素材文件夹变成自己的 VRChat 素材库。
  <br>按适配模型找衣服和发型，查看关联的 BOOTH 商品图，用搭配图记下每套造型用了哪些素材。
  <br>改模时，可以从 Windows 桌面版把选好的素材导入 Unity 工程。
  <br><sub>项目维护者 · <a href="https://github.com/hazyshore">@hazyshore</a></sub>
</p>

<p align="center">
  <strong>简体中文</strong> · <a href="README.en.md">English</a> · <a href="README.ja.md">日本語</a> · <a href="README.ko.md">한국어</a> · <a href="README.ru.md">Русский</a>
</p>

<p align="center">
  <a href="#快速开始"><strong>快速开始</strong></a> ·
  <a href="GUIDE.md">使用指南</a> ·
  <a href="native/static/docs/robot-integrations.md">机器人接入</a> ·
  <a href="#使用边界与免责声明">使用边界与免责声明</a> ·
  <a href="https://github.com/hazyshore/vrc-library/releases">版本发布</a>
</p>

<p align="center">
  <a href="https://github.com/hazyshore/vrc-library/releases/latest"><img src="https://img.shields.io/github/v/release/hazyshore/vrc-library?label=Version&amp;color=b72c47" alt="当前版本" height="20"></a>&nbsp;
  <a href="#windows-x64"><img src="docs/readme/badge-windows.png" alt="Windows x64" width="94" height="20"></a>&nbsp;
  <a href="#fnos"><img src="docs/readme/badge-fnos-zh.png" alt="飞牛 fnOS" width="74" height="20"></a>&nbsp;
  <a href="#docker"><img src="docs/readme/badge-docker.png" alt="Docker Linux x64" width="117" height="20"></a>&nbsp;
  <a href="https://discord.gg/YyeZAypWxG"><img src="https://img.shields.io/badge/Discord-Community-5865F2?logo=discord&amp;logoColor=white" alt="Discord 服务器" height="20"></a>&nbsp;
  <a href="#qq-group"><img src="https://img.shields.io/badge/QQ%20Group-1102570050-12B7F5?logo=qq&amp;logoColor=white" alt="QQ 群 1102570050" height="20"></a>
</p>

<p align="center">
  <img src="docs/readme/library-desktop.png" width="950" alt="VRC 素材库 Windows 桌面版实机截图，左侧是模型分类树，右侧是带商品封面的素材卡片">
  <br>
  <sub>Windows 桌面版实际界面。</sub>
</p>

## 能做什么

- **整理模型、服装和贴图。** 按适配模型、分类、标签或店铺筛选，查看包内展示图、TXT 和 PDF。也可改显示名称、移动素材或从回收站恢复。
- **核对 BOOTH 商品。** 关联商品号后补充封面和介绍。连接自己的 BOOTH 账号，可以核对购买记录与礼物。
- **在 Unity 工程里用上素材。** Windows 桌面版可查看 VCC / ALCOM 工程、管理 VPM 包、备份工程并导入素材，也提供可选的 AI 改模工具。
- **接到自己的工作流。** 支持导入 VTube Studio 模型和百度网盘素材，也为 QQ、Discord、Telegram 等机器人提供 HTTP API。

## 快速开始

Windows 桌面版、飞牛 FPK 和 Docker 镜像可从 [GitHub Releases](https://github.com/hazyshore/vrc-library/releases/latest) 获取，也可以[从源码构建](#从源码构建)。登录后应用会检查版本，也可在「设置 → 关于」手动检查。[应用版本检查](docs/app-updates.md)

### Windows x64

解压整个桌面版 ZIP，运行 `vrc-library-desktop.exe`。选择电脑上的素材文件夹，或连接已有的素材库服务器。

### fnOS

在飞牛应用中心手动安装 x86-64 FPK，授权素材目录后打开应用。[飞牛安装说明](GUIDE.md#安装)

### Docker

在 Linux x86-64 主机上，可从 Docker Hub 拉取 `hazyshore/vrc-library`，或导入发布页的镜像归档。默认端口是 `18891`。[Docker Hub 镜像](https://hub.docker.com/r/hazyshore/vrc-library) · [安装与更新说明](website/install/docker.md)

## 从源码构建

准备 Go 1.24.6、Python 3 和 Pillow。飞牛包构建默认使用 Node.js 和 Edge 或 Chrome 运行前端测试。在 PowerShell 中按实际安装位置填写 `-GoRoot`。

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

桌面版输出到 `build/desktop/`，飞牛包输出到 `dist/`。[完整构建说明](GUIDE.md#构建)

## 更多资料

[BOOTH 商店](docs/store-browser.md) · [百度网盘导入](docs/baidu-netdisk.md) · [Live2D](docs/live2d.md) · [机器人 HTTP API](native/static/docs/bot-api.md) · [更新日志](CHANGELOG.md)

## QQ Group

在 QQ 里搜索群号 `1102570050`。欢迎交流安装和使用，也可以在群里反馈问题。

## 爱发电

<a href="https://afdian.com/a/hazyshore"><img src="native/static/docs/afdian-support.png" width="276" height="96" alt="在爱发电支持 hazyshore"></a>

如果 VRC 素材库帮到了你，欢迎通过爱发电支持项目的开发和维护。

## 使用边界与免责声明

**请尊重创作者的素材授权。** 购买、收礼、免费下载或给朋友开账号，都不会自动扩大素材许可。开通成员下载、转发咒语或让机器人向群聊发图、发文件前，请确认作者允许该内容以这种方式提供给这些接收者。仅供浏览时请关闭原件下载，只做机器人查询时优先回复官方商品页。

在适用法律允许的范围内，项目作者、维护者及贡献者不因提供本软件而对第三方自行上传、共享或转发素材引发的侵权争议或损失承担责任。自托管实例和机器人由其实际运营者管理。

[完整声明与权利反馈说明](native/static/docs/usage-notice.md)

## 许可

自有代码采用 [MIT 许可](LICENSE)。第三方组件的许可和署名见[第三方许可说明](THIRD-PARTY-NOTICES.md)。
