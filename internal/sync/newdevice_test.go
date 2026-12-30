package sync

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"ylnotebook/internal/remote"
)

// 新电脑连接已有内容的云盘：两边合并，不能用空的本地清空云盘。
func TestNewDeviceJoins(t *testing.T) {
	old := map[string]string{"欢迎.md": "A 改过的欢迎文档", "同名.md": "A 写的"}
	for i := range 40 {
		old[fmt.Sprintf("工作/笔记%02d.md", i)] = fmt.Sprint("内容", i)
	}
	setup := func(t *testing.T) (device, string) {
		a := newDevice(t)
		for p, s := range old {
			a.put(p, s)
		}
		r, dir := folder(t)
		run(t, a, r)
		return a, dir
	}

	t.Run("空的新电脑", func(t *testing.T) {
		a, cloud := setup(t)
		r := at(t, cloud)
		b := newDevice(t)
		if res := run(t, b, r); res.Pushed != 0 || res.Conflicts != 0 || res.Pulled != len(old) {
			t.Fatalf("应只下载：%+v", res)
		}
		if !maps.Equal(b.tree(), old) || !maps.Equal(files(cloud), old) {
			t.Fatal("云盘或新电脑的内容不对")
		}
		run(t, a, r)
		if !maps.Equal(a.tree(), old) {
			t.Fatal("原来电脑的内容变了")
		}
	})

	t.Run("新电脑有几篇", func(t *testing.T) {
		a, cloud := setup(t)
		r := at(t, cloud)
		b := newDevice(t)
		b.put("欢迎.md", "默认的欢迎文档")
		b.put("同名.md", "B 写的")
		b.put("新的.md", "B 新写的")
		res := run(t, b, r)
		run(t, a, r)
		got := b.tree()
		t.Logf("%+v 共 %d 篇", res, len(got))
		for p, s := range old {
			if got[p] != s {
				t.Fatalf("%s 应保留云盘的内容，实际 %q", p, got[p])
			}
		}
		have := map[string]string{}
		for p, s := range got {
			have[s] = p
			if old[p] == "" {
				t.Log("多出：", p)
			}
		}
		for _, s := range []string{"默认的欢迎文档", "B 写的", "B 新写的"} {
			if have[s] == "" {
				t.Fatal("新电脑上写的内容丢了：", s)
			}
		}
		if len(got) != len(old)+3 || !maps.Equal(got, a.tree()) || !maps.Equal(got, files(cloud)) {
			t.Fatal("三处应一致")
		}
	})

	t.Run("没动过的欢迎文档让位", func(t *testing.T) {
		const mine = "我改过的欢迎文档"
		for _, editedInCloud := range []bool{true, false} {
			dir := t.TempDir()
			r := at(t, dir)
			b := newDevice(t)
			if err := b.Greet(nil); err != nil {
				t.Fatal(err)
			}
			var name, text string
			for name, text = range b.tree() {
			}
			if name == "" {
				t.Fatal("应有欢迎文档")
			}
			if editedInCloud {
				write(dir, name, mine)
			} else {
				write(dir, name, text)
				b.put(name, mine)
			}
			res := run(t, b, r)
			want := map[string]string{name: mine}
			if res.Conflicts != 0 || !maps.Equal(b.tree(), want) || !maps.Equal(files(dir), want) {
				t.Fatalf("云盘改过=%v：%+v %v", editedInCloud, res, b.tree())
			}
			// 同步过以后再两边都改，仍然两份都留
			write(dir, name, "云盘又改")
			b.put(name, "本机又改")
			if res := run(t, b, r); res.Conflicts != 1 || len(b.tree()) != 2 {
				t.Fatalf("真正的冲突要保留两份：%+v", res)
			}
		}
	})

	t.Run("网盘客户端还没下载完", func(t *testing.T) {
		_, cloud := setup(t)
		dir := t.TempDir() // 新电脑上的同步目录，网盘客户端陆续放入文件
		r := at(t, dir)
		b := newDevice(t)
		b.put("新的.md", "B 新写的")
		run(t, b, r)
		n := 0
		for p, s := range files(cloud) {
			write(dir, p, s)
			if n++; n%15 == 0 {
				run(t, b, r)
			}
		}
		run(t, b, r)
		want := maps.Clone(old)
		want["新的.md"] = "B 新写的"
		if !maps.Equal(b.tree(), want) || !maps.Equal(files(dir), want) {
			t.Fatal("陆续下载时内容应逐步合并")
		}
	})
}

func at(t *testing.T, dir string) remote.Remote {
	t.Helper()
	r, err := remote.Open(remote.Config{Provider: remote.ProviderFolder, Path: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func write(dir, rel, text string) {
	p := filepath.Join(dir, rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

func files(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, _ error) error {
		if !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			b, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}
