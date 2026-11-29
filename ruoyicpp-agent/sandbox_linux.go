//go:build linux

package main

// TaskRun 沙箱：/proc/self/exe 重入 + Landlock(5.13+)。
//
// Go 无法在 fork 后 exec 前插代码，所以 runTask 改为
//   exec /proc/self/exe __sandbox /bin/sh -c cmd
// 子进程 main() 最前拦截 __sandbox → applySandbox → syscall.Exec。
//
// 默认策略（hard model，敏感路径降级）：
//   系统区 rx        /bin /sbin /lib* /usr /boot /opt（含 agent 本体，防改写）
//   伪 FS/运行态 r    /proc /sys /run /dev /dev/pts
//   dev 常用节点 rw   null/zero/urandom/full/ptmx
//   用户区 rw        /home /srv /media /mnt /data
//   临时区 rwx       /tmp /var/tmp（安装脚本常从 /tmp 跑二进制）
//   /var/*  rw       递归展开，/var/lib/ruoyicpp 无规则=全拒（面板数据）
//   /etc/*  rx       递归展开，/etc/ssh 单独 r 且 *_key 私钥不授
//   /root            无规则 = 全拒
// 自定义：env SANDBOX_RULES="rx:/;rw:/tmp;..." 整体替换默认表。

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// landlock_* 三 syscall：5.13 引入，arch 通用号
const (
	sysLandlockCreateRuleset = 444
	sysLandlockAddRule       = 445
	sysLandlockRestrictSelf  = 446

	landlockRulePathBeneath = 1

	llExecute    = 1 << 0
	llWriteFile  = 1 << 1
	llReadFile   = 1 << 2
	llReadDir    = 1 << 3
	llRemoveDir  = 1 << 4
	llRemoveFile = 1 << 5
	llMakeChar   = 1 << 6
	llMakeDir    = 1 << 7
	llMakeReg    = 1 << 8
	llMakeSock   = 1 << 9
	llMakeFifo   = 1 << 10
	llMakeBlock  = 1 << 11
	llMakeSym    = 1 << 12
)

const (
	llAllFS = llExecute | llWriteFile | llReadFile | llReadDir |
		llRemoveDir | llRemoveFile | llMakeChar | llMakeDir |
		llMakeReg | llMakeSock | llMakeFifo | llMakeBlock | llMakeSym
	llRead = llReadFile | llReadDir
	llRX   = llRead | llExecute
	llRW   = llAllFS // 读写+创建+删除+执行（全权）
)

const (
	oPath          = 0o10000000 | syscall.O_CLOEXEC
	prSetNoNewPriv = 38
)

type llRule struct {
	path   string
	access uint64
}

type landlockRulesetAttr struct {
	handledAccessFS uint64
}

type landlockPathBeneathAttr struct {
	allowedAccess uint64
	parentFd      int32
}

func llCreateRuleset(handled uint64) (int, error) {
	var attr landlockRulesetAttr
	attr.handledAccessFS = handled
	fd, _, errno := syscall.Syscall6(sysLandlockCreateRuleset,
		uintptr(unsafe.Pointer(&attr)), unsafe.Sizeof(attr), 0, 0, 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

func llAddPath(rulesetFd int, path string, access uint64) error {
	pfd, err := syscall.Open(path, oPath, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(pfd)
	var attr landlockPathBeneathAttr
	attr.allowedAccess = access
	attr.parentFd = int32(pfd)
	_, _, errno := syscall.Syscall6(sysLandlockAddRule,
		uintptr(rulesetFd), landlockRulePathBeneath,
		uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

func llRestrict(rulesetFd int) error {
	// syscall 包无 Prctl 封装，走裸 SYS_PRCTL（157）
	_, _, e1 := syscall.Syscall(syscall.SYS_PRCTL,
		prSetNoNewPriv, 1, 0)
	if e1 != 0 {
		return e1
	}
	_, _, errno := syscall.Syscall6(sysLandlockRestrictSelf,
		uintptr(rulesetFd), 0, 0, 0, 0, 0)
	if errno != 0 {
		return errno
	}
	return nil
}

var (
	llProbeOnce sync.Once
	llProbeOK   bool
)

// landlockSupported：create_ruleset 探针。ENOSYS/EOPNOTSUPP = 内核<5.13
// 或未启用（容器 seccomp 也可能 EPERM——同样按不支持处理，裸跑）
func landlockSupported() bool {
	llProbeOnce.Do(func() {
		fd, err := llCreateRuleset(llAllFS)
		if err != nil {
			return
		}
		syscall.Close(fd)
		llProbeOK = true
	})
	return llProbeOK
}

// expandGrant：dir 下逐子项授 access；child 是 protected 祖先则递归深入，
// child==protected 本体不授权（任务完全看不到/摸不到）。
// Landlock 是并集语义，不给规则才是唯一"拒绝"手段。
func expandGrant(rules *[]llRule, dir, protected string, access uint64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		p := dir + "/" + e.Name()
		if p == protected {
			continue
		}
		if strings.HasPrefix(protected, p+"/") {
			expandGrant(rules, p, protected, access)
			continue
		}
		*rules = append(*rules, llRule{p, access})
	}
}

// expandDenySuffix：dir 下逐子项授 access，文件名以 suffix 结尾的不授
func expandDenySuffix(rules *[]llRule, dir, suffix string, access uint64) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		*rules = append(*rules, llRule{dir + "/" + e.Name(), access})
	}
}

// defaultRules：hard model 策略表（见文件头注释）
func defaultRules() []llRule {
	rules := []llRule{
		// 系统区只读+执行（/usr 覆盖 agent 本体 /usr/local/bin）
		{"/bin", llRX}, {"/sbin", llRX}, {"/lib", llRX}, {"/lib64", llRX},
		{"/usr", llRX}, {"/boot", llRX}, {"/opt", llRX},
		// 伪 FS 只读
		{"/proc", llRead}, {"/sys", llRead}, {"/run", llRead},
		// dev 默认只读，常用伪节点可写
		{"/dev", llRead}, {"/dev/null", llRW}, {"/dev/zero", llRW},
		{"/dev/urandom", llRW}, {"/dev/full", llRW},
		{"/dev/ptmx", llRW}, {"/dev/pts", llRead},
		// 用户区可写
		{"/home", llRW}, {"/srv", llRW}, {"/media", llRW},
		{"/mnt", llRW}, {"/data", llRW},
		// 临时区全权（安装脚本从 /tmp 跑二进制）
		{"/tmp", llRW}, {"/var/tmp", llRW},
		// /root 无规则 = 全拒
	}
	// /var/* rw，/var/lib/ruoyicpp 递归剔除（面板数据本体）
	expandGrant(&rules, "/var", "/var/lib/ruoyicpp", llRW)
	// /etc/* rx，/etc/ssh 单独 r 且私钥 *_key 不授
	expandGrant(&rules, "/etc", "/etc/ssh", llRX)
	expandDenySuffix(&rules, "/etc/ssh", "_key", llRead)
	return rules
}

// parseSpecRule："rwx:/path" → (access, path)
func parseSpecRule(spec string) (access uint64, path string) {
	i := strings.IndexByte(spec, ':')
	if i <= 0 {
		return 0, ""
	}
	path = strings.TrimSpace(spec[i+1:])
	for _, c := range spec[:i] {
		switch c {
		case 'r':
			access |= llReadFile | llReadDir
		case 'w':
			access |= llWriteFile | llRemoveDir | llRemoveFile |
				llMakeChar | llMakeDir | llMakeReg | llMakeSock |
				llMakeFifo | llMakeBlock | llMakeSym
		case 'x':
			access |= llExecute
		}
	}
	return
}

func parseRules(spec string) []llRule {
	var out []llRule
	for _, s := range strings.Split(spec, ";") {
		a, p := parseSpecRule(s)
		if p != "" && a != 0 {
			out = append(out, llRule{p, a})
		}
	}
	return out
}

// applySandbox：规则落地 + restrict_self。spec 空=默认表。
func applySandbox(spec string) error {
	var rules []llRule
	if spec == "" {
		rules = defaultRules()
	} else {
		rules = parseRules(spec)
	}
	fd, err := llCreateRuleset(llAllFS)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	for _, r := range rules {
		if err := llAddPath(fd, r.path, r.access); err != nil {
			if os.IsNotExist(err) {
				continue // 路径不存在（容器/裁剪根）跳过
			}
			return err
		}
	}
	return llRestrict(fd)
}

// sandboxEntry：main() 最前 __sandbox 分支。
// os.Args = [self __sandbox target arg...]；不返回（exec 或 exit）
func sandboxEntry() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "sandbox: missing target argv")
		os.Exit(126)
	}
	if err := applySandbox(os.Getenv("SANDBOX_RULES")); err != nil {
		// fail-open：策略落地失败仍执行，但输出标注便于排查
		fmt.Fprintf(os.Stderr, "[sandbox] landlock 未生效: %v\n", err)
	}
	argv := os.Args[2:]
	if err := syscall.Exec(argv[0], argv, os.Environ()); err != nil {
		fmt.Fprintf(os.Stderr, "sandbox exec %s: %v\n", argv[0], err)
		os.Exit(127)
	}
}

// taskCommand：nosandbox 或内核不支持 Landlock → 裸 sh；否则自重入沙箱
func taskCommand(cmd string, nosandbox bool) *exec.Cmd {
	if nosandbox || !landlockSupported() {
		return exec.Command("/bin/sh", "-c", cmd)
	}
	c := exec.Command("/proc/self/exe", "__sandbox",
		"/bin/sh", "-c", cmd)
	// 标记环境便于脚本内判断自己在沙箱里（如决定不落盘）
	c.Env = append(os.Environ(), "RUOYICPP_SANDBOX=landlock")
	return c
}
