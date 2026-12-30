//go:build !windows

package main

import "errors"

func openAliyun() error { return errors.New("请手动打开阿里云盘客户端") }

func openBaidu() error { return errors.New("请手动打开百度网盘客户端") }
