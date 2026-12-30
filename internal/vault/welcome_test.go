package vault

import (
	"os"
	"path/filepath"
	"testing"

	"ylnotebook/internal/note"
)

func TestGreet(t *testing.T) {
	file := welcomeTitle + ".md"
	dir, data := t.TempDir(), t.TempDir()
	v := open(t, dir, data)
	if _, err := v.OpenTemplates(); err != nil { // 只有模板也算空
		t.Fatal(err)
	}
	if err := v.Greet([]string{t.TempDir()}); err != nil || gone(v, file) {
		t.Fatal("空文件夹应放入欢迎文档", err)
	}
	n, err := v.Welcome()
	if err != nil || n.ID != byPath(v, file).ID {
		t.Fatal("应打开已有的一篇", err)
	}
	if err := v.Trash(n.ID); err != nil {
		t.Fatal(err)
	}
	v = open(t, dir, data)
	if err := v.Greet(nil); err != nil || !gone(v, file) {
		t.Fatal("删掉后不应再出现", err)
	}
	if n, err := v.Welcome(); err != nil || disk(t, v, n.Path) != lf(welcomeText) {
		t.Fatal(err)
	}

	v = fresh(t)
	put(t, v, "已有.md", "x")
	scan(t, v)
	if err := v.Greet(nil); err != nil || !gone(v, file) {
		t.Fatal("已有笔记时不放", err)
	}
	cloud := t.TempDir()
	os.MkdirAll(filepath.Join(cloud, "工作"), 0o755)
	os.WriteFile(filepath.Join(cloud, "工作", "a.md"), []byte("x"), 0o644)
	for _, c := range []string{cloud, filepath.Join(cloud, "不存在")} {
		v = fresh(t)
		if err := v.Greet([]string{c}); err != nil || !gone(v, file) {
			t.Fatal("云盘里已有笔记或读不了时不放", err)
		}
	}
}

func TestWelcomeHashListed(t *testing.T) {
	if h := note.Sum([]byte(lf(welcomeText))); !IsWelcome(h) {
		t.Fatal("welcome.md 改过了，请把新的值加进 welcomeHashes：", h)
	}
}
