package main

// 通用 RPC（msgRpc 0x20）分发：method + Entry{k,v} → {ok,err,kv,blob}
// blob 承载 JSON 结构化结果，面板原样透传前端。
//
// method 白名单（不在表内一律 nack）：
//   文件：file.list file.read file.read_chunk file.write file.write_chunk file.mkdir file.remove file.rename
//   证书：cert.deploy（写 cert/key + nginx reload）
//   服务：svc.status svc.action( start|stop|restart|reload|enable|disable )
//   cron：cron.list cron.add cron.del cron.toggle cron.run
//   防火墙：fw.list fw.add fw.del
//   docker：docker.ps docker.images docker.action docker.logs
//   nginx：nginx.test nginx.reload nginx.write_vhost
//   端口：port.list（/proc/net 解析监听端口+连接数）
//   内核：sysctl.get sysctl.set
//   fim：fim.scan（sha256 文件清单）
//   杂项：sys.df sys.uname pkg.list pkg.install pkg.remove

import (
	"encoding/json"
	"fmt"
	"strconv"
)

type rpcReq struct {
	method string
	args   map[string]string
}

type rpcResp struct {
	ok   bool
	err  string
	kv   [][2]string
	blob []byte
}

func (r *rpcResp) setBlob(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		r.err = err.Error()
		return
	}
	r.blob = b
}

func (r *rpcResp) kvSet(k, v string) { r.kv = append(r.kv, [2]string{k, v}) }

func decodeRpcReq(p []byte) rpcReq {
	r := &pbr{d: p}
	out := rpcReq{args: map[string]string{}}
	for {
		field, wire := r.next()
		if field == 0 {
			break
		}
		switch field {
		case 1:
			out.method = r.str()
		case 2:
			sub := &pbr{d: []byte(r.str())}
			var k, v string
			for {
				f2, w2 := sub.next()
				if f2 == 0 {
					break
				}
				switch f2 {
				case 1:
					k = sub.str()
				case 2:
					v = sub.str()
				default:
					sub.skip(w2)
				}
			}
			out.args[k] = v
		default:
			r.skip(wire)
		}
	}
	return out
}

// encodeTaskChunk 与平台无关放这里（非 linux 的 runTask 存根也用）
func encodeTaskChunk(data string, done bool, exitCode int) []byte {
	var w pbw
	if data != "" {
		w.str(1, data)
	}
	if done {
		w.boolean(2, true)
		w.varint(3, uint64(int64(exitCode)))
	}
	return w.b
}

func encodeRpcResp(r rpcResp) []byte {
	var w pbw
	w.boolean(1, r.ok)
	if r.err != "" {
		w.str(2, r.err)
	}
	for _, kv := range r.kv {
		var e pbw
		e.str(1, kv[0])
		e.str(2, kv[1])
		w.sub(3, e.b)
	}
	if len(r.blob) > 0 {
		w.str(4, string(r.blob))
	}
	return w.b
}

// rpcDispatch 不在白名单直接 nack——method 是面板可信通道过来的，
// 但仍按白名单防呆（agent 可能被复用/误连）。
func rpcDispatch(q rpcReq) rpcResp {
	r := rpcResp{ok: true}
	var err error
	switch q.method {
	// ---- 文件 ----
	case "file.list":
		err = fileList(&r, q.args["path"])
	case "file.read":
		err = fileRead(&r, q.args["path"])
	case "file.read_chunk":
		off, _ := strconv.Atoi(q.args["offset"])
		size, _ := strconv.Atoi(q.args["size"])
		err = fileReadChunk(&r, q.args["path"], int64(off), int64(size))
	case "cert.deploy":
		err = certDeploy(&r, q.args["name"], q.args["cert"],
			q.args["key"], q.args["reload"] == "1")
	case "file.write":
		err = fileWrite(q.args["path"], q.args["content"])
	case "file.write_chunk":
		off, _ := strconv.Atoi(q.args["offset"])
		err = fileWriteChunk(&r, q.args["path"], q.args["data"],
			int64(off))
	case "file.mkdir":
		err = fileMkdir(q.args["path"])
	case "file.remove":
		err = fileRemove(q.args["path"])
	case "file.rename":
		err = fileRename(q.args["from"], q.args["to"])
	// ---- systemd ----
	case "svc.status":
		err = svcStatus(&r, q.args["name"])
	case "svc.action":
		err = svcAction(q.args["name"], q.args["action"])
	// ---- cron ----
	case "cron.list":
		err = cronList(&r)
	case "cron.add":
		err = cronAdd(q.args["spec"], q.args["cmd"])
	case "cron.del":
		err = cronDel(q.args["id"])
	case "cron.toggle":
		err = cronToggle(q.args["id"], q.args["on"] == "1")
	case "cron.run":
		err = cronRun(&r, q.args["id"])
	// ---- 防火墙 ----
	case "fw.list":
		err = fwList(&r)
	case "fw.add":
		err = fwAdd(q.args["proto"], q.args["port"], q.args["action"],
			q.args["source"])
	case "fw.del":
		err = fwDel(q.args["num"])
	// ---- docker ----
	case "docker.ps":
		err = dockerPS(&r)
	case "docker.images":
		err = dockerImages(&r)
	case "docker.action":
		err = dockerAction(q.args["type"], q.args["op"], q.args["id"])
	case "docker.logs":
		err = dockerLogs(&r, q.args["id"], q.args["lines"])
	case "docker.exec":
		err = dockerExec(&r, q.args["id"], q.args["cmd"])
	// ---- 端口/内核 ----
	case "port.list":
		err = portList(&r)
	case "sysctl.get":
		err = sysctlGet(&r, q.args["name"])
	case "sysctl.set":
		err = sysctlSet(q.args["name"], q.args["value"])
	// ---- fim ----
	case "fim.scan":
		err = fimScan(&r, q.args["path"])
	// ---- nginx ----
	case "nginx.test":
		err = nginxTest(&r)
	case "nginx.reload":
		err = nginxReload(&r)
	case "nginx.write_vhost":
		err = nginxWriteVhost(q.args["name"], q.args["content"])
	// ---- 杂项 ----
	case "sys.df":
		err = sysDf(&r)
	case "sys.uname":
		err = sysUname(&r)
	case "pkg.list":
		err = pkgList(&r)
	case "pkg.install":
		err = pkgInstall(&r, q.args["name"])
	case "pkg.remove":
		err = pkgRemove(&r, q.args["name"])
	default:
		err = fmt.Errorf("unknown method: %s", q.method)
	}
	if err != nil {
		r.ok = false
		r.err = err.Error()
	}
	return r
}
