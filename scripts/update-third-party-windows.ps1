# Maintainer tool: refreshes third_party/windows-amd64 (Subversion + Apache httpd for Windows).
# Only needed when upgrading component versions; normal builds use the committed third_party folder offline.
#
# Sources (pinned by SHA-256):
#   - Subversion 1.15.0 + mod_dav_svn/mod_authz_svn : https://github.com/nono303/win-svn
#   - Apache httpd 2.4.72 (VS18 Win64)               : https://www.apachelounge.com/download/
#   - vcruntime140.dll (VC++ runtime)                 : python.org embeddable package
# Downloads are cached in build/cache. If github.com is unreachable a mirror is tried.
param(
    [string]$CacheDir = (Join-Path $PSScriptRoot '..\build\cache'),
    [string]$Output = (Join-Path $PSScriptRoot '..\third_party\windows-amd64')
)
$ErrorActionPreference = 'Stop'

$sources = @(
    @{ Name = 'svn.zip'; Url = 'https://github.com/nono303/win-svn/releases/download/1.15.0/vs18-x64-avx.zip'
       Sha = '4C369A97FEDCFD9FCBC70D1418E30354206256B15B8CDD3B310F91F093322180' },
    @{ Name = 'httpd.zip'; Url = 'https://www.apachelounge.com/download/VS18/binaries/httpd-2.4.72-261209-Win64-VS18.zip'
       Sha = '12940BA85884332B3CBF6C0E3B03DD74819087DF6BC42032B4105B7D847C61A2' },
    @{ Name = 'python-embed.zip'; Url = 'https://www.python.org/ftp/python/3.14.2/python-3.14.2-embed-amd64.zip'
       Sha = 'F05E28D161C6B15AF64A7CB7F08B4A22B3A6B03EEE71BAEE24EA557B3BDD5798' }
)
$version = 'Subversion 1.15.0 / Apache httpd 2.4.72'

function Get-Source($s) {
    $file = Join-Path $CacheDir $s.Name
    if ((Test-Path $file) -and (Get-FileHash $file -Algorithm SHA256).Hash -eq $s.Sha) { return $file }
    $urls = @($s.Url)
    if ($s.Url -like 'https://github.com/*') { $urls += 'https://gh-proxy.com/' + $s.Url }
    foreach ($u in $urls) {
        Write-Host "下载 $u"
        Remove-Item $file -ErrorAction SilentlyContinue
        & curl.exe -fsSL --retry 3 --connect-timeout 20 --speed-limit 1000 --speed-time 60 -o $file $u
        if ($LASTEXITCODE -eq 0 -and (Get-FileHash $file -Algorithm SHA256).Hash -eq $s.Sha) { return $file }
        Write-Warning "下载失败或校验和不匹配: $u"
    }
    throw "无法获取 $($s.Name)。可手动下载 $($s.Url) 放到 $file 后重试。"
}

New-Item -ItemType Directory -Force $CacheDir | Out-Null
$CacheDir = (Resolve-Path $CacheDir).Path
$files = @{}
foreach ($s in $sources) { $files[$s.Name] = Get-Source $s }

$work = Join-Path $CacheDir 'work'
Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
foreach ($n in 'svn', 'httpd', 'py') { New-Item -ItemType Directory -Force (Join-Path $work $n) | Out-Null }
Expand-Archive $files['svn.zip'] (Join-Path $work 'svn')
Expand-Archive $files['httpd.zip'] (Join-Path $work 'httpd')
Expand-Archive $files['python-embed.zip'] (Join-Path $work 'py')
$svnSrc = Join-Path $work 'svn'
$apSrc = Join-Path $work 'httpd\Apache24'
$vcrt = Join-Path $work 'py\vcruntime140.dll'

$out = Join-Path $work 'runtime'
$svnDir = Join-Path $out 'svn'
$apBin = Join-Path $out 'apache\bin'
$apMod = Join-Path $out 'apache\modules'
$apConf = Join-Path $out 'apache\conf'
$lic = Join-Path $out 'licenses'
foreach ($d in $svnDir, $apBin, $apMod, $apConf, $lic) { New-Item -ItemType Directory -Force $d | Out-Null }

# Subversion command line tools with their own dependency set (svn/deps).
foreach ($e in 'svn', 'svnadmin', 'svnlook', 'svnserve', 'svnsync', 'svnrdump', 'svnmucc', 'svnversion', 'svndumpfilter') {
    Copy-Item (Join-Path $svnSrc "$e.exe") $svnDir
}
Get-ChildItem $svnSrc -Filter 'libsvn_*.dll' | Where-Object Name -ne 'libsvnjavahl-1.dll' | Copy-Item -Destination $svnDir
Copy-Item (Join-Path $svnSrc 'deps\*.dll') $svnDir
Copy-Item $vcrt $svnDir

# Apache keeps its own APR/OpenSSL; mod_dav_svn needs the svn repository libraries next to httpd.exe.
foreach ($f in 'httpd.exe', 'libhttpd.dll', 'libapr-1.dll', 'libaprutil-1.dll', 'libapriconv-1.dll', 'pcre2-8.dll', 'libcrypto-3-x64.dll', 'libssl-3-x64.dll') {
    Copy-Item (Join-Path $apSrc "bin\$f") $apBin
}
foreach ($f in 'libsvn_repos-1', 'libsvn_fs-1', 'libsvn_fs_fs-1', 'libsvn_fs_x-1', 'libsvn_fs_util-1', 'libsvn_delta-1', 'libsvn_subr-1') {
    Copy-Item (Join-Path $svnSrc "$f.dll") $apBin
}
Copy-Item (Join-Path $svnSrc 'deps\libsqlite3.dll'), (Join-Path $svnSrc 'deps\z.dll') $apBin
Copy-Item $vcrt $apBin

$mods = 'authn_core', 'authn_file', 'authz_core', 'authz_user', 'auth_basic', 'authn_socache', 'alias', 'mime',
        'log_config', 'setenvif', 'socache_shmcb', 'ssl', 'rewrite', 'dav'
foreach ($m in $mods) { Copy-Item (Join-Path $apSrc "modules\mod_$m.so") $apMod }
Copy-Item (Join-Path $svnSrc 'mod_dav_svn.so'), (Join-Path $svnSrc 'mod_authz_svn.so') $apMod
Copy-Item (Join-Path $apSrc 'conf\mime.types') $apConf
Copy-Item (Join-Path $apSrc 'LICENSE.txt') (Join-Path $lic 'apache-httpd-LICENSE.txt')
Copy-Item (Join-Path $apSrc 'NOTICE.txt') (Join-Path $lic 'apache-httpd-NOTICE.txt')
Copy-Item (Join-Path $work 'py\LICENSE.txt') (Join-Path $lic 'python-LICENSE.txt') -ErrorAction SilentlyContinue
Set-Content (Join-Path $lic 'README.txt') "Subversion (Apache License 2.0): https://subversion.apache.org  Windows build: https://github.com/nono303/win-svn`nApache httpd (Apache License 2.0): https://httpd.apache.org  Windows build: https://www.apachelounge.com`nvcruntime140.dll: Microsoft Visual C++ Redistributable, taken from the python.org embeddable package."

# Smoke test before packaging.
& (Join-Path $svnDir 'svnadmin.exe') --version --quiet
if ($LASTEXITCODE -ne 0) { throw 'svnadmin 无法运行' }

$manifest = [ordered]@{
    version       = $version
    svn_dir       = 'svn'
    apache_root   = 'apache'
    apache_binary = 'apache/bin/httpd.exe'
    modules       = @(($mods + 'dav_svn', 'authz_svn') | ForEach-Object { [ordered]@{ name = "${_}_module"; file = "modules/mod_$_.so" } })
}
$manifest | ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii (Join-Path $out 'bundle.json')

Remove-Item -Recurse -Force $Output -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Force (Split-Path $Output) | Out-Null
Move-Item $out $Output
Write-Host "已更新 $(Resolve-Path $Output)，请提交 third_party 目录的变更"
