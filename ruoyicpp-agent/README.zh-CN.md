# ruoyicpp-agent

[English](README.md) | [中文](README.zh-CN.md)

---

**ruoyicpp** 服务器运维面板的轻量级节点 Agent。
面板后端为闭源软件，仅以二进制形式分发；
本仓库只包含 Agent 源码与文档。

Agent 运行在被管理主机上，主动通过 WebSocket/TLS 外连面板——
被管端无需开放任何入站端口。

### 功能

- 系统信息上报（CPU / 内存 / 磁盘 / 网络 / 负载，5s 周期）
- 进程列表查看与终止
- 远程命令执行（任务队列，最长 300s）
- PTY 交互式 shell
- RPC 白名单域操作（Linux）
- 沙箱执行、告警、局域网发现
- 断线指数退避自动重连

### 技术栈

**面板后端**（闭源，仅二进制分发）：

| 层 | 技术 |
|---|---|
| 语言 | C++17，单文件静态编译 |
| Web 框架 | Drogon（trantor 异步 IO） |
| 数据库 | SQLite / SQLCipher（静态加密） |
| Web 服务 | 内嵌 nginx（C，进程内运行） |
| 加密/网络 | OpenSSL、libcurl、c-ares |
| 邮件 | mailio（SMTP） |
| JSON | jsoncpp |
| 系统集成 | systemd、iptables/nftables、Docker socket、rathole 隧道 |

**Rust FFI 静态库**（编译进后端）：

- `notify` — inotify 文件监控（FIM 实时层）
- `rathole` — 内网穿透/反向隧道
- `x509-cert` / ACME — Let's Encrypt 证书自动化
- `procfs`、`sysinfo` — Linux 指标采集
- `regex`、`serde_yaml`、`croner`（cron 解析）、`bollard`（Docker API）、`reqwest`（HTTP）、压缩归档等

**节点 Agent**（本仓库）：

| 项 | 说明 |
|---|---|
| 语言 | Go 1.21+ |
| 依赖 | **零依赖**——纯标准库 |
| 传输 | WebSocket over TLS（`wss://`），JSON 帧 |
| 服务 | systemd 单元（`-install` / `-uninstall`） |
| 平台 | linux/amd64、linux/arm64、windows/amd64 |

**Web 前端**（内嵌于后端二进制）：

| 应用 | 技术栈 |
|---|---|
| 桌面端（`web/`） | Vue 3 + Vite + Element Plus + xterm.js + vue-router |
| 移动端（`web-mobile/`） | Vue 3 + Vite + Element Plus（移动端自适应）+ xterm.js |

### 仓库结构

| 文件 | 说明 |
|---|---|
| `*.go` | Go agent 主程序（`package main`） |
| `go.mod` | 模块定义，**零依赖**（纯标准库） |
| `install.sh` | 一键安装脚本（下载二进制 + 注册 systemd） |
| `agent.py` | Python agent（纯 stdlib 备选实现，仅任务轮询） |

### 构建

```bash
CGO_ENABLED=0 go build -ldflags="-s -w" -o ruoyicpp-agent .

# 交叉编译
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -o ruoyicpp-agent-linux-amd64 .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -o ruoyicpp-agent-linux-arm64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o ruoyicpp-agent.exe .
```

### 使用

```bash
# 手动运行
./ruoyicpp-agent -server wss://面板:443/ws/agen -token nk_xxx

# systemd 常驻（推荐）
./ruoyicpp-agent -server wss://面板:443/ws/agen -token nk_xxx -insecure -install

# 被管节点一键安装
curl -fsSL http://面板:7800/agent/install.sh | \
  bash -s -- wss://面板:7800/ws/agen nk_xxx insecure

# Python agent
curl -sL http://面板:7800/agent.py | python3 - --server http://面板:7800 --token nk_xxx
```

### Go agent 与 Python agent 对照

| 能力 | Go agent | Python agent |
|---|---|---|
| 传输方式 | WSS 二进制帧（AGEN 协议） | HTTP 轮询 |
| SysInfo 推送（5s） | ✅ | ❌ 仅 hello 时上报一次 |
| 进程列表/终止 | ✅ | ❌ |
| 远程 shell 执行 | ✅ 流式分块 | ✅ 走任务队列 |
| PTY 交互 shell | ✅ | ❌ |
| 通用 RPC（文件/服务/cron/防火墙/docker/nginx…） | ✅ 白名单 | ❌ |
| 安全告警 | ✅ | ❌ |
| 内网节点发现 | ✅ | ❌ |
| FIM / 沙箱辅助 | ✅ | ❌ |
| systemd 安装 | ✅ `-install` | ✅ `install_service()` |
| 运行时依赖 | 无（静态二进制） | 仅 Python 3 标准库 |

### 协议

WebSocket over TLS（`wss://`），JSON 帧。连接后发送 Hello 帧
`{token, caps, info}`，token（`nk_` 前缀）由面板「节点」页签发。
面板下行 REQ（ProcList / ProcKill / TaskRun / Pty / Rpc …），
Agent 上行 SysInfo（5s）/ 心跳（30s）/ REPLY 结果。

协议细节见 `wire.go`、`ws.go`、`rpc.go`；面板侧实现不在本仓库。

完整协议规范：[docs/PROTOCOL.md](docs/PROTOCOL.md)

### 文档

- [协议规范](docs/PROTOCOL.md) — 帧格式、消息类型、RPC 方法
- [贡献指南](docs/CONTRIBUTING.md) — 开发环境、PR 规范
- [安全策略](docs/SECURITY.md) — 漏洞报告方式
- [更新日志](docs/CHANGELOG.md)

### 测试

```bash
go test ./...
```

### 许可证

MIT，见 [LICENSE](LICENSE)。ruoyicpp 面板后端为专有软件，
不在本仓库开源范围内。
