# 部署指南

[English](DEPLOYMENT.md) | [中文](DEPLOYMENT.zh-CN.md)

---

本文档面向 **ruoyicpp 面板**（闭源二进制）的部署与节点接入。
仅使用 agent 的场景见 [README](../README.zh-CN.md)。

## 环境要求

- Linux（Ubuntu/Debian/CentOS 等，x86_64）
- root 权限（网站管理、防火墙、软件安装需要）
- 零依赖：单文件静态编译，前端已内嵌

## 快速开始

```bash
tar -xzf ruoyicpp-vX.Y.Z-linux-amd64.tar.gz
cd ruoyicpp-vX.Y.Z-linux-amd64
./ruoyicpp
```

默认监听 `0.0.0.0:7800`，浏览器打开 `http://<服务器IP>:7800`，
完成安装向导（设置管理员账号）。

## systemd 常驻部署

**方式 A：自带 deploy.sh**（安装到 `/www/wwwroot/ruoyi/bt`）：

```bash
sudo bash deploy.sh
```

**方式 B：手动安装（任意路径）**：

```bash
sudo mkdir -p /opt/ruoyicpp
sudo cp ruoyicpp config.json /opt/ruoyicpp/
sudo cp ruoyicpp.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now ruoyicpp
```

非默认路径需改 unit 里的 `WorkingDirectory`/`ExecStart`。

日志：`/var/log/ruoyicpp/ruoyicpp.log`

## 配置说明

`config.json` 关键项：

| 配置 | 说明 |
|---|---|
| `listeners[].port` | 面板端口（默认 7800） |
| `listeners[].https` | HTTPS 开关 |
| `app.document_root` | 前端目录（已内嵌，保持默认） |
| `app.threads_num` | 工作线程数（默认 4） |
| `app.log_terminal` | 终端日志开关 |

`ruoyicpp.db`、`license.lic`、`ruoyicpp.db.key` 与二进制同目录，
迁移时三者一起带走。

## 节点 Agent 接入

面板「节点」页添加节点获取 `nk_` token 后，在被管机执行：

```bash
# Go agent（推荐）
./ruoyicpp-agent-linux-amd64 \
  -server wss://<面板>:<端口>/ws/agen -token nk_xxx -insecure -install

# 或一键脚本
curl -fsSL http://<面板>:7800/agent/install.sh | \
  bash -s -- wss://<面板>:7800/ws/agen nk_xxx insecure

# Python agent（无 Go 环境，仅任务轮询）
curl -sL http://<面板>:7800/agent.py | \
  python3 - --server http://<面板>:7800 --token nk_xxx
```

`-install` 注册 systemd 常驻，`-uninstall` 卸载。
被管端**无需开放入站端口**，agent 主动外连。

## 升级与回滚

1. `systemctl stop ruoyicpp`
2. 替换同目录 `ruoyicpp`（保留 `config.json`、`ruoyicpp.db`、`license.lic`）
3. `systemctl start ruoyicpp`

面板「运维工具 → 面板备份」支持配置备份；「部署」支持应用版本回滚。

## 移动端前端

面板已内嵌移动端 SPA，无需单独部署：`http://<面板>:7800/m/`
（自动 301 补尾斜杠）。

如需把移动端构建产物作为**静态站**部署到独立端口/域名：
它是 hash 路由（无需伪静态），但 `/api/`、`/ws/` 必须反代到面板后端：

```nginx
location /api/ {
    proxy_pass http://127.0.0.1:7800;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    client_max_body_size 64m;
    proxy_read_timeout 300s;
}

location /ws/ {
    proxy_pass http://127.0.0.1:7800;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_read_timeout 3600s;
}

location / {
    try_files $uri $uri/ /index.html;
}
```

## 安全清单

- 首次登录后立即改默认密码、开启 TOTP 两步验证
- 仅内网使用时用防火墙限制 7800 访问来源
- 定期查看「安全 → 主机威胁巡检」
- 生产环境启用 HTTPS（内置证书管理 / ACME 自动签发）
