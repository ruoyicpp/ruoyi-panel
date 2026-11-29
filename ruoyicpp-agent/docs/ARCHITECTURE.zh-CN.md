# ruoyicpp-agent 架构

[English](ARCHITECTURE.md) | [中文](ARCHITECTURE.zh-CN.md)

---

## 总览

```
┌──────────────────────────┐         wss:// (TLS)         ┌─────────────────────┐
│   ruoyicpp 面板           │ ◄──────────────────────────► │   ruoyicpp-agent    │
│   （闭源单文件二进制）     │   AGEN 二进制帧               │   （本仓库，Go）     │
│                          │   HMAC-SHA256 签名            │                     │
│  ┌────────────────────┐  │                              │  ┌───────────────┐  │
│  │ Vue3 前端（内嵌）   │  │   hello/sysinfo/proc/rpc/    │  │ /proc 指标    │  │
│  │ REST + WS API      │  │   taskrun/pty/alert          │  │ 进程操作      │  │
│  └────────────────────┘  │                              │  │ RPC 白名单    │  │
│  ┌────────────────────┐  │                              │  │ PTY / 沙箱    │  │
│  │ AgenHub（节点管理） │  │                              │  └───────────────┘  │
│  └────────────────────┘  │                              └─────────────────────┘
└──────────────────────────┘
        ▲ 仅出向连接——被管节点无需开放任何入站端口
```

## 连接模型

- Agent **主动外连** `wss://<面板>/<入口>/ws/agen`
- 认证：Hello 帧携带 `nk_` 节点 token（Hello 不带 HMAC——
  token 本身就是密钥）；之后所有帧用 token 做 HMAC-SHA256 签名
- 面板为每条连接分配单调递增 `seq`；agent 丢弃重放/超窗旧帧

## 消息流

| 方向 | 帧 | 周期 |
|---|---|---|
| agent → 面板 | `msgSysInfo` 推送 | 每 5s |
| 面板 → agent | `msgPing` | 每 30s |
| 面板 → agent | `msgRpc` / `msgTaskRun` / `msgProcKill` / `msgPtyOpen` | 按需（界面操作） |
| agent → 面板 | `msgRpc` RESP / `msgTaskChunk` / `msgPtyData` / `msgAlert` | 按需/流式 |

## Agent 内部结构

| 文件 | 职责 |
|---|---|
| `main.go` | 参数、会话循环、帧分发、重连退避 |
| `ws.go` | WebSocket 客户端（RFC6455，精简实现） |
| `frame.go` | AGEN 帧编解码、HMAC、重放守卫 |
| `wire.go` | protobuf 风格 varint/len-delim 编解码 |
| `sysinfo_*.go` | /proc 指标采集（linux）/ 桩实现（其他） |
| `ops_*.go` | 进程列表/终止、系统操作 |
| `pty_*.go` | PTY 会话 |
| `rpc.go` | RPC 方法白名单分发 |
| `taskrun_*.go` | 远程 shell 执行（流式分块输出） |
| `sandbox_*.go` | Landlock 沙箱（linux） |
| `alert_*.go` | auth.log SSH 爆破扫描 |
| `fim_*.go` | 文件完整性扫描辅助 |
| `lan.go` | 内网节点发现 |
| `install_*.go` | systemd 安装/卸载 |

平台拆分约定：`*_linux.go`（linux build tag）/ `*_other.go`（其他平台桩实现）。
