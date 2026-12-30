package sync

import (
	"context"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ylnotebook/internal/remote"
)

// counted 记录读写了哪些文件。
type counted struct {
	remote.Remote
	got, put, deleted int
}

func (c *counted) Get(x context.Context, p string) ([]byte, error) {
	c.got++
	return c.Remote.Get(x, p)
}
func (c *counted) Put(x context.Context, p string, b []byte) (remote.Entry, error) {
	c.put++
	return c.Remote.Put(x, p, b)
}
func (c *counted) Delete(x context.Context, p string) error {
	c.deleted++
	return c.Remote.Delete(x, p)
}

func compare(t *testing.T, d device, r remote.Remote) map[string]string {
	t.Helper()
	list, err := Compare(ctx, d.Vault, r, Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, x := range list {
		out[x.Path] = x.Kind
	}
	return out
}

func restoreAll(t *testing.T, d device, r remote.Remote) int {
	t.Helper()
	paths := slices.Collect(maps.Keys(compare(t, d, r)))
	n, err := Restore(ctx, d.Vault, r, Options{}, paths)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// 没改过的文件，同步和恢复时都不读不写。
func TestOnlyChangedFilesMove(t *testing.T) {
	r, _ := folder(t)
	d := newDevice(t)
	for i := range 30 {
		d.put(fmt.Sprintf("%d.md", i), fmt.Sprint("内容", i))
	}
	run(t, d, r)
	c := &counted{Remote: r}
	d.put("3.md", "改了")
	run(t, d, c)
	if c.put != 1 || c.got != 0 || c.deleted != 0 {
		t.Fatalf("只改了一个文件，却传了 %+v", c)
	}
	c = &counted{Remote: r}
	run(t, d, c)
	if c.put+c.got+c.deleted != 0 {
		t.Fatalf("没有改动却传了 %+v", c)
	}
	d.put("5.md", "又改了")
	if n := restoreAll(t, d, c); n != 1 || c.got != 1 || c.put+c.deleted != 0 {
		t.Fatalf("只应取回一个 %d %+v", n, c)
	}
}

func TestRestore(t *testing.T) {
	r, cloud := folder(t)
	d := newDevice(t)
	d.put("改.md", "云端版本")
	d.put("删/删.md", "被删的")
	d.put("名.md", "只改名字")
	d.put("图.png", "\x00旧图")
	d.put("同.md", "不变")
	run(t, d, r)
	want := d.tree()
	var id string
	var born any
	for _, n := range d.All() {
		if n.Path == "改.md" {
			id = n.ID
		}
		if n.Path == "删/删.md" {
			born = n.CreatedAt
		}
	}
	d.put("改.md", "改坏了")
	d.put("新.md", "新写的")
	d.put("图.png", "\x00新图")
	os.RemoveAll(filepath.Join(d.Dir(), "删"))
	os.Rename(filepath.Join(d.Dir(), "名.md"), filepath.Join(d.Dir(), "名2.md"))
	got := compare(t, d, r)
	if !maps.Equal(got, map[string]string{"改.md": Changed, "图.png": Changed, "删/删.md": Missing, "名.md": Missing, "名2.md": Extra, "新.md": Extra}) {
		t.Fatal(got)
	}
	restoreAll(t, d, r)
	if !maps.Equal(d.tree(), want) || !maps.Equal(cloudTree(cloud), want) {
		t.Fatalf("%q\n%q", d.tree(), cloudTree(cloud))
	}
	if len(compare(t, d, r)) != 0 {
		t.Fatal("恢复后应当一致")
	}
	h, _ := d.History(id)
	if len(h) == 0 || h[0].Note.Text != "改坏了" {
		t.Fatalf("换掉的内容应在历史版本里 %+v", h)
	}
	trash := map[string]int{}
	for _, n := range d.All() {
		if n.Trashed {
			trash[n.Path]++
		}
		if n.Path == "删/删.md" && n.CreatedAt != born {
			t.Fatal("取回的笔记应保留创建时间")
		}
	}
	if !maps.Equal(trash, map[string]int{"新.md": 1, "图.png": 1}) {
		t.Fatal("新写的和旧附件应在回收站", trash)
	}
	if res := run(t, d, r); res != (Result{}) {
		t.Fatal("恢复后没有要同步的", res)
	}
}

// 只恢复选中的，其他修改照旧，下次同步仍会上传。
func TestRestoreSelected(t *testing.T) {
	r, cloud := folder(t)
	d := newDevice(t)
	d.put("a.md", "1")
	d.put("b.md", "1")
	run(t, d, r)
	d.put("a.md", "2")
	d.put("b.md", "2")
	d.put("c.md", "新")
	if n, err := Restore(ctx, d.Vault, r, Options{}, []string{"a.md"}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	want := map[string]string{"a.md": "1", "b.md": "2", "c.md": "新"}
	if !maps.Equal(d.tree(), want) {
		t.Fatal(d.tree())
	}
	run(t, d, r)
	if !maps.Equal(cloudTree(cloud), want) {
		t.Fatal(cloudTree(cloud))
	}
}

func TestRestoreFromEmptyCloud(t *testing.T) {
	r, _ := folder(t)
	d := newDevice(t)
	d.put("a.md", "1")
	if _, err := Compare(ctx, d.Vault, r, Options{}); err != ErrCloudEmpty {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, d.Vault, r, Options{}, []string{"a.md"}); err != ErrCloudEmpty || len(d.tree()) != 1 {
		t.Fatal(err)
	}
}

// 云端被别的设备改过时，恢复到的是云端最新的内容。
func TestRestoreTakesNewestCloud(t *testing.T) {
	r, _ := folder(t)
	a, b := newDevice(t), newDevice(t)
	a.put("a.md", "1")
	run(t, a, r)
	run(t, b, r)
	b.put("a.md", "别处的新内容")
	run(t, b, r)
	a.put("a.md", "本机改坏")
	restoreAll(t, a, r)
	same(t, a, b)
}

func TestRestoreRandom(t *testing.T) {
	names := []string{"a.md", "b.md", "x/c.md", "x/d.md", "图.png", "y/图.png"}
	for seed := range int64(80) {
		rnd := rand.New(rand.NewSource(seed + seedFrom))
		r, cloud := folder(t)
		d := newDevice(t)
		d.put("根.md", "根")
		for round := range 6 {
			for i := range 1 + rnd.Intn(5) {
				p := names[rnd.Intn(len(names))]
				switch rnd.Intn(4) {
				case 0:
					os.Remove(filepath.Join(d.Dir(), p))
				case 1:
					to := names[rnd.Intn(len(names))]
					if _, err := os.Stat(filepath.Join(d.Dir(), to)); err != nil && filepath.Ext(to) == filepath.Ext(p) {
						os.MkdirAll(filepath.Dir(filepath.Join(d.Dir(), to)), 0o755)
						os.Rename(filepath.Join(d.Dir(), p), filepath.Join(d.Dir(), to))
					}
				default:
					// 长度各不相同：测试写得太快，时间可能一样
					d.put(p, fmt.Sprintf("%d-%d-%d%s", seed, round, i, strings.Repeat(".", round*8+i)))
				}
			}
			if rnd.Intn(2) == 0 {
				run(t, d, r)
				continue
			}
			before := cloudTree(cloud)
			if len(before) == 0 {
				continue
			}
			edited := d.tree()
			restoreAll(t, d, r)
			if !maps.Equal(d.tree(), before) || !maps.Equal(cloudTree(cloud), before) {
				t.Fatalf("种子 %d\n本机 %q\n云端 %q", seed, d.tree(), before)
			}
			kept := map[string]bool{} // 恢复前的每份内容都还能找回
			for _, text := range d.tree() {
				kept[text] = true
			}
			for _, n := range d.All() {
				kept[content(d, n.ID)] = true
				h, _ := d.History(n.ID)
				for _, x := range h {
					kept[x.Note.Text] = true
				}
			}
			for p, text := range edited {
				if !kept[text] {
					t.Fatalf("种子 %d 丢了 %s %q", seed, p, text)
				}
			}
		}
	}
}

func content(d device, id string) string {
	p, err := d.Disk(id)
	if err != nil {
		return ""
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(d.Dir(), p)
	}
	b, _ := os.ReadFile(p)
	return string(b)
}
