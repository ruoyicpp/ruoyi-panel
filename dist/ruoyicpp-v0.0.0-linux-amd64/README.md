# ruoyicpp 运维面板 v0.0.0

Linux 服务器运维管理面板（单文件部署，内嵌 Web 前端）。
闭源软件，本文档仅说明部署与使用。

## 一、环境要求

- Linux（Ubuntu/Debian/CentOS 等，x86_64）
- root 权限运行（网站管理、防火墙、软件安装等功能需要）
- 无需安装任何依赖：单文件静态编译，内嵌前端与全部服务

## 二、快速开始

```bash
# 1. 解压并进入目录
tar -xzf ruoyicpp-v0.0.0-linux-amd64.tar.gz
cd ruoyicpp-v0.0.0-linux-amd64

# 2. 直接运行（首次自动生成 config.json 和数据库）
./ruoyicpp
```

默认监听 `0.0.0.0:7800`，浏览器打开 `http://服务器IP:7800`，
按提示完成安装向导（设置管理员账号）。

## 三、systemd 常驻部署

**方式 A：使用自带 deploy.sh**（适配 `/www/wwwroot/ruoyi/bt` 路径）：

```bash
sudo bash deploy.sh
# 复制二进制/配置并安装 ruoyicpp.service
```

**方式 B：手动安装（任意路径）**：

```bash
sudo mkdir -p /opt/ruoyicpp
sudo cp ruoyicpp config.json /opt/ruoyicpp/
sudo cp ruoyicpp.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now ruoyicpp
systemctl status ruoyicpp
```

> 修改安装路径时编辑 service 里的 `WorkingDirectory`/`ExecStart`。

日志：`/var/log/ruoyicpp/ruoyicpp.log`

## 四、配置说明

`config.json` 关键项：

| 配置 | 说明 |
|---|---|
| `listeners[].port` | 面板监听端口（默认 7800） |
| `listeners[].https` | HTTPS 开关 |
| `app.document_root` | 前端目录（已内嵌，保持默认即可） |
| `app.threads_num` | 工作线程数（默认 4） |
| `app.log_terminal` | 终端日志开关（面板内也可改） |

数据库文件 `ruoyicpp.db`、密钥 `ruoyicpp.db.key` 与 `license.lic`
与二进制同目录，备份/迁移时三者一起带走（缺 `.key` 则数据库无法打开）。

## 五、节点 Agent（被管主机接入）

面板「节点」页面添加节点获取 `nk_` token 后，在被管机执行：

```bash
# Go agent（推荐，实时监控+全功能）
./ruoyicpp-agent-linux-amd64 -server wss://面板IP:端口/ws/agen -token nk_xxx -insecure -install

# 或一键脚本
curl -fsSL http://面板IP:7800/agent/install.sh | \
  bash -s -- wss://面板IP:端口/ws/agen nk_xxx insecure

# Python agent（无 Go 环境，仅任务轮询）
curl -sL http://面板IP:7800/agent.py | \
  python3 - --server http://面板IP:7800 --token nk_xxx
```

`agent -install` 自动注册 systemd 常驻；`-uninstall` 卸载。
被管端无需开放任何入站端口，agent 主动外连面板。

## 六、常用入口

- 桌面端：`http://IP:7800/`
- 移动端：`http://IP:7800/m/`
- API 文档：面板内「API 文档」页

## 七、升级与回滚

1. 停服务：`systemctl stop ruoyicpp`
2. 替换同目录 `ruoyicpp` 二进制（保留 `config.json` / `ruoyicpp.db` / `license.lic`）
3. 启动：`systemctl start ruoyicpp`

面板内「运维工具 → 面板备份」可备份配置；「部署」功能支持应用版本回滚。

## 八、安全建议

- 首次登录后立即修改默认密码、开启 TOTP 两步验证
- 面板仅内网使用时建议防火墙限制 7800 访问来源
- 定期查看「安全 → 主机威胁巡检」结果
- 生产环境用 HTTPS（面板支持证书管理/自动续签）

## 九、常见问题

**Q: 启动报 `[db] 密钥错误或库为明文 ... file is not a database`？**

数据库为 SQLCipher 整库加密，密钥优先级：`RUOYICPP_DB_KEY` 环境变量 >
`ruoyicpp.db.key` 文件 > 自动生成。`ruoyicpp.db` 与 `ruoyicpp.db.key`
必须配套，单独拷贝其一会导致此错误。

- **新环境/不需要旧数据**：备份后删除重建即可（面板自动生成新密钥）：

  ```bash
  cd /opt/ruoyicpp   # 或实际部署目录
  mv ruoyicpp.db ruoyicpp.db.bak 2>/dev/null
  mv ruoyicpp.db.key ruoyicpp.db.key.bak 2>/dev/null
  rm -f ruoyicpp.db-wal ruoyicpp.db-shm
  ./ruoyicpp
  ```

- **需要保留旧数据**：把原机器上配套的 `ruoyicpp.db.key` 一并拷贝到
  `ruoyicpp.db` 同目录（或启动时设 `RUOYICPP_DB_KEY=<原密钥>`）。
  缺 key 的加密库数据无法恢复。

**Q: 移动端静态站点（独立端口/域名）怎么反代 API？**

移动端是 hash 路由的纯静态 SPA，页面不需要伪静态；但 `/api/`、`/ws/`
必须反代到面板后端，否则登录和数据请求全部失败。在该站点的
nginx 伪静态/重写配置中加入：

```nginx
# API 反代到面板后端（按实际后端地址调整）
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

# WebSocket（节点实时通道等）
location /ws/ {
    proxy_pass http://127.0.0.1:7800;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_read_timeout 3600s;
}

# 兜底：直接访问 /install /login 等路径时回 index.html
location / {
    try_files $uri $uri/ /index.html;
}
```

> 也可以不部署静态站：面板本身内嵌移动端，直接访问
> `http://面板IP:7800/m/` 即可（会自动 301 补尾斜杠）。

## 十、技术支持

- 发布仓库：https://github.com/ruoyicpp/ruoyi-panel
- Agent 开源仓库：`ruoyi-panel/ruoyicpp-agent/` 目录
- 文档与反馈：见随包文档 / 官网
