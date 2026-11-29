# 本地编译

先按目标完成[开发环境配置](./environment.md)。从仓库根目录运行构建命令。Windows 命令里的 `-GoRoot` 改为本机 Go 安装目录。

::: code-group

```powershell [Windows 桌面版]
.\build-desktop.ps1 -GoRoot 'C:\Program Files\Go'
```

```powershell [飞牛 fnOS]
.\build.ps1 -GoRoot 'C:\Program Files\Go'
```

```sh [Docker 镜像]
docker compose build vrc-library
```

:::

## 查看产物

| 目标 | 产物与使用方式 |
| --- | --- |
| Windows 桌面版 | `build/desktop/`。运行 `vrc-library-desktop.exe`，保留同目录的服务端、`vrc-get.exe` 和许可文件。 |
| 飞牛 fnOS | `dist/` 中的 x86 FPK。通过飞牛应用中心手动安装。 |
| Docker | 本机镜像 `vrc-library:local`。首次运行还需要准备目录挂载和管理员初始化文件。 |

[Windows 安装](../install/windows.md) · [飞牛安装](../install/fnos.md) · [Docker 部署](../install/docker.md)
