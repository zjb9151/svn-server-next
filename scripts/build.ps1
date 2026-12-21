# Builds svn-server-next program for the target platform:
# frontend is embedded, third_party components are NOT embedded (user configures paths).
# Usage: scripts\build.ps1 [-GOOS windows|linux] [-GOARCH amd64|arm64] [-Version x.y.z]
param(
    [string]$GOOS = 'windows',
    [string]$GOARCH = 'amd64',
    [string]$Version = 'dev',
    [switch]$SkipWeb
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$platform = "$GOOS-$GOARCH"

# Skip bundling third_party components (removed - components are now user-configured)
# The build will NOT embed runtime-*.zip, components must be installed separately

# 1. Frontend.
if (-not $SkipWeb) {
    Push-Location (Join-Path $root 'web')
    try {
        if (-not (Test-Path node_modules)) { npm ci; if ($LASTEXITCODE -ne 0) { throw 'npm ci 失败' } }
        npm run build; if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
    } finally { Pop-Location }
}

# 2. Binary (no embedded runtime).
$out = Join-Path $root "dist\svn-server-next-$platform"
if ($GOOS -eq 'windows') { $out += '.exe' }
Push-Location $root
try {
    $env:CGO_ENABLED = '0'; $env:GOOS = $GOOS; $env:GOARCH = $GOARCH
    go build -trimpath -ldflags "-s -w -X main.version=$Version" -o $out ./cmd/svn-server-next
    if ($LASTEXITCODE -ne 0) { throw 'go build 失败' }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH -ErrorAction SilentlyContinue
    Pop-Location
}
Write-Host ("已生成 {0} ({1:N1} MB)" -f $out, ((Get-Item $out).Length / 1MB))
Write-Host "注意: 本程序不内置 Subversion/Apache 组件，请在系统设置中配置本地组件路径，或使用在线安装功能。"
