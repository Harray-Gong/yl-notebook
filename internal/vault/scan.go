package vault

import (
	"bytes"
	"cmp"
	"errors"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"ylnotebook/internal/note"
)

type diskFile struct {
	rel     string
	size    int64
	modTime int64
}

func (v *Vault) walk() (map[string]diskFile, []string, error) {
	if st, err := os.Stat(v.dir); err != nil || !st.IsDir() {
		return nil, nil, ErrNoDir // 移动硬盘未插入等情况，绝不能当作“全部删除”
	}
	files := map[string]diskFile{}
	var dirs []string
	err := filepath.WalkDir(v.dir, func(p string, d fs.DirEntry, err error) error {
		if p == v.dir {
			return err
		}
		if Ignored(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if err != nil {
			return err // 有目录读不了时放弃本次扫描，避免误判为删除
		}
		if d.IsDir() {
			rel, err := filepath.Rel(v.dir, p)
			dirs = append(dirs, filepath.ToSlash(rel))
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(v.dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		files[rel] = diskFile{rel, info.Size(), info.ModTime().UnixNano()}
		if len(files) > maxFiles {
			return errors.New("文件夹里的文件太多，请选择只存放笔记的文件夹")
		}
		return nil
	})
	return files, dirs, err
}

func (v *Vault) touch(n *note.Note) *note.Note {
	n.UpdatedAt = v.now().UTC()
	n.Rev++
	return n
}

func setContent(n *note.Note, rel string, data []byte) {
	n.Text, n.Blob, n.Size = "", "", int64(len(data))
	if strings.EqualFold(pathpkg.Ext(rel), ".md") && len(data) <= maxText && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		n.Text = string(data)
	} else {
		n.Blob = note.Sum(data) // 非 UTF-8 的 .md 也按附件处理，保证一个字节都不改
	}
}

// Scan 把其他程序（例如 Obsidian）对仓库的修改记入索引，返回是否有变化。
func (v *Vault) Scan() (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.scan()
}

func (v *Vault) scan() (bool, error) {
	files, dirs, err := v.walk()
	if err != nil {
		return false, err
	}
	clear(v.warnings)
	before := v.folders()
	v.dirs = dirs
	changed := !slices.Equal(before, v.folders())
	tracked := map[string]bool{}
	var missing []*record
	present := 0
	for _, r := range v.recs {
		if r.Note.Trashed {
			continue
		}
		present++
		f, ok := files[r.Disk]
		if !ok {
			missing = append(missing, r)
			continue
		}
		tracked[r.Disk] = true
		delete(v.gone, r.Note.ID)
		c, err := v.absorb(r, f)
		if err != nil {
			return changed, err
		}
		changed = changed || c
	}

	// 未登记的文件：可能是新文件，也可能是被改名或移动的旧文件
	type fresh struct {
		diskFile
		data []byte
		hash string
	}
	var added []*fresh
	for rel, f := range files {
		if tracked[rel] {
			continue
		}
		if f.size > MaxFile {
			v.warnings[rel] = "超过 50 MB，不会同步"
			continue
		}
		data, err := os.ReadFile(v.abs(rel))
		if err != nil {
			v.warnings[rel] = "无法读取"
			continue
		}
		added = append(added, &fresh{f, data, note.Sum(data)})
	}
	slices.SortFunc(added, func(a, b *fresh) int { return cmp.Compare(a.rel, b.rel) })
	slices.SortFunc(missing, func(a, b *record) int { return cmp.Compare(a.Disk, b.Disk) })
	missing = slices.DeleteFunc(missing, func(r *record) bool {
		best := -1
		for i, f := range added {
			if f.hash != r.Hash {
				continue
			}
			same := pathpkg.Base(f.rel) == pathpkg.Base(r.Disk)
			if same || (best < 0 && f.size > 0) {
				best = i
			}
			if same {
				break
			}
		}
		if best < 0 {
			return false
		}
		f := added[best]
		added = slices.Delete(added, best, best+1)
		delete(v.gone, r.Note.ID)
		n := r.Note.Clone()
		n.Path = f.rel
		err = errors.Join(err, v.save(&record{v.touch(n), f.rel, true, f.hash, f.size, f.modTime}))
		changed = true
		return true
	})
	if err != nil {
		return changed, err
	}

	for _, f := range added {
		at := time.Unix(0, f.modTime).UTC()
		n := &note.Note{ID: note.NewID(), Path: f.rel, CreatedAt: created(v.abs(f.rel), at), UpdatedAt: at}
		setContent(n, f.rel, f.data)
		if err := v.save(&record{n, f.rel, true, f.hash, f.size, f.modTime}); err != nil {
			return changed, err
		}
		changed = true
	}

	c, err := v.remove(missing, present)
	if err != nil {
		return changed, err
	}
	changed = c || changed
	c, err = v.resolveCollisions()
	return changed || c, err
}

// remove 处理从磁盘上消失的文件：移入回收站。
func (v *Vault) remove(missing []*record, present int) (bool, error) {
	now := v.now()
	var due []*record
	for _, r := range missing {
		first, ok := v.gone[r.Note.ID]
		if !ok {
			v.gone[r.Note.ID] = now
			first = now
		}
		if now.Sub(first) >= v.grace {
			due = append(due, r)
		}
	}
	v.held = nil
	if len(missing) > 10 && len(missing)*2 > present && !v.accept {
		// 大量文件同时消失多半是误操作或磁盘问题，等用户确认，否则会删除所有设备上的笔记。
		for _, r := range missing {
			v.held = append(v.held, r.Note.ID)
		}
		return false, nil
	}
	if len(due) == len(missing) {
		v.accept = false
	}
	for _, r := range due {
		delete(v.gone, r.Note.ID)
		if err := v.adoptDeleted(r); err != nil {
			return true, err
		}
	}
	return len(due) > 0, nil
}

// adoptDeleted 把已经从磁盘上消失的文件放进回收站。
func (v *Vault) adoptDeleted(r *record) error {
	n := r.Note.Clone()
	n.Trashed = true
	v.touch(n)
	// Obsidian 删除时可能已经把文件放进 .trash，直接沿用，不再写一份
	for _, rel := range []string{trashDir + "/" + r.Disk, trashDir + "/" + pathpkg.Base(r.Disk)} {
		if b, err := os.ReadFile(v.abs(rel)); err == nil && note.Sum(b) == r.Hash && v.owner(rel) == nil {
			return v.save(&record{n, rel, true, r.Hash, r.Size, 0})
		}
	}
	if n.Blob != "" {
		return v.save(&record{Note: n}) // 附件内容没有留底，只能从系统回收站或云盘回收站找
	}
	return v.store(n, v.spare(trashDir+"/"+r.Disk), []byte(n.Text))
}

// Held 返回因为大量消失而等待确认的文件数。
func (v *Vault) Held() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.held)
}

// ResolveHeld 处理大量消失的文件：确认删除，或者恢复。
// 笔记从索引恢复；附件没有留底，忘掉它们，下次同步时重新从云端下载。
func (v *Vault) ResolveHeld(remove bool) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if remove {
		v.accept = true
	} else {
		for _, id := range v.held {
			r := v.recs[id]
			if _, err := os.Lstat(v.abs(r.Disk)); err == nil {
				continue
			}
			var err error
			if r.Note.Blob == "" {
				err = v.store(r.Note, r.Disk, []byte(r.Note.Text))
			} else {
				for _, l := range v.state.Links {
					delete(l.Synced, Key(r.Disk))
				}
				err = errors.Join(v.forget(id), v.saveState())
			}
			if err != nil {
				return err
			}
		}
		clear(v.gone)
	}
	_, err := v.scan()
	return err
}

// absorb 检查一个已登记文件是否被外部修改，有则记为一次编辑。
func (v *Vault) absorb(r *record, f diskFile) (bool, error) {
	if f.size == r.Size && f.modTime == r.ModTime {
		return false, nil
	}
	if f.size > MaxFile {
		v.warnings[f.rel] = "超过 50 MB，新的修改不会同步"
		return false, nil
	}
	data, err := os.ReadFile(v.abs(f.rel))
	if err != nil {
		v.warnings[f.rel] = "无法读取，可能正被其他程序占用"
		return false, nil
	}
	hash := note.Sum(data)
	if hash == r.Hash {
		r.Size, r.ModTime = f.size, f.modTime
		return false, v.save(r)
	}
	n := r.Note.Clone()
	if err := v.snapshot(r.Note, len(data) < len(r.Note.Text)/2); err != nil { // 内容骤减多半是误操作，必须留档
		return false, err
	}
	setContent(n, f.rel, data)
	return true, v.save(&record{v.touch(n), r.Disk, true, hash, f.size, f.modTime})
}

// absorbID 在应用改动某个文件之前调用，确保不会覆盖刚发生的外部修改。
func (v *Vault) absorbID(id string) error {
	r := v.recs[id]
	if r == nil || r.Note.Trashed {
		return nil
	}
	st, err := os.Stat(v.abs(r.Disk))
	if err != nil {
		return nil // 消失的文件由 Scan 判断
	}
	_, err = v.absorb(r, diskFile{r.Disk, st.Size(), st.ModTime().UnixNano()})
	return err
}

// prepare 在应用内修改一个文件之前调用：先收进外部修改。
// 文件刚被改名时跟上新位置；刚被删除时先放进回收站，由接下来的修改决定去留。
func (v *Vault) prepare(id string) error {
	r := v.recs[id]
	if r == nil || r.Note.Trashed {
		return nil
	}
	missing := func() bool {
		r := v.recs[id]
		_, err := os.Lstat(v.abs(r.Disk))
		return !r.Note.Trashed && errors.Is(err, fs.ErrNotExist)
	}
	if !missing() {
		return v.absorbID(id)
	}
	if _, err := v.scan(); err != nil {
		return err
	}
	if missing() {
		delete(v.gone, id)
		return v.adoptDeleted(v.recs[id])
	}
	return nil
}

func (v *Vault) owner(disk string) *record {
	k := Key(disk)
	for _, r := range v.recs {
		if r.Present && Key(r.Disk) == k {
			return r
		}
	}
	return nil
}

// resolveCollisions 处理只有大小写不同的文件名（只可能出现在 Linux 上）。
// 它们在 Windows、macOS 和 OneDrive 上是同一个文件，必须改名才能同步。
func (v *Vault) resolveCollisions() (bool, error) {
	groups := map[string][]*record{}
	for _, r := range v.recs {
		if !r.Note.Trashed && v.gone[r.Note.ID].IsZero() {
			groups[Key(r.Disk)] = append(groups[Key(r.Disk)], r)
		}
	}
	changed := false
	for _, g := range groups {
		slices.SortFunc(g, func(a, b *record) int { return cmp.Compare(a.Disk, b.Disk) })
		for _, r := range g[1:] {
			n := r.Note.Clone()
			n.Path = v.freePath(n.Path, "")
			if _, err := v.commit(r, v.touch(n)); err != nil {
				return true, err
			}
			changed = true
		}
	}
	return changed, nil
}

func (v *Vault) spare(p string) string {
	for i := 1; ; i++ {
		c := p
		if i > 1 {
			c = note.Suffix(p, " "+itoa(i))
		}
		if _, err := os.Lstat(v.abs(c)); errors.Is(err, fs.ErrNotExist) {
			return c
		}
	}
}

// store 写文件并登记。
func (v *Vault) store(n *note.Note, disk string, data []byte) error {
	if err := writeFile(v.abs(disk), data); err != nil {
		return err
	}
	st, err := os.Stat(v.abs(disk))
	if err != nil {
		return err
	}
	v.addDirs(disk)
	return v.save(&record{n, disk, true, note.Sum(data), st.Size(), st.ModTime().UnixNano()})
}

// addDirs 登记应用自己建立的文件夹，下次扫描时不会当作外部变化。
func (v *Vault) addDirs(file string) {
	for d := pathpkg.Dir(file); d != "." && !strings.HasPrefix(d, trashDir) && !slices.Contains(v.dirs, d); d = pathpkg.Dir(d) {
		v.dirs = append(v.dirs, d)
	}
}

// commit 让磁盘上的文件变成 n 的样子：先移动，再写内容，然后保存索引。
// 目标位置已有别的文件时返回错误，绝不覆盖。
func (v *Vault) commit(r *record, n *note.Note) (*note.Note, error) {
	n.Size = max(n.Size, int64(len(n.Text)))
	if n.Blob == "" {
		n.Size = int64(len(n.Text))
	}
	dst := n.Path
	if n.Trashed {
		dst = r.Disk
		if !strings.HasPrefix(dst, trashDir+"/") {
			dst = v.spare(trashDir + "/" + n.Path)
		}
	}
	if dst != r.Disk {
		if there, err := os.Lstat(v.abs(dst)); err == nil {
			if own, err := os.Lstat(v.abs(r.Disk)); err != nil || !os.SameFile(own, there) { // 只改大小写时是同一个文件
				return nil, errors.New("已经有同名文件：" + dst)
			}
		}
		if err := os.MkdirAll(filepath.Dir(v.abs(dst)), 0o755); err != nil {
			return nil, err
		}
		if err := os.Rename(v.abs(r.Disk), v.abs(dst)); err != nil {
			return nil, err
		}
	}
	v.addDirs(dst)
	nr := *r
	nr.Disk, nr.Note = dst, n
	if n.Hash() != r.Hash {
		if err := v.store(n, dst, []byte(n.Text)); err != nil {
			// 内容没写成，但文件可能已经移动：按实际情况登记
			old := r.Note.Clone()
			old.Path, old.Trashed = n.Path, n.Trashed
			return nil, errors.Join(err, v.save(&record{old, dst, true, r.Hash, r.Size, r.ModTime}))
		}
	} else if err := v.save(&nr); err != nil {
		return nil, err
	}
	return n.Clone(), nil
}

// forget 删除一个文件的索引和历史，不动文件本身。
func (v *Vault) forget(id string) error {
	delete(v.recs, id)
	delete(v.gone, id)
	delete(v.lastSnap, id)
	if err := os.Remove(v.recordPath(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	// 不用 os.RemoveAll：它在 Windows 的叠加目录里会报“符号链接层数过多”。历史目录里只有一层文件。
	dir := v.historyDir(id)
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, f := range files {
		err = errors.Join(err, os.Remove(filepath.Join(dir, f.Name())))
	}
	return errors.Join(err, os.Remove(dir))
}
