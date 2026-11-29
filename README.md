# ruoyi-panel · ruoyicpp 运维面板发布仓库

ruoyicpp 是一款 Linux 服务器运维面板：单文件 C++ 后端 + 内嵌 Web 前端 + Go 节点 Agent，覆盖网站/数据库/Docker/安全防护/文件管理等运维场景。

本仓库是**发布分发仓库**，包含面板二进制、Agent 源码与文档；面板后端源码不在此开源。

## 目录结构

```
├── dist/ruoyicpp-v0.0.0-linux-amd64/   # 发布包：面板二进制 + agent + 部署脚本 + 使用文档
├── ruoyicpp-agent/                     # Go Agent 开源源码（MIT）
│   ├── README.md / README.zh-CN.md
│   └── docs/                           # 协议 / 架构 / 部署 / 贡献 / 安全文档（中英双语）
├── RELEASE.md                          # 发版流程文档
├── INCIDENT.md                         # 历史故障复盘
└── README-package.md                   # 分发包 README 模板
```

## 快速开始

```bash
# 下载 dist/ 下对应版本的发布包，解压后：
cd ruoyicpp-vX.Y.Z-linux-amd64
./deploy.sh        # 或按 README.md 手动部署
```

详细使用说明见 `dist/ruoyicpp-v0.0.0-linux-amd64/README.md`。

## 在线演示

| 入口 | 地址 |
|---|---|
| PC 桌面端 | http://111.170.49.200:7800 |
| 移动端 | http://111.170.49.200:60000 |

> 演示环境仅供体验，数据可能随时重置，请勿存放重要信息。

## Agent 开源仓库

Go Agent 源码与文档位于 `ruoyicpp-agent/` 目录，也可独立克隆使用：

```bash
git clone https://github.com/ruoyicpp/ruoyi-panel.git
cd ruoyi-panel/ruoyicpp-agent
go build -o ruoyicpp-agent .
```

## 技术栈

### 面板后端（闭源，仅分发二进制）

- **语言/框架**：C++17、Drogon Web 框架、trantor 事件循环
- **数据库**：SQLite / SQLCipher（加密存储）
- **集成**：内嵌 nginx、OpenSSL / libcurl、systemd / iptables / Docker、mailio 邮件
- **Rust FFI 静态库**：notify（FIM inotify）、rathole（内网穿透）、ACME（证书签发）、procfs/sysinfo、regex / yaml / croner / bollard / reqwest
- **部署形态**：单文件静态编译二进制，前端资源内嵌

### Agent（开源，`ruoyicpp-agent/`）

- **语言**：Go 1.21+，零第三方依赖
- **协议**：WebSocket（wss）+ JSON 消息，详见 `ruoyicpp-agent/docs/PROTOCOL.md`
- **能力**：系统信息采集、进程/服务管理、文件操作、命令执行、Docker、证书部署、FIM 扫描、PTY 终端
- **部署**：systemd 常驻服务，支持 linux/amd64、linux/arm64、windows/amd64

### Python Agent（备选，`agent.py`）

- Python 3 标准库实现，HTTP 轮询模式，无需编译

### Web 前端（内嵌于面板二进制）

- **框架**：Vue 3 + Vite + vue-router
- **UI**：Element Plus（桌面端 `web/` 与移动端 `web-mobile/` 共用）
- **终端**：xterm.js

## 联系方式

- 邮箱：ruoyicpp@outlook.com
- 官网：https://www.nulk.cn

## 许可证

- 面板二进制：专有软件，免费下载使用
- `ruoyicpp-agent/`：MIT License
