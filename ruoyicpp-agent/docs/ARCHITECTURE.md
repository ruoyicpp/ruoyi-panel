# Architecture

[English](ARCHITECTURE.md) | [中文](ARCHITECTURE.zh-CN.md)

## Overview

```
┌──────────────────────────┐         wss:// (TLS)         ┌─────────────────────┐
│   ruoyicpp panel         │ ◄──────────────────────────► │   ruoyicpp-agent    │
│   (closed-source binary) │   AGEN binary frames          │   (this repo, Go)   │
│                          │   HMAC-SHA256 signed          │                     │
│  ┌────────────────────┐  │                              │  ┌───────────────┐  │
│  │ Vue3 web (embed)   │  │   hello/sysinfo/proc/rpc/    │  │ /proc metrics │  │
│  │ REST + WS API      │  │   taskrun/pty/alert          │  │ process ops   │  │
│  └────────────────────┘  │                              │  │ RPC whitelist │  │
│  ┌────────────────────┐  │                              │  │ PTY / sandbox │  │
│  │ AgenHub (node mgr) │  │                              │  └───────────────┘  │
│  └────────────────────┘  │                              └─────────────────────┘
└──────────────────────────┘
        ▲ outbound only — managed nodes need no inbound ports
```

## Connection model

- Agent **dials out** to `wss://<panel>/<entry>/ws/agen`
- Auth: Hello frame carries the `nk_` node token (no HMAC on Hello —
  the token *is* the key); all subsequent frames are HMAC-SHA256
  signed with the token
- Panel assigns a monotonically increasing `seq` per connection;
  agent drops replayed/oversized-window REQ frames

## Message flow

| Direction | Frames | Cadence |
|---|---|---|
| agent → panel | `msgSysInfo` push | every 5s |
| panel → agent | `msgPing` | every 30s |
| panel → agent | `msgRpc` / `msgTaskRun` / `msgProcKill` / `msgPtyOpen` | on demand (UI action) |
| agent → panel | `msgRpc` RESP / `msgTaskChunk` / `msgPtyData` / `msgAlert` | on demand / streaming |

## Agent internals

| File | Responsibility |
|---|---|
| `main.go` | flags, session loop, frame dispatch, reconnect backoff |
| `ws.go` | WebSocket client (RFC6455, minimal impl) |
| `frame.go` | AGEN frame encode/parse, HMAC, replay guard |
| `wire.go` | protobuf-wire varint/len-delim codec |
| `sysinfo_*.go` | /proc metrics (linux) / stub (other) |
| `ops_*.go` | process list/kill, system ops |
| `pty_*.go` | PTY session (linux `creack/pty`-free impl) |
| `rpc.go` | RPC method whitelist dispatch |
| `taskrun_*.go` | remote shell exec with streaming chunks |
| `sandbox_*.go` | Landlock sandbox (linux) |
| `alert_*.go` | auth.log SSH brute-force scanning |
| `fim_*.go` | file integrity scan helper |
| `lan.go` | LAN node discovery |
| `install_*.go` | systemd unit install/uninstall |

Platform split convention: `*_linux.go` (build tag linux) /
`*_other.go` (fallback stubs for windows/darwin).
