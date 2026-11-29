package main

// AGEN 帧格式黄金测试：锁定 22 字节帧头布局（与面板 services/AgenProto.cc
// 字节级一致）。回归点即曾经的 headerLen=25 / payloadLen 偏移错位 bug。

import (
	"bytes"
	"encoding/hex"
	"testing"
)

// 黄金帧（key 为空 → 走 NOHMAC 分支，输出确定）：
//
//	MsgType=Ping(0x02) Seq=0x0102030405060708 Flags=REQ|PROTOBUF|NOHMAC(0x31)
//	PayloadLen=2 Payload={0xAA,0xBB}，尾部 32B 全 0
//
// 布局：Magic4|Ver1|MsgType1|Seq8|Flags2|Rsvd2|Len4|Payload2|HMAC32 = 56B
const goldenHex = "4147454e" + "01" + "02" + "0102030405060708" + "0031" + "0000" + "00000002" +
	"aabb" +
	"0000000000000000000000000000000000000000000000000000000000000000"

func TestEncodeGolden(t *testing.T) {
	want, err := hex.DecodeString(goldenHex)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != headerLen+2+hmacLen {
		t.Fatalf("golden len=%d, header+payload+hmac=%d", len(want), headerLen+2+hmacLen)
	}
	got := encodeFrame(msgPing, 0x0102030405060708, flagReq, []byte{0xAA, 0xBB}, "")
	if !bytes.Equal(got, want) {
		t.Fatalf("encode mismatch\n got=%x\nwant=%x", got, want)
	}
}

func TestParseGolden(t *testing.T) {
	buf, _ := hex.DecodeString(goldenHex)
	fs, rest, err := parseFrames(buf, "", true)
	if err != nil {
		t.Fatalf("parse err: %v", err)
	}
	if len(fs) != 1 || len(rest) != 0 {
		t.Fatalf("want 1 frame + empty rest, got n=%d rest=%d", len(fs), len(rest))
	}
	f := fs[0]
	if f.msgType != msgPing || f.seq != 0x0102030405060708 ||
		f.flags != flagReq|flagProto|flagNoHmac || !bytes.Equal(f.payload, []byte{0xAA, 0xBB}) {
		t.Fatalf("bad frame: %+v", f)
	}
}

// 带 HMAC 往返一致；篡改 payload 必须验签失败
func TestRoundTripHMAC(t *testing.T) {
	key := "nk_test"
	raw := encodeFrame(msgTaskChunk, 7, flagResp, []byte("hello"), key)
	fs, _, err := parseFrames(raw, key, true)
	if err != nil || len(fs) != 1 {
		t.Fatalf("round trip: err=%v n=%d", err, len(fs))
	}
	if fs[0].seq != 7 || string(fs[0].payload) != "hello" {
		t.Fatalf("bad round trip: %+v", fs[0])
	}
	raw[len(raw)-hmacLen-1] ^= 0xFF // 改 payload 末字节
	if _, _, err := parseFrames(raw, key, true); err == nil {
		t.Fatal("tampered frame accepted")
	}
}

// 粘包一次解析出两帧；半帧时 rest 保留待续
func TestStickyAndPartial(t *testing.T) {
	a := encodeFrame(msgPing, 1, flagReq, nil, "k")
	b := encodeFrame(msgPong, 2, flagResp, []byte{1}, "k")
	fs, rest, err := parseFrames(append(append([]byte{}, a...), b...), "k", true)
	if err != nil || len(fs) != 2 || len(rest) != 0 {
		t.Fatalf("sticky: err=%v n=%d rest=%d", err, len(fs), len(rest))
	}
	if len(a) < 20 {
		t.Fatalf("frame too short: %d", len(a))
	}
	fs2, rest2, err := parseFrames(a[:20], "k", true)
	if err != nil || len(fs2) != 0 || len(rest2) != 20 {
		t.Fatalf("partial: err=%v n=%d rest=%d", err, len(fs2), len(rest2))
	}
}

// NOHMAC 位仅允许 Hello：非 Hello 帧置位必须被拒（防对端置位绕过验签）
func TestNoHmacOnlyForHello(t *testing.T) {
	key := "nk_test"
	// 伪造：非 Hello 帧（key 空 → 自动置 NOHMAC）必须拒收
	raw := encodeFrame(msgRpc, 9, flagResp, []byte("x"), "")
	if fs, _, err := parseFrames(raw, key, true); err == nil || len(fs) != 0 {
		t.Fatalf("nohmac non-hello accepted: err=%v n=%d", err, len(fs))
	}
	// 合法：Hello 带 NOHMAC（首帧交 token）应放行
	hello := encodeFrame(msgHello, 1, flagReq, []byte("tok"), "")
	if fs, _, err := parseFrames(hello, key, true); err != nil || len(fs) != 1 {
		t.Fatalf("nohmac hello rejected: err=%v n=%d", err, len(fs))
	}
}

// 备用通道预认证：对端用 token 签名的 msgLanAuth 帧应验签通过；
// key 错 / 该帧置 NOHMAC 位（frame.go 会因非 Hello 拒收）必须失败。
func TestLanAuthFrame(t *testing.T) {
	key := "nk_node_token"
	raw := encodeFrame(msgLanAuth, 1, flagReq, []byte("agen-lan-auth"), key)
	fs, rest, err := parseFrames(raw, key, true)
	if err != nil || len(fs) != 1 || len(rest) != 0 {
		t.Fatalf("lan auth parse: err=%v n=%d rest=%d", err, len(fs), len(rest))
	}
	if fs[0].msgType != msgLanAuth {
		t.Fatalf("bad msgType 0x%02x", fs[0].msgType)
	}
	// 错误 token 验签必须失败
	if _, _, err := parseFrames(raw, "wrong", true); err == nil {
		t.Fatal("lan auth accepted with wrong key")
	}
	// LanAuth 不允许 NOHMAC（只有 Hello 可免签）
	if _, _, err := parseFrames(
		encodeFrame(msgLanAuth, 1, flagReq, nil, ""), key, true); err == nil {
		t.Fatal("nohmac lan auth accepted")
	}
}

// M6 重放防护：REQ seq 单调，重复/过旧必须拒；窗口内轻微乱序放行。
func TestReplayGuard(t *testing.T) {
	g := newReplayGuard()
	for _, s := range []uint64{1, 2, 3, 100} {
		if !g.accept(s) {
			t.Fatalf("fresh seq %d rejected", s)
		}
	}
	if g.accept(100) {
		t.Fatal("duplicate seq 100 accepted")
	}
	if g.accept(3) {
		t.Fatal("duplicate seq 3 accepted")
	}
	// 窗口内的未见过 seq 视为乱序，放行（仅一次）
	if !g.accept(99) {
		t.Fatal("in-window seq 99 rejected")
	}
	if g.accept(99) {
		t.Fatal("duplicate in-window seq 99 accepted")
	}
	// 把水位推高后，超出窗口的过旧 seq 必须拒（replay）
	if !g.accept(1 << 20) {
		t.Fatal("jump seq rejected")
	}
	if g.accept(1<<20 - g.window - 1) {
		t.Fatal("stale seq accepted")
	}
	if !g.accept(1<<20 + 1) {
		t.Fatal("next seq rejected")
	}
}
