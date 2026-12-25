package main

import (
	"os"
	"path/filepath"
	"runtime"
)

// dataDirFor resolves the data directory. On Windows everything lives under
// the tool directory (<exe dir>/vela-data); on other systems the long-standing
// ~/code/vela-data default is kept. VELA_DATA_DIR overrides both.
func dataDirFor(goos, exePath, home string) string {
	if goos == "windows" && exePath != "" {
		return filepath.Join(filepath.Dir(exePath), "vela-data")
	}
	if home != "" {
		return filepath.Join(home, "code", "vela-data")
	}
	return "vela-data"
}

func defaultDataDir() string {
	if v := os.Getenv("VELA_DATA_DIR"); v != "" {
		return v
	}
	exe, _ := os.Executable()
	home, _ := os.UserHomeDir()
	return dataDirFor(runtime.GOOS, exe, home)
}

// prepareRuntimeDirs creates <dataDir>/tmp and points the process temp
// environment at it so ffprobe/ffmpeg scratch files never land on C: on
// Windows (and never outside the data dir elsewhere).
func prepareRuntimeDirs(dataDir string) error {
	tmp := filepath.Join(dataDir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		if err := os.Setenv(key, tmp); err != nil {
			return err
		}
	}
	return nil
}
