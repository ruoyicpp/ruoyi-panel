//go:build linux

package main

// TaskRun 流式 shell：/bin/sh -c 起进程，stdout+stderr 合并按片
// 回 TaskChunk(seq=req seq)，进程退出回最后一帧 done=true+exit_code。

import (
	"bufio"
	"os/exec"
	"syscall"
	"time"
)

// field3 nosandbox：1=白名单裸跑（ops 通道），0/缺省=Landlock 沙箱
func decodeTaskRunReq(p []byte) (cmd string, timeoutSec int, nosandbox bool) {
	r := &pbr{d: p}
	for {
		field, wire := r.next()
		if field == 0 {
			break
		}
		switch field {
		case 1:
			cmd = r.str()
		case 2:
			timeoutSec = int(r.varint())
		case 3:
			nosandbox = r.varint() != 0
		default:
			r.skip(wire)
		}
	}
	return
}

// runTask 异步跑 cmd 并把输出分片发回（seq=req seq）。
// timeoutSec=0 用默认 300s。
func runTask(c *wsConn, reqSeq uint64, payload []byte, key string) {
	cmd, timeoutSec, nosandbox := decodeTaskRunReq(payload)
	if timeoutSec <= 0 {
		timeoutSec = 300
	}
	send := func(data string, done bool, code int) {
		c.writeMsg(wsOpBinary, encodeFrame(msgTaskChunk, reqSeq,
			flagResp, encodeTaskChunk(data, done, code), key))
	}

	proc := taskCommand(cmd, nosandbox)
	stdout, err := proc.StdoutPipe()
	if err != nil {
		send("", true, 127)
		return
	}
	proc.Stderr = proc.Stdout // 合并到 stdout
	if err := proc.Start(); err != nil {
		send(err.Error()+"\n", true, 127)
		return
	}

	// 读输出分片发回（行粒度）；readDone 用于收尾同步，
	// 保证 done 帧一定排在最后一片输出之后
	readDone := make(chan struct{})
	safeGo(func() {
		defer close(readDone)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64*1024), 512*1024)
		var batch []byte
		last := time.Now()
		flush := func() {
			if len(batch) > 0 {
				send(string(batch), false, 0)
				batch = batch[:0]
			}
			last = time.Now()
		}
		for sc.Scan() {
			batch = append(batch, sc.Bytes()...)
			batch = append(batch, '\n')
			// ≥4KB 或 ≥200ms 就发一片
			if len(batch) >= 4096 || time.Since(last) > 200*time.Millisecond {
				flush()
			}
		}
		flush()
	})

	// 超时看门狗：到点直接 Kill。不再读 proc.ProcessState——它与 Wait()
	// 写同一字段，是数据竞争（⑥）。
	watchdog := time.AfterFunc(time.Duration(timeoutSec)*time.Second, func() {
		if proc.Process != nil {
			proc.Process.Kill()
		}
	})
	defer watchdog.Stop()

	err = proc.Wait()
	<-readDone // 等输出读完再发终帧，避免 chunk 与 done 乱序

	code := 0
	if err != nil {
		code = 1
		if ee, ok := err.(*exec.ExitError); ok {
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok {
				code = ws.ExitStatus()
				if code < 0 {
					code = 137 // 被信号杀
				}
			}
		}
	}
	send("", true, code)
}
