//go:build !windows

package fsutil

func busy(error) bool { return false }
