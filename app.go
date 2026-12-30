package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	pathpkg "path"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"ylnotebook/internal/fsutil"
	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/vault"
)

// App 是暴露给前端的接口层，只做参数转换和生命周期管理。
type App struct {
	ctx  context.Context
	home string // 应用数据目录：配置、索引、历史和云盘授权

	mu        sync.Mutex
	cfg       appConfig
	vault     *vault.Vault // nil 表示还没有选择或打不开笔记文件夹
	openError string
	loaded    chan struct{} // 启动时的笔记文件夹加载完成后关闭
	held      int
	pending   *pendingConnect
	quitting  bool
	quitTimer *time.Timer

	syncMu     sync.Mutex // 保证同一时刻只有一次同步
	syncCancel context.CancelFunc
	syncDone   chan struct{}
	syncStatus SyncStatus
	syncErrs   map[string]string // 云盘 -> 上次同步的错误
	restoring  bool              // 正在选择要恢复的文件：暂停同步，免得改动先传上去
}

type appConfig struct {
	VaultDir string            `json:"vault_dir"`
	Prefs    map[string]string `json:"prefs,omitempty"` // 界面设置：外观、侧栏、编辑方式等
}

type pendingConnect struct {
	cfg    remote.Config
	auth   *remote.Auth
	ctx    context.Context
	cancel context.CancelFunc
}

func NewApp() *App {
	home := os.Getenv("YLNOTEBOOK_HOME") // 便携模式和测试使用
	if home == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			base = "."
		}
		home = filepath.Join(base, "YLNotebook")
	}
	a := &App{home: home, loaded: make(chan struct{})}
	if b, err := os.ReadFile(a.configPath()); err == nil {
		json.Unmarshal(b, &a.cfg)
	}
	return a
}

func (a *App) configPath() string { return filepath.Join(a.home, "config.json") }

func (a *App) instanceTag() string {
	return regexp.MustCompile(`[^A-Za-z0-9]`).ReplaceAllString(a.home, "-")
}

func (a *App) saveConfig() error {
	b, err := json.MarshalIndent(a.cfg, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(a.configPath(), b)
}

// Prefs 返回记住的界面设置。存在配置文件里，不依赖 WebView 自己的存储：那份数据可能被它重建清空。
func (a *App) Prefs() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := map[string]string{}
	maps.Copy(out, a.cfg.Prefs)
	return out
}

// SetPrefs 合并保存界面设置。
func (a *App) SetPrefs(p map[string]string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.Prefs == nil {
		a.cfg.Prefs = map[string]string{}
	}
	maps.Copy(a.cfg.Prefs, p)
	return a.saveConfig()
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	go func() {
		if a.cfg.VaultDir != "" {
			v, err := a.load(a.cfg.VaultDir)
			a.mu.Lock()
			if a.vault = v; err != nil {
				a.openError = err.Error()
			}
			a.mu.Unlock()
		}
		close(a.loaded)
		a.background()
	}()
}

func (a *App) show() {
	if a.ctx != nil {
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowShow(a.ctx)
	}
}

// beforeClose 先让前端保存未落盘的编辑，再真正退出。
func (a *App) beforeClose(ctx context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.quitting || a.vault == nil {
		return false
	}
	a.quitting = true
	runtime.EventsEmit(ctx, "before-close")
	a.quitTimer = time.AfterFunc(3*time.Second, func() { runtime.Quit(ctx) }) // 前端无响应时兜底
	return true
}

// Quit 由前端在保存完成后调用。
func (a *App) Quit() { runtime.Quit(a.ctx) }

// CancelQuit 在退出前保存失败时调用，保留窗口，避免丢失编辑。
func (a *App) CancelQuit() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.quitTimer != nil {
		a.quitTimer.Stop()
	}
	a.quitting = false
}

func (a *App) shutdown(context.Context) { a.stopSync() }

func (a *App) background() {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
		}
		a.Rescan()
		v, err := a.open()
		if err != nil {
			continue
		}
		a.autoSync(v)
	}
}

// Rescan 收集 Obsidian 等其他程序的修改；定时执行，窗口获得焦点时也会由前端调用。
func (a *App) Rescan() {
	v, err := a.open()
	if err != nil {
		return
	}
	changed, err := v.Scan()
	if err == nil && changed {
		runtime.EventsEmit(a.ctx, "changed")
	}
	held := v.Held()
	a.mu.Lock()
	notify := held > 0 && a.held == 0
	a.held = held
	a.mu.Unlock()
	if notify {
		runtime.EventsEmit(a.ctx, "hold", "local")
	}
}

// ResolveHold 处理大量文件消失的情况：remove 为真表示确实要删除，否则恢复。
// where 是 local，或文件消失的那个云盘。
func (a *App) ResolveHold(where string, remove bool) error {
	v, err := a.open()
	if err != nil {
		return err
	}
	if where != "local" {
		if !remove {
			// 忘掉同步进度：本地文件会被当作新文件重新上传
			if err := v.UpdateLink(where, func(l *vault.Link) { l.Synced = map[string]vault.Base{} }); err != nil {
				return err
			}
		}
		accept := ""
		if remove {
			accept = where
		}
		a.startSync(accept)
		return nil
	}
	if err := v.ResolveHeld(remove); err != nil {
		return err
	}
	runtime.EventsEmit(a.ctx, "changed")
	a.SyncNow()
	return nil
}

func (a *App) open() (*vault.Vault, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.vault == nil {
		return nil, errors.New("还没有打开笔记文件夹")
	}
	return a.vault, nil
}

// ---- 笔记文件夹 ----

type Status struct {
	Ready    bool     `json:"ready"`
	Dir      string   `json:"dir"`
	Default  string   `json:"default"`
	Error    string   `json:"error"`
	Platform string   `json:"platform"`
	Problems []string `json:"problems"`
}

func defaultDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, cloudFolder)
}

// Status 会等启动时的加载完成，界面据此决定显示笔记还是欢迎页。
func (a *App) Status() Status {
	<-a.loaded
	a.mu.Lock()
	v := a.vault
	s := Status{Ready: v != nil, Dir: a.cfg.VaultDir, Default: defaultDir(), Error: a.openError, Platform: goruntime.GOOS, Problems: []string{}}
	a.mu.Unlock()
	if v != nil {
		s.Problems = v.Problems()
	}
	return s
}

func (a *App) load(dir string) (*vault.Vault, error) {
	v, err := vault.Open(dir, filepath.Join(a.home, "vaults", vault.DataKey(dir)))
	if err != nil {
		return nil, err
	}
	// 旧版本没有记录连接属于哪个网盘客户端，按位置识别
	if c, ok := v.Remotes()[remote.ProviderFolder]; ok && slices.ContainsFunc(a.OneDriveDirs(), func(d string) bool { return strings.EqualFold(filepath.Dir(c.Path), filepath.Clean(d)) }) {
		if err := v.SetClient(remote.ProviderFolder, remote.ProviderOneDrive); err != nil {
			return nil, err
		}
	}
	if err := a.useOneDrive(v); err != nil {
		return v, err
	}
	var clouds []string
	for _, c := range v.Remotes() {
		if c.Provider != remote.ProviderFolder {
			return v, nil // 直接连账号的云盘要联网才知道有没有笔记，不放欢迎文档
		}
		clouds = append(clouds, c.Path)
	}
	return v, v.Greet(clouds)
}

// OpenWelcome 返回欢迎文档的 ID，删掉了就重新放一篇。
func (a *App) OpenWelcome() (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	n, err := v.Welcome()
	if err != nil {
		return "", err
	}
	return n.ID, nil
}

// UseDefaultDir 新建并使用默认的笔记文件夹。
func (a *App) UseDefaultDir() error {
	if err := os.MkdirAll(defaultDir(), 0o755); err != nil {
		return err
	}
	return a.use(defaultDir())
}

// RetryDir 重新打开上次的文件夹，例如插回移动硬盘之后。
func (a *App) RetryDir() error {
	a.mu.Lock()
	dir := a.cfg.VaultDir
	a.mu.Unlock()
	return a.use(dir)
}

// ChooseDir 选择笔记文件夹，可以是已有的 Obsidian 仓库。返回是否已更换。
func (a *App) ChooseDir() (bool, error) {
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择笔记文件夹，或已有的 Obsidian 仓库"})
	if err != nil || dir == "" {
		return false, err
	}
	return true, a.use(dir)
}

func (a *App) use(dir string) error {
	a.stopSync()
	v, err := a.load(dir)
	if err != nil {
		return err
	}
	for _, c := range v.Remotes() {
		if c.Provider == remote.ProviderFolder && overlap(dir, c.Path) {
			return errOverlap
		}
	}
	a.mu.Lock()
	a.vault, a.cfg.VaultDir, a.openError, a.held = v, dir, "", 0
	err = a.saveConfig()
	a.mu.Unlock()
	a.syncMu.Lock()
	a.syncStatus, a.syncErrs, a.restoring = SyncStatus{}, nil, false
	a.syncMu.Unlock()
	return err
}

// OpenDir 在文件管理器中打开笔记文件夹。
func (a *App) OpenDir() error {
	return a.with(func(v *vault.Vault) error { return openFolder(v.Dir()) })
}

func (a *App) GetSettings() (vault.Settings, error) {
	v, err := a.open()
	if err != nil {
		return vault.Settings{}, err
	}
	return v.Settings(), nil
}

func (a *App) SaveSettings(s vault.Settings) error {
	v, err := a.open()
	if err != nil {
		return err
	}
	s.SyncMinutes = min(max(s.SyncMinutes, 0), 24*60)
	return v.SetSettings(s)
}

// ---- 笔记 ----

// Summary 是列表里的一行，不含正文。
type Summary struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Snippet   string   `json:"snippet"`
	Notebook  string   `json:"notebook"`
	Tags      []string `json:"tags"`
	Pinned    bool     `json:"pinned"`
	Trashed   bool     `json:"trashed"`
	Conflict  bool     `json:"conflict"`
	Template  bool     `json:"template"` // 在模板文件夹里
	File      bool     `json:"file"`     // 回收站里的附件
	CreatedAt string   `json:"createdAt"`
	UpdatedAt string   `json:"updatedAt"`
}

// Detail 是编辑器打开的笔记。Rev 在保存时原样传回，用来发现期间的其他修改。
type Detail struct {
	Summary
	Body string `json:"body"`
	Rev  int    `json:"rev"`
}

var (
	mdImage = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)|!\[\[[^\]]*\]\]`)
	mdWiki  = regexp.MustCompile(`\[\[(?:[^\]|]*\|)?([^\]]*)\]\]`)
	mdLink  = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	mdMarks = regexp.MustCompile("(?m)^\\s*(#{1,6}|>|[-*+]( \\[[ xX]\\])?|\\d+\\.)\\s+|[*`~|]+|:?-{3,}:?|==[🔴🟠🟡🟢🔵🟣]?|%%")
)

func summarize(n *note.Note) Summary {
	front, body := note.Split(n.Text)
	meta := note.ReadMeta(front)
	tags := append([]string{}, meta.Tags...)
	for _, t := range note.InlineTags(body) {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	title := n.Title()
	if n.Blob != "" {
		title = pathpkg.Base(n.Path)
		body = fmt.Sprintf("附件，%.1f KB", float64(n.Size)/1024)
	}
	text := []rune(body)
	if len(text) > 400 {
		text = text[:400]
	}
	s := mdMarks.ReplaceAllString(mdWiki.ReplaceAllString(mdLink.ReplaceAllString(mdImage.ReplaceAllString(string(text), "[图片]"), "$1"), "$1"), "")
	snippet := []rune(strings.Join(strings.Fields(s), " "))
	if len(snippet) > 90 {
		snippet = snippet[:90]
	}
	return Summary{
		ID: n.ID, Title: title, Snippet: string(snippet), Notebook: n.Folder(), Tags: tags,
		Pinned: meta.Pinned, Trashed: n.Trashed, Conflict: n.Conflict(), File: n.Blob != "", CreatedAt: n.CreatedAt.Format(time.RFC3339), UpdatedAt: n.UpdatedAt.Format(time.RFC3339),
	}
}

func detail(n *note.Note) *Detail {
	front, body := note.Split(n.Text)
	d := &Detail{Summary: summarize(n), Body: body, Rev: n.Rev}
	d.Tags = append([]string{}, note.ReadMeta(front).Tags...) // 编辑器里只列出属性中的标签，正文里的 #标签 就在正文里改
	return d
}

func (a *App) ListNotes() ([]Summary, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	templates := v.TemplateFolder()
	for _, n := range v.All() {
		s := summarize(n)
		s.Template = vault.InFolder(n.Folder(), templates)
		out = append(out, s)
	}
	return out, nil
}

func (a *App) Search(query string) ([]string, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	return v.Search(query), nil
}

func (a *App) GetNote(id string) (*Detail, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	n, err := v.Get(id)
	if err != nil {
		return nil, err
	}
	return detail(n), nil
}

func (a *App) CreateNote(e vault.Edit) (*Detail, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	n, err := v.New(e)
	if err != nil {
		return nil, err
	}
	return detail(n), nil
}

// ---- 模板 ----

func (a *App) ListTemplates() ([]vault.Template, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	return v.Templates(), nil
}

// OpenTemplates 在用户管理模板时调用，返回模板文件夹；第一次会把内置模板写成文件。
func (a *App) OpenTemplates() (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	return v.OpenTemplates()
}

func (a *App) CreateFromTemplate(id string, e vault.Edit) (*Detail, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	n, err := v.NewFromTemplate(id, e)
	if err != nil {
		return nil, err
	}
	return detail(n), nil
}

type SaveResult struct {
	Note     Detail `json:"note"`
	Conflict bool   `json:"conflict"`
}

func (a *App) SaveNote(id string, rev int, e vault.Edit) (*SaveResult, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	n, conflict, err := v.Save(id, rev, e)
	if err != nil {
		return nil, err
	}
	return &SaveResult{*detail(n), conflict}, nil
}

func (a *App) with(f func(*vault.Vault) error) error {
	v, err := a.open()
	if err != nil {
		return err
	}
	return f(v)
}

func (a *App) TrashNote(id string) error {
	return a.with(func(v *vault.Vault) error { return v.Trash(id) })
}
func (a *App) RestoreNote(id string) error {
	return a.with(func(v *vault.Vault) error { return v.Restore(id) })
}
func (a *App) PurgeNote(id string) error {
	return a.with(func(v *vault.Vault) error { return v.Purge(id) })
}

// ---- 文件夹 ----

func (a *App) ListFolders() ([]string, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	return v.Folders(), nil
}

func (a *App) CreateFolder(path string) (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	return v.CreateFolder(path)
}

// MoveFolder 改名或移动文件夹，to 是新的完整路径。
func (a *App) MoveFolder(from, to string) (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	return v.MoveFolder(from, to)
}

// DeleteFolder 把文件夹里的内容移到回收站，然后删除文件夹。
func (a *App) DeleteFolder(path string) error {
	return a.with(func(v *vault.Vault) error { return v.DeleteFolder(path) })
}

func (a *App) RevealFolder(path string) error {
	return a.with(func(v *vault.Vault) error {
		p, err := v.FolderPath(path)
		if err != nil {
			return err
		}
		return openFolder(p)
	})
}

// MoveNote 把笔记放进另一个文件夹，空表示最外层。
func (a *App) MoveNote(id, folder string) error {
	return a.with(func(v *vault.Vault) error { return v.MoveNote(id, folder) })
}

func (a *App) EmptyTrash() error { return a.with((*vault.Vault).EmptyTrash) }

type HistoryItem struct {
	Stamp int64  `json:"stamp"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

func (a *App) History(id string) ([]HistoryItem, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	revs, err := v.History(id)
	out := []HistoryItem{}
	for _, r := range revs {
		_, body := note.Split(r.Note.Text)
		out = append(out, HistoryItem{r.Stamp, r.Note.Title(), body})
	}
	return out, err
}

func (a *App) RevertNote(id string, stamp int64) (*Detail, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	n, err := v.Revert(id, stamp)
	if err != nil {
		return nil, err
	}
	return detail(n), nil
}

// ---- 附件和链接 ----

var inlineImages = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "image/bmp"}

// wikiEmbed 返回插入正文的双链写法，与 Obsidian 相同。
func wikiEmbed(name string, data []byte) string {
	if slices.Contains(inlineImages, http.DetectContentType(data)) {
		return "![[" + name + "]]"
	}
	return "[[" + name + "]]"
}

func attach(v *vault.Vault, noteID, name string, data []byte) (string, error) {
	name, err := v.Attach(noteID, name, data)
	if err != nil {
		return "", err
	}
	return wikiEmbed(name, data), nil
}

// AddAttachment 保存粘贴或拖入的文件，data 为 Base64；返回要插入正文的文字。
func (a *App) AddAttachment(noteID, name, data string) (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", errors.New("附件内容无效")
	}
	return attach(v, noteID, name, b)
}

// PickAttachments 打开文件选择框，把选中的文件复制进仓库。
func (a *App) PickAttachments(noteID string) ([]string, error) {
	v, err := a.open()
	if err != nil {
		return nil, err
	}
	paths, err := runtime.OpenMultipleFilesDialog(a.ctx, runtime.OpenDialogOptions{Title: "添加附件"})
	out := []string{}
	for _, p := range paths {
		if st, err := os.Stat(p); err != nil {
			return out, err
		} else if st.Size() > vault.MaxFile {
			return out, fmt.Errorf("%s 超过 %d MB", filepath.Base(p), vault.MaxFile>>20)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return out, err
		}
		text, err := attach(v, noteID, filepath.Base(p), b)
		if err != nil {
			return out, err
		}
		out = append(out, text)
	}
	return out, err
}

// LinkImage 读取正文引用的图片，返回 data URI；找不到或不是图片时为空。
func (a *App) LinkImage(noteID, link string) (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	n := v.Resolve(noteID, link)
	if n == nil || n.Blob == "" {
		return "", nil
	}
	b, err := v.ReadFile(n.ID)
	if err != nil {
		return "", err
	}
	mime := http.DetectContentType(b) // 以实际内容为准，不相信扩展名
	if !slices.Contains(inlineImages, mime) {
		return "", nil
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// FollowLink 处理点击仓库内的链接：笔记返回它的 ID，附件在文件管理器里显示。
func (a *App) FollowLink(noteID, link string) (string, error) {
	v, err := a.open()
	if err != nil {
		return "", err
	}
	n := v.Resolve(noteID, link)
	if n == nil {
		return "", errors.New("没有找到：" + link)
	}
	if n.Blob == "" {
		return n.ID, nil
	}
	return "", a.RevealNote(n.ID)
}

// RevealNote 在文件管理器中选中这个文件。只显示不打开，避免误运行附件里的程序。
func (a *App) RevealNote(id string) error {
	return a.with(func(v *vault.Vault) error {
		p, err := v.Disk(id)
		if err != nil {
			return err
		}
		return revealFile(p)
	})
}

// OpenLink 用系统浏览器打开链接，只允许安全的协议。
func (a *App) OpenLink(url string) {
	for _, p := range []string{"https://", "http://", "mailto:"} {
		if strings.HasPrefix(strings.ToLower(url), p) {
			runtime.BrowserOpenURL(a.ctx, url)
			return
		}
	}
}
