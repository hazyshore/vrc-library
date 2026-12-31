# macOS 桌面版测试

适用于 Apple Silicon 和 macOS 13 或更新版本。用「本地素材库」管理这台 Mac 上的素材，也可以用「连接服务器」打开已有的飞牛或其他素材库。

启动页右上角可选择简体中文、英语、日语或跟随系统。登录后，语言会在当前账号和客户端间同步。连接远程素材库时请同时更新服务器，详见[多语言与账号同步](fnos-i18n.md)。

## 在 Mac 上构建

准备 Go 1.24.6 和 Xcode 命令行工具（`xcode-select --install`）。从仓库根目录构建并打开应用。

```bash
bash build-macos.sh
open 'build/macos/VRC 素材库.app'
```

同一目录下的 `vrc-library-macos-arm64-<版本>.zip` 是测试包。构建脚本使用临时签名供本机开发测试。正式分发时再使用 Developer ID 签名并提交 Apple 公证。

## 验收本机建库和连接服务器

1. 准备临时目录，放入一份可公开测试的素材。在起始页点「本地素材库」，选择目录并新建管理员账号。
2. 登录，确认能看到扫描结果、搜索和预览。试一次上传和下载，再从工具栏打开 macOS 的「下载」文件夹确认原件可用。
3. 退出再打开，确认原来的库、目录和整理记录仍然存在。应用数据默认在 `~/Library/Application Support/VRC素材库`，素材保留在原目录。
4. 用 `⌘L` 回到起始页。连接测试 NAS 的素材库，然后切回本地库，确认两边的登录和数据互相独立。

可以从终端启动测试实例，让它使用一个全新的应用数据目录。

```bash
VRC_DESKTOP_DATA="$(mktemp -d)" 'build/macos/VRC 素材库.app/Contents/MacOS/vrc-library'
```

本地服务启动报错时，可查看应用数据目录内的 `local-server.log`。
