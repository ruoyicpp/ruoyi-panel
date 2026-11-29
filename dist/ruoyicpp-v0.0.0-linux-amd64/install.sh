#!/bin/bash
# ruoyicpp Go agent 一条命令安装（B/C/D 节点上跑）：
#   curl -fsSL http://面板:7800/agent/install.sh | \
#     bash -s -- wss://面板:443/入口/ws/agen nk_xxx [insecure]
# 或直接：
#   ./install.sh wss://面板IP:7800/ws/agen nk_xxx insecure

set -e
SERVER="$1"; TOKEN="$2"; INSECURE="$3"
[ -z "$SERVER" ] || [ -z "$TOKEN" ] && {
    echo "usage: $0 <server_ws_url> <nk_token> [insecure]" >&2; exit 1; }

BIN=/usr/local/bin/ruoyicpp-agent

# 1) 已有二进制直接用，没有则从面板拉（面板可静态托管 dist/）
if [ ! -x "$BIN" ]; then
    DL="${SERVER/wss:/http:}"; DL="${DL/ws:/http:}"
    DL="${DL%%/ws/agen*}/dist/ruoyicpp-agent"
    echo ">> downloading $DL"
    curl -fsSL "$DL" -o "$BIN" || {
        echo "download failed — 请手动把 ruoyicpp-agent 放到 $BIN" >&2; exit 1; }
    chmod +x "$BIN"
fi

ARGS="-server $SERVER -token $TOKEN"
[ "$INSECURE" = "insecure" ] && ARGS="$ARGS -insecure"

# 2) systemd 常驻
$BIN $ARGS -install && {
    echo ">> installed & started: systemctl status ruoyicpp-agent"
    exit 0
}

# 3) 无 systemd 兜底 nohup
echo ">> no systemd, fallback nohup"
nohup $BIN $ARGS >/var/log/ruoyicpp-agent.log 2>&1 &
echo "pid=$!"
