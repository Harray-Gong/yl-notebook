// Package secret 保存本机的敏感数据（云端主密钥、云盘令牌）。
//
// Windows 使用 DPAPI，只有当前 Windows 用户能解开；其他系统目前依靠 0600 文件权限。
package secret

import (
	"os"

	"ylnotebook/internal/fsutil"
)

func Save(path string, data []byte) error {
	b, err := protect(data)
	if err != nil {
		return err
	}
	return fsutil.WriteAtomic(path, b)
}

func Load(path string) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return unprotect(b)
}
