package vault

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/secret"
)

func open(t *testing.T, dir, data string) *Vault {
	t.Helper()
	v, err := Open(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	v.grace = 0
	return v
}

func fresh(t *testing.T) *Vault { return open(t, t.TempDir(), t.TempDir()) }

func put(t *testing.T, v *Vault, rel, text string) {
	t.Helper()
	p := v.abs(rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func disk(t *testing.T, v *Vault, rel string) string {
	t.Helper()
	b, err := os.ReadFile(v.abs(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func gone(v *Vault, rel string) bool { _, err := os.Lstat(v.abs(rel)); return os.IsNotExist(err) }

func scan(t *testing.T, v *Vault) bool {
	t.Helper()
	c, err := v.Scan()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func byPath(v *Vault, p string) *note.Note {
	for _, n := range v.All() {
		if n.Path == p {
			return n
		}
	}
	return nil
}

func edit(n *note.Note, body string) Edit {
	f, _ := note.Split(n.Text)
	m := note.ReadMeta(f)
	return Edit{Title: n.Title(), Body: body, Notebook: n.Folder(), Tags: m.Tags, Pinned: m.Pinned}
}

func TestPlainMarkdownFiles(t *testing.T) {
	v := fresh(t)
	n, err := v.New(Edit{Title: "网关重构", Body: "正文\n", Notebook: "项目/网关"})
	if err != nil {
		t.Fatal(err)
	}
	if got := disk(t, v, "项目/网关/网关重构.md"); got != "正文\n" {
		t.Fatalf("应是没有任何附加内容的 Markdown：%q", got)
	}
	n, _, err = v.Save(n.ID, n.Rev, Edit{Title: "网关 v2", Body: "新正文", Notebook: "项目", Tags: []string{"go"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := disk(t, v, "项目/网关 v2.md"); got != "---\ntags:\n  - go\n---\n新正文" || !gone(v, "项目/网关/网关重构.md") {
		t.Fatalf("%q", got)
	}
	// 仓库里不能出现应用自己的文件
	filepath.WalkDir(v.dir, func(p string, d os.DirEntry, _ error) error {
		if !d.IsDir() && filepath.Ext(p) != ".md" {
			t.Errorf("多余的文件 %s", p)
		}
		return nil
	})
	if scan(t, v) {
		t.Fatal("自己写的文件被当成外部修改")
	}
	m, _ := v.New(Edit{Title: "网关 V2", Notebook: "项目"})
	if m.Path != "项目/网关 V2 2.md" {
		t.Fatal("重名处理错误", m.Path)
	}
	if x, _ := v.New(Edit{Title: "../../a:b/c", Notebook: "../.obsidian"}); x.Path != "obsidian/_.._a_b_c.md" {
		t.Fatal("路径没有清理", x.Path)
	}
}

func TestExternalChanges(t *testing.T) {
	dir, data := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".obsidian"), 0o755)
	os.WriteFile(filepath.Join(dir, ".obsidian", "app.json"), []byte(`{"attachmentFolderPath":"./附件"}`), 0o644)
	os.WriteFile(filepath.Join(dir, "旧笔记.md"), []byte("---\ntags: [a]\n---\r\n内容\r\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "gbk.md"), []byte{0xc4, 0xe3}, 0o644)
	v := open(t, dir, data)
	if len(v.All()) != 1 {
		t.Fatal("应只识别一篇笔记", len(v.All()))
	}
	n := byPath(v, "旧笔记.md")
	// 编辑保持 CRLF
	n, _, err := v.Save(n.ID, n.Rev, edit(n, "内容\n第二行\n"))
	if err != nil || !strings.HasSuffix(disk(t, v, "旧笔记.md"), "\r\n内容\r\n第二行\r\n") && !strings.HasSuffix(disk(t, v, "旧笔记.md"), "内容\r\n第二行\r\n") {
		t.Fatalf("%v %q", err, disk(t, v, "旧笔记.md"))
	}
	put(t, v, "旧笔记.md", "被 Obsidian 改过")
	if !scan(t, v) || byPath(v, "旧笔记.md").Text != "被 Obsidian 改过" {
		t.Fatal("没发现外部编辑")
	}
	os.MkdirAll(v.abs("归档"), 0o755)
	os.Rename(v.abs("旧笔记.md"), v.abs("归档/新名字.md"))
	scan(t, v)
	if m := byPath(v, "归档/新名字.md"); m == nil || m.ID != n.ID {
		t.Fatal("改名应保留同一篇笔记")
	}
	name, err := v.Attach(n.ID, "图[1].png", []byte("PNG"))
	if err != nil || name != "图(1).png" || disk(t, v, "归档/附件/图(1).png") != "PNG" {
		t.Fatal(name, err)
	}
	if again, _ := v.Attach(n.ID, "图[1].png", []byte("PNG")); again != name {
		t.Fatal("相同附件不应重复保存")
	}
	if r := v.Resolve(n.ID, "图(1).png"); r == nil || r.Path != "归档/附件/图(1).png" {
		t.Fatal("附件链接解析失败")
	}
	os.Remove(v.abs("归档/新名字.md"))
	scan(t, v)
	if m, _ := v.Get(n.ID); !m.Trashed || disk(t, v, ".trash/归档/新名字.md") != "被 Obsidian 改过" {
		t.Fatal("外部删除应能从回收站找回")
	}
	if err := v.Restore(n.ID); err != nil || disk(t, v, "归档/新名字.md") != "被 Obsidian 改过" || !gone(v, ".trash/归档/新名字.md") {
		t.Fatal(err)
	}
	// 重新打开后状态一致，隐藏目录原样
	v2 := open(t, dir, data)
	if len(v2.All()) != 1 || v2.All()[0].ID != n.ID {
		t.Fatal("重新打开后不一致")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "gbk.md")); !bytes.Equal(b, []byte{0xc4, 0xe3}) {
		t.Fatal("改动了非 UTF-8 文件")
	}
}

func TestStaleEditorKeepsExternalEdit(t *testing.T) {
	v := fresh(t)
	n, _ := v.New(Edit{Title: "t", Body: "base"})
	put(t, v, "t.md", "来自 Obsidian")
	got, conflict, err := v.Save(n.ID, n.Rev, edit(n, "来自编辑器"))
	if err != nil || !conflict || got.Text != "来自编辑器" || disk(t, v, "t.md") != "来自编辑器" {
		t.Fatal(err, conflict, got)
	}
	found := false
	for _, x := range v.All() {
		if x.Conflict() && x.Text == "来自 Obsidian" && disk(t, v, x.Path) == x.Text {
			found = true
		}
	}
	if !found {
		t.Fatal("外部编辑丢失")
	}
}

func TestMassDisappearanceIsHeld(t *testing.T) {
	v := fresh(t)
	for i := range 20 {
		v.New(Edit{Title: fmt.Sprint(i), Body: fmt.Sprint("正文", i)})
	}
	wipe := func() {
		for i := range 20 {
			os.Remove(v.abs(fmt.Sprint(i, ".md")))
		}
		scan(t, v)
	}
	wipe()
	if v.Held() != 20 {
		t.Fatal("应等待确认", v.Held())
	}
	if err := v.ResolveHeld(false); err != nil || v.Held() != 0 || disk(t, v, "7.md") != "正文7" {
		t.Fatal("没有恢复", err)
	}
	wipe()
	if err := v.ResolveHeld(true); err != nil || v.Held() != 0 || !v.All()[0].Trashed {
		t.Fatal("没有删除", err)
	}
	os.Rename(v.dir, v.dir+"-x")
	if _, err := v.Scan(); err != ErrNoDir {
		t.Fatal("文件夹不在时不能当作删除", err)
	}
	os.Rename(v.dir+"-x", v.dir)
}

func TestLinksFollowRename(t *testing.T) {
	v := fresh(t)
	a, _ := v.New(Edit{Title: "甲", Notebook: "x"})
	v.New(Edit{Title: "乙", Body: "见 [[甲]]、[[甲|别名]]、[[x/甲#标题]]、[[甲乙]]、![[甲]]"})
	if _, _, err := v.Save(a.ID, a.Rev, Edit{Title: "丙", Notebook: "y"}); err != nil {
		t.Fatal(err)
	}
	if got := disk(t, v, "乙.md"); got != "见 [[丙]]、[[丙|别名]]、[[y/丙#标题]]、[[甲乙]]、![[丙]]" {
		t.Fatal(got)
	}
}

func TestCloudHooks(t *testing.T) {
	v := fresh(t)
	put(t, v, "new.md", "尚未扫描的文件")
	if _, err := v.Put("new.md", "", []byte("远端"), time.Time{}, false); err != ErrChanged {
		t.Fatal("覆盖了未登记的文件", err)
	}
	for _, p := range []string{"../x.md", ".obsidian/plugins/x.js", "a/../../b.md", "/etc/x", "a//b", "c:x.md", `a\..\b.md`, "nul.md", "a /b.md", "a./b.md", ""} {
		if _, err := v.Put(p, "", []byte("x"), time.Time{}, false); err == nil || err == ErrChanged {
			t.Errorf("云端路径 %q 应被拒绝：%v", p, err)
		}
	}
	scan(t, v)
	h := note.Sum([]byte("尚未扫描的文件"))
	id := v.All()[0].ID
	if err := v.Move("new.md", h, "x/改名.md"); err != nil || v.All()[0].ID != id {
		t.Fatal(err)
	}
	put(t, v, "x/改名.md", "刚刚又改了，还没扫描")
	if _, err := v.Put("x/改名.md", h, []byte("远端"), time.Time{}, false); err != ErrChanged {
		t.Fatal("覆盖了刚发生的修改", err)
	}
	scan(t, v)
	c, err := v.Put("x/改名.md", note.Sum([]byte("刚刚又改了，还没扫描")), []byte("远端"), time.Time{}, true)
	if err != nil || disk(t, v, c) != "刚刚又改了，还没扫描" || disk(t, v, "x/改名.md") != "远端" {
		t.Fatal(c, err)
	}
	if err := v.Remove("x/改名.md", note.Sum([]byte("远端"))); err != nil || disk(t, v, ".trash/x/改名.md") != "远端" {
		t.Fatal(err)
	}
	if scan(t, v) {
		t.Fatal("同步写入被当成外部修改")
	}
}

func TestHistoryTrashAndSearch(t *testing.T) {
	v := fresh(t)
	now := time.Now()
	v.now = func() time.Time { return now }
	n, _ := v.New(Edit{Title: "周报", Body: "v1 Alpha", Notebook: "工作"})
	save := func(body string) {
		var err error
		if n, _, err = v.Save(n.ID, n.Rev, edit(n, body)); err != nil {
			t.Fatal(err)
		}
	}
	save("v2 Alpha")
	now = now.Add(time.Minute)
	save("v3 Alpha")
	now = now.Add(time.Hour)
	save("v4 Alpha")
	h, err := v.History(n.ID)
	if err != nil || len(h) != 2 || h[0].Note.Text != "v3 Alpha" {
		t.Fatal(err, len(h))
	}
	if n, err = v.Revert(n.ID, h[1].Stamp); err != nil || disk(t, v, "工作/周报.md") != "v1 Alpha" {
		t.Fatal(err)
	}
	for q, want := range map[string]int{"alpha 周报": 1, "工作": 1, "没有": 0} {
		if ids := v.Search(q); len(ids) != want {
			t.Errorf("搜索 %q 得到 %d 条", q, len(ids))
		}
	}
	if err := v.Purge(n.ID); err == nil {
		t.Fatal("不应能直接彻底删除")
	}
	v.Trash(n.ID)
	now = now.AddDate(0, 0, 29)
	v.purgeExpired()
	if gone(v, ".trash/工作/周报.md") {
		t.Fatal("30 天内不应清理")
	}
	now = now.AddDate(0, 0, 2)
	v.purgeExpired()
	if _, err := v.Get(n.ID); err == nil || !gone(v, ".trash/工作/周报.md") {
		t.Fatal("过期笔记未清理")
	}
}

func TestRemotePersists(t *testing.T) {
	v := fresh(t)
	if err := v.SetRemote("a", &remote.Config{Provider: "folder", Token: remote.Token{Access: "x"}}); err != nil {
		t.Fatal(err)
	}
	if err := v.SetRemote("b", &remote.Config{Provider: "folder", Path: "/b"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		v.UpdateLink(id, func(l *Link) { l.Synced["f"] = Base{Rev: id} })
	}
	if err := v.UpdateToken("a", remote.Token{Access: "y"}); err != nil {
		t.Fatal(err)
	}
	o := open(t, v.dir, v.data)
	if r := o.Remotes(); len(r) != 2 || r["a"].Token.Access != "y" || r["b"].Path != "/b" || o.Link("a").Synced["f"].Rev != "a" || o.Link("b").Synced["f"].Rev != "b" {
		t.Fatal("连接没有保存", r)
	}
	o.SetRemote("a", &remote.Config{Provider: "folder"})
	if len(o.Link("a").Synced) != 1 {
		t.Fatal("重新授权应保留进度")
	}
	o.SetRemote("a", &remote.Config{Provider: "folder", Path: "/other"})
	if len(o.Link("a").Synced) != 0 || len(o.Link("b").Synced) != 1 {
		t.Fatal("换位置应只重新比对这一个")
	}
	o.SetRemote("a", nil)
	if r := open(t, v.dir, v.data).Remotes(); len(r) != 1 || r["b"].Path != "/b" {
		t.Fatal("断开一个不应影响另一个", r)
	}
}

// 旧版本只保存一个连接和一份进度，升级后要原样接上，不能重新比对出冲突。
func TestRemoteMigrates(t *testing.T) {
	v := fresh(t)
	b, _ := json.Marshal(remote.Config{Provider: "folder", Path: "/od/YL笔记"})
	if err := secret.Save(v.remotePath(), b); err != nil {
		t.Fatal(err)
	}
	old := `{"synced":{"a.md":{"path":"a.md","hash":"h","rev":"r"}},"last_sync":"2026-12-30T10:00:00Z","settings":{"sync_minutes":30}}`
	if err := os.WriteFile(filepath.Join(v.data, "state.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	check := func(o *Vault, id string) {
		t.Helper()
		l := o.Link(id)
		if r := o.Remotes(); len(r) != 1 || r[id].Path != "/od/YL笔记" || l.Synced["a.md"].Rev != "r" || l.LastSync.IsZero() {
			t.Fatal("旧连接没有接上", r, l)
		}
		if s := o.Settings(); s.SyncMinutes != 30 {
			t.Fatal(s)
		}
	}
	o := open(t, v.dir, v.data)
	check(o, "folder")
	if err := o.SetClient("folder", "onedrive"); err != nil {
		t.Fatal(err)
	}
	check(o, "onedrive")
	o.SetSettings(Settings{SyncMinutes: 30})
	check(open(t, v.dir, v.data), "onedrive")
}

func TestUntitledNumbering(t *testing.T) {
	v := fresh(t)
	for _, want := range []string{"未命名.md", "未命名 2.md", "未命名 3.md"} {
		if n, err := v.New(Edit{}); err != nil || n.Path != want {
			t.Fatal(n, err, want)
		}
	}
	if n, err := v.New(Edit{Notebook: "工作"}); err != nil || n.Path != "工作/未命名.md" {
		t.Fatal(n, err)
	}
}
