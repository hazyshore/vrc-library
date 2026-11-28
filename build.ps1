param([string]$GoRoot = 'D:\Fnos\_go-runtime\go')
$ErrorActionPreference = 'Stop'
$root = $PSScriptRoot
$go = Join-Path $GoRoot 'bin\go.exe'
if (-not (Test-Path -LiteralPath $go)) { throw "找不到 Go 编译器：$go" }
$version = (Get-Content -LiteralPath (Join-Path $root 'VERSION') -Raw).Trim()
New-Item -ItemType Directory -Force (Join-Path $root 'build') | Out-Null
$saved = @{}
foreach ($name in @('GOOS', 'GOARCH', 'CGO_ENABLED', 'GOTOOLCHAIN')) { $saved[$name] = [Environment]::GetEnvironmentVariable($name, 'Process') }
Push-Location (Join-Path $root 'native')
try {
    $env:GOTOOLCHAIN = 'local'
    $env:CGO_ENABLED = '0'
    & $go test ./...
    if ($LASTEXITCODE -ne 0) { throw 'Go 测试失败' }
    & $go vet ./...
    if ($LASTEXITCODE -ne 0) { throw 'go vet 失败' }
    $ldflags = "-s -w -X main.version=$version"
    & $go build -trimpath -ldflags $ldflags -o ../build/vrc-library-preview.exe .
    if ($LASTEXITCODE -ne 0) { throw 'Windows 预览程序编译失败' }
    Copy-Item -LiteralPath (Join-Path $root 'CHANGELOG.md') -Destination (Join-Path $root 'build\CHANGELOG.md') -Force
    # 前端回归测试：用无界面的 Edge / Chrome 按电脑、手机、平板把主要流程点一遍（tests/ui/run.mjs）。
    # 设环境变量 VRC_SKIP_UI_TESTS=1 可以跳过（比如电脑上没有 Node 或浏览器时）。
    if ($env:VRC_SKIP_UI_TESTS -ne '1') {
        & node (Join-Path $root 'tests\ui\run.mjs') (Join-Path $root 'build\vrc-library-preview.exe')
        if ($LASTEXITCODE -ne 0) { throw '前端测试失败' }
    }
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
    & $go build -trimpath -ldflags "$ldflags -X main.deployment=fnos" -o ../build/vrc-library-linux-amd64 .
    if ($LASTEXITCODE -ne 0) { throw 'Linux 程序编译失败' }
} finally {
    Pop-Location
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
}
python (Join-Path $root 'scripts\build_fpk.py')
if ($LASTEXITCODE -ne 0) { throw 'FPK 打包失败' }
