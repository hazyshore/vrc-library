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
    $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
    & $go build -trimpath -ldflags $ldflags -o ../build/vrc-library-linux-amd64 .
    if ($LASTEXITCODE -ne 0) { throw 'Linux 程序编译失败' }
} finally {
    Pop-Location
    foreach ($name in $saved.Keys) { [Environment]::SetEnvironmentVariable($name, $saved[$name], 'Process') }
}
python (Join-Path $root 'scripts\build_fpk.py')
if ($LASTEXITCODE -ne 0) { throw 'FPK 打包失败' }
