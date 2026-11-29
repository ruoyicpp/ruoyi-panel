# Changelog

All notable changes to ruoyicpp-agent are documented here.
Format follows [Keep a Changelog](https://keepachangelog.com/).

## [Unreleased]

## [0.1.0] - 2026-10

### Added
- Initial public release
- WebSocket/TLS transport (`wss://`) with HMAC-SHA256 frame signing
- Hello auth with `nk_` node tokens; capability bitmask
- SysInfo push every 5s (CPU/mem/disk/net/load/uptime via /proc)
- Process list & kill (`msgProcList` / `msgProcKill`)
- Remote shell execution with streaming output (`msgTaskRun` / `msgTaskChunk`)
- Interactive PTY sessions (`msgPtyOpen/Data/Close`)
- Generic RPC dispatch with method whitelist (files, services, cron,
  firewall, docker, nginx, sysctl, FIM scan, packages)
- Security alert push (`msgAlert`) — SSH brute-force detection on Linux
- LAN discovery helper (`lan.go`)
- systemd install/uninstall (`-install` / `-uninstall`)
- Python agent fallback (`agent.py`, stdlib-only, task polling)
- Exponential-backoff reconnect
- Replay protection (sliding-window seq guard)
- Landlock sandbox on Linux where available

### Security
- `flagNoHmac` accepted on Hello frames only
- RPC method whitelist — unknown methods are NACKed
- HMAC verified on every non-Hello frame
