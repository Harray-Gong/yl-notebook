#!/bin/bash
# 在苹果电脑上打包，Intel 和 Apple 芯片通用，结果在 build/dist。
# 需要：Xcode 命令行工具（xcode-select --install）、Go、Node、Wails CLI
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(sed -n 's/.*"productVersion": *"\([^"]*\)".*/\1/p' wails.json)
mkdir -p build/dist
wails build -clean -skipbindings -platform darwin/universal
root=$(mktemp -d)
trap 'rm -rf "${root:?}"' EXIT
app="$root/YL笔记.app"
cp -R build/bin/*.app "$app"
codesign --force --deep --sign - "$app" # 临时签名；没有苹果开发者账号时，首次打开需在系统设置里允许
ln -s /Applications "$root/Applications"
hdiutil create -volname "YL笔记" -srcfolder "$root" -ov -format UDZO "build/dist/YL-Notebook-$version-macos-universal.dmg"
