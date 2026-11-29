//go:build linux

package main

// Linux 采集：全走 /proc（与面板 C++ 侧 SysInfo 同算法——CPU 两次采样
// 差值、/proc/meminfo、/proc/net/dev、statfs）。

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func kernelRelease() string {
	out, _ := exec.Command("uname", "-r").Output()
	return strings.TrimSpace(string(out))
}

// ---------- CPU：/proc/stat 两次采样 ----------
var (
	prevCpuBusy, prevCpuTotal uint64
	prevCpuAt                 time.Time
	prevNetRx, prevNetTx      uint64
	prevNetAt                 time.Time
	statMu                    sync.Mutex
)

func cpuSample() (busy, total uint64) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 8 || fields[0] != "cpu" {
			continue
		}
		var u, n, sy, idle, iow, irq, sirq uint64
		fmt.Sscanf(fields[1], "%d", &u)
		fmt.Sscanf(fields[2], "%d", &n)
		fmt.Sscanf(fields[3], "%d", &sy)
		fmt.Sscanf(fields[4], "%d", &idle)
		fmt.Sscanf(fields[5], "%d", &iow)
		fmt.Sscanf(fields[6], "%d", &irq)
		fmt.Sscanf(fields[7], "%d", &sirq)
		busy = u + n + sy + irq + sirq
		total = busy + idle + iow
		return
	}
	return
}

func netSample() (rx, tx uint64) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		i := strings.IndexByte(line, ':')
		if i < 0 {
			continue
		}
		iface := strings.TrimSpace(line[:i])
		if iface == "lo" {
			continue
		}
		f := strings.Fields(line[i+1:])
		if len(f) >= 9 {
			r, _ := strconv.ParseUint(f[0], 10, 64)
			t, _ := strconv.ParseUint(f[8], 10, 64)
			rx += r
			tx += t
		}
	}
	return
}

func memInfo() (totalKb, usedKb, swapUsedKb uint64) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return
	}
	defer f.Close()
	var freeKb, availKb, swapTotal uint64
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		var v uint64
		switch {
		case strings.HasPrefix(l, "MemTotal:"):
			fmt.Sscanf(l[9:], "%d", &v)
			totalKb = v
		case strings.HasPrefix(l, "MemFree:"):
			fmt.Sscanf(l[8:], "%d", &v)
			freeKb = v
		case strings.HasPrefix(l, "MemAvailable:"):
			fmt.Sscanf(l[13:], "%d", &v)
			availKb = v
		case strings.HasPrefix(l, "SwapTotal:"):
			fmt.Sscanf(l[10:], "%d", &v)
			swapTotal = v
		case strings.HasPrefix(l, "SwapFree:"):
			fmt.Sscanf(l[9:], "%d", &v)
			swapUsedKb = swapTotal - v
		}
	}
	if availKb > 0 {
		usedKb = totalKb - availKb
	} else {
		usedKb = totalKb - freeKb
	}
	return
}

func diskStat() (usedB, totalB uint64) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return
	}
	totalB = st.Blocks * uint64(st.Bsize)
	freeB := st.Bavail * uint64(st.Bsize)
	if totalB > freeB {
		usedB = totalB - freeB
	}
	return
}

func load1() float64 {
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	var v float64
	fmt.Sscanf(string(b), "%f", &v)
	return v
}

func uptimeS() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	var v float64
	fmt.Sscanf(string(b), "%f", &v)
	return int64(v)
}

// collectSysInfo 组 SysInfo protobuf payload
func collectSysInfo() []byte {
	statMu.Lock()
	defer statMu.Unlock()

	busy, total := cpuSample()
	rx, tx := netSample()
	now := time.Now()

	var cpuPct float64
	if !prevCpuAt.IsZero() && total > prevCpuTotal {
		dt := now.Sub(prevCpuAt).Seconds()
		_ = dt // jiffies 差值即百分比，无需除以时间
		cpuPct = float64(busy-prevCpuBusy) / float64(total-prevCpuTotal) * 100
	}
	prevCpuBusy, prevCpuTotal, prevCpuAt = busy, total, now

	var rxBps, txBps uint64
	if !prevNetAt.IsZero() {
		dt := now.Sub(prevNetAt).Seconds()
		if dt > 0 {
			rxBps = uint64(float64(rx-prevNetRx) / dt)
			txBps = uint64(float64(tx-prevNetTx) / dt)
		}
	}
	prevNetRx, prevNetTx, prevNetAt = rx, tx, now

	mt, mu, su := memInfo()
	du, dtl := diskStat()

	var w pbw
	w.dbl(1, cpuPct)
	w.dbl(2, load1())
	w.varint(3, mt)
	w.varint(4, mu)
	w.varint(5, su)
	w.varint(6, du)
	w.varint(7, dtl)
	w.varint(8, rxBps)
	w.varint(9, txBps)
	w.varint(10, uint64(uptimeS()))
	return w.b
}

// ---------- 进程表 ----------
var (
	prevProc   = map[int]procTimes{}
	prevProcAt time.Time
	procMu     sync.Mutex
	// clkTck：sysconf(_SC_CLK_TCK)，Go 无标准 API；Linux 用户态几乎恒为 100
	clkTck = 100
	// pageSizeKb：sysconf(_SC_PAGESIZE)，取内核实际页大小（大页/ARM64 可能非 4K）
	pageSizeKb = int64(os.Getpagesize() / 1024)
)

type procTimes struct{ utime, stime uint64 }

func procList() []Proc {
	procMu.Lock()
	defer procMu.Unlock()

	totalKb, _, _ := memInfo()
	now := time.Now()
	dt := now.Sub(prevProcAt).Seconds()

	entries, _ := filepath.Glob("/proc/[0-9]*/stat")
	cur := map[int]procTimes{}
	out := make([]Proc, 0, len(entries))

	for _, statPath := range entries {
		b, err := os.ReadFile(statPath)
		if err != nil {
			continue
		}
		// /proc/pid/stat：pid (comm) state ... utime(14) stime(15) rss(24)
		i := strings.LastIndexByte(string(b), ')')
		if i < 0 {
			continue
		}
		head := string(b[:i])
		pid, _ := strconv.Atoi(strings.Fields(head)[0])
		comm := head[strings.IndexByte(head, '(')+1:]
		tail := strings.Fields(string(b[i+2:]))
		if len(tail) < 22 {
			continue
		}
		utime, _ := strconv.ParseUint(tail[11], 10, 64)
		stime, _ := strconv.ParseUint(tail[12], 10, 64)
		rssPages, _ := strconv.ParseInt(tail[21], 10, 64)

		var cpuPct float64
		if dt > 0 {
			if prev, ok := prevProc[pid]; ok {
				dj := float64(utime+stime - prev.utime - prev.stime)
				cpuPct = dj / float64(clkTck) / dt * 100
			}
		}
		cur[pid] = procTimes{utime, stime}

		user := uidName(statPath)
		cmdline := readCmdline(pid)

		rssKb := uint64(0)
		if rssPages > 0 {
			rssKb = uint64(rssPages) * uint64(pageSizeKb)
		}
		var memPct float64
		if totalKb > 0 {
			memPct = float64(rssKb) / float64(totalKb) * 100
		}
		out = append(out, Proc{
			Pid: int32(pid), User: user, Comm: comm,
			CpuPct: cpuPct, MemPct: memPct, RssKb: rssKb,
			Cmdline: cmdline, FdCount: countFd(pid),
		})
	}
	prevProc, prevProcAt = cur, now
	return out
}

func uidName(statPath string) string {
	fi, err := os.Stat(statPath)
	if err != nil {
		return ""
	}
	uid := fi.Sys().(*syscall.Stat_t).Uid
	// 轻量：查 /etc/passwd 一次缓存
	return uidToName(int(uid))
}

var uidCache = struct {
	sync.Once
	m map[int]string
}{m: map[int]string{}}

func uidToName(uid int) string {
	uidCache.Once.Do(func() {
		f, err := os.Open("/etc/passwd")
		if err != nil {
			return
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			p := strings.Split(sc.Text(), ":")
			if len(p) >= 3 {
				if u, err := strconv.Atoi(p[2]); err == nil {
					uidCache.m[u] = p[0]
				}
			}
		}
	})
	if n, ok := uidCache.m[uid]; ok {
		return n
	}
	return strconv.Itoa(uid)
}

func readCmdline(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil || len(b) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
}

func countFd(pid int) uint32 {
	fdPath := fmt.Sprintf("/proc/%d/fd", pid)
	entries, err := filepath.Glob(fdPath + "/*")
	if err != nil {
		return 0
	}
	return uint32(len(entries))
}

// ---------- 消息编码 ----------
type Proc struct {
	Pid     int32
	User    string
	Comm    string
	CpuPct  float64
	MemPct  float64
	RssKb   uint64
	Cmdline string
	FdCount uint32
}

func encodeProcList() []byte {
	var outer pbw
	for _, p := range procList() {
		var w pbw
		w.varint(1, uint64(p.Pid))
		w.str(2, p.User)
		w.str(3, p.Comm)
		w.dbl(4, p.CpuPct)
		w.dbl(5, p.MemPct)
		w.varint(6, p.RssKb)
		w.str(7, p.Cmdline)
		w.varint(8, uint64(p.FdCount))
		outer.sub(1, w.b)
	}
	return outer.b
}

func doProcKill(pid, sig int32) (bool, string) {
	allowed := map[int32]bool{2: true, 9: true, 15: true, 18: true, 19: true}
	if pid <= 1 {
		return false, "refuse pid<=1"
	}
	if int(pid) == os.Getpid() {
		return false, "refuse self"
	}
	if !allowed[sig] {
		return false, "signal not allowed"
	}
	pr, err := os.FindProcess(int(pid))
	if err != nil {
		return false, err.Error()
	}
	if err := pr.Signal(syscall.Signal(sig)); err != nil {
		return false, err.Error()
	}
	return true, ""
}
