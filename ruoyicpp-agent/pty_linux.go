//go:build linux

package main

// PTY 远程终端（零依赖版）：
//   open /dev/ptmx → TIOCSPTLCK 解锁 → TIOCGPTN 拿 pts 号 → open pts →
//   setsid + TIOCSCTTY 起 shell，stderr/stdout/stdin 全部绑 slave。
//   主 goroutine 读 master → PtyData PUSH 回面板；
//   面板 PtyData PUSH → 写 master；PtyClose → kill + close。
// 会话表 map[reqSeq]*ptySession，多终端并发互不干扰。

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	ioctlTIOCSPTLCK = 0x40045431 // unlock ptmx
	ioctlTIOCGPTN   = 0x80045430 // get pts number
	ioctlTIOCSWINSZ = 0x5414     // set window size
	ioctlTIOCSCTTY  = 0x540E     // become controlling tty
)

type winsize struct {
	rows, cols, x, y uint16
}

type ptySession struct {
	master *os.File
	cmd    *exec.Cmd
	done   chan struct{}
	once   sync.Once
}

var (
	ptyMu  sync.Mutex
	ptys   = map[uint64]*ptySession{}
	ptyCnt uint64
)

func ioctl(fd uintptr, req, arg uintptr) error {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if e != 0 {
		return e
	}
	return nil
}

func decodePtyOpenReq(p []byte) (cols, rows uint32, shell string) {
	r := &pbr{d: p}
	cols, rows = 120, 32
	shell = "/bin/bash"
	for {
		field, wire := r.next()
		if field == 0 {
			break
		}
		switch field {
		case 1:
			cols = uint32(r.varint())
		case 2:
			rows = uint32(r.varint())
		case 3:
			if s := r.str(); s != "" {
				shell = s
			}
		default:
			r.skip(wire)
		}
	}
	return
}

func ptyResize(reqSeq uint64, cols, rows uint32) {
	ptyMu.Lock()
	s, ok := ptys[reqSeq]
	ptyMu.Unlock()
	if !ok || s == nil {
		return
	}
	ws := winsize{rows: uint16(rows), cols: uint16(cols)}
	ioctl(s.master.Fd(), ioctlTIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
	// 通知前台进程组（SIGWINCH 由内核随 TIOCSWINSZ 发出）
	if s.cmd != nil && s.cmd.Process != nil {
		s.cmd.Process.Signal(syscall.SIGWINCH)
	}
}

func encodePtyDataFrame(data string) []byte {
	var w pbw
	w.str(1, data)
	return w.b
}

// ptyOpen 起会话，输出经 send(data) 回面板；返回错误则调用方回 Ack(false)
func ptyOpen(reqSeq uint64, payload []byte,
	send func(data string), onExit func()) error {
	cols, rows, shell := decodePtyOpenReq(payload)

	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	var unlock int32
	if err := ioctl(master.Fd(), ioctlTIOCSPTLCK,
		uintptr(unsafe.Pointer(&unlock))); err != nil {
		master.Close()
		return err
	}
	var ptsn uint32
	if err := ioctl(master.Fd(), ioctlTIOCGPTN,
		uintptr(unsafe.Pointer(&ptsn))); err != nil {
		master.Close()
		return err
	}
	// 设置窗口大小
	ws := winsize{rows: uint16(rows), cols: uint16(cols)}
	ioctl(master.Fd(), ioctlTIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))

	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", ptsn),
		os.O_RDWR, 0)
	if err != nil {
		master.Close()
		return err
	}

	cmd := exec.Command(shell)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		master.Close()
		slave.Close()
		return err
	}
	slave.Close() // 父进程不再需要 slave

	s := &ptySession{master: master, cmd: cmd, done: make(chan struct{})}
	ptyMu.Lock()
	ptys[reqSeq] = s
	ptyMu.Unlock()

	// master → 面板
	safeGo(func() {
		buf := make([]byte, 8192)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				send(string(buf[:n]))
			}
			if err != nil {
				break
			}
		}
	})

	// shell 退出 → 通知面板关流
	safeGo(func() {
		cmd.Wait()
		s.once.Do(func() {
			close(s.done)
			onExit()
		})
	})
	return nil
}

func ptyWrite(reqSeq uint64, data string) {
	ptyMu.Lock()
	s, ok := ptys[reqSeq]
	ptyMu.Unlock()
	if ok && s != nil {
		s.master.WriteString(data)
	}
}

func ptyClose(reqSeq uint64) {
	ptyMu.Lock()
	s, ok := ptys[reqSeq]
	if ok {
		delete(ptys, reqSeq)
	}
	ptyMu.Unlock()
	if !ok || s == nil {
		return
	}
	if s.cmd != nil && s.cmd.Process != nil {
		// 先 TERM 后 KILL
		s.cmd.Process.Signal(syscall.SIGTERM)
		safeGo(func() {
			time.Sleep(2 * time.Second)
			s.cmd.Process.Kill()
		})
	}
	s.master.Close()
}

// ptyCloseAll 断线清场
func ptyCloseAll() {
	ptyMu.Lock()
	ids := make([]uint64, 0, len(ptys))
	for id := range ptys {
		ids = append(ids, id)
	}
	ptyMu.Unlock()
	for _, id := range ids {
		ptyClose(id)
	}
}
