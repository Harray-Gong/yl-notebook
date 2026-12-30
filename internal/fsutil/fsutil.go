// Package fsutil 提供断电安全的文件写入。
package fsutil

import (
	"os"
	"path/filepath"
	"time"
)

// WriteAtomic 先写同目录临时文件并落盘，再改名覆盖目标。
func WriteAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	// 云盘客户端或杀毒软件读取文件时会短暂占用它，稍等再试
	for wait := 20 * time.Millisecond; ; wait *= 2 {
		if err = os.Rename(f.Name(), path); err == nil || wait > time.Second || !busy(err) {
			return err
		}
		time.Sleep(wait)
	}
}
