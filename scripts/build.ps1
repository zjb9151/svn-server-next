# Builds a single self-contained svn-server-next program for the target platform:
# frontend + third_party/<GOOS>-<GOARCH> components embedded into the binary.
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

# 1. Pack third_party/<platform> into the embed directory (only the target platform is embedded).
$assets = Join-Path $root 'internal\bundle\assets'
New-Item -ItemType Directory -Force $assets | Out-Null
Get-ChildItem $assets -Filter 'runtime-*.zip' | Remove-Item
$src = Join-Path $root "third_party\$platform"
if (Test-Path (Join-Path $src 'bundle.json')) {
    $zip = Join-Path $assets "runtime-$platform.zip"
    & tar.exe -a -c -f $zip -C $src *   # bsdtar writes zip entries with forward slashes
    if ($LASTEXITCODE -ne 0) { throw '打包第三方组件失败' }
    Write-Host ("已内置第三方组件 {0} ({1:N1} MB)" -f $platform, ((Get-Item $zip).Length / 1MB))
} else {
    Write-Warning "third_party\$platform 不存在，程序将不内置 Subversion/Apache，运行时使用系统安装的版本"
}

# 2. Frontend.
if (-not $SkipWeb) {
    Push-Location (Join-Path $root 'web')
    try {
        if (-not (Test-Path node_modules)) { npm ci; if ($LASTEXITCODE -ne 0) { throw 'npm ci 失败' } }
        npm run build; if ($LASTEXITCODE -ne 0) { throw '前端构建失败' }
    } finally { Pop-Location }
}

# 3. Single binary.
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
