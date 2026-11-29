# 安全策略

[English](SECURITY.md) | [中文](SECURITY.zh-CN.md)

---

## 漏洞报告

请**不要**在公开 issue 中报告安全漏洞。

- 邮箱：ruoyicpp@outlook.com
- 或在 GitHub 私密上报：Security → "Report a vulnerability"

请附上：受影响组件、复现步骤/PoC、影响评估。
我们会在 72 小时内首次回复。

## 支持的版本

| 版本   | 支持 |
|---|---|
| 0.1.x  | ✅ 最新 |
| < 0.1  | ❌     |

## 运维安全提示

- 节点 token（`nk_…`）是共享密钥——按密码对待，泄露后在面板轮换。
- 强烈建议 `wss://`；`-insecure` 会跳过 TLS 校验，仅限可信内网。
- RPC 面是白名单制，未知方法一律拒绝。请保持 agent 更新。
