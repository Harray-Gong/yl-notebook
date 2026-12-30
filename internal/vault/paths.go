package vault

import (
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const trashDir = ".trash" // 与 Obsidian 的仓库回收站位置相同

var (
	unsafeName   = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)
	reservedName = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)
)

// SafeName 把任意文字变成 Windows、macOS、Linux 都合法的文件名。
// 开头的点也会去掉，因此同步来的文件永远不会写进 .obsidian 之类的隐藏目录。
func SafeName(s, fallback string) string {
	s = strings.Trim(unsafeName.ReplaceAllString(s, "_"), " .")
	if r := []rune(s); len(r) > 120 {
		ext := pathpkg.Ext(s)
		if len(ext) > 12 {
			ext = ""
		}
		s = strings.TrimRight(string(r[:120-len(ext)]), " .") + ext
	}
	if s == "" {
		return fallback
	}
	if reservedName.MatchString(s) {
		s = "_" + s
	}
	return s
}

// safePath 清理每一级目录名，结果必定是仓库内的相对路径。
func safePath(p string) string {
	var out []string
	for _, seg := range strings.Split(p, "/") {
		if seg = SafeName(seg, ""); seg != "" {
			out = append(out, seg)
		}
	}
	if len(out) == 0 {
		return "未命名"
	}
	return strings.Join(out, "/")
}

// Key 用于判断两个路径在不区分大小写的文件系统上是否相同。
func Key(p string) string { return strings.ToLower(norm.NFC.String(p)) }

// Ignored 判断扫描时跳过的文件和目录：隐藏文件、Office 临时文件、系统文件。
func Ignored(name string) bool {
	switch strings.ToLower(name) {
	case "desktop.ini", "thumbs.db", "icon\r":
		return true
	}
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~$")
}

// Syncable 判断一个相对路径在各个系统和云盘上是否都合法。
// 从云端下载时也用它检查，因此云端内容不可能写到仓库外面或 .obsidian 之类的隐藏目录里。
func Syncable(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || len(seg) > 240 || Ignored(seg) || unsafeName.MatchString(seg) || reservedName.MatchString(seg) || strings.Trim(seg, " ") != seg || strings.HasSuffix(seg, ".") {
			return false
		}
	}
	return true
}

// CheckDir 拒绝明显不该当作笔记仓库的位置。
func CheckDir(dir string) error {
	if !filepath.IsAbs(dir) {
		return errors.New("请选择一个文件夹")
	}
	dir = filepath.Clean(dir)
	home, _ := os.UserHomeDir()
	if filepath.Dir(dir) == dir || strings.EqualFold(dir, filepath.Clean(home)) {
		return errors.New("不能把整个磁盘或用户主目录当作笔记仓库，请选择或新建一个子文件夹")
	}
	return nil
}
