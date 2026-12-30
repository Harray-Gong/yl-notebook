package remote

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"ylnotebook/internal/fsutil"
)

// folder 把任意本地目录当作云端，可以指向 OneDrive 等客户端的同步目录。
type folder struct{ root string }

func newFolder(root string) (*folder, error) {
	if !filepath.IsAbs(root) {
		return nil, errors.New("请选择一个文件夹")
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		// 不自动创建：移动硬盘未插入时，不能误以为云端是空的。
		return nil, errors.New("同步文件夹不存在：" + root)
	}
	return &folder{root}, nil
}

func (f *folder) path(p string) string { return filepath.Join(f.root, filepath.FromSlash(p)) }

func (f *folder) List(_ context.Context, dir string) ([]Entry, error) {
	files, err := os.ReadDir(f.path(dir))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var out []Entry
	if err != nil {
		return nil, err
	}
	for _, e := range files {
		info, err := e.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, folderEntry(info))
	}
	return out, nil
}

func folderEntry(i os.FileInfo) Entry {
	return Entry{i.Name(), i.IsDir(), fmt.Sprintf("%d-%d", i.ModTime().UnixNano(), i.Size()), i.Size(), i.ModTime()}
}

func (f *folder) Get(_ context.Context, p string) ([]byte, error) {
	b, err := os.ReadFile(f.path(p))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

func (f *folder) Put(_ context.Context, p string, data []byte) (Entry, error) {
	if err := fsutil.WriteAtomic(f.path(p), data); err != nil {
		return Entry{}, err
	}
	info, err := os.Stat(f.path(p))
	if err != nil {
		return Entry{}, err
	}
	return folderEntry(info), nil
}

func (f *folder) Delete(_ context.Context, p string) error {
	if err := os.Remove(f.path(p)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// 顺带清掉因此变空的文件夹，否则改名后云端会留下旧文件夹；非空的文件夹删不掉
	for dir := filepath.Dir(f.path(p)); dir != filepath.Clean(f.root) && len(dir) > len(f.root); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}
