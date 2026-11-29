//go:build linux

package main

// FIM 连续监控（syscall inotify，零依赖）：
//   盯关键系统文件/目录，IN_MODIFY|IN_CLOSE_WRITE|IN_MOVED_TO|IN_DELETE
//   事件聚合后推 fim_change 告警（同 msgAlert 0x13）。
//   事件风暴去重：同路径 10s 内只报一次。

import (
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// 默认监控面：认证/权限/引导/网络关键文件 + /etc 下的敏感子树
var fimWatchPaths = []string{
	"/etc/passwd", "/etc/shadow", "/etc/group", "/etc/sudoers",
	"/etc/ssh/sshd_config", "/etc/crontab", "/etc/hosts",
	"/root/.ssh/authorized_keys",
}
var fimWatchDirs = []string{
	"/etc/cron.d", "/etc/cron.daily", "/etc/nginx/conf.d",
	"/etc/systemd/system", "/root/.ssh",
}

const inotBufSize = 64 * 1024

// inotify 事件结构：wd int32, mask uint32, cookie uint32, len uint32, name[]
func fimWatchLoop(c *wsConn, key string, stop <-chan struct{}) {
	fd, err := syscall.InotifyInit1(syscall.IN_CLOEXEC)
	if err != nil {
		return
	}
	defer syscall.Close(fd)

	wdToPath := map[int]string{}
	addWatch := func(path string) {
		wd, err := syscall.InotifyAddWatch(fd, path,
			syscall.IN_MODIFY|syscall.IN_CLOSE_WRITE|
				syscall.IN_MOVED_TO|syscall.IN_DELETE|
				syscall.IN_DELETE_SELF|syscall.IN_MOVE_SELF|
				syscall.IN_ATTRIB)
		if err == nil {
			wdToPath[wd] = path
		}
	}
	for _, p := range fimWatchPaths {
		addWatch(p)
	}
	for _, d := range fimWatchDirs {
		addWatch(d)
	}
	if len(wdToPath) == 0 {
		return
	}

	var (
		mu     sync.Mutex
		lastAt = map[string]time.Time{}
	)
	report := func(msg string) {
		c.writeMsg(wsOpBinary, encodeFrame(msgAlert, 0,
			flagPush, encodeAlert("fim_change", msg, ""), key))
	}

	buf := make([]byte, inotBufSize)
	for {
		select {
		case <-stop:
			return
		default:
		}
		// 带超时的读：syscall.SetNonblock + EAGAIN 重试睡眠
		syscall.SetNonblock(fd, true)
		n, err := syscall.Read(fd, buf)
		if err != nil {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}
		offset := 0
		for offset+16 <= n {
			wd := int32(*(*int32)(unsafe.Pointer(&buf[offset])))
			mask := *(*uint32)(unsafe.Pointer(&buf[offset+4]))
			nameLen := int(*(*uint32)(unsafe.Pointer(&buf[offset+12])))
			var name string
			if nameLen > 0 && offset+16+nameLen <= n {
				name = strings.TrimRight(
					string(buf[offset+16:offset+16+nameLen]),
					"\x00")
			}
			offset += 16 + nameLen

			base, ok := wdToPath[int(wd)]
			if !ok {
				continue
			}
			full := base
			if name != "" && !strings.HasSuffix(base, name) {
				// 目录 wd：拼子文件名；文件 wd：name 为空即本体
				if !strings.Contains(base, name) {
					full = strings.TrimSuffix(base, "/") + "/" + name
				}
			}
			// 目录内只报文件事件（mask&ISDIR 跳过）
			if mask&syscall.IN_ISDIR != 0 {
				continue
			}
			mu.Lock()
			if t, ok := lastAt[full]; ok &&
				time.Since(t) < 10*time.Second {
				mu.Unlock()
				continue
			}
			lastAt[full] = time.Now()
			mu.Unlock()
			report("FIM: " + full + " 发生变更")
		}
	}
}
