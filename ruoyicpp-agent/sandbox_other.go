//go:build !linux

package main

import "os/exec"

// 非 Linux 存根：sandboxEntry 不会被调（taskCommand 走裸 sh）
func sandboxEntry() {}

// 非 Linux 无 Landlock——永远裸跑
func taskCommand(cmd string, nosandbox bool) *exec.Cmd {
	return exec.Command("/bin/sh", "-c", cmd)
}
