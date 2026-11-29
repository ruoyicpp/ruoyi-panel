//go:build linux

package main

// systemd 安装/卸载：写 unit 到 /etc/systemd/system/ruoyicpp-agent.service。
// token 不写进 ExecStart（避免明文出现在 unit 文件/进程命令行），改写入
// 0600 的 EnvironmentFile /etc/ruoyicpp-agent.env，unit 用 EnvironmentFile 引用。

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const unitName = "ruoyicpp-agent.service"
const unitPath = "/etc/systemd/system/" + unitName
const envPath = "/etc/ruoyicpp-agent.env"

func installService(server, token string) error {
	if server == "" || token == "" {
		return errors.New("install requires -server and -token")
	}
	if os.Geteuid() != 0 {
		return errors.New("install requires root")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.Abs(exe)

	args := fmt.Sprintf("-server %q", server)
	if *insecure {
		args += " -insecure"
	}

	// token 走 0600 的 EnvironmentFile。systemd 双引号内 \ 与 " 需转义。
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(token)
	env := fmt.Sprintf("AGEN_TOKEN=\"%s\"\n", esc)
	if err := os.WriteFile(envPath, []byte(env), 0o600); err != nil {
		return err
	}
	// 存量文件可能权限过宽，强制收紧
	if err := os.Chmod(envPath, 0o600); err != nil {
		return err
	}

	unit := fmt.Sprintf(`[Unit]
Description=ruoyicpp node agent (agen)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=-%s
ExecStart=%s %s
Restart=always
RestartSec=5
User=root

[Install]
WantedBy=multi-user.target
`, envPath, exe, args)

	if err := os.WriteFile(unitPath, []byte(unit), 0o600); err != nil {
		return err
	}
	if err := os.Chmod(unitPath, 0o600); err != nil {
		return err
	}
	for _, cmd := range [][]string{
		{"daemon-reload"},
		{"enable", "--now", unitName},
	} {
		c := exec.Command("systemctl", cmd...)
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s: %v: %s",
				strings.Join(cmd, " "), err, out)
		}
	}
	return nil
}

func uninstallService() error {
	if os.Geteuid() != 0 {
		return errors.New("uninstall requires root")
	}
	exec.Command("systemctl", "disable", "--now", unitName).Run()
	if err := os.Remove(unitPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	// 清理内含明文 token 的 env 文件
	if err := os.Remove(envPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	exec.Command("systemctl", "daemon-reload").Run()
	return nil
}
