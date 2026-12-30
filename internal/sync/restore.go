package sync

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/vault"
)

// 从云盘恢复：放弃本机还没同步的修改，让选中的文件变回云端的样子。只处理内容不一致的文件，不改动云端。
// 被换掉的笔记留在历史版本，附件和本机多出的文件进回收站，都能找回。

const (
	Changed = "changed" // 两边都有，内容不同
	Missing = "missing" // 本机没有
	Extra   = "extra"   // 云端没有
)

// Diff 是一个本机与云端不一致的文件。
type Diff struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

var ErrCloudEmpty = errors.New("云盘里还没有笔记，没有可以恢复的内容")

// compare 找出不一致的文件。大多数文件看版本号就知道没变，不用下载。
func (e *engine) compare() (map[string]Diff, error) {
	for wait := 0; ; wait++ { // 刚消失的文件要等一会儿才能确定是删除
		if _, err := e.v.Scan(); err != nil {
			return nil, err
		}
		if e.v.Held() > 0 {
			return nil, ErrLocalGone
		}
		e.local = e.v.Files()
		busy := false
		for _, l := range e.local {
			busy = busy || l.Busy
		}
		if !busy || wait == 10 {
			break
		}
		select {
		case <-e.ctx.Done():
			return nil, e.ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	if err := e.walk(""); err != nil {
		return nil, err
	}
	if len(e.cloud) == 0 {
		return nil, ErrCloudEmpty
	}
	e.base = e.v.Link(e.opt.Link).Synced
	out := map[string]Diff{}
	for k, c := range e.cloud {
		l, ok := e.local[k]
		switch {
		case c.Size > vault.MaxFile || l.Busy:
		case !ok:
			out[k] = Diff{c.path, Missing}
		default:
			hash := ""
			if b, known := e.base[k]; known && b.Rev == c.Rev {
				hash = b.Hash
			} else {
				data, err := e.r.Get(e.ctx, c.path)
				if errors.Is(err, remote.ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				hash = note.Sum(data)
			}
			if hash != l.Hash {
				out[k] = Diff{l.Path, Changed}
			}
		}
	}
	for k, l := range e.local {
		// 不能同步的文件云端本来就不会有
		if _, ok := e.cloud[k]; !ok && !l.Busy && vault.Syncable(l.Path) {
			out[k] = Diff{l.Path, Extra}
		}
	}
	return out, nil
}

// Compare 列出本机与云端不一致的文件，不做任何改动。
func Compare(ctx context.Context, v *vault.Vault, r remote.Remote, opt Options) ([]Diff, error) {
	e := newEngine(ctx, v, r, opt)
	defer e.cancel(nil)
	all, err := e.compare()
	out := []Diff{}
	for _, d := range all {
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b Diff) int { return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Path, b.Path)) })
	return out, err
}

// Restore 把选中的文件恢复成云端的样子，返回恢复了几个。
func Restore(ctx context.Context, v *vault.Vault, r remote.Remote, opt Options, paths []string) (int, error) {
	e := newEngine(ctx, v, r, opt)
	defer e.cancel(nil)
	all, err := e.compare()
	if err != nil {
		return 0, err
	}
	var fetch, extra []string
	for _, p := range paths {
		k := vault.Key(p)
		if d, ok := all[k]; ok && d.Kind == Extra {
			extra = append(extra, k)
		} else if ok {
			fetch = append(fetch, k)
		}
	}
	slices.Sort(fetch)
	slices.Sort(extra)
	done := 0
	count := func(k string, err error) {
		if err == nil {
			done++
			return
		}
		e.report(k, err)
		if errors.Is(err, vault.ErrChanged) { // 同步时留给下一次，恢复时要让用户知道
			e.problems = append(e.problems, errors.New(all[k].Path+"：文件刚被修改，请再试一次"))
		}
	}
	for _, k := range fetch {
		if e.ctx.Err() != nil {
			break
		}
		from, err := e.restore(k, extra)
		if from != "" { // 本机改过名：换回原来的名字，不用再处理
			extra = slices.DeleteFunc(extra, func(x string) bool { return x == from })
			done++
		}
		count(k, err)
	}
	if len(e.problems) == 0 { // 没取全时，多出的文件可能是改名后的，先不动
		for _, k := range extra {
			if e.ctx.Err() != nil {
				break
			}
			l := e.local[k]
			err := e.v.Remove(l.Path, l.Hash)
			if err == nil {
				err = e.record(k, nil)
			}
			count(k, err)
		}
	}
	if e.ctx.Err() != nil && len(e.problems) == 0 {
		e.problems = append(e.problems, e.ctx.Err())
	}
	return done, errors.Join(append(e.problems, e.flush(false))...)
}

// restore 取回一个文件。它在本机只是被改了名时，返回改名后的那个文件。
func (e *engine) restore(k string, extra []string) (from string, err error) {
	c := e.cloud[k]
	data, err := e.r.Get(e.ctx, c.path)
	if err != nil {
		return "", err
	}
	hash := note.Sum(data)
	l, inLocal := e.local[k]
	switch {
	case inLocal && l.Text:
		_, err = e.v.Put(l.Path, l.Hash, data, c.ModTime, false)
	case inLocal: // 附件没有历史版本，旧的放进回收站
		if err = e.v.Remove(l.Path, l.Hash); err == nil {
			_, err = e.v.Put(c.path, "", data, c.ModTime, false)
		}
	default:
		if len(data) > 0 {
			for _, x := range extra {
				if e.local[x].Hash == hash {
					from = x
					break
				}
			}
		}
		if from != "" {
			if err = e.v.Move(e.local[from].Path, hash, c.path); err != nil {
				return "", err
			}
			e.record(from, nil)
			break
		}
		var ok bool
		if ok, err = e.v.Recover(c.path, hash); err == nil && !ok {
			_, err = e.v.Put(c.path, "", data, c.ModTime, false)
		}
	}
	if err != nil {
		return "", err
	}
	return from, e.record(k, &vault.Base{Path: c.path, Hash: hash, Rev: c.Rev})
}
