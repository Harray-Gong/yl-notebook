#!/bin/bash
# 在 Linux 或 WSL 上打包 Windows 64 位、32 位和 Linux 版，结果在 build/dist。
# 需要：Go、Node、Wails CLI、nsis、libgtk-3-dev、libwebkit2gtk-4.1-dev
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(sed -n 's/.*"productVersion": *"\([^"]*\)".*/\1/p' wails.json)
bin=$PWD/build/bin dist=$PWD/build/dist
mkdir -p "$dist"
(cd frontend && npm install --no-audit --no-fund && npm run build)

for arch in amd64:x64 386:x86; do
  exe=$bin/ylnotebook-${arch#*:}.exe
  wails build -s -skipbindings -platform "windows/${arch%:*}" -o "$(basename "$exe")"
  makensis -V2 -INPUTCHARSET UTF8 -DVERSION="$version" -DEXE="$exe" \
    -DOUT="$dist/YL-Notebook-$version-windows-${arch#*:}-setup.exe" build/windows/setup.nsi
done

wails build -s -skipbindings -platform linux/amd64 -tags webkit2_41 -o ylnotebook-linux
root=$(mktemp -d)
trap 'rm -rf "${root:?}"' EXIT
chmod 755 "$root"
install -Dm755 "$bin/ylnotebook-linux" "$root/usr/bin/ylnotebook"
install -Dm644 LICENSE "$root/usr/share/doc/ylnotebook/copyright"
install -Dm644 build/appicon.png "$root/usr/share/icons/hicolor/1024x1024/apps/ylnotebook.png"
install -Dm644 build/appicon.png "$root/usr/share/pixmaps/ylnotebook.png"
install -Dm644 build/linux/ylnotebook.desktop "$root/usr/share/applications/ylnotebook.desktop"
mkdir "$root/DEBIAN"
cat > "$root/DEBIAN/control" <<C
Package: ylnotebook
Version: $version
Architecture: amd64
Maintainer: YL Notebook <gong86627@qq.com>
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: libc6 (>= 2.34), libgtk-3-0 | libgtk-3-0t64, libwebkit2gtk-4.1-0
Recommends: fonts-noto-cjk
Section: editors
Priority: optional
Description: YL 笔记
 本地 Markdown 笔记工具，与 Obsidian 格式相同，可以同步到云盘。
C
dpkg-deb --root-owner-group -b "$root" "$dist/YL-Notebook-$version-linux-x64.deb"
(cd "$dist" && ls -la)
