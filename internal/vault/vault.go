// Package vault 管理本地笔记仓库。
//
// 仓库是一个普通文件夹，与 Obsidian 兼容：笔记是 .md 文件，文件夹就是真实目录，附件保持原格式。
// 应用自己的索引、历史和同步状态放在仓库外的 data 目录，不会在仓库里留下私有文件。
//
// 文件本身是唯一的事实来源。Scan 发现其他程序的修改并记入索引。
package vault

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"ylnotebook/internal/fsutil"
	"ylnotebook/internal/note"
	"ylnotebook/internal/remote"
	"ylnotebook/internal/secret"
)

const (
	trashDays    = 30
	historyEvery = 10 * time.Minute
	historyKeep  = 50
	MaxFile      = 50 << 20
	maxText      = 5 << 20
	maxFiles     = 50000
)

var (
	ErrNoNote  = errors.New("笔记不存在")
	ErrNoDir   = errors.New("笔记文件夹不存在或无法访问")
	ErrChanged = errors.New("文件刚被修改")
	validID    = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

type Settings struct {
	SyncMinutes int `json:"sync_minutes"` // 0 表示只手动同步
}

// Base 是上次同步结束时一个文件的样子，用来判断之后是哪一边改过。
type Base struct {
	Path string `json:"path"` // 云端路径
	Hash string `json:"hash"` // 内容的 SHA-256
	Rev  string `json:"rev"`  // 云端版本
}

// Link 是与一个云盘的同步进度。
type Link struct {
	Synced   map[string]Base `json:"synced"` // Key(路径) -> 上次同步的样子
	LastSync time.Time       `json:"last_sync"`
}

// State 是本机状态，不上传。
type State struct {
	Links    map[string]*Link `json:"links"` // 云盘 -> 进度
	Settings Settings         `json:"settings"`
	Off      map[string]bool  `json:"off,omitempty"` // 用户主动断开的云盘，不再自动连接

	Greeted bool `json:"greeted,omitempty"` // 已处理过欢迎文档

	// 旧版本只能连接一个云盘，读取后转为 Links
	OldSynced   map[string]Base `json:"synced,omitempty"`
	OldLastSync *time.Time      `json:"last_sync,omitempty"`
}

// record 是一个文件的索引，加上它在磁盘上最后一次已知的样子。
type record struct {
	Note    *note.Note `json:"note"`
	Disk    string     `json:"disk"`    // 实际相对路径；回收站里的文件在 .trash 下
	Present bool       `json:"present"` // 只有在应用外删除的附件才会是 false
	Hash    string     `json:"hash"`    // 磁盘内容的 SHA-256
	Size    int64      `json:"size"`
	ModTime int64      `json:"mtime"`
}

type Vault struct {
	mu          sync.Mutex
	dir         string // 仓库
	data        string // 应用数据
	recs        map[string]*record
	state       State
	remotes     map[string]*remote.Config // 云盘 -> 连接，可以同时有多个
	version     int                       // 笔记每次变化都会增加
	warnings    map[string]string         // 路径 -> 问题
	linkWarning string
	gone        map[string]time.Time
	held        []string // 疑似误删、等用户确认的文件
	accept      bool
	lastSnap    map[string]time.Time
	dirs        []string // 仓库里的全部文件夹，包括空的

	now   func() time.Time
	grace time.Duration // 文件消失多久才当作删除，避开“先删后写”的保存方式
}

// Open 打开仓库文件夹；文件夹必须已存在。
func Open(dir, data string) (*Vault, error) {
	if err := CheckDir(dir); err != nil {
		return nil, err
	}
	v := &Vault{
		dir: filepath.Clean(dir), data: data, recs: map[string]*record{}, remotes: map[string]*remote.Config{}, warnings: map[string]string{},
		gone: map[string]time.Time{}, lastSnap: map[string]time.Time{}, now: time.Now,
	}
	if err := v.loadState(); err != nil {
		return nil, err
	}
	if err := v.loadRecords(); err != nil {
		return nil, err
	}
	if err := v.loadRemotes(); err != nil {
		return nil, err
	}
	if _, err := v.Scan(); err != nil {
		return nil, err
	}
	v.grace = 1500 * time.Millisecond
	v.mu.Lock()
	defer v.mu.Unlock()
	return v, v.purgeExpired()
}

func (v *Vault) Dir() string { return v.dir }

func (v *Vault) abs(rel string) string { return filepath.Join(v.dir, filepath.FromSlash(rel)) }

func readJSON(path string, out any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func writeJSON(path string, in any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(path, b)
}

func (v *Vault) loadState() error {
	err := readJSON(filepath.Join(v.data, "state.json"), &v.state)
	if err == nil && (v.state.Links != nil || v.state.OldSynced != nil) {
		return nil
	}
	// 首次使用，或状态文件损坏：下次同步时重新逐个比对内容。
	v.state = State{Links: map[string]*Link{}, Settings: Settings{SyncMinutes: 10}}
	return v.saveState()
}

func (v *Vault) saveState() error { return writeJSON(filepath.Join(v.data, "state.json"), v.state) }

func (v *Vault) recordPath(id string) string { return filepath.Join(v.data, "index", id+".json") }

func (v *Vault) loadRecords() error {
	files, err := os.ReadDir(filepath.Join(v.data, "index"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, f := range files {
		id, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || !validID.MatchString(id) {
			continue
		}
		var r record
		// 索引损坏不影响笔记：文件还在，扫描时会重新登记。
		if readJSON(v.recordPath(id), &r) == nil && r.Note != nil && r.Note.ID == id {
			v.recs[id] = &r
		}
	}
	return v.dropDuplicates()
}

// dropDuplicates 处理两份索引指向同一个文件的情况（两套应用数据被系统叠在一起时会出现）。
// 只有一个文件，就只留一份索引，不能当成重名去改文件名。多余的索引删掉，文件和历史都不动。
func (v *Vault) dropDuplicates() error {
	groups := map[string][]*record{}
	for _, r := range v.recs {
		if r.Present {
			groups[r.Disk] = append(groups[r.Disk], r)
		}
	}
	for disk, g := range groups {
		if len(g) < 2 {
			continue
		}
		hash := ""
		if b, err := os.ReadFile(v.abs(disk)); err == nil {
			hash = note.Sum(b)
		}
		rank := func(r *record) int { // 与文件内容一致的优先，其次是有历史版本的
			n := 0
			if r.Hash == hash {
				n = 2
			}
			if s, _ := v.historyStamps(r.Note.ID); len(s) > 0 {
				n++
			}
			return n
		}
		slices.SortFunc(g, func(a, b *record) int {
			return cmp.Or(rank(b)-rank(a), b.Note.Rev-a.Note.Rev, cmp.Compare(a.Note.ID, b.Note.ID))
		})
		for _, r := range g[1:] {
			delete(v.recs, r.Note.ID)
			if err := os.Remove(v.recordPath(r.Note.ID)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

func (v *Vault) save(r *record) error {
	v.recs[r.Note.ID] = r
	v.version++
	return writeJSON(v.recordPath(r.Note.ID), r)
}

// ---- 云端连接 ----

func (v *Vault) remotePath() string { return filepath.Join(v.data, "cloud.bin") }

func (v *Vault) loadRemotes() error {
	b, err := secret.Load(v.remotePath())
	var saved struct {
		Links         map[string]*remote.Config `json:"links"`
		remote.Config                           // 旧版本直接保存唯一的连接
	}
	if err == nil {
		err = json.Unmarshal(b, &saved)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		v.linkWarning = "保存的云盘授权无法读取，请重新连接云盘"
	} else if err == nil {
		for id, c := range saved.Links {
			if c != nil {
				v.remotes[id] = c
			}
		}
		if saved.Links == nil && saved.Provider != "" {
			c := saved.Config
			v.remotes[c.ID()] = &c
			if err := v.saveRemotes(); err != nil {
				return err
			}
		}
	}
	if v.state.Links != nil {
		return nil
	}
	v.state.Links = map[string]*Link{}
	for id := range v.remotes { // 旧版本最多一个
		l := &Link{Synced: v.state.OldSynced}
		if v.state.OldLastSync != nil {
			l.LastSync = *v.state.OldLastSync
		}
		v.state.Links[id] = l
	}
	v.state.OldSynced, v.state.OldLastSync = nil, nil
	return v.saveState()
}

func (v *Vault) saveRemotes() error {
	if len(v.remotes) == 0 {
		if err := os.Remove(v.remotePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, err := json.Marshal(map[string]any{"links": v.remotes})
	if err != nil {
		return err
	}
	return secret.Save(v.remotePath(), b)
}

// Remotes 返回全部云盘连接的副本。
func (v *Vault) Remotes() map[string]remote.Config {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := map[string]remote.Config{}
	for id, c := range v.remotes {
		out[id] = *c
	}
	return out
}

// SetRemote 建立、更换或断开（c 为 nil）与一个云盘的连接，不影响其他云盘。
// 换到另一个位置时忘掉同步进度，下次重新比对。
func (v *Vault) SetRemote(id string, c *remote.Config) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.linkWarning = ""
	if o := v.remotes[id]; o == nil || c == nil || o.Provider != c.Provider || o.Path != c.Path || o.ClientID != c.ClientID {
		delete(v.state.Links, id)
		if err := v.saveState(); err != nil {
			return err
		}
	}
	if off := c == nil; off != v.state.Off[id] {
		if v.state.Off == nil {
			v.state.Off = map[string]bool{}
		}
		v.state.Off[id] = off
		if err := v.saveState(); err != nil {
			return err
		}
	}
	if c == nil {
		delete(v.remotes, id)
	} else {
		v.remotes[id] = c
	}
	return v.saveRemotes()
}

// SetClient 补记旧连接由哪个网盘客户端上传，保留同步进度。
func (v *Vault) SetClient(id, client string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	c := v.remotes[id]
	if c == nil || v.remotes[client] != nil {
		return nil
	}
	n := *c
	n.Client = client
	// 先存进度：中途退出时最多重新比对一次，不会丢文件
	if l := v.state.Links[id]; l != nil {
		v.state.Links[client] = l
	}
	delete(v.state.Links, id)
	if err := v.saveState(); err != nil {
		return err
	}
	delete(v.remotes, id)
	v.remotes[client] = &n
	return v.saveRemotes()
}

func (v *Vault) UpdateToken(id string, t remote.Token) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.remotes[id] == nil {
		return nil
	}
	v.remotes[id].Token = t
	return v.saveRemotes()
}

// TurnedOff 表示用户主动断开过这个云盘。
func (v *Vault) TurnedOff(id string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state.Off[id]
}

// Link 返回与一个云盘的同步进度快照。
func (v *Vault) Link(id string) Link {
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.state.Links[id]
	if l == nil {
		return Link{Synced: map[string]Base{}}
	}
	return Link{maps.Clone(l.Synced), l.LastSync}
}

func (v *Vault) UpdateLink(id string, f func(*Link)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.state.Links[id]
	if l == nil {
		l = &Link{}
		v.state.Links[id] = l
	}
	if l.Synced == nil {
		l.Synced = map[string]Base{}
	}
	f(l)
	return v.saveState()
}

func (v *Vault) Settings() Settings {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.state.Settings
}

func (v *Vault) SetSettings(s Settings) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.state.Settings = s
	return v.saveState()
}

// Version 在笔记有任何变化后都会不同，用来判断是否需要同步。
func (v *Vault) Version() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.version
}

// Problems 返回当前无法处理的文件及原因。
func (v *Vault) Problems() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := []string{}
	for p, w := range v.warnings {
		out = append(out, fmt.Sprintf("%s：%s", p, w))
	}
	slices.Sort(out)
	if v.linkWarning != "" {
		out = append(out, v.linkWarning)
	}
	return out
}

// DataKey 返回某个仓库在应用数据目录里的文件夹名。
func DataKey(dir string) string {
	dir = filepath.Clean(dir)
	if runtime.GOOS == "windows" {
		dir = strings.ToLower(dir)
	}
	return note.Sum([]byte(dir))[:16]
}
