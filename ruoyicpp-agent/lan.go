package main

// 备用内网通道（二期）：-lan 开启后 agent 监听 -lan-addr（默认 127.0.0.1:9999），
// 面板反连进来走同一套 AGEN 协议。
// 安全：agent 不会把含明文 token 的 Hello 交给未认证对端——建连后先要求对端发一帧
// 用 token 签名的 msgLanAuth，验签通过才继续；仅内网/手工开启，公网节点不要绑 0.0.0.0。

import (
	"errors"
	"fmt"
	"log"
	"net"
	"time"
)

func lanListen(addr string) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Printf("lan listen %s: %v (备用通道禁用)", addr, err)
		return
	}
	log.Printf("lan backup channel on %s", addr)
	for {
		conn, err := ln.Accept()
		if err != nil {
			continue
		}
		go lanServe(conn)
	}
}

func lanServe(conn net.Conn) {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(15 * time.Second))
	c, err := wsAccept(conn)
	if err != nil {
		log.Printf("lan accept %s: %v", conn.RemoteAddr(), err)
		return
	}
	// 预认证：对端须先出示 HMAC(token) 签名的 msgLanAuth，未通过前不发 Hello
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := lanPreAuth(c); err != nil {
		log.Printf("lan pre-auth %s rejected: %v", conn.RemoteAddr(), err)
		return
	}
	conn.SetDeadline(time.Time{}) // 预认证通过去掉截止
	log.Printf("lan session from %s", conn.RemoteAddr())

	// 与主通道同一套：agent 先 Hello 认证，之后共享会话循环
	if err := runSession(c); err != nil {
		log.Printf("lan session %s closed: %v", conn.RemoteAddr(), err)
	}
}

// lanPreAuth 读取并校验首帧：必须是验签通过的 msgLanAuth（对端用 token 签名）。
func lanPreAuth(c *wsConn) error {
	op, data, err := c.readMsg()
	if err != nil {
		return err
	}
	if op != wsOpBinary {
		return errors.New("non-binary first frame")
	}
	fs, rest, err := parseFrames(data, *token, true)
	if err != nil {
		return err
	}
	if len(rest) != 0 || len(fs) == 0 {
		return errors.New("incomplete frame")
	}
	if fs[0].msgType != msgLanAuth {
		return fmt.Errorf("unexpected msgType 0x%02x", fs[0].msgType)
	}
	return nil
}
