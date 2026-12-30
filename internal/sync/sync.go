// Package sync 让云端文件夹与本地仓库保持一致。
//
// 云端就是本地文件夹的镜像：同样的目录、同样的 .md 和附件，不加密，在云盘里可以直接打开。
// 云端没有任何额外的文件。每台设备在本机记住上次同步时每个文件的样子（vault.Base），
// 与现在的本地、云端各比较一次，就知道是哪一边改过：
//
//	只有一边改过    -> 以改过的一边为准
//	两边都改过      -> 云端版本保留原名，本地版本另存为“冲突副本”
//	一边删、一边改  -> 保留修改
//
// 可以同时连接多个云盘：每个云盘各有一份进度，依次与本地同步。
//
// 网盘都没有统一的条件写入，所以覆盖或删除云端文件之前会再确认一次它没有变化。
package sync

import (
	"context"
	"errors"
	"fmt"
	pathpkg "path"
	"slices"
	"strings"
	"sync"
	"time"

	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/vault"
)

var (
	ErrLocalGone = errors.New("本地有大量文件消失，请先确认是否删除，再继续同步")
	ErrCloudGone = errors.New("云端有大量文件消失，请先确认是否删除，再继续同步")

	listFresh = 10 * time.Second // 目录列表超过这个时间就重新读取
)

const maxProblems = 5 // 出错太多时停止，避免断网时逐个文件重试

type Result struct {
	Pulled    int `json:"pulled"`
	Pushed    int `json:"pushed"`
	Conflicts int `json:"conflicts"`
}

type Options struct {
	Link         string // 哪个云盘，进度分开记录
	Workers      int
	AcceptDelete bool // 用户已确认云端的大量删除
}

type cloudFile struct {
	remote.Entry
	path string
}

type listing struct {
	at   time.Time
	revs map[string]string // vault.Key(文件名) -> 版本
}

type engine struct {
	ctx    context.Context
	cancel context.CancelCauseFunc
	v      *vault.Vault
	r      remote.Remote
	opt    Options

	cloud map[string]cloudFile
	local map[string]vault.File
	base  map[string]vault.Base

	mu       sync.Mutex
	dirs     map[string]*listing
	res      Result
	problems []error
	saved    time.Time
	dirty    map[string]*vault.Base // 尚未保存的进度，nil 表示删除
}

// Run 执行一次双向同步。个别文件失败不影响其他文件，下次会重试。
func Run(ctx context.Context, v *vault.Vault, r remote.Remote, opt Options) (Result, error) {
	if _, err := v.Scan(); err != nil { // 先收集其他程序的修改
		return Result{}, err
	}
	if v.Held() > 0 {
		return Result{}, ErrLocalGone
	}
	e := newEngine(ctx, v, r, opt)
	defer e.cancel(nil)
	if err := e.walk(""); err != nil {
		return e.res, err
	}
	e.local, e.base = v.Files(), v.Link(opt.Link).Synced
	if err := e.guard(); err != nil {
		return e.res, err
	}
	e.sync()
	err := e.flush(len(e.problems) == 0)
	return e.res, errors.Join(append(e.problems, err)...)
}

func newEngine(ctx context.Context, v *vault.Vault, r remote.Remote, opt Options) *engine {
	ctx, cancel := context.WithCancelCause(ctx)
	return &engine{ctx: ctx, cancel: cancel, v: v, r: r, opt: opt, cloud: map[string]cloudFile{}, dirs: map[string]*listing{}, dirty: map[string]*vault.Base{}, saved: time.Now()}
}

func (e *engine) walk(dir string) error {
	list, err := e.r.List(e.ctx, dir)
	if err != nil {
		return err
	}
	slices.SortFunc(list, func(a, b remote.Entry) int { return strings.Compare(a.Name, b.Name) })
	e.remember(dir, list)
	for _, f := range list {
		if vault.Ignored(f.Name) {
			continue
		}
		p := pathpkg.Join(dir, f.Name)
		if !vault.Syncable(f.Name) {
			e.problems = append(e.problems, fmt.Errorf("云端文件名在电脑上不合法，请改名：%s", p))
			continue
		}
		if f.Dir {
			if err := e.walk(p); err != nil {
				return err
			}
			continue
		}
		k := vault.Key(p)
		if o, dup := e.cloud[k]; dup {
			e.problems = append(e.problems, fmt.Errorf("云端有两个仅大小写不同的文件，请改名：%s、%s", o.path, p))
			continue
		}
		e.cloud[k] = cloudFile{f, p}
	}
	return nil
}

func (e *engine) remember(dir string, list []remote.Entry) *listing {
	l := &listing{time.Now(), map[string]string{}}
	for _, f := range list {
		if !f.Dir {
			l.revs[vault.Key(f.Name)] = f.Rev
		}
	}
	e.mu.Lock()
	e.dirs[dir] = l
	e.mu.Unlock()
	return l
}

func split(p string) (dir, name string) {
	dir, name = pathpkg.Split(p)
	return strings.Trim(dir, "/"), name
}

// unchanged 在覆盖或删除云端文件之前确认它仍是 rev 版本；rev 为空表示应当不存在。
func (e *engine) unchanged(p, rev string) error {
	dir, name := split(p)
	e.mu.Lock()
	l := e.dirs[dir]
	e.mu.Unlock()
	if l == nil || time.Since(l.at) > listFresh {
		list, err := e.r.List(e.ctx, dir)
		if err != nil {
			return err
		}
		l = e.remember(dir, list)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if l.revs[vault.Key(name)] != rev {
		return vault.ErrChanged
	}
	return nil
}

func (e *engine) setRev(p, rev string) {
	dir, name := split(p)
	e.mu.Lock()
	defer e.mu.Unlock()
	if l := e.dirs[dir]; l != nil {
		if rev == "" {
			delete(l.revs, vault.Key(name))
		} else {
			l.revs[vault.Key(name)] = rev
		}
	}
}

// guard 防止云端文件夹被误删或换了账号时，把本地笔记也一起删掉。
func (e *engine) guard() error {
	gone := 0
	for k := range e.base {
		if _, ok := e.cloud[k]; !ok {
			if _, ok := e.local[k]; ok {
				gone++
			}
		}
	}
	if gone > 10 && gone*2 > len(e.base) && !e.opt.AcceptDelete {
		return ErrCloudGone
	}
	return nil
}

func (e *engine) sync() {
	keys := map[string]bool{}
	for k := range e.cloud {
		keys[k] = true
	}
	for k := range e.local {
		keys[k] = true
	}
	for k := range e.base {
		keys[k] = true
	}
	var download, upload, dropCloud, dropLocal, recase []string
	for k := range keys {
		c, inCloud := e.cloud[k]
		l, inLocal := e.local[k]
		b, known := e.base[k]
		if l.Busy {
			continue
		}
		if inLocal && !vault.Syncable(l.Path) {
			e.problems = append(e.problems, fmt.Errorf("文件名在其他系统或云盘上不合法，请改名：%s", l.Path))
			continue
		}
		if c.Size > vault.MaxFile {
			e.problems = append(e.problems, fmt.Errorf("云端文件超过 50 MB，不会同步：%s", c.path))
			continue
		}
		cloudSame := inCloud && known && c.Rev == b.Rev
		localSame := inLocal && known && l.Hash == b.Hash
		switch {
		case !inCloud && !inLocal:
			e.record(k, nil)
		case inCloud && inLocal && cloudSame && localSame:
			if pathpkg.Base(c.path) != pathpkg.Base(l.Path) {
				recase = append(recase, k)
			}
		case inCloud && inLocal && cloudSame:
			upload = append(upload, k)
		case inCloud && inLocal:
			download = append(download, k)
		case inLocal && localSame:
			dropLocal = append(dropLocal, k)
		case inLocal:
			upload = append(upload, k)
		case cloudSame:
			dropCloud = append(dropCloud, k)
		default:
			download = append(download, k)
		}
	}
	for _, l := range [][]string{download, upload, dropCloud, dropLocal} {
		slices.Sort(l)
	}

	// 云端的改名表现为“一个文件消失、另一个内容相同的文件出现”
	moved := map[string]string{} // 内容 -> 本地待删除的文件
	for _, k := range dropLocal {
		moved[e.local[k].Hash] = k
	}
	taken := map[string]bool{}
	before := len(e.problems)
	e.each(download, func(k string) error {
		again, err := e.download(k, func(hash string) string {
			e.mu.Lock()
			defer e.mu.Unlock()
			old := moved[hash]
			delete(moved, hash)
			if old != "" {
				taken[old] = true
			}
			return old
		})
		if len(again) > 0 {
			e.mu.Lock()
			upload = append(upload, again...)
			e.mu.Unlock()
		}
		return err
	})
	if len(e.problems) == before { // 下载不完整时，消失的文件可能只是改了名，先不动
		for _, k := range dropLocal {
			if !taken[k] {
				e.each([]string{k}, e.removeLocal)
			}
		}
	}
	before = len(e.problems)
	e.each(upload, e.upload)
	if len(e.problems) == before { // 先保证新文件都在云端，再删除旧的
		e.each(dropCloud, e.removeCloud)
		e.each(recase, e.recase)
	}
}

// each 用若干个协程处理一批文件，收集错误。
func (e *engine) each(keys []string, f func(string) error) {
	queue := make(chan string)
	var wg sync.WaitGroup
	for range min(max(e.opt.Workers, 1), len(keys)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range queue {
				if e.ctx.Err() == nil {
					e.report(k, f(k))
				}
			}
		}()
	}
	for _, k := range keys {
		queue <- k
	}
	close(queue)
	wg.Wait()
	if e.ctx.Err() != nil && len(e.problems) == 0 {
		e.problems = append(e.problems, e.ctx.Err())
	}
}

func (e *engine) report(k string, err error) {
	// 处理期间又被改过的文件留给下一次同步
	if err == nil || errors.Is(err, vault.ErrChanged) || errors.Is(err, remote.ErrNotFound) {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if errors.Is(err, remote.ErrAuth) || errors.Is(err, context.Canceled) {
		if e.ctx.Err() == nil || len(e.problems) == 0 {
			e.problems = append(e.problems, err)
		}
		e.cancel(err)
		return
	}
	name := e.cloud[k].path
	if l, ok := e.local[k]; ok {
		name = l.Path
	}
	e.problems = append(e.problems, fmt.Errorf("%s：%w", name, err))
	if len(e.problems) >= maxProblems {
		e.cancel(err)
	}
}

// record 记下一个文件已经同步，每隔几秒保存一次。
func (e *engine) record(k string, b *vault.Base) error {
	e.mu.Lock()
	e.dirty[k] = b
	due := time.Since(e.saved) > 3*time.Second
	e.mu.Unlock()
	if due {
		return e.flush(false)
	}
	return nil
}

func (e *engine) flush(done bool) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.saved = time.Now()
	if len(e.dirty) == 0 && !done {
		return nil
	}
	dirty := e.dirty
	e.dirty = map[string]*vault.Base{}
	return e.v.UpdateLink(e.opt.Link, func(st *vault.Link) {
		for k, b := range dirty {
			if b == nil {
				delete(st.Synced, k)
			} else {
				st.Synced[k] = *b
			}
		}
		if done {
			st.LastSync = time.Now()
		}
	})
}

func (e *engine) count(f func(*Result)) {
	e.mu.Lock()
	f(&e.res)
	e.mu.Unlock()
}

// download 取回云端版本并与本地合并，返回随后需要上传的文件。
func (e *engine) download(k string, renamed func(hash string) string) (upload []string, err error) {
	c := e.cloud[k]
	e.mu.Lock()
	l, inLocal := e.local[k]
	e.mu.Unlock()
	b, known := e.base[k]
	data, err := e.r.Get(e.ctx, c.path)
	if err != nil {
		return nil, err
	}
	hash := note.Sum(data)
	if inLocal && (!known || pathpkg.Base(c.path) != pathpkg.Base(b.Path)) {
		if l, err = e.localCase(k, c.path); err != nil {
			return nil, err
		}
	}
	now := &vault.Base{Path: c.path, Hash: hash, Rev: c.Rev}
	switch {
	case !inLocal:
		if known && hash == b.Hash { // 只是版本号变了，内容没变：仍然算本地删除
			return nil, e.removeCloud(k)
		}
		if old := renamed(hash); old != "" {
			e.mu.Lock()
			from := e.local[old].Path
			e.mu.Unlock()
			if err := e.v.Move(from, hash, c.path); err != nil {
				return nil, err
			}
			e.record(old, nil)
		} else if _, err := e.v.Put(c.path, "", data, c.ModTime, false); err != nil {
			return nil, err
		}
	case hash == l.Hash:
		return nil, e.record(k, now)
	case known && hash == b.Hash, !known && (e.v.Older(l.Path, hash) || vault.IsWelcome(hash)): // 云端内容其实没变，只有本地改过
		return []string{k}, nil
	default:
		conflict := !known && !vault.IsWelcome(l.Hash) || known && l.Hash != b.Hash // 没动过的欢迎文档直接让位
		copied, err := e.v.Put(l.Path, l.Hash, data, c.ModTime, conflict)
		if err != nil {
			return nil, err
		}
		if conflict {
			e.count(func(r *Result) { r.Conflicts++ })
			if ck := vault.Key(copied); e.cloud[ck].path == "" {
				e.mu.Lock()
				e.local[ck] = vault.File{Path: copied, Hash: l.Hash}
				e.mu.Unlock()
				upload = []string{ck}
			}
		}
	}
	e.count(func(r *Result) { r.Pulled++ })
	return upload, e.record(k, now)
}

// localCase 让本地文件名的大小写与云端一致。目录的大小写不处理：
// 在不区分大小写的系统上它由已有目录决定，强行同步会来回改。
func (e *engine) localCase(k, cloudPath string) (vault.File, error) {
	e.mu.Lock()
	l := e.local[k]
	e.mu.Unlock()
	to := pathpkg.Join(pathpkg.Dir(l.Path), pathpkg.Base(cloudPath))
	if to == l.Path {
		return l, nil
	}
	if err := e.v.Move(l.Path, l.Hash, to); err != nil {
		return l, err
	}
	l.Path = to
	e.mu.Lock()
	e.local[k] = l
	e.mu.Unlock()
	return l, nil
}

// recase 同步只改了大小写的文件名。
func (e *engine) recase(k string) error {
	c, b := e.cloud[k], e.base[k]
	if pathpkg.Base(c.path) != pathpkg.Base(b.Path) {
		if _, err := e.localCase(k, c.path); err != nil {
			return err
		}
		return e.record(k, &vault.Base{Path: c.path, Hash: b.Hash, Rev: b.Rev})
	}
	l := e.local[k]
	data, err := e.v.Read(l.Path, l.Hash)
	if err != nil {
		return err
	}
	if err := e.unchanged(c.path, c.Rev); err != nil {
		return err
	}
	// 先忘掉这个文件再删旧名：中途断网时，下次会把本地文件重新上传，而不是当作云端删除。
	e.record(k, nil)
	if err := e.flush(false); err != nil {
		return err
	}
	if err := e.r.Delete(e.ctx, c.path); err != nil {
		return err
	}
	e.setRev(c.path, "")
	p := pathpkg.Join(pathpkg.Dir(c.path), pathpkg.Base(l.Path))
	put, err := e.r.Put(e.ctx, p, data)
	if err != nil {
		return err
	}
	e.setRev(p, put.Rev)
	e.count(func(r *Result) { r.Pushed++ })
	return e.record(k, &vault.Base{Path: p, Hash: l.Hash, Rev: put.Rev})
}

func (e *engine) upload(k string) error {
	e.mu.Lock()
	l, c := e.local[k], e.cloud[k]
	e.mu.Unlock()
	p := l.Path
	if c.path != "" {
		p = c.path
	}
	if err := e.unchanged(p, c.Rev); err != nil {
		return err
	}
	data, err := e.v.Read(l.Path, l.Hash)
	if err != nil {
		return err
	}
	put, err := e.r.Put(e.ctx, p, data)
	if err != nil {
		return err
	}
	e.setRev(p, put.Rev)
	e.count(func(r *Result) { r.Pushed++ })
	return e.record(k, &vault.Base{Path: p, Hash: l.Hash, Rev: put.Rev})
}

func (e *engine) removeCloud(k string) error {
	c := e.cloud[k]
	if err := e.unchanged(c.path, c.Rev); err != nil {
		return err
	}
	if err := e.r.Delete(e.ctx, c.path); err != nil {
		return err
	}
	e.setRev(c.path, "")
	e.count(func(r *Result) { r.Pushed++ })
	return e.record(k, nil)
}

func (e *engine) removeLocal(k string) error {
	l := e.local[k]
	if err := e.v.Remove(l.Path, l.Hash); err != nil {
		return err
	}
	e.count(func(r *Result) { r.Pulled++ })
	return e.record(k, nil)
}
