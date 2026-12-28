package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// errBadZip marks a zip whose size/hash differs from the plan; the helper
// deletes such a zip so the client downloads it again.
var errBadZip = errors.New("更新包校验失败")

// deriveAppDirFromHelper derives <app> from the helper copy location
// <app>\vela-data\updates\run\vela-updater.exe.
func deriveAppDirFromHelper(exePath string) (string, error) {
	abs, err := filepath.Abs(exePath)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if !strings.EqualFold(filepath.Base(abs), updaterExeName) {
		return "", fmt.Errorf("helper 可执行文件名不是 %s：%s", updaterExeName, abs)
	}
	runDir := filepath.Dir(abs)
	updates := filepath.Dir(runDir)
	velaData := filepath.Dir(updates)
	appDir := filepath.Dir(velaData)
	if !strings.EqualFold(filepath.Base(runDir), runDirName) ||
		!strings.EqualFold(filepath.Base(updates), updatesDirName) ||
		!strings.EqualFold(filepath.Base(velaData), "vela-data") {
		return "", fmt.Errorf("helper 不在 <app>\\vela-data\\updates\\run 下：%s", abs)
	}
	return appDir, nil
}

func loadPending(path string) (*Pending, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 pending 失败：%w", err)
	}
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return nil, errors.New("pending.json 含 UTF-8 BOM")
	}
	var p Pending
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, fmt.Errorf("解析 pending 失败：%w", err)
	}
	return &p, nil
}

// validatePlanForWait checks the identity fields needed before the helper may
// wait for the parent, inspect instances, or decide which processes to stop.
// It intentionally does not touch the zip: the full plan (including the
// downloaded package) is validated after the parent has exited and this
// install's server has been stopped, so a bad zip does not skip the normal
// failure/restart flow.
func validatePlanForWait(plan *Pending, expectedAppDir string) error {
	if plan == nil {
		return errors.New("plan 为空")
	}
	if plan.SchemaVersion != schemaVersion {
		return fmt.Errorf("不支持的 pending schema_version：%d", plan.SchemaVersion)
	}
	if strings.TrimSpace(plan.AppDir) == "" || !filepath.IsAbs(plan.AppDir) {
		return fmt.Errorf("app_dir 必须是绝对路径：%q", plan.AppDir)
	}
	normPlan, err := normalizedAppDir(plan.AppDir)
	if err != nil {
		return err
	}
	normExpected, err := normalizedAppDir(expectedAppDir)
	if err != nil {
		return err
	}
	if normPlan != normExpected {
		return fmt.Errorf("app_dir 与 helper 位置不一致：plan=%q helper=%q", plan.AppDir, expectedAppDir)
	}
	info, err := os.Stat(plan.AppDir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("app_dir 不存在或不是目录：%s", plan.AppDir)
	}
	if st, err := os.Stat(filepath.Join(plan.AppDir, appExeName)); err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("app_dir 缺少 %s：%s", appExeName, plan.AppDir)
	}

	switch plan.Mode {
	case "standalone", "connect":
	default:
		return fmt.Errorf("未知运行模式：%q", plan.Mode)
	}
	if plan.ParentPID <= 0 {
		return errors.New("parent_pid 必须为正整数")
	}
	return nil
}

// validatePlanPayload checks the remaining plan fields and the downloaded zip.
// It runs after the parent has exited, no other instance is running, and this
// install's server/media processes have been stopped.
func validatePlanPayload(plan *Pending) error {
	from, err := parseSemver(plan.FromVersion)
	if err != nil {
		return fmt.Errorf("from_version：%w", err)
	}
	to, err := parseSemver(plan.ToVersion)
	if err != nil {
		return fmt.Errorf("to_version：%w", err)
	}
	if !to.newerThan(from) {
		return fmt.Errorf("to_version(%s) 必须大于 from_version(%s)", plan.ToVersion, plan.FromVersion)
	}
	if plan.FromBuild < 0 || plan.ToBuild <= plan.FromBuild {
		return fmt.Errorf("to_build(%d) 必须大于 from_build(%d)", plan.ToBuild, plan.FromBuild)
	}
	if plan.InstalledSize <= 0 || plan.InstalledSize > maxInstalledSize {
		return fmt.Errorf("installed_size 超出合理范围：%d", plan.InstalledSize)
	}
	if plan.ZipSize <= 0 || plan.ZipSize > maxZipSize {
		return fmt.Errorf("zip_size 超出合理范围：%d", plan.ZipSize)
	}
	if !sha256Re.MatchString(plan.ZipSHA256) {
		return errors.New("zip_sha256 必须是 64 位小写 hex")
	}
	if !tokenRe.MatchString(plan.LaunchToken) {
		return errors.New("launch_token 必须是 32 位小写 hex")
	}
	if _, err := time.Parse(time.RFC3339, plan.CreatedAt); err != nil {
		return fmt.Errorf("created_at 不是合法 RFC3339 时间：%w", err)
	}

	// zip_path must be inside <app>\vela-data\updates\downloads and use the
	// version-pinned single-level file name.
	if !filepath.IsAbs(plan.ZipPath) {
		return fmt.Errorf("zip_path 必须是绝对路径：%q", plan.ZipPath)
	}
	zipAbs := filepath.Clean(plan.ZipPath)
	rel, err := filepath.Rel(downloadsDir(plan.AppDir), zipAbs)
	if err != nil {
		return fmt.Errorf("zip_path 不在 downloads 目录内：%w", err)
	}
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("zip_path 不在 downloads 目录内：%s", zipAbs)
	}
	if strings.ContainsAny(rel, `/\`) {
		return fmt.Errorf("zip_path 必须是 downloads 下的单层文件：%s", zipAbs)
	}
	wantName := zipFileName(plan.ToVersion)
	if rel != wantName {
		return fmt.Errorf("zip_path 文件名必须是 %s：%s", wantName, rel)
	}
	st, err := os.Stat(zipAbs)
	if err != nil || !st.Mode().IsRegular() {
		return fmt.Errorf("zip 文件不存在：%s", zipAbs)
	}
	if st.Size() != plan.ZipSize {
		return fmt.Errorf("%w：大小不符（plan=%d 实际=%d）", errBadZip, plan.ZipSize, st.Size())
	}
	sum, n, err := fileSHA256(zipAbs)
	if err != nil {
		return fmt.Errorf("计算 zip SHA-256 失败：%w", err)
	}
	if n != plan.ZipSize {
		return fmt.Errorf("%w：读取长度不符（plan=%d 实际=%d）", errBadZip, plan.ZipSize, n)
	}
	if sum != plan.ZipSHA256 {
		return fmt.Errorf("%w：SHA-256 不符（plan=%s 实际=%s）", errBadZip, plan.ZipSHA256, sum)
	}
	plan.AppDir = filepath.Clean(plan.AppDir)
	plan.ZipPath = zipAbs

	if err := ensureSameVolume(plan.AppDir); err != nil {
		return err
	}
	return nil
}

// validatePlan checks everything that can be checked before touching the
// installed program files. expectedAppDir is derived from the helper copy
// location (or an explicit app dir for tests). applyLocked calls the two
// halves separately so waiting/cleanup happens before the zip is inspected.
func validatePlan(plan *Pending, expectedAppDir string) error {
	if err := validatePlanForWait(plan, expectedAppDir); err != nil {
		return err
	}
	return validatePlanPayload(plan)
}
