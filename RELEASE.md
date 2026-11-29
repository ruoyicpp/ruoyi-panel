# ruoyicpp 发布文档

> 本文档面向发布操作者：ruoyicpp 面板后端**闭源**，仅发布编译好的
> 二进制；GitHub 只开源 **Agent**（`release/ruoyicpp-agent/`）与文档。

## 开源范围

| 组件 | 仓库 | 形态 |
|---|---|---|
| Go agent（`ruoyicpp-agent`） | GitHub 公开仓库 | **开源**（本目录源码） |
| Python agent（`agent.py`） | 同上 | **开源** |
| 面板后端（ruoyicpp server） | 不开源 | **仅二进制**分发 |
| 前端（web / web-mobile） | 不开源 | 内嵌于后端二进制 |

## 发布物

### GitHub（开源部分）

仓库：`<org>/ruoyicpp-agent`，内容即 `release/ruoyicpp-agent/` 目录，
**只发源码，不挂任何二进制 asset**：

```
ruoyicpp-agent/
├── *.go            # Go agent 源码（零依赖）
├── go.mod
├── install.sh      # 一键安装脚本
├── agent.py        # Python agent 备选实现
├── README.md
└── LICENSE         # MIT
```

需要二进制的用户自行 `go build`（命令见 README）。

### 面板本体 + Agent 二进制（直接分发）

- 面板 `ruoyicpp` 单文件二进制（内嵌前端 + 全部服务，UPX 压缩）
  以及预编译的 `ruoyicpp-agent-*` 多平台产物，**直接分发**：
  官网下载页 / 私有网盘 / 授权邮件，**不经过 GitHub**
- 校验：每个二进制附 `sha256sum`，用户侧 `sha256sum -c` 验证

## 发版流程

### 1. Agent（开源）

```bash
# 代码已在 release/ruoyicpp-agent/，同步到独立 git 仓库
cd release/ruoyicpp-agent
git init && git add -A && git commit -m "agent vX.Y.Z"
git tag vX.Y.Z && git push --tags

# GitHub 只推源码 tag，不传二进制；预编译产物走直接分发渠道
go test ./...
```

GitHub Release notes 模板：

```markdown
## ruoyicpp-agent vX.Y.Z

面向 ruoyicpp 面板的节点 Agent。被管端零入站端口，主动 wss 外连。

### 变更
- （从 git log 提取）

### 使用
见 README.md；面板「节点」页签发 token 后一键安装。
```

### 2. 面板后端 + Agent 二进制（直接分发）

#### 2.1 编译

```bash
cd build && make -j4 ruoyicpp    # UPX 自动压缩

# agent 预编译产物（静态链接，任意发行版可跑）
cd ../release/ruoyicpp-agent
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build -ldflags="-s -w" -o ruoyicpp-agent-linux-amd64 .
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build -ldflags="-s -w" -o ruoyicpp-agent-linux-arm64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o ruoyicpp-agent-windows-amd64.exe .
```

#### 2.2 打包

```bash
VER=v1.2.3   # 面板版本号
PKG=ruoyicpp-$VER-linux-amd64
mkdir -p release/dist/$PKG

cp build/ruoyicpp            release/dist/$PKG/
cp agent-go/ruoyicpp-agent   release/dist/$PKG/ruoyicpp-agent-linux-amd64
cp release/ruoyicpp-agent/install.sh             release/dist/$PKG/
cp release/ruoyicpp-agent/agent.py               release/dist/$PKG/
cp deploy/deploy.sh deploy/*.service deploy/config.json release/dist/$PKG/
cp release/README-package.md release/dist/$PKG/README.md

cd release/dist/$PKG && sha256sum * > ../$PKG.sha256 && cd ..
tar -czf $PKG.tar.gz $PKG
sha256sum $PKG.tar.gz > $PKG.tar.gz.sha256
```

产物：

```
ruoyicpp-v1.2.3-linux-amd64.tar.gz      # 分发包
ruoyicpp-v1.2.3-linux-amd64.tar.gz.sha256
ruoyicpp-v1.2.3-linux-amd64.sha256      # 包内文件校验（可选）
```

包内容：

```
ruoyicpp-v1.2.3-linux-amd64/
├── ruoyicpp                  # 面板单文件（内嵌前端）
├── ruoyicpp-agent-linux-amd64 / -arm64
├── install.sh                # agent 一键安装
├── agent.py                  # python agent 备选
└── README.txt                # 部署说明（首次运行/端口/license）
```

#### 2.3 分发

- 上传 `*.tar.gz` + `.sha256` 到官网下载页 / 网盘 / 授权渠道
- **不传 GitHub**（GitHub 只有 agent 源码仓库）
- Release notes 随包附 `CHANGELOG.md` 或发布在官网

发布说明（随二进制附带 / 官网）：

```markdown
## ruoyicpp vX.Y.Z

### 新增
- 主机威胁巡检（ThreatGuard）：隧道工具/临时目录可执行文件/异常外联/cron/webshell 检测
- FIM 首启默认监控路径 + 新建站点自动挂 watch
- 上传文件 malware 扫描（warn/block 模式）+ MD5 黑名单/MalwareBazaar IOC
- WAF 正则规则层（OWASP CRS 风格）+ 每站点自定义规则
- 移动端补齐：文件管理/建站/数据库/Docker/Compose/软件商店/WebSQL/FIM

### 修复
- FIM 启动阻塞：watch 注册移入后台线程，修复后台模式启动卡死
- WAF 正则括号不配对导致的 SIGABRT
```

## 版本号约定

- 面板后端与 Agent **独立版本号**（agent 当前 `version = "0.1.0"`）
- Agent 需与面板 `/ws/agen` 协议兼容；面板发版涉及协议变更时，
  同步发新版 agent 并在 Release notes 注明最低兼容面板版本

## 合规注意

- `release/ruoyicpp-agent/` 内**不得**包含：面板源码、前端代码、
  license 校验逻辑、加密密钥（`ruoyicpp.db.key`）、真实配置文件
- 上传 GitHub 前自查：`grep -rn "nulk.cn\|license" release/ruoyicpp-agent/`
  确认无授权服务器地址/校验代码泄漏（`agent.py`/`*.go` 里的
  `wss://` 示例地址除外）
