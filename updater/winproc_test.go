package main

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestMutexName(t *testing.T) {
	appDir := t.TempDir()
	name, err := mutexName(appDir)
	if err != nil {
		t.Fatalf("mutexName: %v", err)
	}
	abs, err := filepath.Abs(appDir)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(abs))))
	want := `Local\VelaUpdater-` + hex.EncodeToString(sum[:16])
	mustEqual(t, name, want, "mutex name")
	if !strings.HasPrefix(name, `Local\VelaUpdater-`) {
		t.Errorf("mutex name %q does not start with Local\\VelaUpdater-", name)
	}
	if len(name) != len(`Local\VelaUpdater-`)+32 {
		t.Errorf("mutex name %q length = %d, want prefix + 32 hex chars", name, len(name))
	}

	// Same directory with different casing / trailing separator resolves to
	// the same mutex name.
	for _, variant := range []string{appDir + string(filepath.Separator), strings.ToUpper(appDir), filepath.Join(appDir, ".")} {
		got, err := mutexName(variant)
		if err != nil {
			t.Errorf("mutexName(%q): %v", variant, err)
			continue
		}
		mustEqual(t, got, name, "mutex name for "+variant)
	}

	// Different directories get different mutex names.
	other, err := mutexName(t.TempDir())
	if err != nil {
		t.Fatalf("mutexName(other): %v", err)
	}
	if other == name {
		t.Errorf("two different app dirs share mutex name %q", name)
	}

	if _, err := mutexName("   "); err == nil {
		t.Error("mutexName(blank) succeeded, want error")
	}
}

func TestNormalizedAppDir(t *testing.T) {
	dir := t.TempDir()
	got, err := normalizedAppDir(dir + string(filepath.Separator) + ".")
	if err != nil {
		t.Fatalf("normalizedAppDir: %v", err)
	}
	want, err := filepath.Abs(dir)
	if err != nil {
		t.Fatalf("abs: %v", err)
	}
	mustEqual(t, got, strings.ToLower(filepath.Clean(want)), "normalized app dir")

	for _, blank := range []string{"", "   ", "\t\n"} {
		if _, err := normalizedAppDir(blank); err == nil {
			t.Errorf("normalizedAppDir(%q) succeeded, want error", blank)
		}
	}
}

// TestMutexNameContractVector pins the name shared with
// desktop/lib/updater/update_mutex.dart and its contract test. If either
// implementation changes its normalization, both tests must be updated
// together or the client's helper-mutex probe will silently miss the helper.
func TestMutexNameContractVector(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows path normalization contract vector")
	}
	const want = `Local\VelaUpdater-8f49bacaa0ee440635105dc2169613d2`
	for _, in := range []string{
		`C:\Vela\Vela Test`,
		`C:\Vela\Vela Test\`,
		`c:\vela\vela test`,
		`C:\Vela\.\Vela Test`,
	} {
		got, err := mutexName(in)
		if err != nil {
			t.Errorf("mutexName(%q): %v", in, err)
			continue
		}
		mustEqual(t, got, want, "mutex name for "+in)
	}
}

func TestSetEnv(t *testing.T) {
	base := []string{"PATH=/bin", "VELA_UPDATE_LAUNCH=old", "HOME=/home/u"}
	got := setEnv(base, launchEnv, "new:abc")
	if len(got) != len(base) {
		t.Fatalf("setEnv length = %d, want %d (replace, not append): %v", len(got), len(base), got)
	}
	count := 0
	for _, e := range got {
		upper := strings.ToUpper(e)
		if strings.HasPrefix(upper, "VELA_UPDATE_LAUNCH=") {
			count++
			mustEqual(t, e, "VELA_UPDATE_LAUNCH=new:abc", "replaced env entry")
		}
	}
	mustEqual(t, count, 1, "VELA_UPDATE_LAUNCH entries")
	if got[0] != "PATH=/bin" || got[1] != "HOME=/home/u" {
		t.Errorf("unrelated env entries changed: %v", got)
	}

	// Lower-case key in the existing env is still replaced.
	got = setEnv([]string{"vela_update_launch=old"}, launchEnv, "rollback")
	if len(got) != 1 || got[0] != "VELA_UPDATE_LAUNCH=rollback" {
		t.Errorf("setEnv lower-case key = %v, want [VELA_UPDATE_LAUNCH=rollback]", got)
	}

	// Missing key is appended.
	got = setEnv([]string{"PATH=/bin"}, launchEnv, "new:xyz")
	if len(got) != 2 || got[0] != "PATH=/bin" || got[1] != "VELA_UPDATE_LAUNCH=new:xyz" {
		t.Errorf("setEnv append = %v, want [PATH=/bin VELA_UPDATE_LAUNCH=new:xyz]", got)
	}

	// Empty base works.
	got = setEnv(nil, launchEnv, "new:empty")
	if len(got) != 1 || got[0] != "VELA_UPDATE_LAUNCH=new:empty" {
		t.Errorf("setEnv(nil) = %v", got)
	}
}

func TestAcquireUpdaterMutexReal(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("real Windows named mutex test only runs on Windows")
	}
	appDir := t.TempDir()
	otherDir := t.TempDir()

	release1, exists, err := platformAcquireMutex(appDir)
	if err != nil {
		t.Fatalf("first acquire: %v", err)
	}
	if exists {
		t.Fatalf("first acquire reported exists=true, want false")
	}
	released1 := false
	release1Once := func() {
		if !released1 {
			released1 = true
			release1()
		}
	}
	t.Cleanup(release1Once)

	// Second acquisition of the same app dir sees the existing mutex.
	release2, exists2, err2 := platformAcquireMutex(appDir)
	if err2 != nil {
		t.Fatalf("second acquire: %v", err2)
	}
	if !exists2 {
		t.Errorf("second acquire exists=false, want true")
	}
	if release2 != nil {
		release2()
	}

	// Same app dir written with a trailing separator maps to the same mutex.
	release2b, exists2b, err2b := platformAcquireMutex(appDir + string(filepath.Separator))
	if err2b != nil {
		t.Fatalf("second acquire (trailing sep): %v", err2b)
	}
	if !exists2b {
		t.Errorf("trailing-separator acquire exists=false, want true")
	}
	if release2b != nil {
		release2b()
	}

	// A different app dir is independent.
	release3, exists3, err3 := platformAcquireMutex(otherDir)
	if err3 != nil {
		t.Fatalf("other dir acquire: %v", err3)
	}
	if exists3 {
		t.Errorf("other dir acquire exists=true, want false")
	}
	if release3 != nil {
		release3()
	}

	// After releasing the first handle the mutex can be acquired again.
	release1Once()
	release4, exists4, err4 := platformAcquireMutex(appDir)
	if err4 != nil {
		t.Fatalf("acquire after release: %v", err4)
	}
	if exists4 {
		t.Errorf("acquire after release exists=true, want false")
	}
	if release4 != nil {
		release4()
	}
}
