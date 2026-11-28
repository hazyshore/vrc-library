# VRC 素材库

管理电脑或 NAS 上的 VRChat 模型、服装、贴图和 UnityPackage。用图片预览、适配模型和 BOOTH 商品资料查找素材，也能在 Windows 桌面版管理 Unity 工程并导入素材。

[使用指南](GUIDE.md) · [更新日志](CHANGELOG.md) · [版本发布](https://github.com/hazyshore/vrc-library/releases)

## 主要功能

- **浏览和整理素材**：按分类、适配模型、标签和店铺筛选。可改显示名称、移动到其他分类，以及在回收站恢复误删的素材。
- **核对 BOOTH 商品**：绑定商品号后补充封面和介绍。连接 BOOTH 账号可核对已购与礼物，商品浏览支持按适配模型筛选。
- **预览和导入文件**：查看图片、包内展示图、TXT 和 PDF。可上传本地文件，也可配置从百度网盘导入。
- **管理 Unity 工程**：Windows 桌面版可查看 VCC / ALCOM 工程、管理 VPM 软件包、备份工程，将素材导入当前工程，并使用可选的 AI 改模工具。

## 开始使用

| 运行方式 | 第一步 |
| --- | --- |
| **Windows x64** | 解压整个桌面版包，运行 `vrc-library-desktop.exe`。在起始页选择本地素材文件夹，或填写已有素材库服务的地址。 |
| **飞牛 fnOS x86-64** | 在应用中心手动安装 FPK，给应用授权素材目录，再打开 VRC 素材库。详见[飞牛安装](GUIDE.md#安装)。 |
| **Docker（Linux x86-64）** | 在 `compose.yaml` 配置数据和素材目录的挂载，再运行 `docker compose up -d`。默认端口为 `18891`。 |

## 从源码构建

构建需要 Go 1.24.6、Python 3 和 Pillow。飞牛构建还会用 Node.js 和 Edge 或 Chrome 运行前端测试。在 Windows PowerShell 中执行以下命令，并按实际安装位置填写 `-GoRoot`。

```powershell
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'  # Windows 桌面版
.\build.ps1 -GoRoot 'C:\Program Files\Go'         # 飞牛 FPK
```

桌面版输出到 `build/desktop/`，FPK 输出到 `dist/`。完整依赖和测试方法见[构建说明](GUIDE.md#构建)。

## 更多文档

[QQ / Discord / Telegram 机器人接入](native/static/docs/robot-integrations.md) · [机器人 HTTP API](native/static/docs/bot-api.md) · [Coopanion 插件源码](extensions/cortico-world-vrc-library)

[BOOTH 商店](docs/store-browser.md) · [百度网盘导入](docs/baidu-netdisk.md) · [Live2D 看板娘](docs/live2d.md) · [素材库 MCP](docs/mcp.md)
