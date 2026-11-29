# 闪退/启动卡死问题复盘

> 两起线上故障：后台模式启动卡死（futex 阻塞）、运行中 SIGABRT 闪退。
> 均已修复，本文档记录根因与修复方式。

## 故障 1：后台模式启动卡死，端口不监听

### 现象

- 前台运行正常，`nohup`/systemd 后台启动后进程"活着"但 7800 端口不监听
- `/proc/<pid>/wchan` = `futex_wait_queue`，进程 S 睡眠态
- 日志停在 `GeoIP database loaded`（main.cc:316），之后再无输出
- 线程数 6：main + AsyncFileLogger + notify-rs + 3 worker

### 根因

`main()` 在 GeoIP 初始化后同步调用一串 `svc::*::start()`，其中
`Fim::start()` 在**主线程**做了三件重活：

1. `seedDefaultWatches()` — 遍历所有站点根目录做 `fs::exists`/
   `is_directory`（重载会抛 `filesystem_error`）
2. `rustx::notifyStart()` — 启动 inotify watcher
3. `syncRtWatches()` — 对所有启用 watch 逐个 `notify_watch`，
   recursive 模式需枚举整个目录树建 watch

站点根目录大的话（node_modules、uploads、网络盘），第 3 步在
Rust notify 侧长时间阻塞，主线程永远等不到 `app().run()`。

非 root 环境下更直接：`fs::is_directory("/root/.ssh")` 抛
`filesystem_error` → `terminate` → 进程崩溃（WSL 复现证实）。

### 修复（services/Fim.cc）

- `seedDefaultWatches()` 全部改用 `error_code` 重载的 fs 调用，
  `listSites` 外加 try/catch——权限不足/坏挂载一律跳过
- `Fim::start()` 只 spawn worker 线程；播种 + notifyStart +
  syncRtWatches 全部挪进 `workerLoop` 开头——**启动路径零阻塞**

### 验证

```
[boot] TaskRunner → CronRunner → Fim → ThreatGuard →
MetricsSampler → AgenHub → tunnelApply → services done   （瞬间通过）
[fim] seed watches → syncRtWatches                        （worker 线程后台跑）
→ 7800 正常监听
```

## 故障 2：运行中 SIGABRT 闪退（std::regex_error）

### 现象

```
WARN  Exception thrown from event loop ...: Mismatched '(' and ')' in regular expression
terminate called after throwing an instance of 'std::regex_error'
[ruoyicpp] worker killed by signal 6 (SIGABRT)
```

启动约 17 秒后、第一个走 WAF 检查的请求触发即崩。

### 根因

`services/Security.cc` 新增 `kReRules`（OWASP CRS 风格正则层）中
`re-cmdi` 规则写成：

```cpp
R"(cmd=|exec=|command=|shell=|ping=|ip=|host=).{0,40}(;|\||&&|\$\(|`).{0,10})"
```

正则的**左括号被 `R"(` 定界符吃掉**，`host=)` 变成多余右括号，
ECMAScript 编译失败。`reRules()` 是函数内静态变量（懒加载），
首次 WAF 匹配时才构造 → 启动后首个请求崩溃；且异常发生在线程里
直接 terminate，无法被 try/catch 兜住。

### 修复（services/Security.cc）

1. 补回左括号：`R"((cmd=|...`，25 条 pattern 全部用
   `python re` 验证语法通过
2. `reRules()` 返回类型改为 `CompiledReRule{regex, name}` 结构体，
   逐条 try/catch `std::regex_error`——单条坏 pattern 只跳过自己，
   以后再有问题不可能搞崩进程

## 教训

1. **启动路径禁止同步重活**：任何可能慢/可能抛异常的初始化
   （目录遍历、网络调用、递归 watch）都必须放 worker 线程，
   启动代码只做 spawn
2. **fs 调用一律 error_code 重载**：面板要在各发行版/权限下跑，
   `exists`/`is_directory`/`directory_iterator` 的 throwing
   重载是定时炸弹
3. **正则必须编译期验证**：`std::regex` 的 pattern 错误是运行时
   才抛的，加规则时用脚本全量过一遍；运行时编译必须逐条 try/catch
4. **raw string 定界符陷阱**：`R"(` 的 `(` 是定界符不是内容，
   pattern 以 `(` 开头时要写 `R"((...`（双括号）

## 相关改动文件

- `services/Fim.cc` — FIM 启动异步化 + error_code fs
- `services/Security.cc` — kReRules 括号修复 + 编译兜底
- `main.cc` — 保留 `[boot]`/`[fim]` 启动日志标记（定位神器，建议保留）
