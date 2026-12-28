package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	schemaVersion = 1

	statusStarting   = "starting"
	statusOK         = "ok"
	statusRolledBack = "rolled_back"
	statusNotApplied = "not_applied"
	statusTimeout    = "timeout"
	statusFailed     = "failed"

	phasePrepared   = "prepared"
	phaseBackedUp   = "backed_up"
	phaseSwapped    = "swapped"
	phaseLaunched   = "launched"
	phaseReady      = "ready"
	phaseCommitted  = "committed"
	phaseRolledBack = "rolled_back"
	phaseFailed     = "failed"

	launchEnv = "VELA_UPDATE_LAUNCH"

	appExeName      = "vela.exe"
	serverExeName   = "vela-server.exe"
	updaterExeName  = "vela-updater.exe"
	manifestName    = "package-manifest.json"
	updatesDirName  = "updates"
	stagingDirName  = "staging"
	downloadsName   = "downloads"
	backupDirName   = "backup"
	runDirName      = "run"
	pendingFileName = "pending.json"
	resultFileName  = "result.json"
	readyFileName   = "ready.json"
	failedFileName  = "startup-failed.json"
	logFileName     = "updater.log"
	txFileName      = "transaction.json"

	trimmedLibmpvSize = 29764622
	maxInstalledSize  = int64(2 * 1024 * 1024 * 1024)
	maxZipSize        = int64(512 * 1024 * 1024)
	maxSingleFileSize = int64(1 * 1024 * 1024 * 1024)
	freeSpaceMargin   = int64(128 * 1024 * 1024)
)

var (
	sha256Re = regexp.MustCompile(`^[0-9a-f]{64}$`)
	tokenRe  = regexp.MustCompile(`^[0-9a-f]{32}$`)
	semverRe = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)$`)
)

type Pending struct {
	SchemaVersion int    `json:"schema_version"`
	AppDir        string `json:"app_dir"`
	Mode          string `json:"mode"`
	FromVersion   string `json:"from_version"`
	FromBuild     int    `json:"from_build"`
	ToVersion     string `json:"to_version"`
	ToBuild       int    `json:"to_build"`
	ZipPath       string `json:"zip_path"`
	ZipSize       int64  `json:"zip_size"`
	ZipSHA256     string `json:"zip_sha256"`
	InstalledSize int64  `json:"installed_size"`
	LaunchToken   string `json:"launch_token"`
	ParentPID     int    `json:"parent_pid"`
	CreatedAt     string `json:"created_at"`
}

type Result struct {
	SchemaVersion int    `json:"schema_version"`
	Status        string `json:"status"`
	FromVersion   string `json:"from_version"`
	ToVersion     string `json:"to_version"`
	Message       string `json:"message"`
	LogPath       string `json:"log_path"`
	StartedAt     string `json:"started_at"`
	FinishedAt    string `json:"finished_at"`
	Acknowledged  bool   `json:"acknowledged"`
}

type Ready struct {
	SchemaVersion int    `json:"schema_version"`
	Token         string `json:"token"`
	Version       string `json:"version"`
	Build         int    `json:"build"`
	PID           int    `json:"pid"`
	At            string `json:"at"`
}

type StartupFailed struct {
	SchemaVersion int    `json:"schema_version"`
	Token         string `json:"token"`
	Message       string `json:"message"`
	At            string `json:"at"`
}

type Transaction struct {
	SchemaVersion      int      `json:"schema_version"`
	Phase              string   `json:"phase"`
	AppDir             string   `json:"app_dir"`
	Mode               string   `json:"mode"`
	FromVersion        string   `json:"from_version"`
	ToVersion          string   `json:"to_version"`
	FromBuild          int      `json:"from_build"`
	ToBuild            int      `json:"to_build"`
	LaunchToken        string   `json:"launch_token"`
	StagingDir         string   `json:"staging_dir"`
	BackupProgramDir   string   `json:"backup_program_dir"`
	BackupDBDir        string   `json:"backup_db_dir"`
	ManagedTop         []string `json:"managed_top"`
	NewTop             []string `json:"new_top"`
	OldManifestExisted bool     `json:"old_manifest_existed"`
	NewPID             int      `json:"new_pid,omitempty"`
	Message            string   `json:"message,omitempty"`
	StartedAt          string   `json:"started_at"`
	UpdatedAt          string   `json:"updated_at"`
}

type semver struct {
	Major int
	Minor int
	Patch int
}

func parseSemver(s string) (semver, error) {
	m := semverRe.FindStringSubmatch(s)
	if m == nil {
		return semver{}, fmt.Errorf("非法版本号 %q（需要 major.minor.patch）", s)
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	patch, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return semver{}, fmt.Errorf("非法版本号 %q", s)
	}
	return semver{Major: major, Minor: minor, Patch: patch}, nil
}

func (v semver) newerThan(other semver) bool {
	if v.Major != other.Major {
		return v.Major > other.Major
	}
	if v.Minor != other.Minor {
		return v.Minor > other.Minor
	}
	return v.Patch > other.Patch
}

func normalizedAppDir(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("app_dir 为空")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	return strings.ToLower(abs), nil
}

// mutexName derives the per-install-directory updater mutex name. It must match
// desktop/lib/updater/update_mutex.dart.
func mutexName(appDir string) (string, error) {
	norm, err := normalizedAppDir(appDir)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(norm))
	return `Local\VelaUpdater-` + hex.EncodeToString(sum[:16]), nil
}

func updatesDir(appDir string) string {
	return filepath.Join(appDir, "vela-data", updatesDirName)
}

func stagingRootDir(appDir string) string {
	return filepath.Join(updatesDir(appDir), stagingDirName)
}

func stagingVersionDir(appDir, version string) string {
	return filepath.Join(stagingRootDir(appDir), version)
}

func downloadsDir(appDir string) string {
	return filepath.Join(updatesDir(appDir), downloadsName)
}

func backupRootDir(appDir string) string {
	return filepath.Join(updatesDir(appDir), backupDirName)
}

func backupPreviousDir(appDir string) string {
	return filepath.Join(backupRootDir(appDir), "previous")
}

func backupProgramDir(appDir string) string {
	return filepath.Join(backupPreviousDir(appDir), "program")
}

func backupDBDir(appDir string) string {
	return filepath.Join(backupPreviousDir(appDir), "db")
}

func resultPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), resultFileName)
}

func pendingPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), pendingFileName)
}

func readyPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), readyFileName)
}

func startupFailedPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), failedFileName)
}

func logPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), logFileName)
}

func txPath(appDir string) string {
	return filepath.Join(updatesDir(appDir), txFileName)
}

func payloadRoot(stagingVersionRoot, version string) string {
	return filepath.Join(stagingVersionRoot, "Vela-"+version+"-windows-x64")
}

func zipFileName(version string) string {
	return "Vela-" + version + "-windows-x64.zip"
}

// cleanRelativePath validates a manifest/zip-style relative path and returns
// its slash-separated canonical form. Backslashes, drive/ADS colons, empty or
// dot segments, absolute paths and Windows reserved device names are rejected.
func cleanRelativePath(raw string) (string, error) {
	if raw == "" || !isValidUTF8(raw) {
		return "", errors.New("路径为空或不是合法 UTF-8")
	}
	if strings.ContainsRune(raw, 0) {
		return "", errors.New("路径包含 NUL")
	}
	if strings.HasPrefix(raw, "/") || strings.Contains(raw, "\\") {
		return "", fmt.Errorf("路径必须是相对路径且使用 /：%q", raw)
	}
	if strings.Contains(raw, ":") {
		return "", fmt.Errorf("路径包含盘符或冒号：%q", raw)
	}
	parts := strings.Split(raw, "/")
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", fmt.Errorf("路径包含非法段：%q", raw)
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return "", fmt.Errorf("路径段不能以点或空格结尾：%q", raw)
		}
		if isReservedDeviceName(seg) {
			return "", fmt.Errorf("路径包含 Windows 保留设备名：%q", raw)
		}
	}
	return strings.Join(parts, "/"), nil
}

func isValidUTF8(s string) bool {
	return strings.ToValidUTF8(s, "\uFFFD") == s
}

func isReservedDeviceName(seg string) bool {
	base := seg
	if i := strings.IndexByte(base, '.'); i >= 0 {
		base = base[:i]
	}
	base = strings.ToUpper(strings.TrimSpace(base))
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
		c := base[3]
		return c >= '1' && c <= '9'
	}
	return false
}

// topLevel returns the first path segment in lower case.
func topLevel(p string) string {
	if i := strings.IndexByte(p, '/'); i >= 0 {
		return strings.ToLower(p[:i])
	}
	return strings.ToLower(p)
}

func isProtectedTop(name string) bool {
	switch strings.ToLower(name) {
	case "vela-data", "ffmpeg.exe", "ffprobe.exe", "bin":
		return true
	}
	return false
}

func writeJSONAtomic(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}
	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Most filesystems replace an existing file atomically; some Windows
		// filters reject that form, so fall back to remove+rename.
		if removeErr := os.Remove(path); removeErr == nil {
			if err2 := os.Rename(tmpName, path); err2 == nil {
				return nil
			}
		}
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

func readJSONFile(path string, out any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return fmt.Errorf("%s 含 UTF-8 BOM", filepath.Base(path))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return err
	}
	return nil
}

func nowRFC3339() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func fileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
