//go:build !linux

package main

// 非 Linux 存根：RPC/taskrun/pty 全部不支持（caps 不报，面板不显示入口）

import "errors"

var errNoPlatform = errors.New("not supported on this platform")

// rpc 方法存根（ops_linux.go 同名）
func fileList(r *rpcResp, path string) error          { return errNoPlatform }
func fileRead(r *rpcResp, path string) error          { return errNoPlatform }
func fileWrite(path, content string) error            { return errNoPlatform }
func fileMkdir(path string) error                     { return errNoPlatform }
func fileRemove(path string) error                    { return errNoPlatform }
func fileRename(from, to string) error                { return errNoPlatform }
func fileReadChunk(r *rpcResp, path string, offset, size int64) error {
	return errNoPlatform
}
func fileWriteChunk(r *rpcResp, path, b64 string, offset int64) error {
	return errNoPlatform
}
func certDeploy(r *rpcResp, name, cert, key string, reload bool) error {
	return errNoPlatform
}
func svcStatus(r *rpcResp, name string) error         { return errNoPlatform }
func svcAction(name, action string) error             { return errNoPlatform }
func cronList(r *rpcResp) error                       { return errNoPlatform }
func cronAdd(spec, cmd string) error                  { return errNoPlatform }
func cronDel(id string) error                         { return errNoPlatform }
func cronToggle(id string, on bool) error             { return errNoPlatform }
func cronRun(r *rpcResp, id string) error             { return errNoPlatform }
func fwList(r *rpcResp) error                         { return errNoPlatform }
func fwAdd(proto, port, action, source string) error  { return errNoPlatform }
func fwDel(num string) error                          { return errNoPlatform }
func dockerPS(r *rpcResp) error                       { return errNoPlatform }
func dockerImages(r *rpcResp) error                   { return errNoPlatform }
func dockerAction(typ, op, id string) error           { return errNoPlatform }
func dockerLogs(r *rpcResp, id, lines string) error   { return errNoPlatform }
func nginxTest(r *rpcResp) error                      { return errNoPlatform }
func nginxReload(r *rpcResp) error                    { return errNoPlatform }
func nginxWriteVhost(name, content string) error      { return errNoPlatform }
func sysDf(r *rpcResp) error                          { return errNoPlatform }
func sysUname(r *rpcResp) error                       { return errNoPlatform }
func pkgList(r *rpcResp) error                        { return errNoPlatform }
func pkgInstall(r *rpcResp, name string) error        { return errNoPlatform }
func pkgRemove(r *rpcResp, name string) error         { return errNoPlatform }
func portList(r *rpcResp) error                       { return errNoPlatform }
func sysctlGet(r *rpcResp, name string) error         { return errNoPlatform }
func sysctlSet(name, value string) error              { return errNoPlatform }
func dockerExec(r *rpcResp, id, cmd string) error     { return errNoPlatform }
func fimScan(r *rpcResp, path string) error           { return errNoPlatform }

// taskrun 存根
func runTask(c *wsConn, reqSeq uint64, payload []byte, key string) {
	c.writeMsg(wsOpBinary, encodeFrame(msgTaskChunk, reqSeq,
		flagResp, encodeTaskChunk("", true, 127), key))
}

// pty 存根
func ptyOpen(reqSeq uint64, payload []byte,
	send func(data string), onExit func()) error {
	return errNoPlatform
}
func ptyWrite(reqSeq uint64, data string)            {}
func ptyResize(reqSeq uint64, cols, rows uint32)     {}
func ptyClose(reqSeq uint64)                         {}
func ptyCloseAll()                                   {}
