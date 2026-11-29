# ruoyicpp-agent Protocol

[English](PROTOCOL.md) | [中文](PROTOCOL.zh-CN.md)


## English

Wire protocol between the ruoyicpp panel and node agents.
Transport: **WebSocket over TLS** (`wss://`), binary frames, JSON-free
protobuf-style payload encoding (hand-rolled, see `wire.go`).

### Frame format

Fixed 22-byte header + payload + 32-byte HMAC-SHA256 trailer:

```
Offset  Size  Field
0       4     Magic "AGEN"
4       1     Version (currently 1)
5       1     MsgType
6       8     Seq (big-endian u64)
14      2     Flags (big-endian u16)
16      2     Reserved
18      4     PayloadLen (big-endian u32)
22      N     Payload
22+N    32    HMAC-SHA256(header + payload), key = node token
```

`PayloadLen` is bounded by `maxPayload = 16 MiB`. Frames are length-prefixed
over the WebSocket byte stream; `parseFrames` slices complete frames and
returns the remainder for the next read.

### Flags

| Bit | Name | Meaning |
|---|---|---|
| 0 | `flagReq` | Request (expects a response with same seq) |
| 1 | `flagResp` | Response |
| 2 | `flagPush` | Server/agent-initiated push, no response |
| 3 | `flagGzip` | Payload is gzip-compressed |
| 4 | `flagProto` | Payload uses protobuf wire encoding |
| 5 | `flagNoHmac` | Skip HMAC — **Hello frame only**, token not yet negotiated |

Security rule enforced in `parseFrames`: `flagNoHmac` is accepted **only**
on `msgHello`. Any other frame with the bit set is rejected, preventing
signature bypass on Rpc/TaskRun forgery.

### Message types

| Value | Name | Direction | Description |
|---|---|---|---|
| 0x01 | `msgHello` | agent → panel | Auth: token, version, caps, hostname, auth mode |
| 0x02 | `msgPing` | panel → agent | Heartbeat request |
| 0x03 | `msgPong` | agent → panel | Heartbeat reply |
| 0x04 | `msgLanAuth` | LAN channel | Pre-auth signature check with token |
| 0x10 | `msgSysInfo` | agent → panel (push, 5s) | CPU/mem/disk/net/load/uptime |
| 0x11 | `msgProcList` | both | Process list query / result |
| 0x12 | `msgProcKill` | panel → agent | Kill process by pid+signal |
| 0x13 | `msgAlert` | agent → panel (push) | Security alert |
| 0x1E | `msgTaskChunk` | agent → panel (push) | Streaming task output |
| 0x1F | `msgTaskRun` | panel → agent | Remote shell exec (≤300s) |
| 0x20 | `msgRpc` | both | Generic RPC (see method table) |
| 0x70 | `msgPtyOpen` | panel → agent | Open PTY session |
| 0x71 | `msgPtyData` | both | PTY input/output (bidirectional) |
| 0x72 | `msgPtyClose` | both | Close PTY session |

### Hello payload (protobuf wire)

| Field | Type | Content |
|---|---|---|
| 1 | string | node token (`nk_…`) |
| 2 | string | agent version |
| 3 | varint | capability bitmask |
| 4 | string | hostname |
| 5 | string | kernel release |
| 6 | string | auth mode: `token` / `mtls` |

Capability bits: `capSysinfo=1<<0`, `capProc=1<<1`, `capShell=1<<2`,
`capOps=1<<3`, `capPty=1<<6`.

### SysInfo payload

| Field | Type | Content |
|---|---|---|
| 1 | double | CPU usage % |
| 2 | double | load1 |
| 3 | varint | total memory (KB) |
| 4 | varint | used memory (KB) |
| 5 | varint | free memory (KB) |
| 6 | varint | disk used (bytes) |
| 7 | varint | disk total (bytes) |
| 8 | varint | net rx bytes/sec |
| 9 | varint | net tx bytes/sec |
| 10 | varint | uptime seconds |

### RPC methods (msgRpc 0x20)

Request: `{method: string, args: map<string,string>}`.
Response: `{ok, err, kv, blob}` — `blob` carries JSON for the panel to
pass through to its frontend.

Whitelist (anything else is NACKed):

- **Files**: `file.list` `file.read` `file.read_chunk` `file.write`
  `file.write_chunk` `file.mkdir` `file.remove` `file.rename`
- **Certs**: `cert.deploy`
- **Services**: `svc.status` `svc.action` (start|stop|restart|reload|enable|disable)
- **Cron**: `cron.list` `cron.add` `cron.del` `cron.toggle` `cron.run`
- **Firewall**: `fw.list` `fw.add` `fw.del`
- **Docker**: `docker.ps` `docker.images` `docker.action` `docker.logs` `docker.exec`
- **nginx**: `nginx.test` `nginx.reload` `nginx.write_vhost`
- **Ports**: `port.list`
- **Kernel**: `sysctl.get` `sysctl.set`
- **FIM**: `fim.scan`
- **Misc**: `sys.df` `sys.uname` `pkg.list` `pkg.install` `pkg.remove`

### Replay protection

Panel REQ frames carry a monotonically increasing `seq`
(`AgenHub::sendSeq++`). The agent keeps a sliding-window replay guard
(window = 1024): duplicate or overly old seq values are dropped.
PUSH/RESP frames legitimately reuse seqs and are exempt.

### Session lifecycle

1. Agent dials `wss://panel/<entry>/ws/agen`
2. Sends `msgHello` (flagReq, **no HMAC** — token is the key)
3. Panel replies HelloAck / assigns session key = token
4. Agent pushes `msgSysInfo` every 5s; panel pings every 30s
5. Panel issues REQ frames (Rpc / TaskRun / Pty / ProcKill …);
   agent answers with same-seq RESP frames
6. On disconnect: exponential backoff reconnect
