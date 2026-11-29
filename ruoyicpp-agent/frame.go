package main

// AGEN 帧编解码（与面板 services/AgenProto.cc 对齐）
// 帧：Magic"AGEN"(4) Ver(1) MsgType(1) Seq(BE u64) Flags(2) Rsvd(2)
//     PayloadLen(BE u32) | Payload | HMAC-SHA256(header+payload)(32)
// 帧头固定 22 字节；payloadLen 恒在 [headerLen-4, headerLen)

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
)

const (
	msgHello    = 0x01
	msgPing     = 0x02
	msgPong     = 0x03
	msgLanAuth  = 0x04 // 内网备用通道预认证：对端须先用 token 签名，agent 才发 Hello
	msgSysInfo  = 0x10
	msgProcList = 0x11
	msgProcKill = 0x12
	msgAlert    = 0x13 // agent→panel 安全告警 PUSH

	msgTaskChunk = 0x1E // agent→panel 流式输出（seq=req seq）
	msgTaskRun   = 0x1F // panel→agent 远程 shell
	msgRpc       = 0x20 // 通用 RPC：文件/服务/cron/防火墙/docker/nginx
	msgPtyOpen   = 0x70
	msgPtyData   = 0x71 // 双向：panel→agent 输入；agent→panel 输出
	msgPtyClose  = 0x72

	flagReq    = 1 << 0
	flagResp   = 1 << 1
	flagPush   = 1 << 2
	flagGzip   = 1 << 3
	flagProto  = 1 << 4
	flagNoHmac = 1 << 5

	// 帧头：Magic(4)+Ver(1)+MsgType(1)+Seq(8)+Flags(2)+Rsvd(2)+PayloadLen(4)=22
	headerLen  = 22
	hmacLen    = 32
	maxPayload = 16 << 20
)

type frame struct {
	msgType byte
	seq     uint64
	flags   uint16
	payload []byte
}

func encodeFrame(msgType byte, seq uint64, flags uint16, payload []byte, key string) []byte {
	fl := flags | flagProto
	if key == "" {
		fl |= flagNoHmac
	}
	var b bytes.Buffer
	b.Grow(headerLen + len(payload) + hmacLen)
	b.WriteString("AGEN")
	b.WriteByte(1)
	b.WriteByte(msgType)
	binary.Write(&b, binary.BigEndian, seq)
	binary.Write(&b, binary.BigEndian, fl)
	b.Write([]byte{0, 0})
	binary.Write(&b, binary.BigEndian, uint32(len(payload)))
	b.Write(payload)
	body := b.Bytes()
	if key == "" {
		b.Write(make([]byte, hmacLen))
	} else {
		m := hmac.New(sha256.New, []byte(key))
		m.Write(body)
		b.Write(m.Sum(nil))
	}
	return b.Bytes()
}

// parseFrames 从 buf 切完整帧；verify 时校验 HMAC，坏帧返回 error。
func parseFrames(buf []byte, key string, verify bool) (out []frame, rest []byte, err error) {
	for {
		if len(buf) < headerLen+hmacLen {
			return out, buf, nil
		}
		if !bytes.Equal(buf[:4], []byte("AGEN")) {
			return nil, nil, errors.New("bad magic")
		}
		plen := binary.BigEndian.Uint32(buf[headerLen-4 : headerLen])
		if plen > maxPayload {
			return nil, nil, errors.New("payload too large")
		}
		total := headerLen + int(plen) + hmacLen
		if len(buf) < total {
			return out, buf, nil
		}
		flags := binary.BigEndian.Uint16(buf[14:16])
		noHmac := flags&flagNoHmac != 0
		// NOHMAC 仅允许 Hello（agent 建连首帧交 token，此刻服务端尚未拿到密钥）。
		// 其余帧一旦置 NOHMAC 位直接拒收——否则对端可置位跳过验签伪造 Rpc/TaskRun。
		if noHmac && buf[5] != msgHello {
			return nil, nil, errors.New("nohmac on non-hello frame")
		}
		if verify && !noHmac {
			m := hmac.New(sha256.New, []byte(key))
			m.Write(buf[:headerLen+int(plen)])
			if !hmac.Equal(m.Sum(nil), buf[headerLen+int(plen):total]) {
				return nil, nil, errors.New("bad hmac")
			}
		}
		f := frame{
			msgType: buf[5],
			seq:     binary.BigEndian.Uint64(buf[6:14]),
			flags:   flags,
			payload: append([]byte(nil), buf[headerLen:headerLen+int(plen)]...),
		}
		out = append(out, f)
		buf = buf[total:]
	}
}

// replayGuard 重放防护：面板每连接用自增 sendSeq 发 REQ 帧
// （services/AgenHub.cc: s->sendSeq++），seq 单调递增。这里记录已见 REQ
// seq，拒绝重复帧与超出窗口的过旧帧。仅校验 REQ——PUSH/RESP 会合法复用旧
// seq（如 PtyClose 复用 Open 的 seq），不能拦。
type replayGuard struct {
	max    uint64
	window uint64
	seen   map[uint64]struct{}
}

func newReplayGuard() *replayGuard {
	return &replayGuard{window: 1024, seen: map[uint64]struct{}{}}
}

// accept 返回 false 表示该 seq 为重放（重复或过旧）。
func (g *replayGuard) accept(seq uint64) bool {
	if seq > g.max {
		// 推进水位并淘汰窗口外的旧记录
		for s := range g.seen {
			if seq-s > g.window {
				delete(g.seen, s)
			}
		}
		g.max = seq
	} else if g.max-seq > g.window {
		return false // 过旧
	} else if _, dup := g.seen[seq]; dup {
		return false // 已见
	}
	g.seen[seq] = struct{}{}
	return true
}
