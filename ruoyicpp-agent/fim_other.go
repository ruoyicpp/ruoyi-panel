//go:build !linux

package main

// 非 Linux 无 inotify——fim.watch 不可用

func fimWatchLoop(c *wsConn, key string, stop <-chan struct{}) {
	<-stop // 挂到断线
}
