package sync

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/vault"
)

var ctx = context.Background()

// YLNB_SEED 用来换一批随机场景。
var seedFrom, _ = strconv.ParseInt(os.Getenv("YLNB_SEED"), 10, 64)

type device struct {
	*vault.Vault
	data string
}

func reopen(t *testing.T, dir, data string) device {
	t.Helper()
	v, err := vault.Open(dir, data)
	if err != nil {
		t.Fatal(err)
	}
	v.DisableGrace()
	return device{v, data}
}

func newDevice(t *testing.T) device { return reopen(t, t.TempDir(), t.TempDir()) }

func folder(t *testing.T) (remote.Remote, string) {
	t.Helper()
	dir := t.TempDir()
	r, err := remote.Open(remote.Config{Provider: remote.ProviderFolder, Path: dir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func run(t *testing.T, d device, r remote.Remote) Result {
	t.Helper()
	res, err := Run(ctx, d.Vault, r, Options{Workers: 3})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (d device) put(rel, text string) {
	p := filepath.Join(d.Dir(), rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		panic(err)
	}
}

// tree 返回仓库里实际可见的文件，不经过索引。
func (d device) tree() map[string]string {
	out := map[string]string{}
	filepath.WalkDir(d.Dir(), func(p string, e fs.DirEntry, _ error) error {
		rel, _ := filepath.Rel(d.Dir(), p)
		if strings.HasPrefix(rel, ".") && rel != "." {
			if e.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !e.IsDir() {
			b, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

func same(t *testing.T, a, b device) {
	t.Helper()
	x, y := a.tree(), b.tree()
	if maps.Equal(x, y) {
		return
	}
	for k := range x {
		if x[k] == y[k] {
			delete(x, k)
			delete(y, k)
		}
	}
	t.Fatalf("两端文件不一致：\n%q\n%q", x, y)
}

func save(t *testing.T, d device, n *note.Note, body string) {
	t.Helper()
	if _, _, err := d.Save(n.ID, n.Rev, vault.Edit{Title: n.Title(), Notebook: n.Folder(), Body: body}); err != nil {
		t.Fatal(err)
	}
}

// cloudTree 直接读取云端文件夹：应当就是原样的文件。
func cloudTree(dir string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(dir, func(p string, e fs.DirEntry, _ error) error {
		if !e.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

func TestTwoDevices(t *testing.T) {
	r, cloud := folder(t)
	a, b := newDevice(t), newDevice(t)
	a.put("项目/计划.md", "内容 ![[图.png]]")
	a.put("附件/图.png", "\x00PIXELS")
	run(t, a, r)
	if !maps.Equal(cloudTree(cloud), a.tree()) {
		t.Fatalf("云端应与本地完全一样 %q", cloudTree(cloud))
	}
	if res := run(t, b, r); res.Pulled != 2 {
		t.Fatalf("%+v", res)
	}
	same(t, a, b)
	if res := run(t, b, r); res != (Result{}) {
		t.Fatalf("没有变化时不应产生流量 %+v", res)
	}
	// 直接在云盘里改名，本地应认出是同一篇笔记
	id := b.All()[0].ID
	os.Rename(filepath.Join(cloud, "项目"), filepath.Join(cloud, "归档"))
	run(t, b, r)
	if n := b.All()[0]; n.ID != id || n.Path != "归档/计划.md" {
		t.Fatal("云端改名没有识别", n.Path)
	}
	run(t, a, r)
	same(t, a, b)
	// 两边同时改同一个文件和同一张图片
	a.put("归档/计划.md", "from A")
	b.put("归档/计划.md", "from B")
	a.put("附件/图.png", "\x00AAA")
	b.put("附件/图.png", "\x00BBBB")
	run(t, a, r)
	if res := run(t, b, r); res.Conflicts != 2 {
		t.Fatalf("%+v", res)
	}
	run(t, a, r)
	same(t, a, b)
	all := fmt.Sprintf("%q", a.tree())
	for _, s := range []string{"from A", "from B", "AAA", "BBBB"} {
		if !strings.Contains(all, s) {
			t.Fatal("冲突时丢失了", s, all)
		}
	}
	// 一边删除、一边修改：保留修改
	os.Remove(filepath.Join(a.Dir(), "归档/计划.md"))
	b.put("归档/计划.md", "删除时仍在修改")
	run(t, a, r)
	run(t, b, r)
	run(t, a, r)
	same(t, a, b)
	if a.tree()["归档/计划.md"] != "删除时仍在修改" {
		t.Fatalf("%q", a.tree())
	}
	// 两边都没改时，删除会同步，并进入对方的回收站
	os.Remove(filepath.Join(a.Dir(), "归档/计划.md"))
	run(t, a, r)
	run(t, b, r)
	same(t, a, b)
	if x, err := os.ReadFile(filepath.Join(b.Dir(), ".trash/归档/计划.md")); err != nil || string(x) != "删除时仍在修改" {
		t.Fatal(err)
	}
}

func TestCloudFolderQuirks(t *testing.T) {
	r, cloud := folder(t)
	a := newDevice(t)
	put := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(cloud, p)), 0o755)
		os.WriteFile(filepath.Join(cloud, p), []byte(s), 0o644)
	}
	put(".obsidian/app.json", "{}")
	put("好.md", "1")
	put("a:b.md", "2")
	res, err := Run(ctx, a.Vault, r, Options{})
	if err == nil || !strings.Contains(err.Error(), "a:b.md") || res.Pulled != 1 || len(a.tree()) != 1 {
		t.Fatalf("%v %+v %q", err, res, a.tree())
	}
	if _, err := os.Stat(filepath.Join(a.Dir(), ".obsidian")); err == nil {
		t.Fatal("云端的隐藏目录不得写进本地")
	}
}

func TestCloudWipeIsHeld(t *testing.T) {
	r, cloud := folder(t)
	a := newDevice(t)
	for i := range 20 {
		a.put(fmt.Sprintf("%d.md", i), fmt.Sprint("正文", i))
	}
	run(t, a, r)
	files, _ := filepath.Glob(filepath.Join(cloud, "*.md"))
	for _, f := range files {
		os.Remove(f)
	}
	if _, err := Run(ctx, a.Vault, r, Options{}); !errors.Is(err, ErrCloudGone) || len(a.tree()) != 20 {
		t.Fatal("云端被清空时不应删除本地", err)
	}
	if _, err := Run(ctx, a.Vault, r, Options{AcceptDelete: true}); err != nil || len(a.tree()) != 0 {
		t.Fatal(err, len(a.tree()))
	}
}

// 两台电脑本来就有同一份笔记：连接后不应出现重复文件。
func TestSeededFromSameFolder(t *testing.T) {
	r, _ := folder(t)
	a, b := newDevice(t), newDevice(t)
	for _, d := range []device{a, b} {
		d.put("同.md", "一样")
		d.put("图.png", "\x00一样")
	}
	a.put("异.md", "A")
	b.put("异.md", "B")
	for range 2 {
		run(t, a, r)
		run(t, b, r)
	}
	run(t, a, r)
	same(t, a, b)
	if n := len(a.tree()); n != 4 {
		t.Fatalf("%d 个文件 %q", n, a.tree())
	}
}

// flaky 随机让请求失败；写入可能“已成功但返回错误”。
type flaky struct {
	remote.Remote
	rng *rand.Rand
	mu  *sync.Mutex
}

var errFlaky = errors.New("网络中断")

func (f flaky) fail() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rng.Intn(6) == 0
}
func (f flaky) Get(c context.Context, p string) ([]byte, error) {
	if f.fail() {
		return nil, errFlaky
	}
	return f.Remote.Get(c, p)
}
func (f flaky) List(c context.Context, p string) ([]remote.Entry, error) {
	if f.fail() {
		return nil, errFlaky
	}
	return f.Remote.List(c, p)
}
func (f flaky) Put(c context.Context, p string, b []byte) (remote.Entry, error) {
	if f.fail() {
		return remote.Entry{}, errFlaky
	}
	e, err := f.Remote.Put(c, p, b)
	if f.fail() {
		return remote.Entry{}, errFlaky
	}
	return e, err
}
func (f flaky) Delete(c context.Context, p string) error {
	if f.fail() {
		return errFlaky
	}
	return f.Remote.Delete(c, p)
}

// 三台设备随机地在应用内编辑、用外部程序改文件、改名、删除、断网，
// 最终每台电脑上的文件必须完全一致，并且写过的每段文字都能找到。
func TestRandomConvergence(t *testing.T) {
	for seed := seedFrom; seed < seedFrom+60; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(seed))
			r, cloud := folder(t)
			f := flaky{r, rand.New(rand.NewSource(seed)), &sync.Mutex{}}
			devs := []device{newDevice(t), newDevice(t), newDevice(t)}
			purging := seed%2 == 0
			var tokens []string
			names := []string{"a.md", "b.md", "A.md", "x/a.md", "x/c.md", "y/图.png", "y/z/d.md"}
			for step := range 150 {
				v := devs[rng.Intn(3)]
				tok := fmt.Sprintf("<%d>", step)
				var live, trash []*note.Note
				for _, n := range v.All() {
					if n.Trashed {
						trash = append(trash, n)
					} else {
						live = append(live, n)
					}
				}
				name := names[rng.Intn(len(names))]
				file := filepath.Join(v.Dir(), name)
				switch k := rng.Intn(12); {
				case k == 0:
					if _, err := v.New(vault.Edit{Title: "a", Notebook: []string{"", "x"}[rng.Intn(2)], Body: tok}); err != nil {
						t.Fatal(err)
					}
					tokens = append(tokens, tok)
				case k < 4 && len(live) > 0:
					n := live[rng.Intn(len(live))]
					save(t, v, n, n.Text+tok)
					tokens = append(tokens, tok)
				case k < 6: // 外部程序写入
					v.Scan()
					b, err := os.ReadFile(file)
					if err != nil && strings.HasSuffix(name, ".png") {
						b = []byte{0}
					}
					v.put(name, string(b)+tok)
					if strings.HasSuffix(name, ".md") {
						tokens = append(tokens, tok)
					}
					if _, err := v.Scan(); err != nil {
						t.Fatal(err)
					}
				case k == 6: // 外部改名
					to := filepath.Join(v.Dir(), "m", fmt.Sprint(rng.Intn(4), filepath.Ext(name)))
					if _, err := os.Stat(to); err != nil {
						os.MkdirAll(filepath.Dir(to), 0o755)
						os.Rename(file, to)
					}
				case k == 7:
					os.Remove(file)
				case k == 8 && len(live) > 0:
					n := live[rng.Intn(len(live))]
					if _, _, err := v.Save(n.ID, n.Rev, vault.Edit{Title: string(rune('a' + rng.Intn(4))), Notebook: "x", Body: n.Text}); err != nil {
						t.Fatal(err)
					}
				case k == 9 && len(trash) > 0:
					n := trash[rng.Intn(len(trash))]
					if purging && rng.Intn(2) == 0 {
						v.Purge(n.ID)
					} else {
						v.Restore(n.ID)
					}
				default:
					if _, err := Run(ctx, v.Vault, f, Options{Workers: 1 + int(seed%3)}); err != nil && !errors.Is(err, errFlaky) {
						t.Fatal(err)
					}
				}
			}
			for range 5 {
				for _, v := range devs {
					run(t, v, r)
				}
			}
			same(t, devs[0], devs[1])
			same(t, devs[0], devs[2])
			d := newDevice(t)
			run(t, d, r)
			same(t, devs[0], d)
			if !maps.Equal(cloudTree(cloud), d.tree()) {
				t.Fatal("云端与本地不一致")
			}
			for i, v := range devs {
				if res := run(t, v, r); i == 0 && res.Pushed != 0 {
					t.Fatalf("没有稳定下来 %+v", res)
				}
				re := reopen(t, v.Dir(), v.data)
				same(t, v, re)
				if res := run(t, re, r); res != (Result{}) || len(re.Problems()) != 0 {
					t.Fatalf("重新打开后出现多余的修改 %+v %v", res, re.Problems())
				}
			}
			if purging {
				return
			}
			var all strings.Builder
			for _, v := range devs {
				for _, n := range v.All() {
					all.WriteString(n.Text)
				}
				filepath.WalkDir(filepath.Join(v.data, "history"), func(p string, e fs.DirEntry, _ error) error {
					if e != nil && !e.IsDir() {
						b, _ := os.ReadFile(p)
						all.Write(bytes.ReplaceAll(bytes.ReplaceAll(b, []byte(`\u003c`), []byte("<")), []byte(`\u003e`), []byte(">")))
					}
					return nil
				})
			}
			for _, tok := range tokens {
				if !strings.Contains(all.String(), tok) {
					t.Errorf("文字 %s 丢失", tok)
				}
			}
		})
	}
}
