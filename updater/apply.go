package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type applyOptions struct {
	ParentTimeout time.Duration
	ReadyTimeout  time.Duration
	PollInterval  time.Duration
}

var defaultApplyOptions = applyOptions{
	ParentTimeout: 60 * time.Second,
	ReadyTimeout:  360 * time.Second,
	PollInterval:  200 * time.Millisecond,
}

func formatMiB(n int64) string {
	if n < 0 {
		n = 0
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}

// runPlanCommand implements `vela-updater.exe --plan <pending.json>`.
func runPlanCommand(exePath, pendingPath string) int {
	expectedAppDir, err := deriveAppDirFromHelper(exePath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vela-updater:", err)
		return 1
	}
	log := newUpdaterLog(expectedAppDir)
	defer log.close()
	log.logf("start", "--plan %s helper=%s", pendingPath, exePath)

	// The mutex is acquired before reading or touching any file. A second
	// helper must exit immediately without overwriting the active helper's
	// result or deleting its pending plan, even if that plan is unreadable.
	release, exists, err := acquireUpdaterMutex(expectedAppDir)
	if err != nil {
		log.logf("mutex", "获取更新互斥量失败：%v", err)
		fmt.Fprintln(os.Stderr, "vela-updater:", err)
		return 1
	}
	if exists {
		log.logf("mutex", "已有更新器持有本安装目录的互斥量，直接退出（不写结果、不碰文件）")
		return 0
	}

	plan, err := loadPending(pendingPath)
	if err != nil {
		log.logf("plan", "读取 pending 失败：%v", err)
		st := &runState{
			appDir:      expectedAppDir,
			log:         log,
			startedAt:   nowRFC3339(),
			lockRelease: release,
		}
		defer st.releaseLock()
		_ = st.writeResult(statusNotApplied, "读取更新计划失败："+err.Error(), true)
		st.removePending()
		return 1
	}
	state := &runState{
		appDir:      expectedAppDir,
		log:         log,
		plan:        plan,
		startedAt:   nowRFC3339(),
		lockRelease: release,
	}
	defer state.releaseLock()
	return applyLocked(state, plan, defaultApplyOptions)
}

func unionTop(a, b []string) []string {
	set := make(map[string]struct{}, len(a)+len(b)+1)
	for _, n := range a {
		set[strings.ToLower(n)] = struct{}{}
	}
	for _, n := range b {
		set[strings.ToLower(n)] = struct{}{}
	}
	set[manifestName] = struct{}{}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	// Callers do not depend on order except deterministic transaction output.
	sort.Strings(out)
	return out
}

func (s *runState) restartOld() {
	if err := startOldApp(s.appDir); err != nil {
		s.log.logf("restart", "重启旧版本失败（请手动启动 %s）：%v", filepath.Join(s.appDir, appExeName), err)
	} else {
		s.log.logf("restart", "已以 VELA_UPDATE_LAUNCH=rollback 启动旧版本")
	}
}

// applyLocked runs the transaction after the helper has acquired the mutex.
func applyLocked(state *runState, plan *Pending, opts applyOptions) int {
	appDir := state.appDir
	log := state.log

	// Step 2: remove the previous result and stale handshake files so old
	// results cannot impersonate this run.
	if err := os.Remove(resultPath(appDir)); err != nil && !os.IsNotExist(err) {
		log.logf("cleanup", "删除旧 result.json 失败：%v", err)
	}
	state.removeHandshakeFiles()

	terminalFail := func(status, msg string) int {
		_ = state.writeResult(status, msg, true)
		state.removePending()
		log.logf("finish", "status=%s message=%s", status, msg)
		return 1
	}
	// notApplied writes the terminal result, removes pending, then restarts the
	// old build when the old instance is no longer running. Callers pass
	// restart=false for failures where the old instance may still be running
	// (parent timeout, another instance) or where starting it cannot work
	// (cleanup failure, port occupied).
	notApplied := func(msg string, restart bool) int {
		_ = state.writeResult(statusNotApplied, msg, true)
		state.removePending()
		log.logf("finish", "status=not_applied restart_old=%v message=%s", restart, msg)
		if restart {
			state.restartOld()
		}
		return 1
	}

	// Only the identity fields are checked before waiting. The zip itself is
	// validated after the parent exited and this install's server is stopped;
	// most pre-replacement failures then restart the old build.
	if err := validatePlanForWait(plan, appDir); err != nil {
		log.logf("plan", "计划校验失败：%v", err)
		return notApplied("更新计划校验失败，旧版本未改动："+err.Error(), false)
	}
	log.logf("plan", "计划基本校验通过 from=%s(%d) to=%s(%d) mode=%s", plan.FromVersion, plan.FromBuild, plan.ToVersion, plan.ToBuild, plan.Mode)

	// Step 2: wait for the client process to exit (bounded; PID reuse guarded
	// by image path).
	if exited, reason := waitForParentExit(appDir, plan.ParentPID, opts.ParentTimeout); !exited {
		log.logf("parent", "未确认父进程 %d 已退出（%s）：%s", plan.ParentPID, opts.ParentTimeout, reason)
		return notApplied("等待客户端退出超时（60 秒）或无法确认其已退出，本次更新未执行，旧版本未改动："+reason, false)
	}
	log.logf("parent", "父进程已退出")

	// Step 3: refuse if another vela.exe from this install is still running.
	others, err := findOtherVelaPIDs(appDir, plan.ParentPID)
	if err != nil {
		log.logf("instances", "枚举 vela.exe 失败：%v", err)
		return notApplied("枚举 Vela 进程失败，本次更新未执行："+err.Error(), false)
	}
	if len(others) > 0 {
		log.logf("instances", "检测到同目录其他 vela.exe：%v", others)
		return notApplied(fmt.Sprintf("检测到同一安装目录还有其他 Vela 实例（PID %v），请先关闭其他窗口后重试。", others), false)
	}

	// Step 4: clean this install's server / media children.
	if err := cleanupInstallProcesses(appDir); err != nil {
		log.logf("cleanup", "清理本目录 server/ffmpeg 失败：%v", err)
		return notApplied("清理本安装目录的服务/媒体进程失败，旧版本未改动："+err.Error(), false)
	}
	log.logf("cleanup", "已清理本目录残留的 vela-server/ffmpeg/ffprobe")
	if plan.Mode == "standalone" {
		if err := checkStandalonePort(); err != nil {
			log.logf("port", "7788 绑定检查失败：%v", err)
			return notApplied("无法绑定 127.0.0.1:7788：可能被其他程序或其他 Vela 安装占用；请先关闭占用进程后重试。", false)
		}
		log.logf("port", "127.0.0.1:7788 可绑定")
	}

	// Step 5: validate the remaining plan fields and the downloaded zip. From
	// here on the parent has exited, no other instance exists, and this
	// install's server/media processes are stopped, so failures restart the old
	// build unless the old files themselves are unusable.
	if err := validatePlanPayload(plan); err != nil {
		if errors.Is(err, errBadZip) {
			state.removeZipFile(plan.ZipPath)
		}
		log.logf("plan", "计划/zip 校验失败：%v", err)
		return notApplied("更新计划校验失败，旧版本未改动："+err.Error(), true)
	}
	log.logf("plan", "计划校验通过 zip=%s", plan.ZipPath)

	// Step 5/6: disk space, staging cleanup and safe extraction.
	dbSize := dbSnapshotSize(appDir)
	free, err := diskFreeBytes(updatesDir(appDir))
	if err != nil {
		log.logf("disk", "读取可用空间失败：%v", err)
		return notApplied("无法读取磁盘可用空间，本次更新未执行："+err.Error(), true)
	}
	need := plan.InstalledSize + dbSize + freeSpaceMargin
	log.logf("disk", "解压前空间检查：free=%s need=%s (S=%s D=%s margin=%s)", formatMiB(free), formatMiB(need), formatMiB(plan.InstalledSize), formatMiB(dbSize), formatMiB(freeSpaceMargin))
	if free < need {
		return notApplied(fmt.Sprintf("磁盘空闲空间不足：解压前至少需要 %s（新程序 %s + 数据库快照 %s + 余量 %s），当前可用 %s。本次更新未执行，旧版本未改动。", formatMiB(need), formatMiB(plan.InstalledSize), formatMiB(dbSize), formatMiB(freeSpaceMargin), formatMiB(free)), true)
	}

	state.cleanStaging()
	payloadRoot, err := extractZip(plan.ZipPath, stagingVersionDir(appDir, plan.ToVersion), plan.ToVersion)
	if err != nil {
		log.logf("extract", "解压失败：%v", err)
		state.cleanStaging()
		if errors.Is(err, errBadZipPackage) {
			state.removeZipFile(plan.ZipPath)
			return notApplied("解压更新包失败，已删除损坏/不安全的 zip，旧版本未改动："+err.Error(), true)
		}
		// Disk/permission errors do not make the verified zip bad; keep it so
		// a retry after fixing the environment can reuse it.
		return notApplied("解压更新包失败（磁盘/权限等环境错误），已保留 zip，旧版本未改动："+err.Error(), true)
	}
	log.logf("extract", "安全解压完成：%s", payloadRoot)

	// Step 7: package manifest + payload integrity.
	newManifest, err := validatePayloadManifest(payloadRoot, plan)
	if err != nil {
		log.logf("manifest", "包清单/内容校验失败：%v", err)
		state.cleanStaging()
		state.removeZipFile(plan.ZipPath)
		return notApplied("更新包内容校验失败，已删除校验不通过的 zip，旧版本未改动："+err.Error(), true)
	}
	newTop := manifestTopLevels(newManifest)
	oldTop, oldExisted, err := readOldManifest(appDir, newTop)
	if err != nil {
		log.logf("oldmanifest", "旧包清单校验失败：%v", err)
		state.cleanStaging()
		return notApplied("旧 package-manifest.json 校验失败，为避免误删旧文件未执行更新（zip 有效，已保留；修复旧清单后可重试）："+err.Error(), true)
	}
	managed := unionTop(oldTop, newTop)
	managedSet := make(map[string]struct{}, len(managed))
	for _, n := range managed {
		managedSet[strings.ToLower(n)] = struct{}{}
	}
	log.logf("managed", "旧顶层=%v 新顶层=%v 托管=%v oldManifestExisted=%v", oldTop, newTop, managed, oldExisted)

	// Step 9 pre-check: after extraction, only the DB snapshot copy plus margin
	// still needs free space (old program is moved, not copied).
	free, err = diskFreeBytes(updatesDir(appDir))
	if err != nil {
		state.cleanStaging()
		return notApplied("无法读取磁盘可用空间，本次更新未执行："+err.Error(), true)
	}
	if free < dbSize+freeSpaceMargin {
		state.cleanStaging()
		return notApplied(fmt.Sprintf("磁盘空闲空间不足：备份数据库快照与余量至少需要 %s，当前可用 %s。本次更新未执行，旧版本未改动。", formatMiB(dbSize+freeSpaceMargin), formatMiB(free)), true)
	}

	// Step 8/9: transaction + backup.
	tx := &Transaction{
		SchemaVersion:      schemaVersion,
		Phase:              phasePrepared,
		AppDir:             appDir,
		Mode:               plan.Mode,
		FromVersion:        plan.FromVersion,
		ToVersion:          plan.ToVersion,
		FromBuild:          plan.FromBuild,
		ToBuild:            plan.ToBuild,
		LaunchToken:        plan.LaunchToken,
		StagingDir:         stagingVersionDir(appDir, plan.ToVersion),
		BackupProgramDir:   backupProgramDir(appDir),
		BackupDBDir:        backupDBDir(appDir),
		ManagedTop:         managed,
		NewTop:             newTop,
		OldManifestExisted: oldExisted,
		StartedAt:          state.startedAt,
	}
	if err := state.writeTx(tx); err != nil {
		state.cleanStaging()
		return notApplied("写事务日志失败，本次更新未执行："+err.Error(), true)
	}

	moved, restoreFailed, err := backupManagedProgram(appDir, managedSet, plan.LaunchToken)
	if err != nil {
		log.logf("backup", "备份旧程序失败：%v moved=%v restoreFailed=%v", err, moved, restoreFailed)
		state.cleanStaging()
		if restoreFailed {
			// The swap never started: keep phase prepared so --recover only
			// copies the entries that did make it into backup back to appDir
			// and never deletes old files that were not backed up.
			tx.Phase = phasePrepared
			tx.Message = "备份失败且恢复旧文件失败"
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("备份旧程序失败，且自动恢复旧文件失败：%v。备份与日志已保留（%s、%s）；可关闭本目录进程后执行 --recover 重试，或按 README 手动恢复旧程序（不要恢复 DB 快照）。", err, backupProgramDir(appDir), logPath(appDir)))
		}
		tx.Phase = phaseRolledBack
		tx.Message = "备份阶段失败，已恢复旧程序"
		_ = state.writeTx(tx)
		return notApplied("备份旧程序/数据库快照失败，旧版本未改动："+err.Error(), true)
	}
	log.logf("backup", "已备份旧程序条目：%v", moved)

	tx.Phase = phaseBackedUp
	if err := state.writeTx(tx); err != nil {
		state.cleanStaging()
		restoreErr := restoreProgramFromBackup(appDir, newTop)
		if restoreErr != nil {
			tx.Phase = phaseFailed
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("写事务日志失败且恢复旧程序失败：%v（事务：%v）。请保留 %s 并手动恢复。", restoreErr, err, backupProgramDir(appDir)))
		}
		tx.Phase = phaseRolledBack
		_ = state.writeTx(tx)
		_ = state.writeResult(statusNotApplied, "写事务日志失败，已恢复旧程序："+err.Error(), true)
		state.removePending()
		state.restartOld()
		return 1
	}

	// Step 10: swap.
	if err := swapPayload(payloadRoot, appDir, newTop); err != nil {
		log.logf("swap", "交换新程序失败：%v", err)
		state.cleanStaging()
		restoreErr := restoreProgramFromBackup(appDir, newTop)
		if restoreErr != nil {
			tx.Phase = phaseFailed
			tx.Message = "交换失败且恢复旧程序失败"
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("交换新程序失败，且自动恢复旧程序失败：%v（交换错误：%v）。请保留 %s 并查看 %s，按 README 手动恢复。", restoreErr, err, backupProgramDir(appDir), logPath(appDir)))
		}
		tx.Phase = phaseRolledBack
		tx.Message = "交换阶段失败，已恢复旧程序"
		_ = state.writeTx(tx)
		_ = state.writeResult(statusNotApplied, "交换程序文件失败，已恢复旧程序："+err.Error(), true)
		state.removePending()
		state.restartOld()
		return 1
	}
	tx.Phase = phaseSwapped
	if err := state.writeTx(tx); err != nil {
		log.logf("transaction", "写 swapped 事务失败：%v", err)
		state.cleanStaging()
		restoreErr := restoreProgramFromBackup(appDir, newTop)
		if restoreErr != nil {
			tx.Phase = phaseFailed
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("写事务日志失败且恢复旧程序失败：%v。请保留 %s 并手动恢复。", restoreErr, backupProgramDir(appDir)))
		}
		tx.Phase = phaseRolledBack
		_ = state.writeTx(tx)
		_ = state.writeResult(statusNotApplied, "写事务日志失败，已恢复旧程序："+err.Error(), true)
		state.removePending()
		state.restartOld()
		return 1
	}
	log.logf("swap", "新程序已交换到 %s", appDir)

	// Step 11: launch and handshake.
	tx.Phase = phaseLaunched
	tx.NewPID = 0
	if err := state.writeTx(tx); err != nil {
		log.logf("transaction", "写 launched 事务失败：%v", err)
		state.cleanStaging()
		restoreErr := restoreProgramFromBackup(appDir, newTop)
		if restoreErr != nil {
			tx.Phase = phaseFailed
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("写事务日志失败且恢复旧程序失败：%v。请保留 %s 并手动恢复。", restoreErr, backupProgramDir(appDir)))
		}
		tx.Phase = phaseRolledBack
		_ = state.writeTx(tx)
		_ = state.writeResult(statusNotApplied, "写事务日志失败，已恢复旧程序："+err.Error(), true)
		state.removePending()
		state.restartOld()
		return 1
	}
	state.removeHandshakeFiles()
	if err := state.writeResult(statusStarting, "正在启动新版本并等待就绪…", false); err != nil {
		state.cleanStaging()
		restoreErr := restoreProgramFromBackup(appDir, newTop)
		if restoreErr != nil {
			tx.Phase = phaseFailed
			_ = state.writeTx(tx)
			return terminalFail(statusFailed, fmt.Sprintf("写 result.json 失败且恢复旧程序失败：%v。请保留 %s 并手动恢复。", restoreErr, backupProgramDir(appDir)))
		}
		tx.Phase = phaseRolledBack
		_ = state.writeTx(tx)
		_ = state.writeResult(statusNotApplied, "写 result.json 失败，已恢复旧程序；请检查 updates 目录权限。", true)
		state.removePending()
		state.restartOld()
		return 1
	}
	log.logf("launch", "正在启动新版本：%s", filepath.Join(appDir, appExeName))
	proc, err := startLaunchedApp(filepath.Join(appDir, appExeName), appDir, "new:"+plan.LaunchToken)
	if err != nil {
		log.logf("launch", "启动新版本失败：%v", err)
		state.cleanStaging()
		state.removeZipFile(plan.ZipPath)
		reason := "启动新版本失败，已恢复旧程序：" + err.Error()
		return rollbackAfterLaunchFailure(state, tx, newTop, statusNotApplied, reason)
	}
	tx.NewPID = proc.pid
	if err := state.writeTx(tx); err != nil {
		log.logf("transaction", "记录新 PID 失败：%v", err)
	}
	log.logf("launch", "新版本 PID=%d，等待 ready/startup-failed（超时 %s）", proc.pid, opts.ReadyTimeout)

	outcome := waitForLaunch(appDir, plan, proc, opts, log)
	switch outcome.kind {
	case launchReady:
		log.logf("handshake", "收到匹配的 ready.json（pid=%d），提交更新", proc.pid)
		tx.Phase = phaseReady
		if err := state.writeTx(tx); err != nil {
			log.logf("transaction", "写 ready 事务失败：%v", err)
		}
		if err := state.writeResult(statusOK, fmt.Sprintf("已更新到 v%s（build %d）。旧程序备份与数据库快照保留在 %s。", plan.ToVersion, plan.ToBuild, backupPreviousDir(appDir)), true); err != nil {
			log.logf("result", "写 ok 结果失败：%v", err)
		}
		tx.Phase = phaseCommitted
		if err := state.writeTx(tx); err != nil {
			log.logf("transaction", "写 committed 事务失败：%v", err)
		}
		state.cleanStaging()
		state.cleanAllDownloads()
		state.removePending()
		log.logf("finish", "status=ok")
		return 0
	case launchTimeout:
		log.logf("handshake", "超时（%s）：%s", opts.ReadyTimeout, outcome.detail)
		tx.Message = "等待新版本就绪超时，未回滚，保留新程序与备份"
		_ = state.writeTx(tx) // keep phase launched
		_ = state.writeResult(statusTimeout, "新版本已启动，但在 360 秒内未收到 ready/startup-failed 且未退出；未回滚。请检查新版本窗口是否正常；需要回退可按 README 使用 --rollback。", true)
		state.cleanStaging()
		state.removePending()
		log.logf("finish", "status=timeout")
		return 1
	case launchStartupFailed, launchExited:
		log.logf("handshake", "新版本未成功就绪（%s）：%s", outcome.kind, outcome.detail)
		state.cleanStaging()
		state.removeZipFile(plan.ZipPath)
		return rollbackAfterLaunchFailure(state, tx, newTop, statusRolledBack, outcome.detail)
	default:
		log.logf("handshake", "未知握手结果：%s", outcome.kind)
		state.cleanStaging()
		return rollbackAfterLaunchFailure(state, tx, newTop, statusRolledBack, "更新器内部握手状态异常")
	}
}

// rollbackAfterLaunchFailure restores the old program from backup (never the
// DB), writes the terminal result before restarting the old app, and keeps
// backup + log. newTop is used to remove new entries.
func rollbackAfterLaunchFailure(state *runState, tx *Transaction, newTop []string, status, reason string) int {
	appDir := state.appDir
	log := state.log
	if err := cleanupAppProcesses(appDir); err != nil {
		log.logf("rollback", "结束新版本及其服务/媒体进程失败：%v", err)
		tx.Phase = phaseFailed
		tx.Message = "回滚前无法结束新版本进程"
		_ = state.writeTx(tx)
		_ = state.writeResult(statusFailed, fmt.Sprintf("更新失败，且无法结束新版本进程（%v），未自动回滚；%s。旧程序备份保留在 %s，请查看 %s 并按 README 处理。", err, reason, backupProgramDir(appDir), logPath(appDir)), true)
		state.removePending()
		return 1
	}
	if err := restoreProgramFromBackup(appDir, newTop); err != nil {
		log.logf("rollback", "恢复旧程序失败：%v", err)
		tx.Phase = phaseFailed
		tx.Message = "恢复旧程序失败"
		_ = state.writeTx(tx)
		_ = state.writeResult(statusFailed, fmt.Sprintf("更新失败，且自动回滚旧程序失败：%v；%s。旧程序备份保留在 %s，日志见 %s；请按 README 手动恢复（不要恢复 DB 快照）。", err, reason, backupProgramDir(appDir), logPath(appDir)), true)
		state.removePending()
		return 1
	}
	// Result first, then transaction, then delete pending, then restart old.
	_ = state.writeResult(status, reason, true)
	tx.Phase = phaseRolledBack
	tx.Message = reason
	_ = state.writeTx(tx)
	state.removePending()
	log.logf("rollback", "已回滚程序文件（数据库保留新库，不恢复快照）；%s", reason)
	state.restartOld()
	return 0
}

const (
	launchReady         = "ready"
	launchStartupFailed = "startup_failed"
	launchExited        = "exited"
	launchTimeout       = "timeout"
)

type launchOutcome struct {
	kind   string
	detail string
}

// readReadyMatch reads ready.json and returns whether it is a valid ready
// signal for this launch. mismatch is true when the file has our token but
// wrong version/build/pid (useful for diagnostics).
func readReadyMatch(appDir string, plan *Pending, pid int) (ok bool, present bool, mismatch string) {
	var r Ready
	if err := readJSONFile(readyPath(appDir), &r); err != nil {
		return false, false, ""
	}
	if r.SchemaVersion != schemaVersion {
		return false, true, fmt.Sprintf("ready schema=%d", r.SchemaVersion)
	}
	if r.Token != plan.LaunchToken {
		return false, true, "旧 token"
	}
	if r.Version != plan.ToVersion || r.Build != plan.ToBuild || r.PID != pid {
		return false, true, fmt.Sprintf("token 匹配但 version/build/pid 不符（got %s+%d pid=%d, want %s+%d pid=%d）", r.Version, r.Build, r.PID, plan.ToVersion, plan.ToBuild, pid)
	}
	return true, true, ""
}

func readStartupFailedMatch(appDir string, plan *Pending) (ok bool, msg string, present bool) {
	var sf StartupFailed
	if err := readJSONFile(startupFailedPath(appDir), &sf); err != nil {
		return false, "", false
	}
	if sf.SchemaVersion != schemaVersion || sf.Token != plan.LaunchToken {
		return false, "", true
	}
	return true, sf.Message, true
}

func waitForLaunch(appDir string, plan *Pending, proc *launchedProcess, opts applyOptions, log *updaterLog) launchOutcome {
	poll := opts.PollInterval
	if poll <= 0 {
		poll = 200 * time.Millisecond
	}
	deadline := time.Now().Add(opts.ReadyTimeout)
	loggedMismatch := ""
	logOnce := func(msg string) {
		if msg == "" || msg == loggedMismatch {
			return
		}
		loggedMismatch = msg
		log.logf("handshake", "忽略尚未匹配的就绪信号：%s", msg)
	}
	check := func() (launchOutcome, bool) {
		if ok, _, mismatch := readReadyMatch(appDir, plan, proc.pid); ok {
			return launchOutcome{kind: launchReady, detail: "ready.json 匹配"}, true
		} else {
			logOnce(mismatch)
		}
		if ok, msg, present := readStartupFailedMatch(appDir, plan); ok {
			if strings.TrimSpace(msg) == "" {
				msg = "新版本报告启动失败"
			}
			return launchOutcome{kind: launchStartupFailed, detail: "新版本启动失败（startup-failed）：" + msg}, true
		} else if present && strings.TrimSpace(loggedMismatch) == "" {
			logOnce("忽略旧 token 的 startup-failed.json")
		}
		return launchOutcome{}, false
	}
	for {
		if out, done := check(); done {
			return out
		}
		if exited, err := proc.exited(); exited {
			// A ready or startup-failed file may have been written just before
			// exit; re-check before deciding the process failed to start.
			if out, done := check(); done {
				return out
			}
			code := 0
			if err != nil {
				var ee exitCoder
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				} else {
					code = -1
				}
			}
			return launchOutcome{
				kind:   launchExited,
				detail: fmt.Sprintf("新版本在写出就绪信号前退出（退出码 %d，无论 0 或非 0 都视为启动失败），已回滚程序文件。", code),
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			// Final check for files after timeout.
			if out, done := check(); done {
				return out
			}
			if exited, _ := proc.exited(); exited {
				if out, done := check(); done {
					return out
				}
				return launchOutcome{kind: launchExited, detail: "新版本在就绪前退出（超时边界），已回滚程序文件。"}
			}
			readyPresent := false
			var r Ready
			if err := readJSONFile(readyPath(appDir), &r); err == nil {
				readyPresent = true
			}
			sfPresent := false
			var sf StartupFailed
			if err := readJSONFile(startupFailedPath(appDir), &sf); err == nil {
				sfPresent = true
			}
			return launchOutcome{
				kind:   launchTimeout,
				detail: fmt.Sprintf("新进程仍在运行；ready.json 存在=%v，startup-failed.json 存在=%v，token/版本/PID 未匹配（旧 token 或字段不符）；未回滚", readyPresent, sfPresent),
			}
		}
		sleep := poll
		if remaining < sleep {
			sleep = remaining
		}
		time.Sleep(sleep)
	}
}

// exitCoder is implemented by *exec.ExitError; declared as an interface so
// tests can use a fake error as well.
type exitCoder interface {
	ExitCode() int
}
