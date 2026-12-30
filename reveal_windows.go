package main

import (
	"os/exec"
	"syscall"
)

// explorer 的参数格式特殊，不能用标准的转义方式。Windows 文件名里不会有引号。
func explorer(args string) error {
	c := exec.Command("explorer.exe")
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: "explorer.exe " + args}
	return c.Start()
}

func revealFile(p string) error { return explorer(`/select,"` + p + `"`) }
func openFolder(p string) error { return explorer(`"` + p + `"`) }
