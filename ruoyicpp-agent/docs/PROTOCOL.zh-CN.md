# ruoyicpp-agent 协议规范

[English](PROTOCOL.md) | [中文](PROTOCOL.zh-CN.md)

---

面板与节点 Agent 之间的线路协议。
传输：**WebSocket over TLS**（`wss://`），二进制帧，
protobuf 风格编码（手写实现，见 `wire.go`）。

## 帧格式

22 字节固定头 + payload + 32 字节 HMAC-SHA256 尾：

```
偏移  长度  字段
0     4     Magic "AGEN"
4     1     版本（当前 1）
5     1     MsgType
6     8     Seq（大端 u64）
14    2     Flags（大端 u16）
16    2     保留
18    4     PayloadLen（大端 u32）
22    N     Payload
22+N  32    HMAC-SHA256(header + payload)，密钥 = 节点 token
```

`PayloadLen` 上限 16 MiB。帧在 WebSocket 字节流上按长度切分，
`parseFrames` 切出完整帧、余量留给下一次读取。

## Flags

| 位 | 名称 | 含义 |
|---|---|---|
| 0 | `flagReq` | 请求（同 seq 期待响应） |
| 1 | `flagResp` | 响应 |
| 2 | `flagPush` | 主动推送，无需响应 |
| 3 | `flagGzip` | payload 已 gzip 压缩 |
| 4 | `flagProto` | protobuf wire 编码 |
| 5 | `flagNoHmac` | 跳过 HMAC——**仅 Hello 帧**，token 尚未协商 |

安全规则：`flagNoHmac` 只允许出现在 `msgHello` 上，
其余帧置位直接拒收，防止伪造 Rpc/TaskRun。

## 消息类型

| 值 | 名称 | 方向 | 说明 |
|---|---|---|---|
| 0x01 | `msgHello` | agent → 面板 | 认证：token、版本、能力、主机名、认证方式 |
| 0x02 | `msgPing` | 面板 → agent | 心跳请求 |
| 0x03 | `msgPong` | agent → 面板 | 心跳应答 |
| 0x04 | `msgLanAuth` | 内网通道 | token 签名预认证 |
| 0x10 | `msgSysInfo` | agent → 面板（5s 推送） | CPU/内存/磁盘/网络/负载/运行时长 |
| 0x11 | `msgProcList` | 双向 | 进程列表查询/结果 |
| 0x12 | `msgProcKill` | 面板 → agent | 按 pid+signal 杀进程 |
| 0x13 | `msgAlert` | agent → 面板（推送） | 安全告警 |
| 0x1E | `msgTaskChunk` | agent → 面板（推送） | 任务流式输出 |
| 0x1F | `msgTaskRun` | 面板 → agent | 远程 shell（≤300s） |
| 0x20 | `msgRpc` | 双向 | 通用 RPC（见方法表） |
| 0x70 | `msgPtyOpen` | 面板 → agent | 打开 PTY 会话 |
| 0x71 | `msgPtyData` | 双向 | PTY 输入/输出 |
| 0x72 | `msgPtyClose` | 双向 | 关闭 PTY 会话 |

## Hello payload（protobuf wire）

| 字段 | 类型 | 内容 |
|---|---|---|
| 1 | string | 节点 token（`nk_…`） |
| 2 | string | agent 版本 |
| 3 | varint | 能力位掩码 |
| 4 | string | 主机名 |
| 5 | string | 内核版本 |
| 6 | string | 认证方式：`token` / `mtls` |

能力位：`capSysinfo=1<<0`、`capProc=1<<1`、`capShell=1<<2`、
`capOps=1<<3`、`capPty=1<<6`。

## SysInfo payload

| 字段 | 类型 | 内容 |
|---|---|---|
| 1 | double | CPU 使用率 % |
| 2 | double | load1 |
| 3 | varint | 内存总量（KB） |
| 4 | varint | 内存已用（KB） |
| 5 | varint | 内存可用（KB） |
| 6 | varint | 磁盘已用（字节） |
| 7 | varint | 磁盘总量（字节） |
| 8 | varint | 网络接收 B/s |
| 9 | varint | 网络发送 B/s |
| 10 | varint | 运行时长（秒） |

## RPC 方法（msgRpc 0x20）

请求：`{method: string, args: map<string,string>}`。
响应：`{ok, err, kv, blob}`——`blob` 为 JSON，面板原样透传前端。

白名单（不在表内一律 NACK）：

- **文件**：`file.list` `file.read` `file.read_chunk` `file.write`
  `file.write_chunk` `file.mkdir` `file.remove` `file.rename`
- **证书**：`cert.deploy`
- **服务**：`svc.status` `svc.action`（start|stop|restart|reload|enable|disable）
- **定时任务**：`cron.list` `cron.add` `cron.del` `cron.toggle` `cron.run`
- **防火墙**：`fw.list` `fw.add` `fw.del`
- **Docker**：`docker.ps` `docker.images` `docker.action` `docker.logs` `docker.exec`
- **nginx**：`nginx.test` `nginx.reload` `nginx.write_vhost`
- **端口**：`port.list`
- **内核**：`sysctl.get` `sysctl.set`
- **FIM**：`fim.scan`
- **杂项**：`sys.df` `sys.uname` `pkg.list` `pkg.install` `pkg.remove`

## 重放防护

面板 REQ 帧携带单调递增 `seq`。Agent 维护滑动窗口重放守卫
（窗口 1024）：重复或过旧 seq 丢弃。PUSH/RESP 合法复用 seq，不校验。

## 会话生命周期

1. Agent 连接 `wss://面板/<入口>/ws/agen`
2. 发送 `msgHello`（flagReq，**无 HMAC**——token 即密钥）
3. 面板回 HelloAck，会话密钥 = token
4. Agent 每 5s 推 `msgSysInfo`，面板每 30s Ping
5. 面板下发 REQ（Rpc / TaskRun / Pty / ProcKill …），
   Agent 以同 seq RESP 应答
6. 断线指数退避重连
