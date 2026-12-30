//go:build !windows

package vault

import "time"

// created 在其他系统上没有统一的取法，用修改时间代替。
func created(_ string, modified time.Time) time.Time { return modified }
