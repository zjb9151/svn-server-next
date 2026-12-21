#!/usr/bin/env sh
# Builds svn-server-next program for the target platform:
# frontend is embedded, third_party components are NOT embedded (user configures paths).
# Usage: GOOS=linux GOARCH=amd64 VERSION=1.0.0 scripts/build.sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
GOOS=${GOOS:-$(go env GOOS)}
GOARCH=${GOARCH:-$(go env GOARCH)}
VERSION=${VERSION:-dev}
platform="$GOOS-$GOARCH"

# Skip bundling third_party components (removed - components are now user-configured)
# The build will NOT embed runtime-*.zip, components must be installed separately

# 1. Frontend.
if [ "${SKIP_WEB:-}" != "1" ]; then
  (cd "$root/web" && { [ -d node_modules ] || npm ci; } && npm run build)
fi

# 2. Binary (no embedded runtime).
out="$root/dist/svn-server-next-$platform"
[ "$GOOS" = windows ] && out="$out.exe"
cd "$root"
CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$out" ./cmd/svn-server-next
echo "已生成 $out"
echo "注意: 本程序不内置 Subversion/Apache 组件，请在系统设置中配置本地组件路径，或使用在线安装功能。"
