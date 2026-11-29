//go:build !linux

package main

// 非 Linux 无 auth.log 监视

func alertLoop(c *wsConn, key string, stop <-chan struct{}) {
	<-stop // 直接挂到断线
}
