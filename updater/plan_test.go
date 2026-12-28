package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// validPlanFixture creates an appDir with vela.exe and a zip in downloads with
// the expected name, returning a plan that passes validatePlan.
func validPlanFixture(t *testing.T) (appDir string, plan *Pending) {
	t.Helper()
	appDir = t.TempDir()
	mustWriteString(t, filepath.Join(appDir, appExeName), "OLD-VELA")
	zipBytes := []byte("PK-fake-zip-bytes-for-validatePlan")
	zipPath := filepath.Join(downloadsDir(appDir), zipFileName(testNewVersion))
	mustWrite(t, zipPath, zipBytes)
	return appDir, &Pending{
		SchemaVersion: schemaVersion,
		AppDir:        appDir,
		Mode:          "standalone",
		FromVersion:   testOldVersion,
		FromBuild:     testOldBuild,
		ToVersion:     testNewVersion,
		ToBuild:       testNewBuild,
		ZipPath:       zipPath,
		ZipSize:       int64(len(zipBytes)),
		ZipSHA256:     sha256Hex(zipBytes),
		InstalledSize: 1024,
		LaunchToken:   testToken,
		ParentPID:     4242,
		CreatedAt:     nowRFC3339(),
	}
}

func TestValidatePlanSuccess(t *testing.T) {
	for _, mode := range []string{"standalone", "connect"} {
		t.Run(mode, func(t *testing.T) {
			appDir, plan := validPlanFixture(t)
			plan.Mode = mode
			// Redundant separators and "." segments are cleaned.
			plan.AppDir = appDir + string(filepath.Separator) + "."
			plan.ZipPath = filepath.Join(downloadsDir(appDir), ".", zipFileName(testNewVersion))
			if err := validatePlan(plan, appDir); err != nil {
				t.Fatalf("validatePlan: %v", err)
			}
			mustEqual(t, plan.AppDir, filepath.Clean(appDir), "cleaned AppDir")
			mustEqual(t, plan.ZipPath, filepath.Clean(filepath.Join(downloadsDir(appDir), zipFileName(testNewVersion))), "cleaned ZipPath")
		})
	}
}

func TestValidatePlanAppDirMismatch(t *testing.T) {
	appDir, plan := validPlanFixture(t)
	plan.AppDir = t.TempDir()
	err := validatePlan(plan, appDir)
	if err == nil || !strings.Contains(err.Error(), "app_dir 与 helper 位置不一致") {
		t.Fatalf("err=%v, want app_dir mismatch", err)
	}
}

func TestValidatePlanErrors(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, p *Pending, appDir string)
		wantErr string
		badZip  bool
	}{
		{"nil plan", nil, "plan 为空", false},
		{"wrong schema", func(t *testing.T, p *Pending, appDir string) { p.SchemaVersion = 2 }, "schema_version", false},
		{"empty app dir", func(t *testing.T, p *Pending, appDir string) { p.AppDir = "" }, "app_dir 必须是绝对路径", false},
		{"relative app dir", func(t *testing.T, p *Pending, appDir string) { p.AppDir = "relative/app" }, "app_dir 必须是绝对路径", false},
		{"unknown mode", func(t *testing.T, p *Pending, appDir string) { p.Mode = "server" }, "未知运行模式", false},
		{"empty mode", func(t *testing.T, p *Pending, appDir string) { p.Mode = "" }, "未知运行模式", false},
		{"bad from version", func(t *testing.T, p *Pending, appDir string) { p.FromVersion = "1.0" }, "from_version", false},
		{"bad to version", func(t *testing.T, p *Pending, appDir string) { p.ToVersion = "v2.0.0" }, "to_version", false},
		{"equal version", func(t *testing.T, p *Pending, appDir string) {
			p.ToVersion = p.FromVersion
			p.ToBuild = p.FromBuild + 1
		}, "必须大于", false},
		{"older version", func(t *testing.T, p *Pending, appDir string) { p.ToVersion = "0.9.0" }, "必须大于", false},
		{"negative from build", func(t *testing.T, p *Pending, appDir string) { p.FromBuild = -1 }, "to_build", false},
		{"equal build", func(t *testing.T, p *Pending, appDir string) { p.ToBuild = p.FromBuild }, "to_build", false},
		{"smaller build", func(t *testing.T, p *Pending, appDir string) { p.ToBuild = p.FromBuild - 1 }, "to_build", false},
		{"installed size zero", func(t *testing.T, p *Pending, appDir string) { p.InstalledSize = 0 }, "installed_size", false},
		{"installed size negative", func(t *testing.T, p *Pending, appDir string) { p.InstalledSize = -1 }, "installed_size", false},
		{"installed size too large", func(t *testing.T, p *Pending, appDir string) { p.InstalledSize = maxInstalledSize + 1 }, "installed_size", false},
		{"zip size zero", func(t *testing.T, p *Pending, appDir string) { p.ZipSize = 0 }, "zip_size", false},
		{"zip size too large", func(t *testing.T, p *Pending, appDir string) { p.ZipSize = maxZipSize + 1 }, "zip_size", false},
		{"uppercase zip hash", func(t *testing.T, p *Pending, appDir string) { p.ZipSHA256 = strings.ToUpper(p.ZipSHA256) }, "zip_sha256", false},
		{"short zip hash", func(t *testing.T, p *Pending, appDir string) { p.ZipSHA256 = "abcd" }, "zip_sha256", false},
		{"uppercase token", func(t *testing.T, p *Pending, appDir string) { p.LaunchToken = strings.ToUpper(p.LaunchToken) }, "launch_token", false},
		{"short token", func(t *testing.T, p *Pending, appDir string) { p.LaunchToken = "0123" }, "launch_token", false},
		{"zero parent pid", func(t *testing.T, p *Pending, appDir string) { p.ParentPID = 0 }, "parent_pid", false},
		{"negative parent pid", func(t *testing.T, p *Pending, appDir string) { p.ParentPID = -3 }, "parent_pid", false},
		{"bad created at", func(t *testing.T, p *Pending, appDir string) { p.CreatedAt = "2026-01-01 00:00:00" }, "created_at", false},
		{"relative zip path", func(t *testing.T, p *Pending, appDir string) {
			p.ZipPath = filepath.Join("downloads", zipFileName(testNewVersion))
		}, "zip_path 必须是绝对路径", false},
		{"zip outside downloads", func(t *testing.T, p *Pending, appDir string) {
			p.ZipPath = filepath.Join(appDir, "elsewhere", zipFileName(testNewVersion))
		}, "zip_path 不在 downloads 目录内", false},
		{"zip traversal out of downloads", func(t *testing.T, p *Pending, appDir string) {
			p.ZipPath = filepath.Join(downloadsDir(appDir), "..", zipFileName(testNewVersion))
		}, "zip_path 不在 downloads 目录内", false},
		{"zip nested in downloads", func(t *testing.T, p *Pending, appDir string) {
			p.ZipPath = filepath.Join(downloadsDir(appDir), "sub", zipFileName(testNewVersion))
		}, "单层文件", false},
		{"zip wrong file name", func(t *testing.T, p *Pending, appDir string) {
			p.ZipPath = filepath.Join(downloadsDir(appDir), zipFileName("3.0.0"))
		}, "zip_path 文件名必须是", false},
		{"zip missing", func(t *testing.T, p *Pending, appDir string) {
			if err := os.Remove(p.ZipPath); err != nil {
				t.Fatalf("remove zip: %v", err)
			}
		}, "zip 文件不存在", false},
		{"zip path is directory", func(t *testing.T, p *Pending, appDir string) {
			if err := os.Remove(p.ZipPath); err != nil {
				t.Fatalf("remove zip: %v", err)
			}
			if err := os.MkdirAll(p.ZipPath, 0o755); err != nil {
				t.Fatalf("mkdir zip path: %v", err)
			}
		}, "zip 文件不存在", false},
		{"zip size mismatch", func(t *testing.T, p *Pending, appDir string) { p.ZipSize++ }, "大小不符", true},
		{"zip hash mismatch", func(t *testing.T, p *Pending, appDir string) { p.ZipSHA256 = strings.Repeat("0", 64) }, "SHA-256 不符", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			appDir, plan := validPlanFixture(t)
			var err error
			if tc.mutate == nil {
				err = validatePlan(nil, appDir)
			} else {
				tc.mutate(t, plan, appDir)
				err = validatePlan(plan, appDir)
			}
			if err == nil {
				t.Fatalf("validatePlan succeeded, want error containing %q", tc.wantErr)
			}
			mustContain(t, err.Error(), tc.wantErr, "validatePlan error")
			if tc.badZip && !errors.Is(err, errBadZip) {
				t.Errorf("errors.Is(err, errBadZip) = false for %v", err)
			}
			if !tc.badZip && errors.Is(err, errBadZip) {
				t.Errorf("errors.Is(err, errBadZip) = true for non-zip error %v", err)
			}
		})
	}
}

func TestValidatePlanMissingAppDirOrExe(t *testing.T) {
	t.Run("app dir missing", func(t *testing.T) {
		_, plan := validPlanFixture(t)
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		plan.AppDir = missing
		err := validatePlan(plan, missing)
		if err == nil || !strings.Contains(err.Error(), "app_dir 不存在或不是目录") {
			t.Fatalf("err=%v, want missing app_dir", err)
		}
	})

	t.Run("vela.exe missing", func(t *testing.T) {
		appDir, plan := validPlanFixture(t)
		if err := os.Remove(filepath.Join(appDir, appExeName)); err != nil {
			t.Fatalf("remove vela.exe: %v", err)
		}
		err := validatePlan(plan, appDir)
		if err == nil || !strings.Contains(err.Error(), "缺少 vela.exe") {
			t.Fatalf("err=%v, want missing vela.exe", err)
		}
	})

	t.Run("vela.exe is directory", func(t *testing.T) {
		appDir, plan := validPlanFixture(t)
		if err := os.Remove(filepath.Join(appDir, appExeName)); err != nil {
			t.Fatalf("remove vela.exe: %v", err)
		}
		if err := os.MkdirAll(filepath.Join(appDir, appExeName), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := validatePlan(plan, appDir); err == nil || !strings.Contains(err.Error(), "缺少 vela.exe") {
			t.Fatalf("err=%v, want missing vela.exe", err)
		}
	})
}

func TestDeriveAppDirFromHelper(t *testing.T) {
	appDir := t.TempDir()
	helper := filepath.Join(appDir, "vela-data", "updates", "run", "vela-updater.exe")
	got, err := deriveAppDirFromHelper(helper)
	if err != nil {
		t.Fatalf("deriveAppDirFromHelper: %v", err)
	}
	if !sameDirString(got, appDir) {
		t.Errorf("derived %q, want %q", got, appDir)
	}

	// Directory names are matched case-insensitively on Windows.
	helperUpper := filepath.Join(appDir, "Vela-Data", "Updates", "Run", "VELA-UPDATER.EXE")
	if got, err := deriveAppDirFromHelper(helperUpper); err != nil {
		t.Errorf("deriveAppDirFromHelper(case variants): %v", err)
	} else if !sameDirString(got, appDir) {
		t.Errorf("derived %q, want %q", got, appDir)
	}

	// A relative path is resolved against the working directory.
	if got, err := deriveAppDirFromHelper(filepath.Join("relative", "app", "vela-data", "updates", "run", "vela-updater.exe")); err != nil {
		t.Errorf("deriveAppDirFromHelper(relative): %v", err)
	} else if !filepath.IsAbs(got) {
		t.Errorf("derived %q is not absolute", got)
	}

	bad := []struct {
		name   string
		helper string
		want   string
	}{
		{"wrong exe name", filepath.Join(appDir, "vela-data", "updates", "run", "vela.exe"), "helper 可执行文件名不是"},
		{"missing run dir", filepath.Join(appDir, "vela-data", "updates", "vela-updater.exe"), "helper 不在"},
		{"missing updates dir", filepath.Join(appDir, "vela-data", "run", "vela-updater.exe"), "helper 不在"},
		{"missing vela-data dir", filepath.Join(appDir, "updates", "run", "vela-updater.exe"), "helper 不在"},
		{"extra nesting", filepath.Join(appDir, "vela-data", "updates", "run", "sub", "vela-updater.exe"), "helper 不在"},
	}
	for _, tc := range bad {
		t.Run(tc.name, func(t *testing.T) {
			_, err := deriveAppDirFromHelper(tc.helper)
			if err == nil {
				t.Fatalf("deriveAppDirFromHelper(%q) succeeded, want error", tc.helper)
			}
			mustContain(t, err.Error(), tc.want, "error")
		})
	}
}

func TestLoadPending(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pending.json")

	want := Pending{
		SchemaVersion: schemaVersion,
		AppDir:        `C:\Vela`,
		Mode:          "standalone",
		FromVersion:   testOldVersion,
		FromBuild:     testOldBuild,
		ToVersion:     testNewVersion,
		ToBuild:       testNewBuild,
		ZipPath:       `C:\Vela\vela-data\updates\downloads\Vela-2.0.0-windows-x64.zip`,
		ZipSize:       123,
		ZipSHA256:     strings.Repeat("a", 64),
		InstalledSize: 456,
		LaunchToken:   testToken,
		ParentPID:     99,
		CreatedAt:     nowRFC3339(),
	}
	if err := writeJSONAtomic(path, &want); err != nil {
		t.Fatalf("write pending: %v", err)
	}
	got, err := loadPending(path)
	if err != nil {
		t.Fatalf("loadPending: %v", err)
	}
	if *got != want {
		t.Errorf("loadPending = %+v, want %+v", *got, want)
	}

	if _, err := loadPending(filepath.Join(dir, "missing.json")); err == nil || !strings.Contains(err.Error(), "读取 pending 失败") {
		t.Errorf("missing pending err=%v, want 读取 pending 失败", err)
	}

	bomPath := filepath.Join(dir, "bom.json")
	mustWrite(t, bomPath, append([]byte{0xEF, 0xBB, 0xBF}, mustRead(t, path)...))
	if _, err := loadPending(bomPath); err == nil || !strings.Contains(err.Error(), "BOM") {
		t.Errorf("BOM pending err=%v, want BOM error", err)
	}

	badPath := filepath.Join(dir, "bad.json")
	mustWriteString(t, badPath, `{"schema_version": `)
	if _, err := loadPending(badPath); err == nil || !strings.Contains(err.Error(), "解析 pending 失败") {
		t.Errorf("bad pending err=%v, want 解析 pending 失败", err)
	}
}
