//go:build linux

package main

// 安全告警监视（msgAlert 0x13，agent→panel PUSH）：
//   每 30s 扫 auth.log 增量，统计 "Failed password" 按 IP 聚合；
//   60s 窗口内同 IP ≥5 次失败 → 推 ssh_brute 告警。
// 日志源自动探测：/var/log/auth.log（Debian）→ /var/log/secure（RHEL）。

import (
	"bufio"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var authRe = regexp.MustCompile(
	`Failed password .* from ([0-9a-fA-F:.]+)`)

type alertState struct {
	mu      sync.Mutex
	offset  int64 // auth.log 已读偏移
	fails   map[string][]time.Time
	logPath string
	ports   map[string]bool // 端口监听基线（proto:port）
	portInit bool          // 首轮只建基线不告警
}

var alertSt = &alertState{
	fails: map[string][]time.Time{},
	ports: map[string]bool{},
}

func encodeAlert(kind, msg, detail string) []byte {
	var w pbw
	w.str(1, kind)
	w.str(2, msg)
	if detail != "" {
		w.str(3, detail)
	}
	return w.b
}

// alertLoop 随连接启停：每 30s 增量扫一次
func alertLoop(c *wsConn, key string, stop <-chan struct{}) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
			checkPorts(c, key)
		select {
		case <-stop:
			return
		case <-t.C:
			checkAuthLog(c, key)
		}
	}
}

func findAuthLog() string {
	for _, p := range []string{
		"/var/log/auth.log", "/var/log/secure", "/var/log/messages",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func checkAuthLog(c *wsConn, key string) {
	alertSt.mu.Lock()
	defer alertSt.mu.Unlock()

	if alertSt.logPath == "" {
		alertSt.logPath = findAuthLog()
		if alertSt.logPath == "" {
			return
		}
		// 首次定位：seek 到末尾，不回放历史
		if fi, err := os.Stat(alertSt.logPath); err == nil {
			alertSt.offset = fi.Size()
		}
	}

	f, err := os.Open(alertSt.logPath)
	if err != nil {
		alertSt.logPath = "" // 被删/轮转，下次重探测
		return
	}
	defer f.Close()

	fi, _ := f.Stat()
	if fi != nil && fi.Size() < alertSt.offset {
		alertSt.offset = 0 // 轮转重置
	}
	f.Seek(alertSt.offset, 0)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	now := time.Now()
	for sc.Scan() {
		m := authRe.FindStringSubmatch(sc.Text())
		if m != nil {
			ip := m[1]
			alertSt.fails[ip] = append(alertSt.fails[ip], now)
		}
	}
	if pos, err := f.Seek(0, 1); err == nil {
		alertSt.offset = pos
	}

	// 聚合：60s 窗口 ≥5 次 → 告警一次（窗口内不重复报）
	for ip, ts := range alertSt.fails {
		var recent []time.Time
		for _, t := range ts {
			if now.Sub(t) < 60*time.Second {
				recent = append(recent, t)
			}
		}
		alertSt.fails[ip] = recent
		if len(recent) >= 5 {
			msg := "SSH 爆破疑似：" + ip +
				" 60s内 " + strconv.Itoa(len(recent)) + " 次认证失败"
			c.writeMsg(wsOpBinary, encodeFrame(msgAlert, 0,
				flagPush, encodeAlert("ssh_brute", msg,
					strings.Join([]string{ip}, ",")), key))
			delete(alertSt.fails, ip) // 报一次清窗
		}
	}
}

// checkPorts：监听端口 diff——基线后出现新 LISTEN → port_listen 告警
// 首轮只建基线不告警（启动即有的不算异常）
func checkPorts(c *wsConn, key string) {
	cur := listeningPorts()
	alertSt.mu.Lock()
	defer alertSt.mu.Unlock()
	if !alertSt.portInit {
		alertSt.ports = cur
		alertSt.portInit = true
		return
	}
	for p := range cur {
		if !alertSt.ports[p] {
			c.writeMsg(wsOpBinary, encodeFrame(msgAlert, 0,
				flagPush, encodeAlert("port_listen",
					"新监听端口："+p, ""), key))
		}
	}
	alertSt.ports = cur
}

// listeningPorts：/proc/net/{tcp,tcp6,udp,udp6} 的 LISTEN/UNCONN 端口集
func listeningPorts() map[string]bool {
	out := map[string]bool{}
	for _, f := range []struct {
		path  string
		proto string
		state string // tcp 只看 LISTEN(0A)，udp 看 UNCONN(07)
	}{
		{"/proc/net/tcp", "tcp", "0A"},
		{"/proc/net/tcp6", "tcp", "0A"},
		{"/proc/net/udp", "udp", "07"},
		{"/proc/net/udp6", "udp", "07"},
	} {
		b, err := os.ReadFile(f.path)
		if err != nil {
			continue
		}
		for i, ln := range strings.Split(string(b), "\n") {
			if i == 0 {
				continue
			}
			fs := strings.Fields(ln)
			if len(fs) < 4 || fs[3] != f.state {
				continue
			}
			parts := strings.Split(fs[1], ":")
			if len(parts) != 2 {
				continue
			}
			pn, err := strconv.ParseUint(parts[1], 16, 32)
			if err != nil || pn == 0 {
				continue
			}
			out[f.proto+":"+strconv.FormatUint(pn, 10)] = true
		}
	}
	return out
}
