package fsutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// 只允许共享读取地打开文件，和网盘客户端上传时一样。
func hold(t *testing.T, path string) windows.Handle {
	p, _ := windows.UTF16PtrFromString(path)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestWriteAtomicWaitsForReader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	if err := WriteAtomic(path, []byte("1")); err != nil {
		t.Fatal(err)
	}
	h := hold(t, path)
	if err := os.Rename(path, path+"x"); err == nil {
		t.Fatal("文件没有真的被占用")
	}
	time.AfterFunc(300*time.Millisecond, func() { windows.CloseHandle(h) })
	if err := WriteAtomic(path, []byte("2")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "2" {
		t.Fatalf("内容是 %q", b)
	}
}

func TestWriteAtomicGivesUp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	if err := WriteAtomic(path, []byte("1")); err != nil {
		t.Fatal(err)
	}
	h := hold(t, path)
	defer windows.CloseHandle(h)
	start := time.Now()
	if err := WriteAtomic(path, []byte("2")); err == nil {
		t.Fatal("一直被占用时应该报错")
	}
	if d := time.Since(start); d > 4*time.Second {
		t.Fatalf("等了 %v", d)
	}
	if m, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".tmp-*")); len(m) > 0 {
		t.Fatal("留下了临时文件", m)
	}
}
