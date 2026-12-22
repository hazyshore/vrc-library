param([string]$GoRoot = 'D:\Fnos\_go-runtime\go', [string]$OutputDir = '')
# 桌面版（Wails v2 + WebView2）：代码在 desktop/（独立的 Go 模块）。输出到 build/desktop/，两个文件要放在一起：
#   vrc-library-desktop.exe  桌面程序（起始页：连接服务器 / 本地素材库）
#   vrc-library-server.exe   本地素材库用的素材库程序（就是 native/ 的 Windows 版，桌面程序在后台启动它）
#   vrc-get.exe              读 Unity 工程装了哪些包（第三方，见 THIRD-PARTY-NOTICES.txt）
# 设置、登录状态、本地素材库的数据在 %APPDATA%\VRC素材库，设环境变量 VRC_DESKTOP_DATA 可以换目录。
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$go = Join-Path $GoRoot 'bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { throw "找不到 Go 编译器：$go" }
$version = (Get-Content -LiteralPath (Join-Path $root 'PREVIEW_VERSION') -Raw).Trim()
$out = if ($OutputDir) { [IO.Path]::GetFullPath($OutputDir) } else { Join-Path $root 'build\desktop' }
New-Item -ItemType Directory -Force $out | Out-Null
Copy-Item -LiteralPath (Join-Path $root 'CHANGELOG.md') -Destination (Join-Path $out 'CHANGELOG.md') -Force
foreach ($name in @('LICENSE', 'THIRD-PARTY-NOTICES.md', 'third_party/go/NOTICES.txt')) {
    $destination = Join-Path $out $name
    New-Item -ItemType Directory -Force (Split-Path $destination) | Out-Null
    Copy-Item -LiteralPath (Join-Path $root $name) -Destination $destination -Force
}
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
        & $go test -tags production .
        if ($LASTEXITCODE -ne 0) { throw '桌面版测试失败' }
        & $go vet -tags production .
        if ($LASTEXITCODE -ne 0) { throw 'go vet（桌面版）失败' }
        # production：Wails 要求的构建标签；-H windowsgui：不弹黑色命令行窗口
        & $go build -tags production -trimpath -ldflags "-s -w -H windowsgui -X main.version=$version" -o (Join-Path $out 'vrc-library-desktop.exe') .
        if ($LASTEXITCODE -ne 0) { throw '桌面版编译失败' }
    } finally { Pop-Location }
} finally {
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
}

# vrc-get（ALCOM 的命令行版，MIT 许可，https://github.com/vrc-get/vrc-get）：桌面版用它读 Unity 工程装了哪些包。
# 固定版本、按官方发布页给的 SHA-256 核对；下载一次后缓存在 build/tools/。升级时改这三行，并重新取那个版本的 LICENSE。
# 注意：vrc-get 后来的版本改成了 MPL 2.0，升级到那些版本时随附说明里要写明源码地址。
$vrcGetVersion = '1.9.2'
$vrcGetSha256 = '7fe9c87d0bb8a7264b63f6ddf922c93c444271561131eb5445fa6f0139755da6'
$vrcGetUrl = "https://github.com/vrc-get/vrc-get/releases/download/v$vrcGetVersion/x86_64-pc-windows-msvc-vrc-get.exe"
$vrcGetCache = Join-Path $root "build\tools\vrc-get-$vrcGetVersion\vrc-get.exe"
if (-not (Test-Path -LiteralPath $vrcGetCache)) {
    New-Item -ItemType Directory -Force (Split-Path $vrcGetCache) | Out-Null
    Write-Output "下载 vrc-get $vrcGetVersion …"
    Invoke-WebRequest -Uri $vrcGetUrl -OutFile $vrcGetCache -UseBasicParsing
}
if ((Get-FileHash -LiteralPath $vrcGetCache -Algorithm SHA256).Hash.ToLower() -ne $vrcGetSha256) {
    Remove-Item -LiteralPath $vrcGetCache
    throw 'vrc-get 的校验值对不上，已删除下载的文件'
}
Copy-Item -LiteralPath $vrcGetCache (Join-Path $out 'vrc-get.exe') -Force
$license = Get-Content -LiteralPath (Join-Path $root 'desktop\third_party\vrc-get-LICENSE.txt') -Raw
$notice = "VRC 素材库桌面版附带的第三方程序`r`n`r`nvrc-get.exe $vrcGetVersion`r`n来源：https://github.com/vrc-get/vrc-get （未修改的官方发布程序）`r`n许可：MIT`r`n`r`n" + ($license -replace "(?<!`r)`n", "`r`n")
$ratsLicense = [IO.File]::ReadAllText((Join-Path $root 'desktop\unity-plugin\com.hazyshore.vrclib\ThirdParty-RATS-LICENSE.txt'))
$notice += "`r`n`r`nRATS Animator 信息显示代码（已改编）`r`n来源：https://github.com/rrazgriz/RATS`r`n版本：1.3.2，commit 384b3f3bc1d5b8389ed8c27fb3268b19593a5c9d`r`n改编范围：节点内标签、图层 WD、参数类型显示；接入 VRC 素材库原生图回调。`r`n`r`n" + ($ratsLicense -replace "(?<!`r)`n", "`r`n")
$mcpLicense = [IO.File]::ReadAllText((Join-Path $root 'desktop\third_party\unity-mcp\LICENSE'))
$notice += "`r`n`r`nMCP for Unity（已改编，改动见 third_party/unity-mcp/VENDORED.md）`r`n来源：https://github.com/CoplayDev/unity-mcp`r`n版本：10.3.1-beta.7`r`n`r`n" + ($mcpLicense -replace "(?<!`r)`n", "`r`n")
[IO.File]::WriteAllText((Join-Path $out 'THIRD-PARTY-NOTICES.txt'), $notice, [Text.UTF8Encoding]::new($true))
# 0.148.24 起桌面版不带 Live2D（AI 改模页的看板娘去掉了）；输出目录里旧版本留下的 live2d 文件夹删掉
$live2dOut = Join-Path $out 'live2d'
if (Test-Path -LiteralPath $live2dOut) { Remove-Item -LiteralPath $live2dOut -Recurse -Force }
Write-Output "已编译：$out（vrc-library-desktop.exe、vrc-library-server.exe、vrc-get.exe 放在一起）"
