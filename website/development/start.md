# 开始开发

## 找到要改的模块

| 位置 | 内容 |
| --- | --- |
| `native/` | 素材库服务端及浏览器界面。前端代码在 `native/static/`。 |
| `desktop/` | Windows 桌面端、Unity 工程管理和桌面端集成。 |
| `fnos/` | 飞牛应用的安装和运行配置。 |
| `website/` | 本文档网站。 |

## 运行素材库前端回归

先在仓库根目录按[本地编译](./build.md)生成飞牛安装包。默认打包流程会生成 Windows 预览程序，并用该程序运行前端回归。已有对应版本预览程序时，可在仓库根目录单独重跑回归。

```powershell
node .\tests\ui\run.mjs .\build\vrc-library-preview.exe
```

改动桌面端时，编译后在 Windows 打开应用，按改动内容检查本地素材库和连接服务器。改动站点时，可以走[文档网站预览流程](./website.md)。
