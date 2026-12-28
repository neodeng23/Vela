package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func loadTransaction(appDir string) (*Transaction, error) {
	var tx Transaction
	err := readJSONFile(txPath(appDir), &tx)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if tx.SchemaVersion != schemaVersion {
		return nil, fmt.Errorf("不支持的 transaction schema_version：%d", tx.SchemaVersion)
	}
	return &tx, nil
}

func readTerminalResult(appDir string) *Result {
	var r Result
	if err := readJSONFile(resultPath(appDir), &r); err != nil {
		return nil
	}
	if r.SchemaVersion != schemaVersion {
		return nil
	}
	if r.Status == statusStarting {
		return nil
	}
	return &r
}

func terminalResultExists(appDir string) bool {
	return readTerminalResult(appDir) != nil
}

// runMaintenanceCommand implements --recover and --rollback. Both hold the
// same per-install mutex as --plan. Neither ever restores the DB snapshot.
func runMaintenanceCommand(exePath, appDirArg string, rollback bool) int {
	var appDir string
	var err error
	if appDirArg != "" {
		appDir, err = filepath.Abs(appDirArg)
		if err == nil {
			appDir = filepath.Clean(appDir)
		}
	} else {
		appDir, err = deriveAppDirFromHelper(exePath)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "vela-updater:", err)
		return 1
	}
	info, statErr := os.Stat(appDir)
	if statErr != nil || !info.IsDir() {
		fmt.Fprintln(os.Stderr, "vela-updater: app_dir 不存在：", appDir)
		return 1
	}
	log := newUpdaterLog(appDir)
	defer log.close()
	mode := "--recover"
	if rollback {
		mode = "--rollback"
	}
	log.logf("start", "%s app_dir=%s helper=%s", mode, appDir, exePath)

	release, exists, err := acquireUpdaterMutex(appDir)
	if err != nil {
		log.logf("mutex", "获取更新互斥量失败：%v", err)
		fmt.Fprintln(os.Stderr, "vela-updater:", err)
		return 1
	}
	if exists {
		log.logf("mutex", "已有更新器持有本安装目录的互斥量，直接退出（不写结果、不碰文件）")
		return 0
	}
	state := &runState{
		appDir:      appDir,
		log:         log,
		startedAt:   nowRFC3339(),
		lockRelease: release,
	}
	defer state.releaseLock()

	tx, txErr := loadTransaction(appDir)
	if txErr != nil {
		log.logf("transaction", "读取 transaction.json 失败：%v", txErr)
		if rollback {
			return failMaintenance(state, nil, statusFailed, "事务日志损坏，无法可靠确定本次更新文件；未自动回滚。请查看 backup 与 updater.log，按 README 手动恢复。")
		}
		return failMaintenance(state, nil, statusFailed, "事务日志损坏，未自动恢复。请查看 backup 与 updater.log，按 README 处理。")
	}
	if tx != nil {
		state.tx = tx
		if tx.AppDir != "" && !sameDirString(tx.AppDir, appDir) {
			log.logf("transaction", "transaction.app_dir(%s) 与本次 app_dir(%s) 不一致，仍按本次 app_dir 处理", tx.AppDir, appDir)
		}
	}
	if rollback {
		return runRollback(state, tx)
	}
	return runRecover(state, tx)
}

func sameDirString(a, b string) bool {
	na, errA := normalizedAppDir(a)
	nb, errB := normalizedAppDir(b)
	return errA == nil && errB == nil && na == nb
}

func failMaintenance(state *runState, tx *Transaction, status, msg string) int {
	return failMaintenancePhase(state, tx, status, msg, false)
}

// failMaintenancePhase is failMaintenance with the option to keep the
// transaction phase. A failed partial restore during --recover/--rollback must
// stay prepared so a later --recover still knows not to delete unbacked-up old
// files.
func failMaintenancePhase(state *runState, tx *Transaction, status, msg string, keepPhase bool) int {
	_ = state.writeResult(status, msg, true)
	if tx != nil {
		if !keepPhase {
			tx.Phase = phaseFailed
		}
		tx.Message = msg
		_ = state.writeTx(tx)
	}
	state.removePending()
	state.log.logf("finish", "status=%s message=%s", status, msg)
	return 1
}

func deriveNewTopForRollback(state *runState, tx *Transaction) ([]string, error) {
	if tx != nil && len(tx.NewTop) > 0 {
		return tx.NewTop, nil
	}
	m, err := loadPackageManifest(filepath.Join(state.appDir, manifestName))
	if err != nil {
		return nil, fmt.Errorf("没有事务记录且无法读取当前 package-manifest.json：%w", err)
	}
	return manifestTopLevels(m), nil
}

func runRollback(state *runState, tx *Transaction) int {
	appDir := state.appDir
	log := state.log
	if tx != nil && tx.Phase == phasePrepared {
		return rollbackPrepared(state, tx)
	}
	backupEntries, err := os.ReadDir(backupProgramDir(appDir))
	if err != nil || len(backupEntries) == 0 {
		if err == nil {
			err = errors.New("备份目录为空")
		}
		msg := fmt.Sprintf("找不到可用的旧程序备份（%s），无法回滚；当前程序未改动。", backupProgramDir(appDir))
		log.logf("rollback", "%s err=%v", msg, err)
		return failMaintenance(state, tx, statusFailed, msg)
	}
	newTop, err := deriveNewTopForRollback(state, tx)
	if err != nil {
		log.logf("rollback", "无法确定要移除的新条目：%v", err)
		return failMaintenance(state, tx, statusFailed, "无法确定当前新版本的文件清单，未自动回滚："+err.Error())
	}
	if err := cleanupAppProcesses(appDir); err != nil {
		log.logf("rollback", "结束新版本及其服务/媒体进程失败：%v", err)
		return failMaintenance(state, tx, statusFailed, fmt.Sprintf("结束正在运行的新版本进程失败，未自动回滚（%v）。请先关闭 Vela 及其本地服务后重试。", err))
	}
	if err := restoreProgramFromBackup(appDir, newTop); err != nil {
		log.logf("rollback", "恢复旧程序失败：%v", err)
		return failMaintenance(state, tx, statusFailed, fmt.Sprintf("按备份恢复旧程序失败：%v。备份与日志已保留：%s、%s；请按 README 手动恢复（不要恢复 DB 快照）。", err, backupProgramDir(appDir), logPath(appDir)))
	}
	msg := fmt.Sprintf("已按 --rollback 回滚程序文件与旧清单（数据库未恢复，保留新库）。旧程序备份仍保留在 %s。", backupProgramDir(appDir))
	_ = state.writeResult(statusRolledBack, msg, true)
	if tx != nil {
		tx.Phase = phaseRolledBack
		tx.Message = "显式 --rollback"
		_ = state.writeTx(tx)
	}
	state.cleanStaging()
	state.removePending()
	log.logf("rollback", "显式回滚完成，重启旧版本")
	state.restartOld()
	return 0
}

// rollbackPrepared handles an explicit --rollback while the transaction is
// still in prepared: backup may be partial and no new payload was swapped in.
// Only entries that made it into backup are copied back; nothing in appDir is
// removed, so old files that were never moved survive.
func rollbackPrepared(state *runState, tx *Transaction) int {
	appDir := state.appDir
	log := state.log
	if err := cleanupAppProcesses(appDir); err != nil {
		log.logf("rollback", "结束旧版本/server/ffmpeg 进程失败：%v", err)
		msg := fmt.Sprintf("结束本目录正在运行的进程失败，未自动恢复：%v。请先关闭 Vela 及其本地服务后重试。", err)
		return failMaintenancePhase(state, tx, statusFailed, msg, true)
	}
	restored, err := restoreProgramFromPartialBackup(appDir, tx.LaunchToken)
	if err != nil {
		log.logf("rollback", "恢复备份中的旧程序条目失败：%v", err)
		msg := fmt.Sprintf("恢复备份中的旧程序条目失败：%v。备份与日志已保留：%s、%s；未删除安装目录中的旧文件，可用 --recover 重试或按 README 手动恢复（不要恢复 DB 快照）。", err, backupProgramDir(appDir), logPath(appDir))
		return failMaintenancePhase(state, tx, statusFailed, msg, true)
	}
	status := statusRolledBack
	var msg string
	if restored > 0 {
		msg = fmt.Sprintf("已按 --rollback 把备份中的 %d 个旧程序条目恢复到安装目录（未删除未备份的旧文件；数据库未恢复，保留新库）。旧程序备份仍保留在 %s。", restored, backupProgramDir(appDir))
	} else {
		status = statusNotApplied
		msg = "旧程序尚未被替换，没有属于本次更新且需要恢复的旧程序备份；未改动程序文件（数据库未恢复，保留新库）。"
	}
	_ = state.writeResult(status, msg, true)
	tx.Phase = phaseRolledBack
	tx.Message = "显式 --rollback（替换前）"
	_ = state.writeTx(tx)
	state.cleanStaging()
	state.removePending()
	state.removeHandshakeFiles()
	log.logf("rollback", "替换前回滚完成 restored=%d status=%s，重启旧版本", restored, status)
	state.restartOld()
	return 0
}

func runRecover(state *runState, tx *Transaction) int {
	appDir := state.appDir
	log := state.log
	if tx == nil {
		log.logf("recover", "未找到 transaction.json，不恢复程序文件")
		state.removeHandshakeFiles()
		state.cleanStaging()
		if !terminalResultExists(appDir) {
			_ = state.writeResult(statusNotApplied, "恢复（--recover）：未找到事务日志，未改动任何程序文件、未恢复数据库。当前版本保持不变。", true)
		}
		state.removePending()
		return 0
	}
	switch tx.Phase {
	case phasePrepared:
		log.logf("recover", "事务阶段 prepared：只把本次事务已备份的旧条目复制回安装目录（不删除任何未备份的旧文件，不恢复 DB）")
		if err := cleanupAppProcesses(appDir); err != nil {
			log.logf("recover", "结束残留的 Vela/server/ffmpeg 失败：%v", err)
			return failMaintenancePhase(state, tx, statusFailed, fmt.Sprintf("恢复旧程序前无法结束残留的 Vela 进程（%v），未自动恢复；请手动结束该目录的 vela.exe/vela-server.exe 后重试 --recover。", err), true)
		}
		restored, err := restoreProgramFromPartialBackup(appDir, tx.LaunchToken)
		if err != nil {
			log.logf("recover", "恢复备份中的旧程序条目失败：%v", err)
			return failMaintenancePhase(state, tx, statusFailed, fmt.Sprintf("恢复备份中的旧程序条目失败：%v。备份与日志已保留：%s、%s；未删除安装目录中的旧文件，可修复后重试 --recover 或按 README 手动恢复（不要恢复 DB 快照）。", err, backupProgramDir(appDir), logPath(appDir)), true)
		}
		if !terminalResultExists(appDir) {
			msg := "恢复（--recover）：更新在备份阶段中断，备份中没有属于本次事务的旧条目；未改动安装目录中的程序文件（数据库未恢复，保留现状）。"
			if restored > 0 {
				msg = fmt.Sprintf("恢复（--recover）：更新在备份阶段中断，已把备份中的 %d 个旧程序条目恢复到安装目录（未备份的旧文件保留原处；数据库未恢复，保留现状）。", restored)
			}
			_ = state.writeResult(statusNotApplied, msg, true)
		}
		tx.Phase = phaseRolledBack
		tx.Message = "recover 恢复旧程序"
		_ = state.writeTx(tx)
		state.cleanStaging()
		state.removePending()
		state.removeHandshakeFiles()
		log.logf("recover", "替换前恢复完成 restored=%d，重启旧版本", restored)
		state.restartOld()
		return 0

	case phaseBackedUp, phaseSwapped:
		log.logf("recover", "事务阶段 %s：按备份恢复旧程序与旧清单（不恢复 DB）", tx.Phase)
		if err := cleanupAppProcesses(appDir); err != nil {
			log.logf("recover", "结束残留的 Vela/server/ffmpeg 失败：%v", err)
			return failMaintenance(state, tx, statusFailed, fmt.Sprintf("恢复旧程序前无法结束残留的 Vela 进程（%v），未自动恢复；请手动结束该目录的 vela.exe/vela-server.exe 后重试 --recover。", err))
		}
		if err := restoreProgramFromBackup(appDir, tx.NewTop); err != nil {
			log.logf("recover", "恢复旧程序失败：%v", err)
			return failMaintenance(state, tx, statusFailed, fmt.Sprintf("恢复旧程序失败：%v。备份与日志已保留：%s、%s；请按 README 手动恢复（不要恢复 DB 快照）。", err, backupProgramDir(appDir), logPath(appDir)))
		}
		if !terminalResultExists(appDir) {
			_ = state.writeResult(statusNotApplied, "恢复（--recover）：更新在替换前中断，已恢复旧程序文件与旧清单（数据库未恢复，保留现状）。", true)
		}
		tx.Phase = phaseRolledBack
		tx.Message = "recover 恢复旧程序"
		_ = state.writeTx(tx)
		state.cleanStaging()
		state.removePending()
		state.removeHandshakeFiles()
		log.logf("recover", "旧程序已恢复，重启旧版本")
		state.restartOld()
		return 0

	case phaseLaunched, phaseReady, phaseCommitted:
		log.logf("recover", "事务阶段 %s：向前恢复，保留新程序与新库，不结束正在运行的进程", tx.Phase)
		existing := readTerminalResult(appDir)
		if existing == nil {
			if tx.Phase == phaseReady || tx.Phase == phaseCommitted {
				_ = state.writeResult(statusOK, "恢复（--recover）：更新器此前已收到就绪信号/已提交，保留新程序与数据。", true)
				tx.Phase = phaseCommitted
				tx.Message = "recover 向前恢复（已就绪）"
			} else {
				_ = state.writeResult(statusFailed, "恢复（--recover）：更新器在确认新版本就绪前中断。已保留新程序与数据，未结束正在运行的新版本；请人工确认新版本窗口/日志，必要时按 README 使用 --rollback。", true)
				tx.Phase = phaseFailed
				tx.Message = "recover 向前恢复（未确认就绪）"
			}
			_ = state.writeTx(tx)
		} else {
			log.logf("recover", "保留已有终态结果 status=%s", existing.Status)
		}
		state.cleanStaging()
		state.cleanAllDownloads()
		state.removePending()
		state.removeHandshakeFiles()
		log.logf("recover", "向前恢复清理完成（保留 backup 与新程序）")
		return 0

	case phaseRolledBack:
		log.logf("recover", "事务已回滚，仅清理残留 staging/pending/握手文件")
		state.cleanStaging()
		state.removePending()
		state.removeHandshakeFiles()
		return 0

	case phaseFailed:
		if !terminalResultExists(appDir) {
			_ = state.writeResult(statusFailed, "恢复（--recover）：事务处于 failed 阶段且没有终态结果；未自动改动程序文件，旧程序备份与日志保留。", true)
		}
		state.cleanStaging()
		state.removePending()
		state.removeHandshakeFiles()
		return 1

	default:
		log.logf("recover", "未知事务阶段 %q，未自动恢复", tx.Phase)
		return failMaintenance(state, tx, statusFailed, fmt.Sprintf("未知事务阶段 %q，未自动恢复；请查看日志与备份并按 README 手动处理。", tx.Phase))
	}
}
