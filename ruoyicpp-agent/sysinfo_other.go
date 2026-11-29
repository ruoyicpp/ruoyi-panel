//go:build !linux

package main

// 非 Linux（Windows/darwin）存根：agent 可编译可连接，
// caps 不报 sysinfo/proc——面板会隐藏对应功能入口。
// 后续要做 Windows 采集再上 wmi/x/sys，不影响协议。

import (
	"errors"
	"runtime"
)

var errUnsupported = errors.New("unsupported platform")

func kernelRelease() string { return runtime.GOOS + "/" + runtime.GOARCH }

func collectSysInfo() []byte { return nil }

type Proc struct {
	Pid     int32
	User    string
	Comm    string
	CpuPct  float64
	MemPct  float64
	RssKb   uint64
	Cmdline string
}

func encodeProcList() []byte { return nil }

func doProcKill(pid, sig int32) (bool, string) {
	return false, "unsupported platform"
}

func installService(server, token string) error {
	return errUnsupported
}

func uninstallService() error { return errUnsupported }
