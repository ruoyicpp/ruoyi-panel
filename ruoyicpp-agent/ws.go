package main

// 极简 WebSocket 客户端（RFC6455 客户端侧）——替代 gorilla/websocket，
// agent 保持零第三方依赖：离线 go build 直接出单二进制。
//
// 覆盖：HTTP Upgrade 握手、二进制消息读写、客户端 mask、
// ping/pong/close 控制帧、分片消息重组。

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// sha1Sum 取字符串 sha1 → base64（WS Accept 键）
func sha1Sum(s string) string {
	h := sha1.Sum([]byte(s))
	return base64.StdEncoding.EncodeToString(h[:])
}

const (
	wsOpContinuation = 0x0
	wsOpText         = 0x1
	wsOpBinary       = 0x2
	wsOpClose        = 0x8
	wsOpPing         = 0x9
	wsOpPong         = 0xA
)

type wsConn struct {
	c        net.Conn
	br       *bufio.Reader
	wmu      sync.Mutex // 多 goroutine 并发写帧串行化
	uri      *url.URL
	isServer bool // lan 备用通道：收帧解 mask，发帧不 mask
}

// wsDial 建立 ws:// 或 wss:// 连接并完成 Upgrade 握手。
// certFile/keyFile 非空时带上客户端证书（mTLS 双向认证，二期）。
func wsDial(rawURL string, insecure bool,
	certFile, keyFile string, timeout time.Duration) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("bad url: %w", err)
	}
	host := u.Host
	port := u.Port()
	var conn net.Conn
	switch u.Scheme {
	case "wss", "https":
		if port == "" {
			host += ":443"
		}
		cfg := &tls.Config{InsecureSkipVerify: insecure} //nolint:gosec
		if certFile != "" && keyFile != "" {
			cert, err := tls.LoadX509KeyPair(certFile, keyFile)
			if err != nil {
				return nil, fmt.Errorf("client cert: %w", err)
			}
			cfg.Certificates = []tls.Certificate{cert}
		}
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: timeout},
			"tcp", host, cfg)
	case "ws", "http":
		if port == "" {
			host += ":80"
		}
		conn, err = net.DialTimeout("tcp", host, timeout)
	default:
		return nil, fmt.Errorf("scheme must be ws/wss, got %q", u.Scheme)
	}
	if err != nil {
		return nil, err
	}

	key := make([]byte, 16)
	rand.Read(key)
	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	req := fmt.Sprintf("GET %s HTTP/1.1\r\nHost: %s\r\n"+
		"Upgrade: websocket\r\nConnection: Upgrade\r\n"+
		"Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n",
		path, u.Host, base64.StdEncoding.EncodeToString(key))
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}

	conn.SetReadDeadline(time.Now().Add(timeout))
	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("handshake read: %w", err)
	}
	if !strings.Contains(status, "101") {
		conn.Close()
		return nil, fmt.Errorf("upgrade refused: %s", strings.TrimSpace(status))
	}
	// 吃掉剩余响应头
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return nil, err
		}
		if line == "\r\n" {
			break
		}
	}
	conn.SetReadDeadline(time.Time{})
	return &wsConn{c: conn, br: br, uri: u}, nil
}

// writeMsg 发送单帧（opcode + payload），客户端必须 mask。
func (w *wsConn) writeMsg(op byte, payload []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	var hdr [14]byte
	n := 0
	hdr[n] = 0x80 | op // FIN + opcode
	n++
	mask := byte(0x80)
	if w.isServer {
		mask = 0 // 服务器帧不 mask
	}
	switch {
	case len(payload) < 126:
		hdr[n] = mask | byte(len(payload))
		n++
	case len(payload) <= 0xFFFF:
		hdr[n] = mask | 126
		n++
		binary.BigEndian.PutUint16(hdr[n:], uint16(len(payload)))
		n += 2
	default:
		hdr[n] = mask | 127
		n++
		binary.BigEndian.PutUint64(hdr[n:], uint64(len(payload)))
		n += 8
	}
	var mk [4]byte
	out := payload
	if !w.isServer {
		// 客户端必须 mask：写 4B key + 异或 payload
		rand.Read(mk[:])
		copy(hdr[n:], mk[:])
		n += 4
		masked := make([]byte, len(payload))
		for i, b := range payload {
			masked[i] = b ^ mk[i%4]
		}
		out = masked
	}
	if _, err := w.c.Write(hdr[:n]); err != nil {
		return err
	}
	_, err := w.c.Write(out)
	return err
}

// readMsg 读一条完整消息（重组分片）；自动应答 ping、遇 close 返回 io.EOF。
// 返回 opcode（Binary/Text）。
func (w *wsConn) readMsg() (byte, []byte, error) {
	var msg []byte
	var firstOp byte
	for {
		op, fin, payload, err := w.readFrame()
		if err != nil {
			return 0, nil, err
		}
		switch op {
		case wsOpPing:
			w.writeMsg(wsOpPong, payload)
			continue
		case wsOpPong:
			continue
		case wsOpClose:
			w.writeMsg(wsOpClose, nil)
			return 0, nil, io.EOF
		}
		if firstOp == 0 {
			firstOp = op
		}
		msg = append(msg, payload...)
		if fin {
			return firstOp, msg, nil
		}
	}
}

func (w *wsConn) readFrame() (op byte, fin bool, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(w.br, h[:]); err != nil {
		return
	}
	fin = h[0]&0x80 != 0
	op = h[0] & 0x0F
	masked := h[1]&0x80 != 0
	ln := uint64(h[1] & 0x7F)
	switch ln {
	case 126:
		var e [2]byte
		if _, err = io.ReadFull(w.br, e[:]); err != nil {
			return
		}
		ln = uint64(binary.BigEndian.Uint16(e[:]))
	case 127:
		var e [8]byte
		if _, err = io.ReadFull(w.br, e[:]); err != nil {
			return
		}
		ln = binary.BigEndian.Uint64(e[:])
	}
	if ln > maxPayload {
		err = errors.New("ws frame too large")
		return
	}
	var mk [4]byte
	if masked {
		if _, err = io.ReadFull(w.br, mk[:]); err != nil {
			return
		}
	}
	payload = make([]byte, ln)
	if _, err = io.ReadFull(w.br, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= mk[i%4]
		}
	}
	return
}

func (w *wsConn) close() { w.c.Close() }

// wsAccept 服务端侧握手：读请求行+头，校验 Upgrade，回 101。
// 内网备用通道用——面板反连 agent:9999。
func wsAccept(conn net.Conn) (*wsConn, error) {
	br := bufio.NewReader(conn)
	line, err := br.ReadString('\n')
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(line, "GET ") {
		return nil, errors.New("not a GET")
	}
	var key, upgrade string
	for {
		h, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if h == "\r\n" {
			break
		}
		parts := strings.SplitN(h, ":", 2)
		if len(parts) != 2 {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		switch name {
		case "sec-websocket-key":
			key = val
		case "upgrade":
			upgrade = strings.ToLower(val)
		}
	}
	if upgrade != "websocket" || key == "" {
		return nil, errors.New("bad ws handshake")
	}
	// Accept = base64(sha1(key + magicGUID))
	sha := sha1Sum(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11")
	resp := "HTTP/1.1 101 Switching Protocols\r\n" +
		"Upgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + sha + "\r\n\r\n"
	if _, err := conn.Write([]byte(resp)); err != nil {
		return nil, err
	}
	return &wsConn{c: conn, br: br, isServer: true}, nil
}
