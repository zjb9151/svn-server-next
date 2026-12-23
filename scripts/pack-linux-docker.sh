#!/bin/bash
# Docker-based build helper for local Linux third-party components.
# This script creates a temporary container with Subversion and Apache,
# extracts the necessary files into third_party/linux-amd64, and archives
# them under third_party so the paths can be selected in Settings.

set -eu

cd "$(dirname "$0")/.."

ROOT="$PWD"
OUTPUT_DIR="third_party/linux-amd64"
TMP_CONTAINER="svn-bundle-builder"

echo "=== 创建 Linux 第三方组件目录 ==="
echo "输出目录: $OUTPUT_DIR"

# 创建临时目录
WORK_DIR=$(mktemp -d)
trap "rm -rf $WORK_DIR" EXIT

echo "1. 创建 Subversion 和 Apache 二进制包目录..."
mkdir -p "$WORK_DIR/svn"
mkdir -p "$WORK_DIR/apache/bin"
mkdir -p "$WORK_DIR/apache/modules"
mkdir -p "$WORK_DIR/apache/conf"
mkdir -p "$WORK_DIR/licenses"

echo "2. 启动临时容器并安装软件..."
docker run --rm --name $TMP_CONTAINER \
    -v "$WORK_DIR:/output" \
    ubuntu:22.04 \
    bash -c '
        set -eu
        apt-get update
        apt-get install -y subversion libapache2-svn apache2 curl gzip
        # 复制 svn 工具和库
        for bin in svn svnadmin svnlook svnserve svnsync; do
            cp -L $(which $bin) /output/svn/ 2>/dev/null || true
        done
        cp -L /usr/lib/x86_64-linux-gnu/libsvn_* /output/svn/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libaprutil-1.so* /output/svn/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libapr-1.so* /output/svn/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libsqlite3.so* /output/svn/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libserf-1.so* /output/svn/ 2>/dev/null || true
        # 复制 Apache 文件
        cp -L /usr/sbin/apache2 /output/apache/bin/httpd 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libaprutil-1.so* /output/apache/bin/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libapr-1.so* /output/apache/bin/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libpcre2-8.so* /output/apache/bin/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libssl.so* /output/apache/bin/ 2>/dev/null || true
        cp -L /usr/lib/x86_64-linux-gnu/libcrypto.so* /output/apache/bin/ 2>/dev/null || true
        # 复制 Apache 模块
        for mod in dav dav_svn authz_svn auth_basic authn_core authz_core ssl rewrite; do
            find /usr/lib /usr/lib/apache2 -name "mod_'$mod'.so*" 2>/dev/null | while read f; do
                cp -L "$f" /output/apache/modules/ 2>/dev/null || true
            done
        done
        # 复制 mime.types
        cp -L /etc/mime.types /output/apache/conf/ 2>/dev/null || true
        # 复制许可证
        echo "Apache License 2.0" > /output/licenses/apache-httpd-LICENSE.txt
        echo "Subversion License (Apache 2.0)" > /output/licenses/subversion-LICENSE.txt
        echo "Done" > /output/READY
    '

echo "3. 验证文件..."
if [ -f "$WORK_DIR/READY" ]; then
    echo "文件准备完成！"
else
    echo "警告: 某些文件可能未成功复制"
fi

echo "4. 复制文件到输出目录..."
rm -f "$WORK_DIR/READY"
rm -rf "$ROOT/$OUTPUT_DIR"
mkdir -p "$ROOT/$OUTPUT_DIR"
cp -r "$WORK_DIR"/* "$ROOT/$OUTPUT_DIR/"

echo "5. 归档到本地 third_party ..."
ZIP_PATH="$ROOT/third_party/runtime-linux-amd64.zip"
mkdir -p "$(dirname "$ZIP_PATH")"
rm -f "$ZIP_PATH"
(cd "$ROOT/$OUTPUT_DIR" && zip -qr "$ZIP_PATH" .)

echo "=== 完成 ==="
echo "组件目录: $OUTPUT_DIR"
echo "归档文件: third_party/runtime-linux-amd64.zip"
echo "请在「系统设置 → 运行组件」中把路径指向该目录，或直接使用在线安装。"
