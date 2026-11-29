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

## Agent 开源仓库

Go Agent 源码与文档位于 `ruoyicpp-agent/` 目录，也可独立克隆使用：

```bash
git clone https://github.com/ruoyicpp/ruoyi-panel.git
cd ruoyi-panel/ruoyicpp-agent
go build -o ruoyicpp-agent .
```

## 技术栈

| 组件 | 技术 |
|---|---|
| 面板后端（闭源） | C++17、Drogon、SQLite/SQLCipher、内嵌 nginx |
| Agent（开源） | Go 1.21+，零第三方依赖，WebSocket + JSON |
| Web 前端 | Vue 3 + Vite + Element Plus（桌面端 + 移动端） |

## 许可证

- 面板二进制：专有软件，需授权使用
- `ruoyicpp-agent/`：MIT License
