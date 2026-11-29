# Contributing

[English](CONTRIBUTING.md) | [中文](CONTRIBUTING.zh-CN.md)

Thanks for your interest in ruoyicpp-agent!

## Ground rules

- **Zero dependencies**: this agent is pure Go standard library on
  purpose — managed nodes may be offline/air-gapped. Do not add
  third-party modules without a strong reason (discuss first).
- Keep platform splits in the existing `*_linux.go` / `*_other.go`
  convention; Windows support is best-effort.
- Security-sensitive paths (RPC dispatch, PTY, sandbox) must keep
  their whitelist/guard checks — see `PROTOCOL.md`.

## Development

```bash
go build ./...
go test ./...
go vet ./...
gofmt -l .        # must print nothing
```

Cross-compile check before submitting:

```bash
CGO_ENABLED=0 GOOS=linux   GOARCH=amd64 go build ./...
CGO_ENABLED=0 GOOS=linux   GOARCH=arm64 go build ./...
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./...
```

## Pull requests

1. Fork, branch from `main`, keep commits focused
2. `go test ./...` and `gofmt` clean
3. Describe protocol-visible changes in the PR — frame format,
   message types, or RPC methods affect panel compatibility
4. Bump `version` in `main.go` if the change is user-visible

Protocol changes require panel-side coordination — open an issue
discussing compatibility before implementing.
