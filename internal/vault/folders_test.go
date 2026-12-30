package vault

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func want(t *testing.T, v *Vault, dirs ...string) {
	t.Helper()
	if got := v.Folders(); !slices.Equal(got, dirs) {
		t.Fatalf("文件夹是 %v，应为 %v", got, dirs)
	}
}

func TestFolders(t *testing.T) {
	v := fresh(t)
	if _, err := v.CreateFolder("项目/网关"); err != nil {
		t.Fatal(err)
	}
	want(t, v, "项目", "项目/网关")
	for _, bad := range []string{"", " ", "a/", "a?b", ".x", "../x", "con", "项目", "项目/网关"} {
		if _, err := v.CreateFolder(bad); err == nil {
			t.Fatalf("%q 不应该能建", bad)
		}
	}
	a, _ := v.New(Edit{Title: "方案", Body: "x [[项目/网关/图.png]]", Notebook: "项目/网关"})
	put(t, v, "项目/网关/图.png", "\x89PNG\x00")
	put(t, v, "attachments/b.bin", "\x00")
	put(t, v, "索引.md", "[[项目/网关/方案|看这里]] [[方案#一]] ![[图.png]] [[别的/方案]]")
	old, _ := v.New(Edit{Title: "旧", Notebook: "项目"})
	v.Trash(old.ID)
	scan(t, v)
	want(t, v, "项目", "项目/网关") // 附件文件夹不列出

	if _, err := v.MoveFolder("项目", "项目/x"); err == nil {
		t.Fatal("移进自己里面")
	}
	if to, err := v.MoveFolder("项目", "工作 A"); err != nil || to != "工作 A" {
		t.Fatal(to, err)
	}
	want(t, v, "工作 A", "工作 A/网关")
	if got := disk(t, v, "索引.md"); got != "[[工作 A/网关/方案|看这里]] [[方案#一]] ![[图.png]] [[别的/方案]]" {
		t.Fatal(got)
	}
	n, err := v.Get(a.ID)
	if err != nil || n.Path != "工作 A/网关/方案.md" || !strings.Contains(n.Text, "[[工作 A/网关/图.png]]") || !gone(v, "项目") {
		t.Fatal(n, err)
	}
	if scan(t, v) {
		t.Fatal("改名后索引应与磁盘一致")
	}
	if err := v.Restore(old.ID); err != nil || gone(v, "工作 A/旧.md") {
		t.Fatal("恢复应回到改名后的文件夹", err)
	}

	// 单篇移动，重名自动加序号
	v.New(Edit{Title: "方案"})
	if err := v.MoveNote(a.ID, ""); err != nil || gone(v, "方案 2.md") {
		t.Fatal(err)
	}
	if err := v.MoveNote(a.ID, "没有"); err == nil {
		t.Fatal("目标文件夹不存在")
	}
	want(t, v, "工作 A", "工作 A/网关") // 空了也保留

	// 有不认识的文件时不删文件夹，也不动那个文件
	put(t, v, "工作 A/.hidden", "k")
	if err := v.DeleteFolder("工作 A"); err == nil || disk(t, v, "工作 A/.hidden") != "k" || !gone(v, "工作 A/旧.md") || !gone(v, "工作 A/网关") {
		t.Fatal(err)
	}
	os.Remove(v.abs("工作 A/.hidden"))
	if err := v.DeleteFolder("工作 A"); err != nil || !gone(v, "工作 A") {
		t.Fatal(err)
	}
	want(t, v)
	if err := v.Restore(old.ID); err != nil || gone(v, "工作 A/旧.md") {
		t.Fatal(err)
	}
	want(t, v, "工作 A")
}

func TestFolderCaseRenameAndOldKind(t *testing.T) {
	v := fresh(t)
	put(t, v, "Work/a.md", "---\nkind: project\n---\n正文")
	scan(t, v)
	n := byPath(v, "Work/a.md")
	if _, err := v.MoveFolder("Work", "work"); err != nil {
		t.Fatal(err)
	}
	want(t, v, "work")
	// 旧版写入的分类属性原样保留
	if _, _, err := v.Save(n.ID, n.Rev+1, Edit{Title: "a", Body: "新", Notebook: "work", Tags: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if got := disk(t, v, "work/a.md"); got != "---\nkind: project\ntags:\n  - x\n---\n新" {
		t.Fatal(got)
	}
}
