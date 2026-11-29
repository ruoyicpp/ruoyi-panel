# 贡献指南

[English](CONTRIBUTING.md) | [中文](CONTRIBUTING.zh-CN.md)

---

感谢对 ruoyicpp-agent 的关注！

## 基本原则

- **零依赖**：agent 刻意只用 Go 标准库——被管节点可能离线/内网。
  不要随意引入第三方模块（先提 issue 讨论）。
- 沿用现有 `*_linux.go` / `*_other.go` 平台拆分约定；
  Windows 支持是 best-effort。
- 安全敏感路径（RPC 分发、PTY、沙箱）必须保留白名单/守卫校验，
  见 `PROTOCOL.md`。

## 开发

```bash
go build ./...
go test ./...
go vet ./...
gofmt -l .        # 必须无输出
```

提交前交叉编译验证：

```bash
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
```

## Pull Request

1. Fork 后从 `main` 拉分支，commit 聚焦单一改动
2. `go test ./...` 通过、`gofmt` 干净
3. 涉及协议的改动（帧格式/消息类型/RPC 方法）请在 PR 中说明——
   影响面板兼容性
4. 用户可见的改动请在 `main.go` 里 bump `version`

协议变更需要面板侧配合——先开 issue 讨论兼容性再动手实现。
