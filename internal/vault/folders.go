package vault

import (
	"cmp"
	"errors"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
)

// 文件夹就是仓库里的真实目录，由用户自己建立。空文件夹也会显示。

var errNoFolder = errors.New("文件夹不存在")

func inside(p, dir string) bool { return strings.HasPrefix(p, dir+"/") }

// Folders 返回全部文件夹的路径。只放附件的文件夹不列出。
func (v *Vault) Folders() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.folders()
}

func (v *Vault) folders() []string {
	seen := map[string]bool{}
	notes := map[string]bool{} // 里面（含下级）有笔记的文件夹
	for _, d := range v.dirs {
		seen[d] = true
	}
	for _, r := range v.recs {
		if r.Note.Trashed {
			continue
		}
		for d := pathpkg.Dir(r.Disk); d != "."; d = pathpkg.Dir(d) {
			seen[d] = true
			if r.Note.Blob == "" {
				notes[d] = true
			}
		}
	}
	setting, templates := v.attachmentSetting(), v.templateFolder()
	out := []string{}
	for d := range seen {
		if InFolder(d, templates) {
			continue // 模板单独管理
		}
		if notes[d] || !forAttachments(setting, d) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Compare(Key(a), Key(b)) })
	return out
}

// forAttachments 判断是不是附件设置里指定的文件夹（或它的下级）。
func forAttachments(setting, dir string) bool {
	for d := dir; d != "."; d = pathpkg.Dir(d) {
		if a := attachmentFolderIn(setting, pathpkg.Dir(d)); a != "" && Key(pathpkg.Clean(a)) == Key(d) && a != pathpkg.Dir(d) {
			return true
		}
	}
	return false
}

// known 返回已有文件夹的实际写法。
func (v *Vault) known(path string) (string, bool) {
	for _, d := range v.folders() {
		if Key(d) == Key(path) {
			return d, true
		}
	}
	return "", false
}

func checkFolder(path string) (string, error) {
	var out []string
	for _, seg := range strings.Split(strings.ReplaceAll(path, `\`, "/"), "/") {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			return "", errors.New("文件夹名称不能为空")
		}
		if SafeName(seg, "") != seg || Ignored(seg) {
			return "", errors.New(`这个名称不能用：不能包含 < > : " | ? *，也不能以点开头或结尾`)
		}
		out = append(out, seg)
	}
	return strings.Join(out, "/"), nil
}

// FolderPath 返回文件夹的绝对路径。
func (v *Vault) FolderPath(path string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	d, ok := v.known(path)
	if !ok {
		return "", errNoFolder
	}
	return v.abs(d), nil
}

// CreateFolder 新建文件夹，可以用 / 一次建多级。
func (v *Vault) CreateFolder(path string) (string, error) {
	path, err := checkFolder(path)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.reserved(path); err != nil {
		return "", err
	}
	if _, ok := v.known(path); ok {
		return "", errors.New("已经有同名的文件夹")
	}
	if parent, ok := v.known(pathpkg.Dir(path)); ok {
		path = parent + "/" + pathpkg.Base(path)
	}
	if st, err := os.Lstat(v.abs(path)); err == nil && !st.IsDir() {
		return "", errors.New("已经有同名的文件")
	}
	if err := os.MkdirAll(v.abs(path), 0o755); err != nil {
		return "", err
	}
	_, err = v.scan()
	return path, err
}

// MoveFolder 改名或移动文件夹，里面的笔记保留历史，指向它们的双链跟着更新。
func (v *Vault) MoveFolder(from, to string) (string, error) {
	to, err := checkFolder(to)
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := v.reserved(to); err != nil {
		return "", err
	}
	if _, err := v.scan(); err != nil { // 先收进其他程序的修改
		return "", err
	}
	from, ok := v.known(from)
	if !ok {
		return "", errNoFolder
	}
	if from == to {
		return to, nil
	}
	if inside(Key(to), Key(from)) {
		return "", errors.New("不能把文件夹移到它自己里面")
	}
	if there, err := os.Lstat(v.abs(to)); err == nil {
		if own, err := os.Lstat(v.abs(from)); err != nil || !os.SameFile(own, there) { // 只改大小写时是同一个文件夹
			return "", errors.New("已经有同名的文件夹")
		}
	}
	moves := map[string]string{}
	for id, r := range v.recs {
		if !r.Note.Trashed && inside(r.Disk, from) {
			moves[id] = to + r.Disk[len(from):]
		}
	}
	links := v.planLinks(moves)
	if err := os.MkdirAll(filepath.Dir(v.abs(to)), 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(v.abs(from), v.abs(to)); err != nil {
		return "", errors.New("文件夹正被其他程序使用，暂时不能改名或移动")
	}
	var errs []error
	for id, r := range v.recs {
		p, moved := moves[id]
		if !moved {
			if !r.Note.Trashed || !inside(r.Note.Path, from) {
				continue
			}
			p = to + r.Note.Path[len(from):] // 回收站里的笔记恢复时回到新位置
		}
		nr := *r
		nr.Note = r.Note.Clone()
		nr.Note.Path = p
		if moved {
			nr.Disk = p
			nr.Note.Rev++
		}
		errs = append(errs, v.save(&nr))
	}
	for _, l := range links {
		errs = append(errs, v.applyLink(l))
	}
	_, err = v.scan()
	return to, errors.Join(append(errs, err)...)
}

// DeleteFolder 把里面的笔记和附件移到回收站，再删除空下来的文件夹。
// 应用不认识的文件不会动，此时保留文件夹并返回错误说明。
func (v *Vault) DeleteFolder(path string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := v.scan(); err != nil {
		return err
	}
	path, ok := v.known(path)
	if !ok {
		return errNoFolder
	}
	var ids []string
	for id, r := range v.recs {
		if !r.Note.Trashed && inside(r.Disk, path) {
			ids = append(ids, id)
		}
	}
	for _, id := range ids {
		if err := v.prepare(id); err != nil {
			return err
		}
		if r := v.recs[id]; r != nil && !r.Note.Trashed {
			n := r.Note.Clone()
			n.Trashed = true
			if _, err := v.commit(r, v.touch(n)); err != nil {
				return err
			}
		}
	}
	dirs := []string{path}
	for _, d := range v.dirs {
		if inside(d, path) {
			dirs = append(dirs, d)
		}
	}
	slices.SortFunc(dirs, func(a, b string) int { return len(b) - len(a) }) // 先删下级
	for _, d := range dirs {
		v.removeEmpty(d)
	}
	if _, err := v.scan(); err != nil {
		return err
	}
	if _, err := os.Lstat(v.abs(path)); err == nil {
		return errors.New("笔记已移到回收站，但文件夹里还有其他文件（隐藏文件或过大的文件），所以保留了文件夹")
	}
	return nil
}

// removeEmpty 删除空文件夹；系统自动生成的文件不算内容。
func (v *Vault) removeEmpty(dir string) bool {
	files, err := os.ReadDir(v.abs(dir))
	if err != nil {
		return false
	}
	for _, f := range files {
		switch strings.ToLower(f.Name()) {
		case "desktop.ini", "thumbs.db", ".ds_store":
		default:
			return false
		}
	}
	for _, f := range files {
		os.Remove(filepath.Join(v.abs(dir), f.Name()))
	}
	return os.Remove(v.abs(dir)) == nil // 只会删除空目录
}

// pruneDirs 在同步移走或删除一个文件后，清掉因此变空的文件夹。
func (v *Vault) pruneDirs(file string) {
	for d := pathpkg.Dir(file); d != "." && v.removeEmpty(d); d = pathpkg.Dir(d) {
		v.dirs = slices.DeleteFunc(slices.Clone(v.dirs), func(s string) bool { return s == d })
	}
}

// MoveNote 把笔记放进另一个文件夹，空表示最外层。
func (v *Vault) MoveNote(id, folder string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if folder != "" {
		d, ok := v.known(folder)
		if !ok {
			return errNoFolder
		}
		folder = d
	}
	if err := v.prepare(id); err != nil {
		return err
	}
	r, err := v.isNote(id)
	if err != nil {
		return err
	}
	if r.Note.Trashed {
		return errors.New("这篇笔记在回收站里，请先恢复")
	}
	if r.Note.Folder() == folder {
		return nil
	}
	n := r.Note.Clone()
	n.Path = v.freePath(pathpkg.Join(folder, pathpkg.Base(n.Path)), id)
	n.Rev++
	links := v.planLinks(map[string]string{id: n.Path})
	if _, err := v.commit(r, n); err != nil {
		return err
	}
	for _, l := range links {
		if err := v.applyLink(l); err != nil {
			return err
		}
	}
	return nil
}
