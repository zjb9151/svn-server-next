#!/usr/bin/env sh
# Builds a single self-contained svn-server-next program for the target platform:
# frontend + third_party/<GOOS>-<GOARCH> components embedded into the binary.
# Usage: GOOS=linux GOARCH=amd64 VERSION=1.0.0 scripts/build.sh
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
GOOS=${GOOS:-$(go env GOOS)}
GOARCH=${GOARCH:-$(go env GOARCH)}
VERSION=${VERSION:-dev}
platform="$GOOS-$GOARCH"

assets="$root/internal/bundle/assets"
mkdir -p "$assets"
rm -f "$assets"/runtime-*.zip
src="$root/third_party/$platform"
if [ -f "$src/bundle.json" ]; then
  (cd "$src" && zip -qr -X "$assets/runtime-$platform.zip" .)
  echo "已内置第三方组件 $platform"
else
  echo "警告: third_party/$platform 不存在，程序将不内置 Subversion/Apache，运行时使用系统安装的版本" >&2
fi

if [ "${SKIP_WEB:-}" != "1" ]; then
  (cd "$root/web" && { [ -d node_modules ] || npm ci; } && npm run build)
fi

out="$root/dist/svn-server-next-$platform"
[ "$GOOS" = windows ] && out="$out.exe"
cd "$root"
CGO_ENABLED=0 GOOS=$GOOS GOARCH=$GOARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$out" ./cmd/svn-server-next
echo "已生成 $out"
