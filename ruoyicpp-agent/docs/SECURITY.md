# Security Policy

[English](SECURITY.md) | [中文](SECURITY.zh-CN.md)


## Reporting a vulnerability

Please **do not** open a public issue for security vulnerabilities.

- Email: ruoyicpp@outlook.com
- Or open a private security advisory on GitHub:
  Security tab → "Report a vulnerability"

Please include:

- Affected component (agent / protocol / installer)
- Steps to reproduce or proof of concept
- Impact assessment

You can expect an initial response within 72 hours.

## Supported versions

| Version | Supported |
|---|---|
| 0.1.x   | ✅ latest |
| < 0.1   | ❌        |

## Security notes for operators

- The agent token (`nk_…`) is a shared secret — treat it like a
  password. Rotate it from the panel if leaked.
- `wss://` is strongly recommended; `-insecure` disables TLS
  verification and should only be used on trusted LANs.
- The RPC surface is whitelist-based; unknown methods are rejected.
  Keep the agent updated.
