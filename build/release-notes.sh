#!/bin/bash
# 按目录里实际有的安装包生成下载说明
set -euo pipefail
cd "$1"
echo "| 你的电脑 | 下载这个 |"
echo "|---|---|"
row() { local f; for f in $2; do [ -e "$f" ] && echo "| $1 | \`$f\` |"; done; return 0; }
row "Windows 10、11（64 位，大多数电脑）" '*windows-x64*'
row "Windows 10（32 位）" '*windows-x86*'
row "Ubuntu 22.04、Debian 12 或更新" '*linux-x64*'
row "macOS 13 或更新（Intel 和 Apple 芯片通用）" '*macos*'
echo
echo "- Windows 提示“已保护你的电脑”时，点“更多信息 → 仍要运行”。"
if ls ./*macos* >/dev/null 2>&1; then
  echo "- macOS 第一次打开会被拦住，到“系统设置 → 隐私与安全性”点“仍要打开”。这个版本还没有在苹果电脑上试用过。"
fi
