#!/usr/bin/env python3
"""ruoyicpp 面板节点 agent（纯 stdlib，零依赖）

用法:
    python3 agent.py --server http://面板IP:7800[/入口] --token nk_xxx [--interval 5]

一键部署（在面板「节点」页添加节点后获得）:
    curl -sL http://面板IP:7800/agent.py | python3 - --server http://面板IP:7800 --token nk_xxx

协议:
    POST {server}/api/agent/hello   {token, info:{hostname,os,load,mem_pct,disk_pct}}
    GET  {server}/api/agent/tasks   ?token=        → {items:[{id,type,payload}]}
    POST {server}/api/agent/result  {token, task_id, status, output}
"""

import argparse
import json
import os
import platform
import shutil
import signal
import socket
import subprocess
import sys
import time
import urllib.error
import urllib.parse
import urllib.request

_running = True


def _sigterm(signum, frame):
    global _running
    _running = False


def http_json(method, url, body=None, timeout=10):
    data = None
    headers = {"Content-Type": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, headers=headers,
                                 method=method)
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode() or "{}")


def collect_info():
    info = {"hostname": socket.gethostname(),
            "os": f"{platform.system()} {platform.release()}"}
    try:
        load = os.getloadavg()
        info["load"] = round(load[0], 2)
        info["cpu_cores"] = os.cpu_count() or 1
    except (OSError, AttributeError):
        pass
    try:
        mem = {}
        with open("/proc/meminfo") as f:
            for line in f:
                k, _, v = line.partition(":")
                mem[k] = int(v.strip().split()[0])  # kB
        total = mem.get("MemTotal", 0)
        avail = mem.get("MemAvailable", 0)
        if total:
            info["mem_pct"] = round((total - avail) * 100.0 / total, 1)
    except Exception:
        pass
    try:
        du = shutil.disk_usage("/")
        info["disk_pct"] = round(du.used * 100.0 / du.total, 1)
    except Exception:
        pass
    return info


def run_task(task):
    """执行 shell 任务，返回 (status, output)"""
    try:
        r = subprocess.run(task["payload"], shell=True, timeout=300,
                           stdout=subprocess.PIPE,
                           stderr=subprocess.STDOUT, text=True,
                           errors="replace")
        out = (r.stdout or "")[:240 * 1024]
        status = "done" if r.returncode == 0 else "failed"
        if status == "failed":
            out += f"\n[exit {r.returncode}]"
        return status, out
    except subprocess.TimeoutExpired:
        return "failed", "[timeout 300s]"
    except Exception as e:
        return "failed", f"[agent error] {e}"


UNIT_NAME = "ruoyicpp-agent"


def install_service(server, token, interval):
    """生成 systemd unit 并 enable --now。需 root。"""
    if os.geteuid() != 0:
        print("[agent] --install 需要 root", file=sys.stderr)
        return 1
    if not os.path.isdir("/run/systemd/system"):
        print("[agent] 未检测到 systemd（/run/systemd/system）",
              file=sys.stderr)
        return 1
    script = os.path.realpath(sys.argv[0])
    unit = f"""[Unit]
Description=ruoyicpp node agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/bin/env python3 {script} --server {server} --token {token} --interval {interval}
Restart=always
RestartSec=5
# 掉线不拖垮：只留最小权限面，agent 本来就是执行远端命令的
NoNewPrivileges=false

[Install]
WantedBy=multi-user.target
"""
    path = f"/etc/systemd/system/{UNIT_NAME}.service"
    with open(path, "w") as f:
        f.write(unit)
    for cmd in (["systemctl", "daemon-reload"],
                ["systemctl", "enable", "--now", UNIT_NAME]):
        r = subprocess.run(cmd, capture_output=True, text=True)
        if r.returncode != 0:
            print(f"[agent] {' '.join(cmd)}: {r.stderr.strip()}",
                  file=sys.stderr)
            return 1
    print(f"[agent] installed as {UNIT_NAME}.service (enabled+started)")
    return 0


def uninstall_service():
    if os.geteuid() != 0:
        print("[agent] --uninstall 需要 root", file=sys.stderr)
        return 1
    path = f"/etc/systemd/system/{UNIT_NAME}.service"
    subprocess.run(["systemctl", "disable", "--now", UNIT_NAME],
                   capture_output=True)
    subprocess.run(["systemctl", "daemon-reload"], capture_output=True)
    try:
        os.remove(path)
    except OSError:
        pass
    print(f"[agent] {UNIT_NAME} removed")
    return 0


def main():
    ap = argparse.ArgumentParser(description="ruoyicpp node agent")
    ap.add_argument("--server",
                    help="面板地址，含安全入口前缀，如 http://ip:7800/abc/")
    ap.add_argument("--token", help="节点 token（nk_ 开头）")
    ap.add_argument("--interval", type=float, default=5.0,
                    help="轮询间隔秒，默认 5")
    ap.add_argument("--install", action="store_true",
                    help="注册 systemd 服务并启动（需 root）")
    ap.add_argument("--uninstall", action="store_true",
                    help="停止并移除 systemd 服务")
    args = ap.parse_args()

    if args.uninstall:
        sys.exit(uninstall_service())
    if args.install:
        if not args.server or not args.token:
            ap.error("--install 需要 --server 和 --token")
        sys.exit(install_service(args.server.rstrip("/"), args.token,
                                 args.interval))

    if not args.server or not args.token:
        ap.error("--server 和 --token 必填（或用 --install/--uninstall）")

    server = args.server.rstrip("/")
    token = args.token
    if not token.startswith("nk_"):
        print("[agent] token 应以 nk_ 开头", file=sys.stderr)
        sys.exit(1)

    signal.signal(signal.SIGTERM, _sigterm)
    signal.signal(signal.SIGINT, _sigterm)

    hello_url = f"{server}/api/agent/hello"
    tasks_url = (f"{server}/api/agent/tasks?token="
                 f"{urllib.parse.quote(token)}")
    result_url = f"{server}/api/agent/result"

    print(f"[agent] server={server} interval={args.interval}s",
          flush=True)

    while _running:
        try:
            # 心跳 + 上报
            http_json("POST", hello_url,
                      {"token": token, "info": collect_info()})
            # 拉任务
            res = http_json("GET", tasks_url)
            for task in res.get("items", []):
                print(f"[agent] exec task #{task['id']}: "
                      f"{task.get('payload', '')[:80]}", flush=True)
                status, output = run_task(task)
                try:
                    http_json("POST", result_url,
                              {"token": token, "task_id": task["id"],
                               "status": status, "output": output})
                except Exception as e:
                    print(f"[agent] report #{task['id']} failed: {e}",
                          file=sys.stderr, flush=True)
        except urllib.error.HTTPError as e:
            if e.code == 401:
                print("[agent] token 无效（401），退出", file=sys.stderr)
                sys.exit(2)
            print(f"[agent] http {e.code}: {e.reason}",
                  file=sys.stderr, flush=True)
            time.sleep(min(args.interval * 3, 30))
            continue
        except Exception as e:
            print(f"[agent] poll error: {e}", file=sys.stderr, flush=True)
        # 可中断 sleep
        t = 0.0
        while _running and t < args.interval:
            time.sleep(0.5)
            t += 0.5

    print("[agent] stopped", flush=True)


if __name__ == "__main__":
    main()
