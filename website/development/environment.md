# 开发环境配置

按你要开发的模块准备工具。

| 目标 | 开发环境 |
| --- | --- |
| Windows 桌面版 | Windows、PowerShell、Go 1.24.6、Python 3 和 Pillow。运行桌面版需要 Microsoft Edge WebView2 Runtime。 |
| 飞牛 fnOS 安装包 | Windows、PowerShell、Go 1.24.6、Python 3 和 Pillow。默认前端回归另外使用 Node.js 和 Microsoft Edge 或 Chrome。 |
| Docker 服务 | Linux x86-64 主机、Docker 和 Docker Compose。构建镜像时用 Dockerfile 中指定的 Go 版本。 |
| 文档网站 | Node.js 22.12 或更高版本，以及随附的 npm。 |

## 检查工具是否可用

::: code-group

```powershell [Windows / fnOS 打包]
go version
python --version
python -m pip install Pillow
python -c "import PIL; print(PIL.__version__)"
node --version
```

```sh [Docker 服务]
docker --version
docker compose version
```

```sh [文档网站]
node --version
npm --version
```

:::

如果 Go 没有加到 `PATH`，构建时通过 `-GoRoot` 指向包含 `bin\go.exe` 的 Go 安装目录。

[开始开发](./start.md) · [本地编译](./build.md)
