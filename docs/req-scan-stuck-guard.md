# 需求：job 卡在不可中断 syscall 时的防护（cancel 无响应、库锁不释放）

> 状态：开发中。发现于 2026-12-31 PVR 库扫描事故（job 96/97/98/99 连续卡死，cancel 无效，库锁不释放），需求方 neo 已知情。

## 事故回顾

PVR 是本地库，根路径在网络卷上（`/Volumes/Media/PVR` ← NAS SMB 共享 `//user@192.168.1.10/Media`）。vela-server 由 launchd 拉起，没有 GUI 会话上下文；它第一次 `open()` 网络卷目录时，macOS TCC（`kTCCServiceSystemPolicyNetworkVolumes`）弹出授权框，而 `open()` 在授权返回前一直阻塞。无人点「允许」→ `open()` 永远不返回。

> 事故当时误判为「SMB 挂载半死」。实际同一时刻独立进程对该目录 `WalkDir` 533 个文件仅需 108 ms；tccd 日志 `AUTHREQ_PROMPTING` 的时间戳与 job 96 / 99 的启动时刻精确对应。重新编译后二进制 cdhash 变化 → TCC 既有授权不匹配 → 再次弹框，所以「重启 server」和「重启 Mac」都无效。

无论诱因是 TCC 授权、smbfs 还是其他文件系统，后果链都一样：

1. `snapshotLocal` 的 `filepath.WalkDir` 第一步 `open()` 挂死（不可中断 syscall，Go context cancel 唤不醒）。
2. scan job 永远 `phase=listing, done=0`；`POST /api/jobs/{id}/cancel` 返回 ok 但状态永远 running。
3. `HasRunningJobForLibrary` 查的是 DB 里的 running 状态 → 该库再也无法扫描（409）。

## 需求（三层防护，独立可用）

### A. 扫描前探活 + 按事实归因

`snapshotLocal` 在 `os.Stat(root)` 之后、`WalkDir` 之前，对 root 做一次**带超时的真实 open 探活**：

- `os.Open(root)` + `Readdirnames(1)`，整体 5 秒超时（goroutine + select）。
- 探活超时 → 扫描报错退出（沿用「枚举失败不写库」的既有语义），**不进 WalkDir**。这样 Vela 自己不会成为挂在 syscall 里的进程。
- 错误信息按事实归因：超时 ≠ 挂载半死。TCC 授权阻塞的表现同样是 open 超时，Vela 分不清，所以错误文案要同时给出两种可能和处理方法——「open 探活超时：挂载无响应，或 vela-server 缺少 macOS「网络卷」访问权限（系统设置 → 隐私与安全性 → 文件和文件夹）」。不猜哪一种。
- `os.Stat` 保留（判断存在性），但**不再作为可用性判据**——stat 走内核 fast path，探不出 open 会阻塞的情况。

### B. job 级无进度 watchdog（兜底）

A 只保护 listing 的第一步。进入 WalkDir 后任何一个子目录的 open 都可能挂，所以 job runner 需要一个**通用的无进度 watchdog**：

- 在 `registerJobCancel` 这一层统一实现（scan / scrape / organize 三类 runner 共用），不各自实现。
- 记录最近一次 progress 更新时间；超过 N 秒（listing 阶段 120s，其他阶段按各自进度节律另行定）无 progress → 判定 job 卡死。
- 卡死后 job 立即写为 `failed`（error 写明 watchdog 触发），`jobCancel` 注销，库锁随之释放（锁是 DB 状态，不是内存锁）。
- 挂在 syscall 里的 goroutine 留在后台，不再计入 `bgJobs`，server 退出不等它。
- 115 库 listing 是分页网络请求，有 progress 汇报，同样适用。

### C. cancel 的诚实语义

挂在不可中断 syscall 的 job，cancel 无法真正停止——这是 Go/OS 事实。要求：

- `handleCancelJob` 调用 `cancel()` 后，**立即**把 job 写为 `canceled` 并注销 `jobCancel`，不等 runner goroutine 退出。
- 库锁随之立即释放，用户可以重试。
- runner goroutine 退出时的 `finishJob` 对已终态的 job 不再覆盖（`FinishJob` 只更新 running 状态的行）。
- 被取消的 job 不计入 `bgJobs`，`waitJobsDrained` 不等它。

## 验收

模拟 open 挂起（测试里对 scanner 注入一个永不返回的 open）：

- 扫描在探活阶段 5s 内报错退出，库可再次扫描；
- 无探活覆盖的子目录挂起，watchdog 到期将 job 置 failed 并释放锁；
- cancel 后 job 状态立即 canceled、锁立即释放，`HasRunningJobForLibrary` 返回 0；
- 三类 job runner（scan / scrape / organize）行为一致。

## 明确不做

- 不做 SMB 挂载的自动重挂/修复，不代做 TCC 授权（都是 OS 层职责，超出 Vela 边界）。
- 不改 115 库的 listing 逻辑（115 的慢是分页延迟，已有 progress 汇报）。
- 构建流程加固定 identifier 的 codesign（让 TCC 授权跨编译复用）——neo 决定暂不做。
