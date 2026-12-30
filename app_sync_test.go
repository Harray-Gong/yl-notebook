package main

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ylnotebook/internal/remote"
	"ylnotebook/internal/vault"
)

type rig struct {
	t    *testing.T
	v    *vault.Vault
	data string
	all  map[string]remote.Config
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, data: t.TempDir(), all: map[string]remote.Config{}}
	r.reopen(t.TempDir())
	for _, id := range []string{"onedrive", "baidu"} {
		r.all[id] = remote.Config{Provider: remote.ProviderFolder, Client: id, Path: t.TempDir()}
	}
	return r
}

func (r *rig) reopen(dir string) {
	v, err := vault.Open(dir, r.data)
	if err != nil {
		r.t.Fatal(err)
	}
	v.DisableGrace()
	r.v = v
}

func (r *rig) dir(where string) string {
	if where == "local" {
		return r.v.Dir()
	}
	return r.all[where].Path
}

func (r *rig) put(where, rel, text string) {
	p := filepath.Join(r.dir(where), rel)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) tree(where string) map[string]string {
	out := map[string]string{}
	filepath.WalkDir(r.dir(where), func(p string, e fs.DirEntry, _ error) error {
		rel, _ := filepath.Rel(r.dir(where), p)
		if strings.HasPrefix(rel, ".trash") {
			return fs.SkipDir
		}
		if !e.IsDir() {
			b, _ := os.ReadFile(p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

func (r *rig) sync() SyncStatus {
	r.t.Helper()
	st, errs := syncAll(context.Background(), r.v, r.all, "")
	if len(errs) > 0 || st.Error != "" {
		r.t.Fatal(st.Error, errs)
	}
	return st
}

func (r *rig) same(want map[string]string) {
	r.t.Helper()
	for _, w := range []string{"local", "onedrive", "baidu"} {
		if got := r.tree(w); !maps.Equal(got, want) {
			r.t.Fatalf("%s 不一致：\n%q\n应为\n%q", w, got, want)
		}
	}
}

// 改一处，一次同步之后几个地方都一样。
func TestChangeReachesEverywhere(t *testing.T) {
	r := newRig(t)
	want := map[string]string{"a.md": "1", "项目/b.md": "2"}
	r.put("local", "a.md", "1")
	r.put("local", "项目/b.md", "2")
	r.sync()
	r.same(want)
	for i, where := range []string{"local", "onedrive", "baidu"} {
		text := fmt.Sprintf("在%s改的 %d", where, i)
		r.put(where, "a.md", text)
		want["a.md"] = text
		r.sync()
		r.same(want)
		r.put(where, where+".md", "新增")
		want[where+".md"] = "新增"
		r.sync()
		r.same(want)
	}
	for _, where := range []string{"local", "onedrive", "baidu"} {
		if err := os.Remove(filepath.Join(r.dir(where), where+".md")); err != nil {
			t.Fatal(err)
		}
		delete(want, where+".md")
		r.sync()
		r.same(want)
	}
	os.Rename(filepath.Join(r.dir("baidu"), "a.md"), filepath.Join(r.dir("baidu"), "改名.md"))
	want["改名.md"] = want["a.md"]
	delete(want, "a.md")
	r.sync()
	r.same(want)
	if st := r.sync(); st.Result.Pulled+st.Result.Pushed != 0 {
		t.Fatal("没有改动时不应传输", st.Result)
	}
}

// 两个云盘上改了同一篇：两份都保留，最后各处一致。
func TestBothCloudsEdited(t *testing.T) {
	r := newRig(t)
	r.put("local", "a.md", "原文")
	r.sync()
	r.put("onedrive", "a.md", "甲")
	r.put("baidu", "a.md", "乙")
	r.sync()
	r.sync()
	got := r.tree("local")
	r.same(got)
	all := ""
	for _, text := range got {
		all += text
	}
	if len(got) != 2 || !strings.Contains(all, "甲") || !strings.Contains(all, "乙") {
		t.Fatalf("%q", got)
	}
}

// 一个云盘出错不影响另一个；恢复后补上。
func TestOneCloudFails(t *testing.T) {
	r := newRig(t)
	r.put("local", "a.md", "1")
	r.sync()
	away := r.dir("onedrive") + "x"
	os.Rename(r.dir("onedrive"), away)
	r.put("local", "a.md", "2")
	st, errs := syncAll(context.Background(), r.v, r.all, "")
	if errs["onedrive"] == "" || errs["baidu"] != "" || !strings.HasPrefix(st.Error, "OneDrive：") || r.tree("baidu")["a.md"] != "2" {
		t.Fatal(st, errs)
	}
	os.Rename(away, r.dir("onedrive"))
	r.sync()
	r.same(map[string]string{"a.md": "2"})
}

// 一个云盘被清空时先问，既不删本机，也不影响另一个云盘。
func TestEmptiedCloudAsks(t *testing.T) {
	r := newRig(t)
	want := map[string]string{}
	for i := range 15 {
		want[fmt.Sprintf("%d.md", i)] = fmt.Sprint("内容", i)
		r.put("local", fmt.Sprintf("%d.md", i), fmt.Sprint("内容", i))
	}
	r.sync()
	for f := range want {
		os.Remove(filepath.Join(r.dir("baidu"), f))
	}
	st, _ := syncAll(context.Background(), r.v, r.all, "")
	if st.Hold != "baidu" || !maps.Equal(r.tree("local"), want) || !maps.Equal(r.tree("onedrive"), want) {
		t.Fatal("应先询问", st)
	}
	if st, _ := syncAll(context.Background(), r.v, r.all, "onedrive"); st.Hold != "baidu" {
		t.Fatal("确认的是另一个云盘，不应删除", st)
	}
	r.v.UpdateLink("baidu", func(l *vault.Link) { l.Synced = map[string]vault.Base{} })
	r.sync()
	r.same(want)
}

// 后来加上的云盘里已有同样的笔记：不产生冲突副本。
func TestAddSecondCloud(t *testing.T) {
	r := newRig(t)
	baidu := r.all["baidu"]
	delete(r.all, "baidu")
	r.put("local", "a.md", "1")
	r.sync()
	r.all["baidu"] = baidu
	r.put("baidu", "a.md", "1")
	r.put("baidu", "只在百度.md", "3")
	if st := r.sync(); st.Result.Conflicts != 0 {
		t.Fatal(st.Result)
	}
	r.same(map[string]string{"a.md": "1", "只在百度.md": "3"})
}

// 随机改动本机和两个云盘，最后各处必须一致，且每次写下的最新内容都还在。
func TestRandomManyClouds(t *testing.T) {
	for seed := range int64(60) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewSource(seed))
			r := newRig(t)
			n := 0
			for range 25 {
				wrote := map[string]bool{}
				used := map[string]bool{}
				for range 1 + rnd.Intn(4) {
					where := []string{"local", "onedrive", "baidu"}[rnd.Intn(3)]
					rel := []string{"a.md", "b.md", "c/d.md", "c/e.md", "图.png"}[rnd.Intn(5)]
					if used[where+rel] {
						continue
					}
					used[where+rel] = true
					if rnd.Intn(4) == 0 {
						os.Remove(filepath.Join(r.dir(where), rel))
						continue
					}
					n++
					text := fmt.Sprintf("第 %d 次 %s", n, strings.Repeat("x", rnd.Intn(5)))
					r.put(where, rel, text)
					wrote[text] = true
				}
				if rnd.Intn(5) == 0 {
					r.reopen(r.v.Dir())
				}
				r.sync()
				r.sync()
				got := r.tree("local")
				r.same(got)
				for _, text := range got {
					delete(wrote, text)
				}
				if len(wrote) > 0 {
					t.Fatalf("丢了内容 %v，现有 %q", wrote, got)
				}
			}
		})
	}
}

// 旧版本保存的 OneDrive 连接没有记录客户端，升级后要识别出来并保留进度。
func TestOldOneDriveConnection(t *testing.T) {
	od, dir, home := t.TempDir(), t.TempDir(), t.TempDir()
	for _, k := range []string{"OneDriveConsumer", "OneDriveCommercial"} {
		t.Setenv(k, "")
	}
	t.Setenv("OneDrive", "")
	a := &App{home: home}
	v, err := a.load(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OneDrive", od)
	v.SetRemote("folder", &remote.Config{Provider: "folder", Path: filepath.Join(od, cloudFolder)})
	v.UpdateLink("folder", func(l *vault.Link) { l.Synced["a.md"] = vault.Base{Rev: "1"} })
	if v, err = a.load(dir); err != nil {
		t.Fatal(err)
	}
	if r := v.Remotes(); len(r) != 1 || r["onedrive"].Client != "onedrive" || v.Link("onedrive").Synced["a.md"].Rev != "1" {
		t.Fatal(r)
	}
}

// 登录了 OneDrive 就默认连上；用户断开后不再自动连。
func TestOneDriveByDefault(t *testing.T) {
	od, dir := t.TempDir(), t.TempDir()
	for _, k := range []string{"OneDriveConsumer", "OneDriveCommercial"} {
		t.Setenv(k, "")
	}
	t.Setenv("OneDrive", od)
	a := &App{home: t.TempDir()}
	load := func() *vault.Vault {
		t.Helper()
		v, err := a.load(dir)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := load()
	if c := v.Remotes()["onedrive"]; c.Path != filepath.Join(od, cloudFolder) {
		t.Fatal(v.Remotes())
	}
	v.SetRemote("onedrive", nil)
	if v = load(); len(v.Remotes()) != 0 {
		t.Fatal("断开后又自动连上了", v.Remotes())
	}
	v.SetRemote("onedrive", &remote.Config{Provider: "folder", Client: "onedrive", Path: od})
	if v = load(); v.TurnedOff("onedrive") || len(v.Remotes()) != 1 {
		t.Fatal("重新连接后应恢复默认")
	}
	// 笔记文件夹本来就在那里时不连接，否则会自己同步自己
	if v, err := a.load(filepath.Join(od, cloudFolder)); err != nil || len(v.Remotes()) != 0 {
		t.Fatal(err)
	}
}

// 换过云盘后 OneDrive 里是旧内容：重新连上时直接更新，不产生冲突副本。
func TestStaleCloudIsUpdated(t *testing.T) {
	r := newRig(t)
	r.put("local", "a.md", "旧")
	r.sync()
	old := r.all["onedrive"]
	delete(r.all, "onedrive")
	r.v.SetRemote("onedrive", nil)
	r.put("local", "a.md", "改过")
	r.v.Scan()
	r.put("local", "a.md", "新")
	r.sync()
	r.all["onedrive"] = old
	if st := r.sync(); st.Result.Conflicts != 0 {
		t.Fatal(st.Result, r.tree("local"))
	}
	r.same(map[string]string{"a.md": "新"})
}

// 阿里云盘和 OneDrive 共用一个目录：照常同步、恢复，不会互相当成对方的改动。
func TestSharedFolder(t *testing.T) {
	r := newRig(t)
	r.all["aliyun"] = remote.Config{Provider: remote.ProviderFolder, Client: "aliyun", Path: r.all["onedrive"].Path}
	want := map[string]string{"a.md": "1", "b/c.md": "2"}
	r.put("local", "a.md", "1")
	r.put("local", "b/c.md", "2")
	r.sync()
	r.same(want)
	for i, where := range []string{"local", "aliyun", "baidu"} {
		want["a.md"] = fmt.Sprint(where, i)
		r.put(where, "a.md", want["a.md"])
		if i == 1 {
			delete(want, "b/c.md")
			os.Remove(filepath.Join(r.dir("local"), "b/c.md"))
		}
		if st := r.sync(); st.Result.Conflicts != 0 {
			t.Fatal(st.Result)
		}
		r.same(want)
	}
	if st := r.sync(); st.Result.Pulled+st.Result.Pushed != 0 {
		t.Fatal("没有改动时不应传输", st.Result)
	}
	od, bd, al := r.all["onedrive"], r.all["baidu"], r.all["aliyun"]
	inner := remote.Config{Provider: remote.ProviderFolder, Client: "aliyun", Path: filepath.Join(od.Path, "x")}
	two := remote.Config{Provider: remote.ProviderFolder, Client: "baidu", Path: od.Path}
	if clash(od, al) || clash(al, od) || clash(od, bd) || !clash(od, inner) || !clash(od, two) {
		t.Fatal("目录冲突判断不对")
	}
}
