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

数据库文件 `ruoyicpp.db` 与 `license.lic` 与二进制同目录，
备份/迁移时三者一起带走。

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

## 九、技术支持

- Agent 开源仓库：https://github.com/`<org>`/ruoyicpp-agent
- 文档与反馈：见随包文档 / 官网
