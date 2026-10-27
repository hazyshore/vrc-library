param([string]$GoRoot = 'D:\Fnos\_go-runtime\go')
# 桌面版（Wails v2 + WebView2）：代码在 desktop/（独立的 Go 模块）。输出到 build/desktop/，两个文件要放在一起：
#   vrc-library-desktop.exe  桌面程序（起始页：连接服务器 / 本地素材库）
#   vrc-library-server.exe   本地素材库用的素材库程序（就是 native/ 的 Windows 版，桌面程序在后台启动它）
# 设置、登录状态、本地素材库的数据在 %APPDATA%\VRC素材库，设环境变量 VRC_DESKTOP_DATA 可以换目录。
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$go = Join-Path $GoRoot 'bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { throw "找不到 Go 编译器：$go" }
$version = (Get-Content -LiteralPath (Join-Path $root 'VERSION') -Raw).Trim()
$out = Join-Path $root 'build\desktop'
New-Item -ItemType Directory -Force $out | Out-Null
$saved = @{}
foreach ($name in @('CGO_ENABLED', 'GOTOOLCHAIN', 'GOOS', 'GOARCH')) { $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
try {
    $env:GOTOOLCHAIN = 'local'
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'; $env:GOARCH = 'amd64'
    Push-Location (Join-Path $root 'native')
    try {
        & $go build -trimpath -ldflags "-s -w -X main.version=$version" -o (Join-Path $out 'vrc-library-server.exe') .
        if ($LASTEXITCODE -ne 0) { throw '素材库程序（Windows）编译失败' }
    } finally { Pop-Location }
    # 程序图标（和飞牛应用图标同一张）：生成 desktop/rsrc_windows_amd64.syso，go build 自动链接进 exe
    python (Join-Path $root 'scripts\desktop_icon.py')
    if ($LASTEXITCODE -ne 0) { throw '生成程序图标失败' }
    Push-Location (Join-Path $root 'desktop')
    try {
        & $go vet -tags production .
        if ($LASTEXITCODE -ne 0) { throw 'go vet（桌面版）失败' }
        # production：Wails 要求的构建标签；-H windowsgui：不弹黑色命令行窗口
        & $go build -tags production -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" -o (Join-Path $out 'vrc-library-desktop.exe') .
        if ($LASTEXITCODE -ne 0) { throw '桌面版编译失败' }
    } finally { Pop-Location }
} finally {
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
}
Write-Output "已编译：$out（vrc-library-desktop.exe + vrc-library-server.exe，两个放在一起）"
