package vault

import (
	"errors"
	"os"
	"strings"
	"time"

	"ylnotebook/internal/note"
)

// 本文件是同步引擎使用的接口。每个操作都带上引擎看到的内容哈希，
// 期间文件又被改过时返回 ErrChanged，由下一次同步重新判断。

// File 是仓库里一个可同步的文件。
type File struct {
	Path string
	Hash string
	Busy bool // 文件刚刚消失，还不能确定是删除还是正在保存
	Text bool // 笔记有历史版本，附件没有
}

// Files 返回所有不在回收站里的文件，键为 Key(路径)。
func (v *Vault) Files() map[string]File {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := map[string]File{}
	for id, r := range v.recs {
		if !r.Note.Trashed {
			_, busy := v.gone[id]
			out[Key(r.Disk)] = File{r.Disk, r.Hash, busy, r.Note.Blob == ""}
		}
	}
	return out
}

func (v *Vault) live(path string) *record {
	if r := v.owner(path); r != nil && !r.Note.Trashed {
		return r
	}
	return nil
}

// check 确认文件仍是引擎看到的内容；hash 为空表示应当不存在。
func (v *Vault) check(path, hash string) (*record, error) {
	r := v.live(path)
	if r == nil {
		if _, err := os.Lstat(v.abs(path)); hash != "" || !errors.Is(err, os.ErrNotExist) {
			return nil, ErrChanged
		}
		return nil, nil
	}
	b, err := os.ReadFile(v.abs(r.Disk))
	if err != nil || r.Hash != hash || note.Sum(b) != hash {
		return nil, ErrChanged
	}
	return r, nil
}

// Read 读取准备上传的内容。
func (v *Vault) Read(path, hash string) ([]byte, error) {
	b, err := os.ReadFile(v.abs(path))
	if err != nil || note.Sum(b) != hash {
		return nil, ErrChanged
	}
	return b, nil
}

// Put 写入从云端下载的内容。old 是本地现有内容的哈希，空表示本地没有这个文件。
// keep 为真时先把本地内容另存为冲突副本，并返回副本路径。
func (v *Vault) Put(path, old string, data []byte, at time.Time, keep bool) (copied string, err error) {
	if !Syncable(path) {
		return "", errors.New("文件名不合法")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.check(path, old)
	if err != nil {
		return "", err
	}
	if at.IsZero() {
		at = v.now()
	}
	if r == nil {
		n := &note.Note{ID: note.NewID(), Path: path, CreatedAt: at.UTC(), UpdatedAt: at.UTC()}
		setContent(n, path, data)
		return "", v.store(n, path, data)
	}
	if keep {
		b, err := os.ReadFile(v.abs(r.Disk))
		if err != nil {
			return "", err
		}
		if copied, err = v.keepCopy(r.Note, b); err != nil {
			return "", err
		}
	} else if err := v.snapshot(r.Note, true); err != nil {
		return "", err
	}
	n := r.Note.Clone()
	setContent(n, r.Disk, data)
	n.UpdatedAt = at.UTC()
	n.Rev++
	return copied, v.store(n, r.Disk, data)
}

// Move 处理云端的改名：保留同一篇笔记和它的历史。
func (v *Vault) Move(from, hash, to string) error {
	if !Syncable(to) {
		return errors.New("文件名不合法")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.check(from, hash)
	if err != nil {
		return err
	}
	if Key(from) != Key(to) {
		if _, err := v.check(to, ""); err != nil {
			return err
		}
	}
	n := r.Note.Clone()
	n.Path = to
	n.Rev++
	if _, err = v.commit(r, n); err == nil {
		v.pruneDirs(from)
	}
	return err
}

// Remove 处理云端的删除：移到本地回收站。
func (v *Vault) Remove(path, hash string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	r, err := v.check(path, hash)
	if err != nil {
		return err
	}
	n := r.Note.Clone()
	n.Trashed = true
	if _, err = v.commit(r, v.touch(n)); err == nil {
		v.pruneDirs(path)
	}
	return err
}

// IsNote 判断路径是不是 Markdown 笔记。
func IsNote(path string) bool { return strings.HasSuffix(strings.ToLower(path), ".md") }

// Recover 从本地回收站取回同一位置、同样内容的文件，保留它的创建时间和历史。没有时返回假。
func (v *Vault) Recover(path, hash string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, err := v.check(path, ""); err != nil {
		return false, err
	}
	for _, r := range v.recs {
		if !r.Note.Trashed || !r.Present || r.Hash != hash || Key(r.Note.Path) != Key(path) {
			continue
		}
		if b, err := os.ReadFile(v.abs(r.Disk)); err != nil || note.Sum(b) != hash {
			continue
		}
		n := r.Note.Clone()
		n.Trashed, n.Path = false, path
		_, err := v.commit(r, v.touch(n))
		return err == nil, err
	}
	return false, nil
}

// Older 判断云端的内容是否就是这个文件以前的样子：曾经同步到别的云盘，或在历史版本里。
// 新连接一个云盘时，这种文件只是云端旧了，不算两边都改过。
func (v *Vault) Older(path, hash string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, l := range v.state.Links {
		if l.Synced[Key(path)].Hash == hash {
			return true
		}
	}
	r := v.live(path)
	if r == nil {
		return false
	}
	stamps, _ := v.historyStamps(r.Note.ID)
	for _, ms := range stamps {
		var n note.Note
		if readJSON(v.historyFile(r.Note.ID, ms), &n) == nil && n.Text != "" && note.Sum([]byte(n.Text)) == hash {
			return true
		}
	}
	return false
}
