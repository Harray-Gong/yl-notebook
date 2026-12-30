package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// openBaidu 打开已安装的百度网盘客户端。
func openBaidu() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Baidu\BaiduYunGuanjia`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if dir, _, err := k.GetStringValue("installDir"); err == nil && filepath.IsAbs(dir) {
			exe := filepath.Join(dir, "BaiduNetdisk.exe")
			if _, err := os.Stat(exe); err == nil {
				return exec.Command(exe).Start()
			}
		}
	}
	return errors.New("没有找到百度网盘客户端，请先安装")
}

// openAliyun 打开已安装的阿里云盘客户端，位置从系统的卸载列表里找。
func openAliyun() error {
	const list = `Software\Microsoft\Windows\CurrentVersion\Uninstall`
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, view := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			if exe := findAliyun(root, list, view); exe != "" {
				return exec.Command(exe).Start()
			}
		}
	}
	return errors.New("没有找到阿里云盘客户端，请先安装")
}

func findAliyun(root registry.Key, list string, view uint32) string {
	k, err := registry.OpenKey(root, list, registry.ENUMERATE_SUB_KEYS|view)
	if err != nil {
		return ""
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(-1)
	for _, n := range names {
		app, err := registry.OpenKey(root, list+`\`+n, registry.QUERY_VALUE|view)
		if err != nil {
			continue
		}
		name, _, _ := app.GetStringValue("DisplayName")
		dir, _, _ := app.GetStringValue("InstallLocation")
		app.Close()
		exe := filepath.Join(strings.Trim(dir, `"`), "aDrive.exe")
		if strings.HasPrefix(name, "阿里云盘") && filepath.IsAbs(exe) {
			if _, err := os.Stat(exe); err == nil {
				return exe
			}
		}
	}
	return ""
}
