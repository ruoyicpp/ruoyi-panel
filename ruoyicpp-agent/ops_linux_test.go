//go:build linux

package main

// ④ 路径守卫单测：系统关键前缀下的写/删必须被拒；普通数据目录放行。

import "testing"

func TestDenySystemPath(t *testing.T) {
	// 应拒绝：根路径 + 系统关键前缀（含 Clean 归一后的穿越）
	deny := []string{
		"", "/", ".", "/etc", "/etc/passwd", "/etc/../etc/shadow",
		"/usr", "/usr/bin/env", "/boot/vmlinuz", "/dev/sda",
		"/proc/self", "/sys/kernel", "/bin/sh", "/sbin/init",
		"/lib/x86_64-linux-gnu/libc.so.6", "/lib64/ld-linux.so",
		"/var/lib/docker",
	}
	for _, p := range deny {
		if err := denySystemPath(p); err == nil {
			t.Errorf("denySystemPath(%q) = nil, want error", p)
		}
	}
	// 应放行：普通数据/可写目录
	allow := []string{
		"/www/site/index.html", "/home/u/app", "/tmp/x", "/data",
		"/opt/app/bin", "/var/www/html", "/etcx", "/usrr",
		"/root/app", "/srv/backup.tar",
	}
	for _, p := range allow {
		if err := denySystemPath(p); err != nil {
			t.Errorf("denySystemPath(%q) = %v, want nil", p, err)
		}
	}
}

func TestApkAction(t *testing.T) {
	cases := map[string]string{
		"install": "add",
		"remove":  "del",
		"update":  "update",
	}
	for in, want := range cases {
		if got := apkAction(in); got != want {
			t.Errorf("apkAction(%q) = %q, want %q", in, got, want)
		}
	}
}
