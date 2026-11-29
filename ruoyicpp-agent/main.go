package main

// ruoyicpp Go agent：连面板 /ws/agen（wss），Hello 认证后跑主循环：
//   - 5s 推 SysInfo（Linux /proc）
//   - 响应 ProcList / ProcKill REQ
//   - 30s 心跳 Ping；断线指数退避重连
//
// 用法：
//   agent -server wss://面板:443/入口/ws/agen -token nk_xxx
//   agent -install        注册 systemd（Linux）常驻
//
// Windows：可编译可连接，caps 不含 sysinfo/proc（采集未实现）。

import (
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"time"
)

const version = "0.1.0"

const (
	capSysinfo = 1 << 0
	capProc    = 1 << 1
	capShell   = 1 << 2
	capOps     = 1 << 3 // rpc 白名单域（linux）
	capPty     = 1 << 6
)

var (
	serverURL  = flag.String("server", "", "wss://host[:port]/[入口/]ws/agen（必填）")
	token      = flag.String("token", "", "nk_ 节点 token（必填）")
	insecure   = flag.Bool("insecure", false, "跳过 TLS 证书校验（内网自签）")
	install    = flag.Bool("install", false, "注册 systemd 常驻（Linux）")
	uninstall  = flag.Bool("uninstall", false, "卸载 systemd 单元")
	pushEvery  = flag.Duration("push", 5*time.Second, "sysinfo 推送间隔")
	pingEvery  = flag.Duration("ping", 30*time.Second, "心跳间隔")
	fimWatch   = flag.Bool("fim", true, "inotify 监控关键系统文件（Linux）")
	clientCert = flag.String("cert", "", "mTLS 客户端证书 PEM（二期）")
	clientKey  = flag.String("key", "", "mTLS 客户端私钥 PEM（二期）")
	lanOn      = flag.Bool("lan", false, "启用内网备用通道（面板反连）")
	lanAddr    = flag.String("lan-addr", "127.0.0.1:9999",
		"备用通道监听地址（仅内网，勿绑 0.0.0.0）")
)

// reqSem 限制 RPC/TaskRun 并发 goroutine 数：每请求一 goroutine，慢操作
// （pkg.install/fim.scan）无上限会把 agent 打爆。满载时新请求 fast-fail 回错误帧。
var reqSem = make(chan struct{}, 32)

func acquireSem() bool {
	select {
	case reqSem <- struct{}{}:
		return true
	default:
		return false
	}
}

func releaseSem() { <-reqSem }

// safeGo 起一个带 panic 兜底的 goroutine——常驻 agent 不能被单个请求的
// panic 拖垮（读循环/PTY/TaskRun/告警监视等全部走它）。
func safeGo(fn func()) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("panic recovered: %v\n%s", r, debug.Stack())
			}
		}()
		fn()
	}()
}

func caps() uint64 {
	var c uint64
	if runtime.GOOS == "linux" {
		c = capSysinfo | capProc | capShell | capOps | capPty
	}
	return c
}

// encodeHello 组 Hello payload（agen.proto Hello）
func encodeHello() []byte {
	var w pbw
	w.str(1, *token)
	w.str(2, version)
	w.varint(3, caps())
	hn, _ := os.Hostname()
	w.str(4, hn)
	w.str(5, kernelRelease())
	mode := "token"
	if *clientCert != "" {
		mode = "mtls"
	}
	w.str(6, mode)
	return w.b
}

func main() {
	// TaskRun 沙箱重入：/proc/self/exe __sandbox /bin/sh -c cmd
	// 必须早于 flag.Parse——target argv 里的 -c/-x 会被 flag 吞
	if len(os.Args) > 1 && os.Args[1] == "__sandbox" {
		sandboxEntry() // linux: landlock+exec，不返回
	}

	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)

	// systemd 安装时 token 放在 0600 的 EnvironmentFile（AGEN_TOKEN），
	// 不写进 ExecStart，避免明文出现在 unit/命令行。这里做环境变量兜底。
	if *token == "" {
		if v := os.Getenv("AGEN_TOKEN"); v != "" {
			*token = v
		}
	}

	if *install {
		if err := installService(*serverURL, *token); err != nil {
			log.Fatalf("install: %v", err)
		}
		fmt.Println("installed: systemctl status ruoyicpp-agent")
		return
	}
	if *uninstall {
		if err := uninstallService(); err != nil {
			log.Fatalf("uninstall: %v", err)
		}
		fmt.Println("uninstalled")
		return
	}
	if *serverURL == "" || *token == "" {
		log.Fatal("-server and -token required")
	}
	if *lanOn {
		safeGo(func() { lanListen(*lanAddr) }) // 内网备用通道（面板反连）
	}

	backoff := time.Second
	for {
		connected, err := runOnce(*serverURL)
		log.Printf("disconnected: %v (retry in %v)", err, backoff)
		if connected {
			backoff = time.Second // 成功建过连，退避复位
		}
		time.Sleep(backoff)
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func runOnce(raw string) (connected bool, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return false, fmt.Errorf("bad server url: %w", err)
	}
	c, err := wsDial(raw, *insecure, *clientCert, *clientKey,
		10*time.Second)
	if err != nil {
		return false, fmt.Errorf("dial: %w", err)
	}
	log.Printf("connected %s", u)
	return true, runSession(c)
}

// runSession 会话主循环——主通道（wsDial 客户端）和
// lan 备用通道（wsAccept 服务端）共用：
//
//	agent 先 Hello（客户端无 HMAC），之后帧按 token 验签
func runSession(c *wsConn) error {
	defer c.close()
	defer ptyCloseAll() // 断线清掉所有 PTY 会话

	// Hello（无 HMAC——token 就是密钥，此刻服务端还没拿到）
	hello := encodeFrame(msgHello, 1, flagReq, encodeHello(), "")
	if err := c.writeMsg(wsOpBinary, hello); err != nil {
		return fmt.Errorf("hello: %w", err)
	}

	var (
		seq   uint64 = 2
		rxBuf        = newRingBuf()
		rpl          = newReplayGuard() // M6 重放防护：REQ seq 单调
	)

	// 读循环
	errCh := make(chan error, 1)
	safeGo(func() {
		for {
			op, data, err := c.readMsg()
			if err != nil {
				errCh <- err
				return
			}
			if op != wsOpBinary {
				continue
			}
			rxBuf.put(data)
			fs, _, perr := parseFrames(rxBuf.bytes(), *token, true)
			rxBuf.reset()
			if perr != nil {
				errCh <- perr
				return
			}
			for _, f := range fs {
				// 仅校验 REQ（PUSH/RESP 合法复用旧 seq）
				if f.flags&flagReq != 0 && !rpl.accept(f.seq) {
					errCh <- fmt.Errorf("replayed/duplicate req seq %d", f.seq)
					return
				}
				if err := handleFrame(c, f, &seq); err != nil {
					errCh <- err
					return
				}
			}
		}
	})

	pingT := time.NewTicker(*pingEvery)
	defer pingT.Stop()
	// sysinfo 推送独立节拍——此前只在 ping tick(30s) 里顺带判断，
	// -push 小于 30s 时永远推不出（M1）
	pushInterval := *pushEvery
	if pushInterval <= 0 {
		pushInterval = 5 * time.Second
	}
	pushT := time.NewTicker(pushInterval)
	defer pushT.Stop()

	// 安全告警监视：auth.log SSH 爆破（linux；其他平台空转）
	stopAlert := make(chan struct{})
	defer close(stopAlert)
	safeGo(func() { alertLoop(c, *token, stopAlert) })
	if *fimWatch {
		safeGo(func() { fimWatchLoop(c, *token, stopAlert) }) // inotify FIM（linux）
	}

	pushSysInfo := func() error {
		if caps()&capSysinfo == 0 {
			return nil
		}
		push := encodeFrame(msgSysInfo, seq, flagPush, collectSysInfo(), *token)
		seq++
		return c.writeMsg(wsOpBinary, push)
	}
	if err := pushSysInfo(); err != nil { // 建连即推一帧
		return err
	}

	for {
		select {
		case err := <-errCh:
			return err
		case <-pingT.C:
			ping := encodeFrame(msgPing, seq, flagReq, nil, *token)
			seq++
			if err := c.writeMsg(wsOpBinary, ping); err != nil {
				return err
			}
		case <-pushT.C:
			if err := pushSysInfo(); err != nil {
				return err
			}
		}
	}
}

func handleFrame(c *wsConn, f frame, seq *uint64) error {
	switch f.msgType {
	case msgPing:
		return c.writeMsg(wsOpBinary,
			encodeFrame(msgPong, f.seq, flagResp, nil, *token))
	case msgPong:
		return nil
	case msgHello: // HelloAck
		r := &pbr{d: f.payload}
		for {
			field, wire := r.next()
			if field == 0 {
				break
			}
			if field == 1 && wire == 2 {
				log.Printf("hello ack: node=%s", r.str())
			} else {
				r.skip(wire)
			}
		}
		return nil
	case msgProcList:
		payload := encodeProcList()
		return c.writeMsg(wsOpBinary,
			encodeFrame(msgProcList, f.seq, flagResp, payload, *token))
	case msgProcKill:
		pid, sig := decodeProcKillReq(f.payload)
		ok, errStr := doProcKill(pid, sig)
		return c.writeMsg(wsOpBinary,
			encodeFrame(msgProcKill, f.seq, flagResp,
				encodeAck(ok, errStr), *token))

	case msgRpc:
		// 异步执行——pkg.install/fim.scan 等慢操作不阻塞读循环；
		// 并发闸满载时 fast-fail，避免 goroutine 无上限堆积
		if !acquireSem() {
			return c.writeMsg(wsOpBinary, encodeFrame(msgRpc, f.seq,
				flagResp, encodeRpcResp(rpcResp{
					ok: false, err: "agent busy: too many rpc"}),
				*token))
		}
		safeGo(func() {
			defer releaseSem()
			resp := rpcDispatch(decodeRpcReq(f.payload))
			c.writeMsg(wsOpBinary,
				encodeFrame(msgRpc, f.seq, flagResp,
					encodeRpcResp(resp), *token))
		})
		return nil

	case msgTaskRun:
		// 异步跑——runTask 内部按片回 TaskChunk(seq=f.seq)
		if !acquireSem() {
			return c.writeMsg(wsOpBinary, encodeFrame(msgTaskChunk,
				f.seq, flagResp,
				encodeTaskChunk("agent busy: too many tasks\n", true, 127),
				*token))
		}
		safeGo(func() {
			defer releaseSem()
			runTask(c, f.seq, f.payload, *token)
		})
		return nil

	case msgPtyOpen:
		send := func(data string) {
			c.writeMsg(wsOpBinary, encodeFrame(msgPtyData, f.seq,
				flagResp, encodePtyDataFrame(data), *token))
		}
		onExit := func() {
			c.writeMsg(wsOpBinary, encodeFrame(msgPtyClose, f.seq,
				flagResp, nil, *token))
		}
		if err := ptyOpen(f.seq, f.payload, send, onExit); err != nil {
			return c.writeMsg(wsOpBinary,
				encodeFrame(msgPtyClose, f.seq, flagResp,
					encodeAck(false, err.Error()), *token))
		}
		return nil
	case msgPtyData:
		data, cols, rows := decodePtyIn(f.payload)
		if cols > 0 && rows > 0 {
			ptyResize(f.seq, cols, rows)
		}
		if data != "" {
			ptyWrite(f.seq, data)
		}
		return nil
	case msgPtyClose:
		ptyClose(f.seq)
		return nil

	default:
		log.Printf("unhandled msgType=0x%02x", f.msgType)
		return nil
	}
}

// PtyData 入站解码：data=1 cols=2 rows=3（cols/rows 非 0 = resize）
func decodePtyIn(p []byte) (data string, cols, rows uint32) {
	r := &pbr{d: p}
	for {
		field, wire := r.next()
		if field == 0 {
			break
		}
		switch field {
		case 1:
			data = r.str()
		case 2:
			cols = uint32(r.varint())
		case 3:
			rows = uint32(r.varint())
		default:
			r.skip(wire)
		}
	}
	return
}

func decodeProcKillReq(p []byte) (pid, sig int32) {
	r := &pbr{d: p}
	for {
		field, wire := r.next()
		if field == 0 {
			break
		}
		switch field {
		case 1:
			pid = int32(r.varint())
		case 2:
			sig = int32(r.varint())
		default:
			r.skip(wire)
		}
	}
	return
}

func encodeAck(ok bool, errStr string) []byte {
	var w pbw
	w.boolean(1, ok)
	if errStr != "" {
		w.str(2, errStr)
	}
	return w.b
}
