package vault

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"ylnotebook/internal/note"
)

func itoa(i int) string { return strconv.Itoa(i) }

// Edit 是界面提交的可编辑字段。
type Edit struct {
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	Notebook string   `json:"notebook"` // 文件夹，可以有多级
	Tags     []string `json:"tags"`
	Pinned   bool     `json:"pinned"`
}

const untitled = "未命名"

func (v *Vault) get(id string) (*record, error) {
	if r := v.recs[id]; r != nil {
		return r, nil
	}
	return nil, ErrNoNote
}

func (v *Vault) isNote(id string) (*record, error) {
	r, err := v.get(id)
	if err == nil && r.Note.Blob != "" {
		return nil, ErrNoNote
	}
	return r, err
}

// All 返回全部笔记的副本，以及回收站里的附件。
func (v *Vault) All() []*note.Note {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := []*note.Note{}
	for _, r := range v.recs {
		if r.Note.Blob == "" || r.Note.Trashed {
			out = append(out, r.Note.Clone())
		}
	}
	slices.SortFunc(out, func(a, b *note.Note) int {
		return cmp.Or(b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.ID, b.ID))
	})
	return out
}

func (v *Vault) Get(id string) (*note.Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.get(id)
	if err != nil {
		return nil, err
	}
	return r.Note.Clone(), nil
}

// Disk 返回文件的绝对路径。
func (v *Vault) Disk(id string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.get(id)
	if err != nil {
		return "", err
	}
	if !r.Present {
		return "", errors.New("文件已不在这台电脑上")
	}
	return v.abs(r.Disk), nil
}

// freePath 返回没有被占用的路径，重名时加序号。
func (v *Vault) freePath(p, self string) string {
	used := map[string]bool{}
	for id, r := range v.recs {
		if id != self && !r.Note.Trashed {
			used[Key(r.Note.Path)] = true
		}
	}
	for i := 1; ; i++ {
		c := p
		if i > 1 {
			c = note.Suffix(p, " "+itoa(i))
		}
		if used[Key(c)] {
			continue
		}
		if _, err := os.Lstat(v.abs(c)); err == nil {
			if o := v.owner(c); o == nil || o.Note.ID != self {
				continue
			}
		}
		return c
	}
}

func notePath(folder, title string) string {
	name := SafeName(title, untitled) + ".md"
	if strings.Trim(folder, "/ ") == "" {
		return name
	}
	return safePath(folder) + "/" + name
}

func (v *Vault) New(e Edit) (*note.Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.create(e)
}

func (v *Vault) create(e Edit) (*note.Note, error) { return v.createWith("", e) }

func (v *Vault) createWith(front string, e Edit) (*note.Note, error) {
	now := v.now().UTC()
	n := &note.Note{
		ID: note.NewID(), Path: v.freePath(notePath(e.Notebook, e.Title), ""), CreatedAt: now, UpdatedAt: now,
		Text: note.WriteMeta(front, note.Meta{Tags: e.Tags, Pinned: e.Pinned}) + e.Body,
	}
	n.Size = int64(len(n.Text))
	return n.Clone(), v.store(n, n.Path, []byte(n.Text))
}

func lf(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

// Save 保存编辑。rev 是编辑器打开笔记时的版本；如果期间文件被同步或其他程序改过，
// 对方的内容会另存为冲突副本，此时返回 conflict=true。
func (v *Vault) Save(id string, rev int, e Edit) (saved *note.Note, conflict bool, err error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.prepare(id); err != nil {
		return nil, false, err
	}
	r, err := v.isNote(id)
	if err != nil {
		return nil, false, err
	}
	cur := r.Note
	revive := cur.Trashed && rev != cur.Rev // 编辑期间被别处删除：保留编辑
	if cur.Trashed && !revive {
		return nil, false, errors.New("这篇笔记在回收站里，请先恢复")
	}
	front, body := note.Split(cur.Text)
	newBody := e.Body
	if lf(body) == lf(newBody) {
		newBody = body // 只有换行符差异，保持原样
	} else if strings.Contains(body, "\r\n") {
		newBody = strings.ReplaceAll(lf(newBody), "\n", "\r\n")
	}
	n := cur.Clone()
	n.Text = note.WriteMeta(front, note.Meta{Tags: e.Tags, Pinned: e.Pinned}) + newBody
	if e.Title != cur.Title() || strings.Trim(e.Notebook, "/ ") != cur.Folder() {
		if p := notePath(e.Notebook, e.Title); p != cur.Path {
			n.Path = v.freePath(p, id)
		}
	}
	if revive {
		n.Trashed = false
		n.Path = v.freePath(n.Path, id)
	}
	if n.Text == cur.Text && n.Path == cur.Path && !revive {
		return cur.Clone(), false, nil
	}
	conflict = !revive && rev != cur.Rev && lf(body) != lf(newBody)
	if conflict {
		if _, err := v.keepCopy(cur, []byte(cur.Text)); err != nil {
			return nil, false, err
		}
	}
	if n.Text != cur.Text {
		if err := v.snapshot(cur, conflict); err != nil {
			return nil, false, err
		}
	}
	var links []linkEdit
	if n.Path != cur.Path {
		links = v.planLinks(map[string]string{id: n.Path})
	}
	if saved, err = v.commit(r, v.touch(n)); err != nil {
		return nil, false, err
	}
	for _, l := range links {
		if err := v.applyLink(l); err != nil {
			return nil, false, err
		}
	}
	return saved, conflict, nil
}

// keepCopy 把一份会被覆盖的内容另存为冲突副本，返回它的路径。
func (v *Vault) keepCopy(n *note.Note, data []byte) (string, error) {
	hash := note.Sum(data)
	p := note.ConflictPath(n.Path, hash)
	if b, err := os.ReadFile(v.abs(p)); err == nil && note.Sum(b) == hash {
		return p, nil
	}
	p = v.freePath(p, "")
	now := v.now().UTC()
	c := &note.Note{ID: note.NewID(), Path: p, CreatedAt: n.CreatedAt, UpdatedAt: now}
	setContent(c, p, data)
	return p, v.store(c, p, data)
}

func (v *Vault) mutate(id string, f func(*note.Note)) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.change(id, f)
}

func (v *Vault) change(id string, f func(*note.Note)) error {
	if err := v.prepare(id); err != nil {
		return err
	}
	r, err := v.get(id)
	if err != nil {
		return err
	}
	n := r.Note.Clone()
	f(n)
	_, err = v.commit(r, v.touch(n))
	return err
}

func (v *Vault) Trash(id string) error {
	return v.mutate(id, func(n *note.Note) { n.Trashed = true })
}

func (v *Vault) Restore(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.prepare(id); err != nil {
		return err
	}
	r, err := v.get(id)
	if err != nil {
		return err
	}
	if !r.Present {
		return errors.New("这个附件是在应用外删除的，请到系统回收站或云盘回收站里找回")
	}
	return v.change(id, func(n *note.Note) {
		n.Trashed = false
		n.Path = v.freePath(n.Path, n.ID)
	})
}

// Purge 彻底删除回收站里的一个文件。
func (v *Vault) Purge(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.get(id)
	if err != nil {
		return err
	}
	if !r.Note.Trashed {
		return errors.New("请先把笔记移到回收站")
	}
	return v.purge(r)
}

func (v *Vault) EmptyTrash() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.purgeWhere(func(*note.Note) bool { return true })
}

func (v *Vault) purgeExpired() error {
	cutoff := v.now().AddDate(0, 0, -trashDays)
	return v.purgeWhere(func(n *note.Note) bool { return n.UpdatedAt.Before(cutoff) })
}

func (v *Vault) purgeWhere(want func(*note.Note) bool) error {
	var problems error
	for _, r := range v.recs {
		if r.Note.Trashed && want(r.Note) {
			problems = errors.Join(problems, v.purge(r)) // 一个删不掉不影响其余的
		}
	}
	return problems
}

func (v *Vault) purge(r *record) error {
	if r.Present {
		if err := os.Remove(v.abs(r.Disk)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return v.forget(r.Note.ID)
}

// Search 返回同时包含所有关键词的笔记 ID，标题命中的排在前面。
func (v *Vault) Search(query string) []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	terms := strings.Fields(strings.ToLower(query))
	type hit struct {
		n     *note.Note
		score int
	}
	var hits []hit
next:
	for _, r := range v.recs {
		n := r.Note
		if n.Blob != "" {
			continue
		}
		title, path, text := strings.ToLower(n.Title()), strings.ToLower(n.Path), strings.ToLower(n.Text)
		score := 0
		for _, t := range terms {
			switch {
			case strings.Contains(title, t):
				score += 3
			case strings.Contains(path, t):
				score += 2
			case strings.Contains(text, t):
				score++
			default:
				continue next
			}
		}
		hits = append(hits, hit{n, score})
	}
	slices.SortFunc(hits, func(a, b hit) int {
		return cmp.Or(b.score-a.score, b.n.UpdatedAt.Compare(a.n.UpdatedAt), cmp.Compare(a.n.ID, b.n.ID))
	})
	ids := []string{}
	for _, h := range hits {
		ids = append(ids, h.n.ID)
	}
	return ids
}

// ---- 历史版本（只存本机） ----

func (v *Vault) historyDir(id string) string { return filepath.Join(v.data, "history", id) }

func (v *Vault) historyFile(id string, ms int64) string {
	return filepath.Join(v.historyDir(id), fmt.Sprintf("%d.json", ms))
}

func (v *Vault) historyStamps(id string) ([]int64, error) {
	files, err := os.ReadDir(v.historyDir(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []int64
	for _, f := range files {
		if s, ok := strings.CutSuffix(f.Name(), ".json"); ok {
			if ms, err := strconv.ParseInt(s, 10, 64); err == nil {
				out = append(out, ms)
			}
		}
	}
	slices.Sort(out)
	return out, err
}

// snapshot 保存被覆盖的旧版本。自动保存很频繁，所以默认每 10 分钟最多留一份。
func (v *Vault) snapshot(old *note.Note, force bool) error {
	if old.Text == "" {
		return nil
	}
	stamps, err := v.historyStamps(old.ID)
	if err != nil {
		return err
	}
	last := v.lastSnap[old.ID]
	if last.IsZero() && len(stamps) > 0 {
		last = time.UnixMilli(stamps[len(stamps)-1])
	}
	now := v.now()
	if !force && now.Sub(last) < historyEvery {
		return nil
	}
	ms := now.UnixMilli()
	for slices.Contains(stamps, ms) {
		ms++
	}
	if err := writeJSON(v.historyFile(old.ID, ms), old); err != nil {
		return err
	}
	v.lastSnap[old.ID] = now
	for i := 0; i < len(stamps)+1-historyKeep; i++ {
		os.Remove(v.historyFile(old.ID, stamps[i]))
	}
	return nil
}

type Revision struct {
	Stamp int64
	Note  *note.Note
}

// History 返回历史版本，新的在前。
func (v *Vault) History(id string) ([]Revision, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := v.isNote(id); err != nil {
		return nil, err
	}
	stamps, err := v.historyStamps(id)
	if err != nil {
		return nil, err
	}
	out := []Revision{}
	for _, ms := range slices.Backward(stamps) {
		var n note.Note
		if readJSON(v.historyFile(id, ms), &n) == nil {
			out = append(out, Revision{ms, &n})
		}
	}
	return out, nil
}

// Revert 把内容恢复到某个历史版本；文件名不变，当前内容会先存入历史。
func (v *Vault) Revert(id string, stamp int64) (*note.Note, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.prepare(id); err != nil {
		return nil, err
	}
	r, err := v.isNote(id)
	if err != nil {
		return nil, err
	}
	var old note.Note
	if err := readJSON(v.historyFile(id, stamp), &old); err != nil {
		return nil, err
	}
	if err := v.snapshot(r.Note, true); err != nil {
		return nil, err
	}
	n := r.Note.Clone()
	n.Text = old.Text
	return v.commit(r, v.touch(n))
}

// ---- 附件 ----

// attachmentFolder 遵循 Obsidian 的“附件默认存放路径”设置，没有设置时用 attachments。
func (v *Vault) attachmentFolder(noteFolder string) string {
	return attachmentFolderIn(v.attachmentSetting(), noteFolder)
}

func (v *Vault) attachmentSetting() string {
	var cfg struct {
		Path *string `json:"attachmentFolderPath"`
	}
	readJSON(filepath.Join(v.dir, ".obsidian", "app.json"), &cfg)
	if cfg.Path == nil {
		return "attachments"
	}
	return *cfg.Path
}

func attachmentFolderIn(p, noteFolder string) string {
	if p == "." || strings.HasPrefix(p, "./") {
		return pathpkg.Join(noteFolder, p)
	}
	return strings.Trim(p, "/")
}

// Attach 保存附件，返回可以直接写进 [[ ]] 的文件名。
func (v *Vault) Attach(noteID, name string, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("附件是空的")
	}
	if len(data) > MaxFile {
		return "", fmt.Errorf("附件不能超过 %d MB", MaxFile>>20)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.isNote(noteID)
	if err != nil {
		return "", err
	}
	// [[ ]] 语法里有特殊含义的字符不能出现在附件名中
	name = SafeName(strings.NewReplacer("[", "(", "]", ")", "#", "_", "^", "_").Replace(name), "附件")
	folder := v.attachmentFolder(r.Note.Folder())
	hash := note.Sum(data)
	names := map[string]string{}
	for _, o := range v.recs {
		if !o.Note.Trashed {
			names[Key(pathpkg.Base(o.Note.Path))] = o.Note.Hash()
		}
	}
	final := name
	for i := 2; names[Key(final)] != ""; i++ {
		if names[Key(final)] == hash {
			return final, nil // 同名同内容，直接引用已有文件
		}
		final = note.Suffix(name, " "+itoa(i))
	}
	rel := final
	if folder != "" {
		rel = safePath(folder) + "/" + final
	}
	rel = v.freePath(rel, "")
	now := v.now().UTC()
	n := &note.Note{ID: note.NewID(), Path: rel, CreatedAt: now, UpdatedAt: now}
	setContent(n, rel, data)
	return pathpkg.Base(rel), v.store(n, rel, data)
}
