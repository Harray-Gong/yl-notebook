package vault

import (
	"os"
	"syscall"
	"time"
)

// created 返回文件的创建时间。复制来的文件创建时间会晚于修改时间，这时修改时间更接近真正的写作时间。
func created(path string, modified time.Time) time.Time {
	if st, err := os.Stat(path); err == nil {
		if d, ok := st.Sys().(*syscall.Win32FileAttributeData); ok {
			if at := time.Unix(0, d.CreationTime.Nanoseconds()).UTC(); at.Before(modified) {
				return at
			}
		}
	}
	return modified
}
