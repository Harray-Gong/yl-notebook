package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"ylnotebook/internal/remote"
	syncer "ylnotebook/internal/sync"
	"ylnotebook/internal/vault"
)

const cloudFolder = "YL笔记"

var errOverlap = errors.New("云端文件夹和本地笔记文件夹不能是同一个，也不能互相包含")

// overlap 判断两个目录是否相同或互相包含。
func overlap(a, b string) bool {
	inside := func(p, dir string) bool {
		rel, err := filepath.Rel(dir, p)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return inside(a, b) || inside(b, a)
}

// ConnectRequest 是界面填写的连接信息。
type ConnectRequest struct {
	Provider string `json:"provider"`
	Path     string `json:"path"`
	ClientID string `json:"clientId"`
	Client   string `json:"client"` // folder：onedrive、baidu、aliyun 或空
}

// AuthView 是需要用户完成的授权步骤；Needed 为假时直接调用 ConnectFinish。
type AuthView struct {
	Needed   bool   `json:"needed"`
	UserCode string `json:"userCode"`
	URL      string `json:"url"`
}

// RemoteView 是一个云盘连接的概要，不含任何密钥。
type RemoteView struct {
	ID       string `json:"id"` // onedrive、baidu、aliyun 或 folder
	Provider string `json:"provider"`
	Client   string `json:"client"` // 通过哪个网盘的本机客户端同步
	Path     string `json:"path"`
	LastSync string `json:"lastSync"`
	Error    string `json:"error"`
}

type SyncStatus struct {
	Running bool          `json:"running"`
	Error   string        `json:"error"`
	Hold    string        `json:"hold"` // local 或某个云盘：该处大量文件消失，等用户确认
	Result  syncer.Result `json:"result"`
	At      time.Time     `json:"-"`
	Time    string        `json:"time"`
}

// links 是可以同时使用的云盘，按这个顺序同步。
var links = []struct{ id, name string }{
	{remote.ProviderOneDrive, "OneDrive"},
	{remote.ClientBaidu, "百度网盘"},
	{remote.ClientAliyun, "阿里云盘"},
	{remote.ProviderFolder, "本地文件夹"},
}

func (a *App) PickSyncFolder(client string) (string, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择同步目录"})
	if client == remote.ClientBaidu {
		dir = baiduInside(dir)
	}
	return dir, err
}

// baiduInside 处理用户选了上一级目录的情况：百度网盘会在所选位置里自己建一个 BaiduSyncdisk，只有它里面的内容才会上传。
func baiduInside(dir string) string {
	if dir == "" {
		return dir
	}
	inner := filepath.Join(dir, "BaiduSyncdisk")
	if st, err := os.Stat(inner); err == nil && st.IsDir() {
		return inner
	}
	return dir
}

func (a *App) OpenBaidu() error { return openBaidu() }

func (a *App) OpenAliyun() error { return openAliyun() }

// clash 判断两个连接的目录是否冲突。阿里云盘只上传，可以和别的云盘用同一个目录，但不能一个套着另一个。
func clash(a, b remote.Config) bool {
	if a.Provider != remote.ProviderFolder || b.Provider != remote.ProviderFolder || a.ID() == b.ID() || !overlap(a.Path, b.Path) {
		return false
	}
	same := strings.EqualFold(filepath.Clean(a.Path), filepath.Clean(b.Path))
	return !same || a.Client != remote.ClientAliyun && b.Client != remote.ClientAliyun
}

// OneDriveDirs 返回这台电脑上已登录的 OneDrive 目录，个人版和企业版可能各有一个。
// 笔记放进去后由 OneDrive 客户端上传，不需要注册应用或再次登录。
func (a *App) OneDriveDirs() []string {
	out := []string{}
	for _, k := range []string{"OneDriveConsumer", "OneDriveCommercial", "OneDrive"} {
		dir := os.Getenv(k)
		if dir == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, dir) }) {
			continue
		}
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			out = append(out, dir)
		}
	}
	return out
}

// useOneDrive 默认使用这台电脑上已登录的 OneDrive；用户主动断开过就不再自动连接。
func (a *App) useOneDrive(v *vault.Vault) error {
	dirs := a.OneDriveDirs()
	if _, ok := v.Remotes()[remote.ProviderOneDrive]; ok || len(dirs) == 0 || v.TurnedOff(remote.ProviderOneDrive) {
		return nil
	}
	c := remote.Config{Provider: remote.ProviderFolder, Client: remote.ProviderOneDrive, Path: filepath.Join(dirs[0], cloudFolder)}
	if overlap(v.Dir(), c.Path) {
		return nil
	}
	for _, o := range v.Remotes() {
		if clash(o, c) {
			return nil
		}
	}
	if err := os.MkdirAll(c.Path, 0o755); err != nil {
		return nil // OneDrive 暂时不能用不影响打开笔记，下次启动再试
	}
	return v.SetRemote(remote.ProviderOneDrive, &c)
}

func (r ConnectRequest) config() (remote.Config, error) {
	c := remote.Config{Provider: r.Provider, Path: strings.TrimSpace(r.Path), ClientID: strings.TrimSpace(r.ClientID)}
	switch c.Provider {
	case remote.ProviderFolder:
		if c.Path == "" {
			return c, errors.New("请选择同步目录")
		}
		if r.Client == remote.ClientBaidu {
			c.Path = baiduInside(c.Path)
		}
		if st, err := os.Stat(c.Path); err != nil || !st.IsDir() {
			return c, errors.New("同步目录不存在")
		}
		if filepath.Base(c.Path) != cloudFolder {
			c.Path = filepath.Join(c.Path, cloudFolder)
		}
		switch r.Client {
		case remote.ProviderOneDrive, remote.ClientBaidu, remote.ClientAliyun:
			c.Client = r.Client
		}
	default:
		c.Path = cloudFolder
	}
	return c, nil
}

// ConnectStart 发起云盘授权。
func (a *App) ConnectStart(req ConnectRequest) (AuthView, error) {
	a.ConnectCancel()
	cfg, err := req.config()
	if err != nil {
		return AuthView{}, err
	}
	v, err := a.open()
	if err != nil {
		return AuthView{}, err
	}
	if cfg.Provider == remote.ProviderFolder {
		if overlap(v.Dir(), cfg.Path) {
			return AuthView{}, errOverlap
		}
		for _, l := range links {
			if o, ok := v.Remotes()[l.id]; ok && clash(o, cfg) {
				return AuthView{}, errors.New("这个目录已经用于" + l.name + "，请选择另一个")
			}
		}
		if err := os.MkdirAll(cfg.Path, 0o755); err != nil {
			return AuthView{}, err
		}
	}
	auth, err := remote.StartAuth(a.ctx, cfg)
	if err != nil {
		return AuthView{}, err
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.mu.Lock()
	a.pending = &pendingConnect{cfg: cfg, auth: auth, ctx: ctx, cancel: cancel}
	a.mu.Unlock()
	if auth == nil {
		return AuthView{}, nil
	}
	return AuthView{true, auth.UserCode, auth.VerifyURL}, nil
}

func (a *App) ConnectCancel() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending != nil {
		a.pending.cancel()
		a.pending = nil
	}
}

// ConnectFinish 等待授权完成，确认能访问云盘后保存连接并开始同步。
func (a *App) ConnectFinish() error {
	a.mu.Lock()
	p, v := a.pending, a.vault
	a.mu.Unlock()
	if p == nil || v == nil {
		return errors.New("请重新发起连接")
	}
	if p.auth != nil {
		tok, err := p.auth.Wait(p.ctx)
		if err != nil {
			return err
		}
		p.cfg.Token, p.auth = tok, nil
	}
	r, err := remote.Open(p.cfg, func(t remote.Token) { p.cfg.Token = t })
	if err != nil {
		return err
	}
	if _, err := r.List(p.ctx, ""); err != nil {
		return err
	}
	a.stopSync()
	if err := v.SetRemote(p.cfg.ID(), &p.cfg); err != nil {
		return err
	}
	a.mu.Lock()
	a.pending = nil
	a.mu.Unlock()
	a.SyncNow()
	return nil
}

// Disconnect 断开一个云盘，其他云盘继续同步。
func (a *App) Disconnect(id string) error {
	a.stopSync()
	a.syncMu.Lock()
	delete(a.syncErrs, id)
	var left []string
	for _, l := range links {
		if e := a.syncErrs[l.id]; e != "" {
			left = append(left, l.name+"："+e)
		}
	}
	a.syncStatus.Error, a.syncStatus.Hold = strings.Join(left, "\n"), ""
	st := a.syncStatus
	a.syncMu.Unlock()
	if err := a.with(func(v *vault.Vault) error { return v.SetRemote(id, nil) }); err != nil {
		return err
	}
	runtime.EventsEmit(a.ctx, "sync", st)
	return nil
}

// GetRemotes 返回已连接的云盘。
func (a *App) GetRemotes() ([]RemoteView, error) {
	out := []RemoteView{}
	v, err := a.open()
	if err != nil {
		return out, err
	}
	all := v.Remotes()
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	for _, l := range links {
		c, ok := all[l.id]
		if !ok {
			continue
		}
		view := RemoteView{ID: l.id, Provider: c.Provider, Client: c.Client, Path: c.Path, Error: a.syncErrs[l.id]}
		if at := v.Link(l.id).LastSync; !at.IsZero() {
			view.LastSync = at.Format(time.RFC3339)
		}
		out = append(out, view)
	}
	return out, nil
}

func (a *App) status() SyncStatus {
	a.syncMu.Lock()
	defer a.syncMu.Unlock()
	return a.syncStatus
}

func (a *App) GetSyncStatus() SyncStatus { return a.status() }

// stopSync 取消正在进行的同步并等它完全退出，避免旧同步把进度写回到新的连接上。
func (a *App) stopSync() {
	a.syncMu.Lock()
	cancel, done := a.syncCancel, a.syncDone
	a.syncMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// SyncNow 在后台与所有云盘同步一次；已在同步时忽略。进度通过 "sync" 事件通知。
func (a *App) SyncNow() { a.startSync("") }

// startSync 依次与每个云盘同步。acceptDelete 是用户已确认其中大量删除的云盘。
func (a *App) startSync(acceptDelete string) {
	v, err := a.open()
	if err != nil {
		return
	}
	all := v.Remotes()
	if len(all) == 0 {
		return
	}
	before := v.Version()
	a.syncMu.Lock()
	if a.syncStatus.Running || a.restoring {
		a.syncMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(a.ctx)
	finished := make(chan struct{})
	a.syncCancel, a.syncDone = cancel, finished
	a.syncStatus = SyncStatus{Running: true, At: time.Now()}
	a.syncMu.Unlock()
	runtime.EventsEmit(a.ctx, "sync", a.status())

	go func() {
		defer close(finished)
		defer cancel()
		done, errs := syncAll(ctx, v, all, acceptDelete)
		a.syncMu.Lock()
		a.syncStatus, a.syncErrs = done, errs
		a.syncMu.Unlock()
		if v.Version() != before {
			runtime.EventsEmit(a.ctx, "changed")
		}
		runtime.EventsEmit(a.ctx, "sync", done)
	}()
}

// syncAll 让本地和所有云盘变成一样。从后面的云盘取回了改动时，前面的再同步一次。
func syncAll(ctx context.Context, v *vault.Vault, all map[string]remote.Config, acceptDelete string) (SyncStatus, map[string]string) {
	var out SyncStatus
	errs := map[string]string{}
	todo := map[string]bool{}
	for id := range all {
		todo[id] = true
	}
	for range 3 { // 正常情况下第二轮只剩上传；别处一直在改时留给下一次
		again := map[string]bool{}
		for i, l := range links {
			if !todo[l.id] || ctx.Err() != nil {
				continue
			}
			res, err := syncOne(ctx, v, l.id, all[l.id], l.id == acceptDelete)
			out.Result.Pulled += res.Pulled
			out.Result.Pushed += res.Pushed
			out.Result.Conflicts += res.Conflicts
			delete(errs, l.id)
			switch {
			case err == nil, errors.Is(err, context.Canceled):
			case errors.Is(err, syncer.ErrLocalGone):
				out.Hold, out.Error = "local", err.Error()
				return out.finish(), errs
			default:
				errs[l.id] = err.Error()
				if errors.Is(err, syncer.ErrCloudGone) && out.Hold == "" {
					out.Hold = l.id
				}
			}
			if res.Pulled+res.Conflicts > 0 {
				for _, o := range links[:i] {
					if _, ok := all[o.id]; ok && errs[o.id] == "" {
						again[o.id] = true
					}
				}
			}
		}
		if todo = again; len(todo) == 0 {
			break
		}
	}
	var lines []string
	for _, l := range links {
		if e := errs[l.id]; e != "" {
			lines = append(lines, l.name+"："+e)
		}
	}
	out.Error = strings.Join(lines, "\n")
	return out.finish(), errs
}

func (s SyncStatus) finish() SyncStatus {
	s.At = time.Now()
	s.Time = s.At.Format(time.RFC3339)
	return s
}

func syncOne(ctx context.Context, v *vault.Vault, id string, cfg remote.Config, acceptDelete bool) (syncer.Result, error) {
	r, err := remote.Open(cfg, func(t remote.Token) { v.UpdateToken(id, t) })
	if err != nil {
		return syncer.Result{}, err
	}
	return syncer.Run(ctx, v, r, syncer.Options{Link: id, Workers: 4, AcceptDelete: acceptDelete})
}

// autoSync 按设置的间隔同步。间隔从上次同步算起，重新打开应用不会马上把改动传上去。
func (a *App) autoSync(v *vault.Vault) {
	all := v.Remotes()
	st := a.status()
	if len(all) == 0 || st.Running {
		return
	}
	every := time.Duration(v.Settings().SyncMinutes) * time.Minute
	for id := range all {
		last := v.Link(id).LastSync
		first := last.IsZero() && st.At.IsZero() // 刚自动连上的云盘先同步一次
		if first || every > 0 && time.Since(last) > every && time.Since(st.At) > every {
			a.SyncNow()
			return
		}
	}
}

// ---- 从云盘恢复 ----

// RestorePreview 列出本机与一个云盘不一致的文件，并暂停同步，直到 RestoreApply 或 RestoreCancel。
func (a *App) RestorePreview(id string) ([]syncer.Diff, error) {
	a.syncMu.Lock()
	a.restoring = true
	running, done := a.syncStatus.Running, a.syncDone
	a.syncMu.Unlock()
	if running {
		<-done
	}
	var out []syncer.Diff
	err := a.withRemote(id, func(v *vault.Vault, r remote.Remote) (err error) {
		out, err = syncer.Compare(a.ctx, v, r, syncer.Options{Link: id})
		return err
	})
	return out, err
}

func (a *App) RestoreCancel() {
	a.syncMu.Lock()
	a.restoring = false
	a.syncMu.Unlock()
}

// RestoreApply 把选中的文件恢复成云盘里的版本，返回恢复了几个。
func (a *App) RestoreApply(id string, paths []string) (int, error) {
	defer a.RestoreCancel()
	n := 0
	err := a.withRemote(id, func(v *vault.Vault, r remote.Remote) (err error) {
		n, err = syncer.Restore(a.ctx, v, r, syncer.Options{Link: id}, paths)
		return err
	})
	runtime.EventsEmit(a.ctx, "changed")
	return n, err
}

func (a *App) withRemote(id string, f func(*vault.Vault, remote.Remote) error) error {
	v, err := a.open()
	if err != nil {
		return err
	}
	cfg, ok := v.Remotes()[id]
	if !ok {
		return errors.New("这个云盘还没有连接")
	}
	r, err := remote.Open(cfg, func(t remote.Token) { v.UpdateToken(id, t) })
	if err != nil {
		return err
	}
	return f(v, r)
}
