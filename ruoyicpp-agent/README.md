# ruoyicpp-agent

[English](README.md) | [中文](README.zh-CN.md)

---

Lightweight node agent for the **ruoyicpp** server operations panel.
The panel backend is proprietary software distributed as binary only;
this repository contains the agent source code and documentation.

The agent runs on managed hosts and dials **out** to the panel over
WebSocket/TLS — no inbound ports need to be opened on managed nodes.

### Features

- System metrics reporting (CPU / memory / disk / network / load, 5s)
- Process list & kill
- Remote command execution (task queue, up to 300s)
- Interactive PTY shell
- RPC whitelist domains (Linux)
- Sandboxed execution, alerting, LAN discovery
- Exponential-backoff auto-reconnect

### Tech Stack

**Panel backend** (proprietary, binary-only):

| Layer | Technology |
|---|---|
| Language | C++17, single static binary |
| Web framework | Drogon (trantor async IO) |
| Database | SQLite / SQLCipher (encrypted at rest) |
| Web server | Embedded nginx (C, in-process) |
| Crypto / net | OpenSSL, libcurl, c-ares |
| Mail | mailio (SMTP) |
| JSON | jsoncpp |
| System integration | systemd, iptables/nftables, Docker socket, rathole tunnels |

**Rust FFI static libraries** (linked into the backend):

- `notify` — inotify-based file watching (FIM real-time layer)
- `rathole` — NAT traversal / reverse tunnel
- `x509-cert` / ACME — Let's Encrypt certificate automation
- `procfs`, `sysinfo` — Linux metrics collection
- `regex`, `serde_yaml`, `croner` (cron parser), `bollard` (Docker API), `reqwest` (HTTP), `git2`-style archive ops

**Node agent** (this repository):

| Item | Detail |
|---|---|
| Language | Go 1.21+ |
| Dependencies | **zero** — pure standard library |
| Transport | WebSocket over TLS (`wss://`), JSON frames |
| Service | systemd unit (`-install` / `-uninstall`) |
| Platforms | linux/amd64, linux/arm64, windows/amd64 |

**Web frontend** (embedded in the backend binary):

| App | Stack |
|---|---|
| Desktop (`web/`) | Vue 3 + Vite + Element Plus + xterm.js + vue-router |
| Mobile (`web-mobile/`) | Vue 3 + Vite + Element Plus (mobile-adaptive UI) + xterm.js |

### Repository layout

| File | Description |
|---|---|
| `*.go` | Go agent (`package main`) |
| `go.mod` | Module file — **zero dependencies** |
| `install.sh` | One-line installer (binary + systemd) |
| `agent.py` | Python agent (stdlib-only fallback) |

### Build

```bash
CGO_ENABLED=0 go build -ldflags="-s -w" -o ruoyicpp-agent .

# Cross-compile
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o ruoyicpp-agent-linux-amd64 .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -o ruoyicpp-agent-linux-arm64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o ruoyicpp-agent.exe .
```

### Usage

```bash
# Manual
./ruoyicpp-agent -server wss://panel:443/ws/agen -token nk_xxx

# systemd (recommended)
./ruoyicpp-agent -server wss://panel:443/ws/agen -token nk_xxx -insecure -install

# One-liner on managed node
curl -fsSL http://panel:7800/agent/install.sh | \
  bash -s -- wss://panel:7800/ws/agen nk_xxx insecure

# Python agent
curl -sL http://panel:7800/agent.py | python3 - --server http://panel:7800 --token nk_xxx
```

### Go agent vs Python agent

| Capability | Go agent | Python agent |
|---|---|---|
| Transport | WSS binary frames (AGEN protocol) | HTTP polling |
| SysInfo push (5s) | ✅ | ❌ hello-time report only |
| Process list / kill | ✅ | ❌ |
| Remote shell exec | ✅ streaming chunks | ✅ via task queue |
| PTY interactive shell | ✅ | ❌ |
| Generic RPC (files/svc/cron/fw/docker/nginx…) | ✅ whitelist | ❌ |
| Security alerts | ✅ | ❌ |
| LAN discovery | ✅ | ❌ |
| FIM / sandbox helpers | ✅ | ❌ |
| systemd install | ✅ `-install` | ✅ `install_service()` |
| Runtime deps | none (static binary) | Python 3 stdlib only |

### Protocol

WebSocket over TLS (`wss://`), JSON frames. Agent sends a Hello frame
`{token, caps, info}` after connecting; the token (`nk_` prefix) is
issued from the panel's Nodes page. Panel pushes REQ frames
(ProcList / ProcKill / TaskRun / Pty / Rpc …); agent replies with
SysInfo (5s), Pong heartbeat (30s) and REPLY results.

See `wire.go`, `ws.go`, `rpc.go` for details. The panel-side
implementation is not part of this repository.

Full protocol specification: [docs/PROTOCOL.md](docs/PROTOCOL.md)

### Documentation

- [Protocol spec](docs/PROTOCOL.md) — frame format, message types, RPC methods
- [Contributing](docs/CONTRIBUTING.md) — dev setup, PR rules
- [Security policy](docs/SECURITY.md) — vuln reporting
- [Changelog](docs/CHANGELOG.md)

### Test

```bash
go test ./...
```

### License

MIT — see [LICENSE](LICENSE). The ruoyicpp panel server itself is
proprietary and not covered by this license.
