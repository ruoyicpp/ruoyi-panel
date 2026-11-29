//go:build linux

package main

// rpc.go 白名单方法的 Linux 实现：文件/systemd/cron(iptables)/docker/nginx
// 约定：出错返回 error，调用方统一 ok=false+err。

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func run(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// ---------- 文件 ----------

// protectedPrefixes 系统关键目录：agent 以 root 运行，写/删这些前缀下的
// 文件足以搞垮主机或提权。仅拦写入/破坏性操作；读取/列举放行（文件管理器
// 需要浏览 /etc 等做运维）。
var protectedPrefixes = []string{
	"/etc", "/usr", "/boot", "/dev", "/proc", "/sys",
	"/bin", "/sbin", "/lib", "/lib64", "/var/lib",
}

// denySystemPath 校验写入/破坏性操作的路径：拒绝根路径与系统关键前缀。
// 先 filepath.Clean 归一（挡 /etc/../www 之类穿越），再做前缀比较。
func denySystemPath(p string) error {
	if p == "" {
		return errors.New("path required")
	}
	cp := filepath.Clean(p)
	if cp == "/" || cp == "." {
		return errors.New("refuse root path")
	}
	for _, pre := range protectedPrefixes {
		if cp == pre || strings.HasPrefix(cp, pre+"/") {
			return fmt.Errorf("path %q under protected prefix %q", cp, pre)
		}
	}
	return nil
}

func fileList(r *rpcResp, path string) error {
	if path == "" {
		path = "/"
	}
	ents, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	type e struct {
		Name  string `json:"name"`
		Size  int64  `json:"size"`
		Mtime int64  `json:"mtime"`
		Dir   bool   `json:"dir"`
		Perm  string `json:"perm"`
	}
	out := make([]e, 0, len(ents))
	for _, en := range ents {
		fi, err := en.Info()
		if err != nil {
			continue
		}
		out = append(out, e{en.Name(), fi.Size(),
			fi.ModTime().Unix(), en.IsDir(), fi.Mode().String()})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return out[i].Name < out[j].Name
	})
	r.setBlob(map[string]any{"path": path, "entries": out})
	return nil
}

func fileRead(r *rpcResp, path string) error {
	if path == "" {
		return errors.New("path required")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return errors.New("is a directory")
	}
	const maxRead = 8 << 20
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, maxRead+1)
	n, _ := f.Read(buf)
	// 用 json.Marshal 转义——Go 的 %q 会产出 JSON 不接受的转义
	// （非法 UTF-8、\x 转义等），导致面板侧 JSON.parse 失败。
	b, _ := json.Marshal(map[string]any{
		"path": path, "content": string(buf[:n]), "truncated": n > maxRead,
	})
	r.blob = b
	return nil
}

func fileWrite(path, content string) error {
	if err := denySystemPath(path); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func fileMkdir(path string) error {
	if err := denySystemPath(path); err != nil {
		return err
	}
	return os.MkdirAll(path, 0o755)
}

func fileRemove(path string) error {
	if err := denySystemPath(path); err != nil {
		return err
	}
	return os.RemoveAll(path)
}

func fileRename(from, to string) error {
	if err := denySystemPath(from); err != nil {
		return err
	}
	if err := denySystemPath(to); err != nil {
		return err
	}
	return os.Rename(from, to)
}

// fileReadChunk：分片下载（备份产物等大文件取回用）
// offset/size 由调用方控制，单片 ≤1MB；返回 blob={data(base64),eof,total}
func fileReadChunk(r *rpcResp, path string, offset, size int64) error {
	if path == "" {
		return errors.New("path required")
	}
	if size <= 0 || size > 1<<20 {
		size = 1 << 20
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if fi.IsDir() {
		return errors.New("is a directory")
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= fi.Size() {
		r.blob = []byte(fmt.Sprintf(
			`{"eof":true,"total":%d,"data":""}`, fi.Size()))
		return nil
	}
	if _, err := f.Seek(offset, 0); err != nil {
		return err
	}
	buf := make([]byte, size)
	n, _ := f.Read(buf)
	b64 := base64.StdEncoding.EncodeToString(buf[:n])
	eof := offset+int64(n) >= fi.Size()
	r.blob = []byte(fmt.Sprintf(
		`{"eof":%v,"total":%d,"data":"%s"}`, eof, fi.Size(), b64))
	return nil
}

// fileWriteChunk：分片上传（大文件部署/备份上传）
// data=base64，offset=-1 追加；返回 {offset, size} 供断点续传
func fileWriteChunk(r *rpcResp, path, b64 string, offset int64) error {
	if err := denySystemPath(path); err != nil {
		return err
	}
	if b64 == "" {
		return errors.New("data required")
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return fmt.Errorf("bad base64: %w", err)
	}
	if len(data) > 1<<20 {
		return errors.New("chunk >1MB")
	}
	var f *os.File
	if offset < 0 {
		f, err = os.OpenFile(path,
			os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	} else {
		f, err = os.OpenFile(path,
			os.O_CREATE|os.O_WRONLY, 0o644)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if offset >= 0 {
		if _, err := f.Seek(offset, 0); err != nil {
			return err
		}
	}
	pos, _ := f.Seek(0, 1)
	if _, err := f.Write(data); err != nil {
		return err
	}
	fi, _ := f.Stat()
	var total int64
	if fi != nil {
		total = fi.Size()
	}
	r.blob = []byte(fmt.Sprintf(
		`{"offset":%d,"size":%d}`, pos, total))
	return nil
}

// certDeploy：写证书到 /etc/nginx/certs/<name>.* 并可选 reload
func certDeploy(r *rpcResp, name, certPem, keyPem string, reload bool) error {
	if name == "" || certPem == "" || keyPem == "" {
		return errors.New("name/cert/key required")
	}
	name = filepath.Base(name) // 防路径穿越
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' ||
			c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_') {
			return fmt.Errorf("bad cert name %q", name)
		}
	}
	dir := "/etc/nginx/certs"
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(dir+"/"+name+".crt",
		[]byte(certPem), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(dir+"/"+name+".key",
		[]byte(keyPem), 0o600); err != nil {
		return err
	}
	r.kvSet("cert_path", dir+"/"+name+".crt")
	r.kvSet("key_path", dir+"/"+name+".key")
	if reload {
		if err := nginxReload(r); err != nil {
			r.kvSet("reload_error", err.Error())
			// 不 fail 整体——证书已落盘，reload 错误单独上报
		}
	}
	return nil
}

// ---------- systemd ----------

func svcStatus(r *rpcResp, name string) error {
	if name == "" {
		return errors.New("name required")
	}
	out, _ := run("systemctl", "status", name, "--no-pager", "-l")
	r.kvSet("output", out)
	act, _ := run("systemctl", "is-active", name)
	en, _ := run("systemctl", "is-enabled", name)
	r.kvSet("active", act)
	r.kvSet("enabled", en)
	return nil
}

func svcAction(name, action string) error {
	switch action {
	case "start", "stop", "restart", "reload", "enable", "disable":
	default:
		return fmt.Errorf("bad action %q", action)
	}
	if name == "" {
		return errors.New("name required")
	}
	out, err := run("systemctl", action, name)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

// ---------- cron（/etc/cron.d/ruoyicpp-agent） ----------

const cronFile = "/etc/cron.d/ruoyicpp-agent"

func readCronJobs() ([]string, error) {
	b, err := os.ReadFile(cronFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var jobs []string
	for _, ln := range strings.Split(string(b), "\n") {
		ln = strings.TrimSpace(ln)
		if ln != "" && !strings.HasPrefix(ln, "#header") {
			jobs = append(jobs, ln)
		}
	}
	return jobs, nil
}

func writeCronJobs(jobs []string) error {
	var sb strings.Builder
	sb.WriteString("#header managed by ruoyicpp-agent\n")
	for _, j := range jobs {
		sb.WriteString(j + "\n")
	}
	return os.WriteFile(cronFile, []byte(sb.String()), 0o644)
}

func cronList(r *rpcResp) error {
	jobs, err := readCronJobs()
	if err != nil {
		return err
	}
	r.setBlob(map[string]any{"jobs": jobs})
	return nil
}

func cronAdd(spec, cmd string) error {
	if spec == "" || cmd == "" {
		return errors.New("spec/cmd required")
	}
	// spec 形如 "*/5 * * * *"；整行 = spec + " root " + cmd
	jobs, err := readCronJobs()
	if err != nil {
		return err
	}
	jobs = append(jobs, fmt.Sprintf("%s root %s", spec, cmd))
	return writeCronJobs(jobs)
}

func cronDel(id string) error {
	i, err := strconv.Atoi(id)
	if err != nil {
		return err
	}
	jobs, err := readCronJobs()
	if err != nil {
		return err
	}
	if i < 0 || i >= len(jobs) {
		return errors.New("index out of range")
	}
	jobs = append(jobs[:i], jobs[i+1:]...)
	return writeCronJobs(jobs)
}

func cronToggle(id string, on bool) error {
	i, err := strconv.Atoi(id)
	if err != nil {
		return err
	}
	jobs, err := readCronJobs()
	if err != nil {
		return err
	}
	if i < 0 || i >= len(jobs) {
		return errors.New("index out of range")
	}
	if on {
		jobs[i] = strings.TrimPrefix(jobs[i], "# ")
	} else if !strings.HasPrefix(jobs[i], "# ") {
		jobs[i] = "# " + jobs[i]
	}
	return writeCronJobs(jobs)
}

func cronRun(r *rpcResp, id string) error {
	i, err := strconv.Atoi(id)
	if err != nil {
		return err
	}
	jobs, err := readCronJobs()
	if err != nil {
		return err
	}
	if i < 0 || i >= len(jobs) {
		return errors.New("index out of range")
	}
	job := strings.TrimPrefix(jobs[i], "# ")
	// 取 spec 之后的命令部分（5 段 spec + " root " + cmd）
	parts := strings.Fields(job)
	if len(parts) < 7 {
		return errors.New("malformed job")
	}
	cmdline := strings.Join(parts[6:], " ")
	out, err := exec.Command("/bin/sh", "-c", cmdline).CombinedOutput()
	r.kvSet("output", string(out))
	return err
}

// ---------- 防火墙（iptables INPUT） ----------

func fwList(r *rpcResp) error {
	out, err := run("iptables", "-L", "INPUT", "-n", "--line-numbers", "-v")
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	r.kvSet("rules", out)
	return nil
}

func fwAdd(proto, port, action, source string) error {
	if port == "" {
		return errors.New("port required")
	}
	if proto == "" {
		proto = "tcp"
	}
	target := "ACCEPT"
	switch strings.ToUpper(action) {
	case "DROP", "REJECT", "ACCEPT":
		target = strings.ToUpper(action)
	}
	args := []string{"-A", "INPUT", "-p", proto, "--dport", port}
	if source != "" {
		args = append(args, "-s", source)
	}
	args = append(args, "-j", target)
	out, err := run("iptables", args...)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

func fwDel(num string) error {
	if num == "" {
		return errors.New("num required")
	}
	out, err := run("iptables", "-D", "INPUT", num)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

// ---------- docker ----------

func dockerPS(r *rpcResp) error {
	out, err := run("docker", "ps", "-a",
		"--format", `{"id":"{{.ID}}","name":"{{.Names}}","image":"{{.Image}}","status":"{{.Status}}","state":"{{.State}}","ports":"{{.Ports}}"}`)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	// 每行已是一条 JSON 对象，拼成数组
	if out == "" {
		r.blob = []byte("[]")
		return nil
	}
	r.blob = []byte("[" + strings.Join(strings.Split(out, "\n"), ",") + "]")
	return nil
}

func dockerImages(r *rpcResp) error {
	out, err := run("docker", "images",
		"--format", `{"id":"{{.ID}}","repo":"{{.Repository}}","tag":"{{.Tag}}","size":"{{.Size}}","created":"{{.CreatedSince}}"}`)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	if out == "" {
		r.blob = []byte("[]")
		return nil
	}
	r.blob = []byte("[" + strings.Join(strings.Split(out, "\n"), ",") + "]")
	return nil
}

func dockerAction(typ, op, id string) error {
	if id == "" {
		return errors.New("id required")
	}
	var args []string
	switch typ {
	case "container":
		switch op {
		case "start", "stop", "restart", "rm", "pause", "unpause":
			args = []string{op, id}
		default:
			return fmt.Errorf("bad op %q", op)
		}
	case "image":
		if op != "rmi" {
			return fmt.Errorf("bad op %q", op)
		}
		args = []string{"rmi", id}
	default:
		return fmt.Errorf("bad type %q", typ)
	}
	out, err := run("docker", args...)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

func dockerLogs(r *rpcResp, id, lines string) error {
	if id == "" {
		return errors.New("id required")
	}
	if lines == "" {
		lines = "200"
	}
	out, err := run("docker", "logs", "--tail", lines, id)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	r.kvSet("output", out)
	return nil
}

// ---------- nginx ----------

func nginxTest(r *rpcResp) error {
	out, err := run("nginx", "-t")
	r.kvSet("output", out)
	return err
}

func nginxReload(r *rpcResp) error {
	out, err := run("systemctl", "reload", "nginx")
	if err != nil {
		out, err = run("nginx", "-s", "reload")
	}
	r.kvSet("output", out)
	return err
}

func nginxWriteVhost(name, content string) error {
	if name == "" || content == "" {
		return errors.New("name/content required")
	}
	// 安全名：防路径穿越
	name = filepath.Base(name)
	if !strings.HasSuffix(name, ".conf") {
		name += ".conf"
	}
	// sites-available 优先，其次 conf.d
	candidates := []string{
		"/etc/nginx/sites-available/" + name,
		"/etc/nginx/conf.d/" + name,
	}
	var dst string
	for _, c := range candidates {
		if _, err := os.Stat(filepath.Dir(c)); err == nil {
			dst = c
			break
		}
	}
	if dst == "" {
		return errors.New("no nginx conf dir found")
	}
	if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
		return err
	}
	// sites-available 还要 link 到 enabled
	if strings.Contains(dst, "sites-available") {
		link := "/etc/nginx/sites-enabled/" + name
		os.Remove(link)
		if err := os.Symlink(dst, link); err != nil {
			return err
		}
	}
	return nil
}

// ---------- 杂项 ----------

func sysDf(r *rpcResp) error {
	out, err := run("df", "-h", "-x", "tmpfs", "-x", "devtmpfs")
	if err != nil {
		return err
	}
	r.kvSet("output", out)
	return nil
}

func sysUname(r *rpcResp) error {
	out, _ := run("uname", "-a")
	r.kvSet("uname", out)
	hn, _ := os.Hostname()
	r.kvSet("hostname", hn)
	r.kvSet("time", time.Now().Format(time.RFC3339))
	return nil
}

func pkgList(r *rpcResp) error {
	var out string
	var err error
	if _, e := os.Stat("/usr/bin/dpkg-query"); e == nil {
		out, err = run("dpkg-query", "-W",
			"-f=${Package} ${Version}\n")
	} else if _, e := os.Stat("/usr/bin/rpm"); e == nil {
		out, err = run("rpm", "-qa", "--queryformat",
			"%{NAME} %{VERSION}\n")
	} else {
		return errors.New("no pkg manager found")
	}
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	lines := strings.Split(out, "\n")
	if len(lines) > 500 {
		lines = lines[:500]
	}
	r.setBlob(map[string]any{"packages": lines, "truncated": len(lines) >= 500})
	return nil
}

// ---------- 端口（/proc/net/{tcp,tcp6,udp,udp6} 监听态） ----------

func portList(r *rpcResp) error {
	type port struct {
		Proto string `json:"proto"`
		Port  int    `json:"port"`
		Pid   int    `json:"pid,omitempty"`
		Comm  string `json:"comm,omitempty"`
	}
	var out []port
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6",
		"/proc/net/udp", "/proc/net/udp6"} {
		proto := "tcp"
		if strings.Contains(f, "udp") {
			proto = "udp"
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		// 先收 socket inode，再映射 pid
		inodeToPid := socketInodes()
		for i, ln := range strings.Split(string(b), "\n") {
			if i == 0 {
				continue
			}
			fs := strings.Fields(ln)
			if len(fs) < 10 || fs[3] != "0A" { // 0A=LISTEN
				continue
			}
			parts := strings.Split(fs[1], ":")
			if len(parts) != 2 {
				continue
			}
			pn, _ := strconv.ParseInt(parts[1], 16, 32)
			p := port{Proto: proto, Port: int(pn)}
			if pid, ok := inodeToPid[fs[9]]; ok {
				p.Pid = pid
				p.Comm = commOf(pid)
			}
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	r.setBlob(map[string]any{"ports": out})
	return nil
}

// socketInodes：/proc/*/fd → socket:[inode] → pid
func socketInodes() map[string]int {
	m := map[string]int{}
	ents, _ := os.ReadDir("/proc")
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		fds, _ := filepath.Glob(
			fmt.Sprintf("/proc/%d/fd/*", pid))
		for _, fd := range fds {
			l, err := os.Readlink(fd)
			if err != nil || !strings.HasPrefix(l, "socket:[") {
				continue
			}
			inode := strings.TrimSuffix(
				strings.TrimPrefix(l, "socket:["), "]")
			m[inode] = pid
		}
	}
	return m
}

func commOf(pid int) string {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// ---------- sysctl ----------

func sysctlGet(r *rpcResp, name string) error {
	if name == "" {
		// 全量 dump 太重，给常用几项
		names := []string{
			"kernel.hostname", "vm.swappiness", "net.core.somaxconn",
			"fs.file-max", "net.ipv4.ip_forward", "vm.max_map_count",
			"kernel.pid_max",
		}
		type item struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}
		items := make([]item, 0, len(names))
		for _, n := range names {
			out, _ := run("sysctl", "-n", n)
			items = append(items, item{n, out})
		}
		// 走 json.Marshal——%q 会产出 JSON 不接受的转义
		r.setBlob(map[string]any{"items": items})
		return nil
	}
	out, err := run("sysctl", "-n", name)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	r.kvSet(name, out)
	return nil
}

func sysctlSet(name, value string) error {
	if name == "" || value == "" {
		return errors.New("name/value required")
	}
	// 防注入：仅允许合法 sysctl key 和简单值
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' ||
			c == '.' || c == '_' || c == '-') {
			return fmt.Errorf("bad sysctl name %q", name)
		}
	}
	out, err := run("sysctl", "-w", name+"="+value)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

// ---------- docker exec ----------

func dockerExec(r *rpcResp, id, cmd string) error {
	if id == "" || cmd == "" {
		return errors.New("id/cmd required")
	}
	// 防注入：cmd 走 exec.Command 数组不经 shell
	parts := strings.Fields(cmd)
	args := append([]string{"exec", id}, parts...)
	out, err := run("docker", args...)
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	r.kvSet("output", out)
	return nil
}

// ---------- pkg install/remove（apt/dnf/yum） ----------

func pkgCmd(action string) ([]string, error) {
	for _, c := range []struct {
		bin  string
		args []string
	}{
		{"apt-get", []string{"-y", action}},
		{"dnf", []string{"-y", action}},
		{"yum", []string{"-y", action}},
		{"apk", []string{apkAction(action)}},
	} {
		if _, err := exec.LookPath(c.bin); err == nil {
			return append([]string{c.bin}, c.args...), nil
		}
	}
	return nil, errors.New("no pkg manager")
}

// apkAction：apk 的子命令是 add/del，不是 install/remove
func apkAction(action string) string {
	switch action {
	case "install":
		return "add"
	case "remove":
		return "del"
	}
	return action
}

func pkgInstall(r *rpcResp, name string) error {
	if name == "" {
		return errors.New("name required")
	}
	cmd, err := pkgCmd("install")
	if err != nil {
		return err
	}
	out, err := run(cmd[0], append(cmd[1:], name)...)
	r.kvSet("output", lastLines(out, 50))
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

func pkgRemove(r *rpcResp, name string) error {
	if name == "" {
		return errors.New("name required")
	}
	cmd, err := pkgCmd("remove")
	if err != nil {
		return err
	}
	out, err := run(cmd[0], append(cmd[1:], name)...)
	r.kvSet("output", lastLines(out, 50))
	if err != nil {
		return fmt.Errorf("%s: %s", err, out)
	}
	return nil
}

func lastLines(s string, n int) string {
	ls := strings.Split(s, "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, "\n")
}

// ---------- FIM（sha256 文件清单） ----------

func fimScan(r *rpcResp, path string) error {
	if path == "" {
		return errors.New("path required")
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	type item struct {
		Path string `json:"path"`
		Sha  string `json:"sha256"`
		Size int64  `json:"size"`
	}
	var items []item
	walk := func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, _ := d.Info()
		if info == nil || info.Size() > 32<<20 {
			return nil // >32MB 跳过
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		sum := sha256Hex(b)
		items = append(items, item{p, sum, info.Size()})
		return nil
	}
	if fi.IsDir() {
		err = filepath.WalkDir(path, walk)
	} else {
		err = walk(path, dirEntry{fi}, nil)
	}
	if err != nil {
		return err
	}
	if len(items) > 2000 {
		items = items[:2000]
	}
	r.setBlob(map[string]any{"files": items,
		"truncated": len(items) >= 2000})
	return nil
}

// dirEntry 包装 os.FileInfo 成 fs.DirEntry（单文件走 walk 用）
type dirEntry struct{ fi os.FileInfo }

func (d dirEntry) Name() string { return d.fi.Name() }
func (d dirEntry) IsDir() bool  { return d.fi.IsDir() }
func (d dirEntry) Type() os.FileMode {
	return d.fi.Mode().Type()
}
func (d dirEntry) Info() (os.FileInfo, error) { return d.fi, nil }

func sha256Hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
