# Deployment Guide

[English](DEPLOYMENT.md) | [中文](DEPLOYMENT.zh-CN.md)

This guide covers deploying the **ruoyicpp panel** (closed-source
binary) and connecting node agents. For agent-only usage see the
[README](../README.md).

## Requirements

- Linux (Ubuntu/Debian/CentOS etc., x86_64)
- root privileges (site management, firewall, software installs)
- No dependencies — single static binary with embedded frontend

## Quick start

```bash
tar -xzf ruoyicpp-vX.Y.Z-linux-amd64.tar.gz
cd ruoyicpp-vX.Y.Z-linux-amd64
./ruoyicpp
```

Listens on `0.0.0.0:7800` by default; open `http://<server-ip>:7800`
and finish the install wizard (admin account).

## systemd deployment

**Option A — bundled `deploy.sh`** (installs to `/www/wwwroot/ruoyi/bt`):

```bash
sudo bash deploy.sh
```

**Option B — manual (any path)**:

```bash
sudo mkdir -p /opt/ruoyicpp
sudo cp ruoyicpp config.json /opt/ruoyicpp/
sudo cp ruoyicpp.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now ruoyicpp
```

Edit `WorkingDirectory`/`ExecStart` in the unit if you use a
non-default path.

Logs: `/var/log/ruoyicpp/ruoyicpp.log`

## Configuration

Key `config.json` fields:

| Key | Description |
|---|---|
| `listeners[].port` | Panel port (default 7800) |
| `listeners[].https` | HTTPS toggle |
| `app.document_root` | Frontend dir (embedded, keep default) |
| `app.threads_num` | Worker threads (default 4) |
| `app.log_terminal` | Terminal log toggle |

`ruoyicpp.db`, `license.lic` and `ruoyicpp.db.key` live next to the
binary — back them up together when migrating.

## Node agents

After adding a node in the panel's **Nodes** page you get an `nk_`
token. On the managed host:

```bash
# Go agent (recommended)
./ruoyicpp-agent-linux-amd64 \
  -server wss://<panel>:<port>/ws/agen -token nk_xxx -insecure -install

# or one-liner
curl -fsSL http://<panel>:7800/agent/install.sh | \
  bash -s -- wss://<panel>:7800/ws/agen nk_xxx insecure

# Python agent (no Go runtime, task polling only)
curl -sL http://<panel>:7800/agent.py | \
  python3 - --server http://<panel>:7800 --token nk_xxx
```

`-install` registers a systemd unit; `-uninstall` removes it.
Managed nodes need **no inbound ports** — the agent dials out.

## Upgrade / rollback

1. `systemctl stop ruoyicpp`
2. Replace the `ruoyicpp` binary (keep `config.json`, `ruoyicpp.db`,
   `license.lic`)
3. `systemctl start ruoyicpp`

Panel backup/restore is available under **Ops Tools → Panel Backup**;
app-level rollback under **Deploy**.

## Mobile frontend

The panel embeds the mobile SPA — no separate deployment needed:
`http://<panel>:7800/m/` (auto-redirects to trailing slash).

If you serve the mobile build as a **static site** on a separate port or
domain, it uses hash routing (no pseudo-static needed), but `/api/` and
`/ws/` must be reverse-proxied to the panel backend:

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

## Security checklist

- Change the default password and enable TOTP after first login
- Restrict port 7800 to trusted sources if the panel is LAN-only
- Review **Security → Threat Patrol** findings regularly
- Use HTTPS in production (built-in cert management / ACME)
