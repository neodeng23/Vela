package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testManifestStruct() *PackageManifest {
	vela := []byte("VELA")
	appso := []byte("SO")
	return &PackageManifest{
		SchemaVersion: schemaVersion,
		Version:       testNewVersion,
		Build:         testNewBuild,
		Files: []PackageFile{
			{Path: "data/app.so", Size: int64(len(appso)), SHA256: sha256Hex(appso)},
			{Path: "vela.exe", Size: int64(len(vela)), SHA256: sha256Hex(vela)},
		},
		InstalledSize: int64(len(vela) + len(appso)),
	}
}

func TestParsePackageManifestBytesValid(t *testing.T) {
	m := testManifestStruct()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got, err := parsePackageManifestBytes(data)
	if err != nil {
		t.Fatalf("parsePackageManifestBytes: %v", err)
	}
	if got.SchemaVersion != schemaVersion || got.Version != testNewVersion || got.Build != testNewBuild || got.InstalledSize != m.InstalledSize {
		t.Errorf("unexpected manifest: %+v", got)
	}
	if len(got.Files) != len(m.Files) {
		t.Fatalf("files len = %d, want %d", len(got.Files), len(m.Files))
	}
	for i := range m.Files {
		if got.Files[i] != m.Files[i] {
			t.Errorf("files[%d] = %+v, want %+v", i, got.Files[i], m.Files[i])
		}
	}

	// Pretty-printed with trailing newline is accepted as well.
	pretty := manifestFromFiles(t, testNewVersion, testNewBuild, map[string][]byte{"vela.exe": []byte("VELA")})
	if _, err := parsePackageManifestBytes(append(pretty, '\n')); err != nil {
		t.Errorf("pretty manifest with trailing newline rejected: %v", err)
	}
}

func TestParsePackageManifestBytesInvalid(t *testing.T) {
	goodJSON := func(t *testing.T, m *PackageManifest) []byte {
		t.Helper()
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return data
	}
	validSHA := strings.Repeat("a", 64)

	cases := []struct {
		name    string
		build   func(t *testing.T) []byte
		wantErr string
	}{
		{
			name: "utf8 bom",
			build: func(t *testing.T) []byte {
				return append([]byte{0xEF, 0xBB, 0xBF}, goodJSON(t, testManifestStruct())...)
			},
			wantErr: "BOM",
		},
		{
			name:    "invalid utf8",
			build:   func(t *testing.T) []byte { return []byte{'{', 0xff, 0xfe, '}'} },
			wantErr: "不是合法 UTF-8",
		},
		{
			name:    "malformed json",
			build:   func(t *testing.T) []byte { return []byte(`{"schema_version": 1,`) },
			wantErr: "解析 package-manifest.json 失败",
		},
		{
			name:    "json null",
			build:   func(t *testing.T) []byte { return []byte(`null`) },
			wantErr: "schema_version",
		},
		{
			name: "wrong schema version",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.SchemaVersion = 2
				return goodJSON(t, m)
			},
			wantErr: "schema_version",
		},
		{
			name: "bad version",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Version = "2.0"
				return goodJSON(t, m)
			},
			wantErr: "version",
		},
		{
			name: "negative build",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Build = -1
				return goodJSON(t, m)
			},
			wantErr: "build 不能为负",
		},
		{
			name: "empty files",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = nil
				m.InstalledSize = 0
				return goodJSON(t, m)
			},
			wantErr: "files 为空",
		},
		{
			name: "installed size zero",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.InstalledSize = 0
				return goodJSON(t, m)
			},
			wantErr: "installed_size 超出合理范围",
		},
		{
			name: "installed size negative",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.InstalledSize = -5
				return goodJSON(t, m)
			},
			wantErr: "installed_size 超出合理范围",
		},
		{
			name: "installed size too large",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.InstalledSize = maxInstalledSize + 1
				return goodJSON(t, m)
			},
			wantErr: "installed_size 超出合理范围",
		},
		{
			name: "backslash path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Path = `data\app.so`
				return goodJSON(t, m)
			},
			wantErr: "相对路径",
		},
		{
			name: "absolute path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Path = "/data/app.so"
				return goodJSON(t, m)
			},
			wantErr: "相对路径",
		},
		{
			name: "dotdot path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Path = "../app.so"
				return goodJSON(t, m)
			},
			wantErr: "非法段",
		},
		{
			name: "reserved device path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Path = "data/CON.txt"
				return goodJSON(t, m)
			},
			wantErr: "保留设备名",
		},
		{
			name: "non canonical path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Path = "data/./app.so"
				return goodJSON(t, m)
			},
			wantErr: "非法段",
		},
		{
			name: "self listed manifest",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: manifestName, Size: 2, SHA256: validSHA})
				m.InstalledSize += 2
				return goodJSON(t, m)
			},
			wantErr: "不应把自身列入",
		},
		{
			name: "protected vela-data",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: "vela-data/vela.db", Size: 2, SHA256: validSHA})
				m.InstalledSize += 2
				return goodJSON(t, m)
			},
			wantErr: "受保护路径",
		},
		{
			name: "protected ffmpeg",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: "ffmpeg.exe", Size: 2, SHA256: validSHA})
				m.InstalledSize += 2
				return goodJSON(t, m)
			},
			wantErr: "受保护路径",
		},
		{
			name: "protected ffprobe",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: "ffprobe.exe", Size: 2, SHA256: validSHA})
				m.InstalledSize += 2
				return goodJSON(t, m)
			},
			wantErr: "受保护路径",
		},
		{
			name: "protected bin",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: "bin/tool.exe", Size: 2, SHA256: validSHA})
				m.InstalledSize += 2
				return goodJSON(t, m)
			},
			wantErr: "受保护路径",
		},
		{
			name: "case insensitive duplicate",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, PackageFile{Path: "VELA.EXE", Size: 4, SHA256: validSHA})
				m.InstalledSize += 4
				return goodJSON(t, m)
			},
			wantErr: "大小写不敏感重复",
		},
		{
			name: "duplicate exact path",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = append(m.Files, m.Files[1])
				m.InstalledSize += m.Files[1].Size
				return goodJSON(t, m)
			},
			wantErr: "大小写不敏感重复",
		},
		{
			name: "uppercase hash",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].SHA256 = strings.ToUpper(m.Files[0].SHA256)
				return goodJSON(t, m)
			},
			wantErr: "sha256 非法",
		},
		{
			name: "short hash",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].SHA256 = strings.Repeat("a", 63)
				return goodJSON(t, m)
			},
			wantErr: "sha256 非法",
		},
		{
			name: "non hex hash",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].SHA256 = strings.Repeat("g", 64)
				return goodJSON(t, m)
			},
			wantErr: "sha256 非法",
		},
		{
			name: "negative file size",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Size = -1
				return goodJSON(t, m)
			},
			wantErr: "文件大小非法",
		},
		{
			name: "file size too large",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files[0].Size = maxSingleFileSize + 1
				return goodJSON(t, m)
			},
			wantErr: "文件大小非法",
		},
		{
			name: "installed size mismatch",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.InstalledSize++
				return goodJSON(t, m)
			},
			wantErr: "不一致",
		},
		{
			name: "total size over limit",
			build: func(t *testing.T) []byte {
				m := testManifestStruct()
				m.Files = []PackageFile{
					{Path: "a.bin", Size: 1 << 30, SHA256: validSHA},
					{Path: "b.bin", Size: 1 << 30, SHA256: validSHA},
					{Path: "c.bin", Size: 1 << 30, SHA256: validSHA},
				}
				m.InstalledSize = 1 << 30
				return goodJSON(t, m)
			},
			wantErr: "文件总大小超过上限",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePackageManifestBytes(tc.build(t))
			if err == nil {
				t.Fatalf("parsePackageManifestBytes succeeded (%+v), want error containing %q", got, tc.wantErr)
			}
			mustContain(t, err.Error(), tc.wantErr, "parsePackageManifestBytes error")
		})
	}
}

func TestManifestTopLevels(t *testing.T) {
	m := &PackageManifest{
		Files: []PackageFile{
			{Path: "vela.exe"},
			{Path: "data/app.so"},
			{Path: "data/sub/other.txt"},
			{Path: "libmpv-2.dll"},
			{Path: "NewDir/extra.txt"},
			{Path: "Vela.exe"},
		},
	}
	got := manifestTopLevels(m)
	want := []string{"data", "libmpv-2.dll", "newdir", "package-manifest.json", "vela.exe"}
	if len(got) != len(want) {
		t.Fatalf("manifestTopLevels = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("manifestTopLevels[%d] = %q, want %q (all=%v)", i, got[i], want[i], got)
		}
	}
}

func TestReadOldManifest(t *testing.T) {
	newTop := []string{"data", "vela.exe", "new-only.dll"}

	t.Run("missing degrades to old=new", func(t *testing.T) {
		appDir := t.TempDir()
		got, existed, err := readOldManifest(appDir, newTop)
		if err != nil {
			t.Fatalf("readOldManifest: %v", err)
		}
		if existed {
			t.Error("existed = true, want false")
		}
		want := []string{"data", "new-only.dll", "vela.exe"}
		if len(got) != len(want) {
			t.Fatalf("oldTop = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("oldTop[%d] = %q, want %q", i, got[i], want[i])
			}
		}
		// The returned slice must not alias newTop.
		got[0] = "mutated"
		if newTop[0] == "mutated" {
			t.Error("returned slice aliases newTop")
		}
	})

	t.Run("valid manifest", func(t *testing.T) {
		appDir := t.TempDir()
		m := testManifestStruct()
		mustWrite(t, filepath.Join(appDir, manifestName), marshalManifest(t, m))
		got, existed, err := readOldManifest(appDir, newTop)
		if err != nil {
			t.Fatalf("readOldManifest: %v", err)
		}
		if !existed {
			t.Error("existed = false, want true")
		}
		want := []string{"data", "package-manifest.json", "vela.exe"}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("oldTop = %v, want %v", got, want)
		}
	})

	t.Run("corrupt manifest fails", func(t *testing.T) {
		appDir := t.TempDir()
		mustWriteString(t, filepath.Join(appDir, manifestName), `{"schema_version": 1, "files": [`)
		got, existed, err := readOldManifest(appDir, newTop)
		if err == nil {
			t.Fatalf("readOldManifest succeeded (%v), want error", got)
		}
		if !existed {
			t.Error("existed = false, want true for a present but invalid manifest")
		}
		mustContain(t, err.Error(), "旧 package-manifest.json 非法", "readOldManifest error")
	})

	t.Run("invalid schema fails", func(t *testing.T) {
		appDir := t.TempDir()
		m := testManifestStruct()
		m.SchemaVersion = 9
		mustWrite(t, filepath.Join(appDir, manifestName), marshalManifest(t, m))
		_, existed, err := readOldManifest(appDir, newTop)
		if err == nil {
			t.Fatal("readOldManifest succeeded, want error")
		}
		if !existed {
			t.Error("existed = false, want true")
		}
	})

	t.Run("directory at manifest path fails", func(t *testing.T) {
		appDir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(appDir, manifestName), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		_, _, err := readOldManifest(appDir, newTop)
		if err == nil {
			t.Fatal("readOldManifest succeeded, want error")
		}
	})
}

func payloadFiles(libmpv []byte) map[string][]byte {
	return map[string][]byte{
		"vela.exe":         []byte("NEW-VELA"),
		"vela-server.exe":  []byte("NEW-SERVER"),
		"vela-updater.exe": []byte("NEW-UPDATER"),
		"data/app.so":      []byte("NEW-APP-SO"),
		"libmpv-2.dll":     libmpv,
	}
}

// writePayload writes files plus a matching package-manifest.json into a fresh
// directory and returns the payload root and manifest.
func writePayload(t *testing.T, files map[string][]byte) (string, *PackageManifest) {
	t.Helper()
	manifestBytes := manifestFromFiles(t, testNewVersion, testNewBuild, files)
	m, err := parsePackageManifestBytes(manifestBytes)
	if err != nil {
		t.Fatalf("fixture manifest invalid: %v", err)
	}
	root := filepath.Join(t.TempDir(), "payload")
	for _, rel := range sortedKeys(files) {
		mustWrite(t, filepath.Join(root, filepath.FromSlash(rel)), files[rel])
	}
	mustWrite(t, filepath.Join(root, manifestName), manifestBytes)
	return root, m
}

func planForManifest(m *PackageManifest) *Pending {
	return &Pending{
		SchemaVersion: schemaVersion,
		Mode:          "standalone",
		ToVersion:     m.Version,
		ToBuild:       m.Build,
		InstalledSize: m.InstalledSize,
		LaunchToken:   testToken,
	}
}

func TestValidatePayloadManifestSuccess(t *testing.T) {
	files := payloadFiles(fullLibmpvBytes())
	root, want := writePayload(t, files)
	plan := planForManifest(want)
	got, err := validatePayloadManifest(root, plan)
	if err != nil {
		t.Fatalf("validatePayloadManifest: %v", err)
	}
	if got.Version != want.Version || got.Build != want.Build || got.InstalledSize != want.InstalledSize || len(got.Files) != len(want.Files) {
		t.Errorf("manifest = %+v, want %+v", got, want)
	}
}

func TestValidatePayloadManifestMissingRequired(t *testing.T) {
	required := []string{"vela.exe", "vela-server.exe", "vela-updater.exe", "data/app.so", "libmpv-2.dll"}
	for _, missing := range required {
		t.Run(missing, func(t *testing.T) {
			files := payloadFiles(fullLibmpvBytes())
			delete(files, missing)
			root, m := writePayload(t, files)
			plan := planForManifest(m)
			got, err := validatePayloadManifest(root, plan)
			if err == nil {
				t.Fatalf("validatePayloadManifest succeeded (%+v), want missing-required error", got)
			}
			mustContain(t, err.Error(), "包内缺少必需文件："+missing, "validatePayloadManifest error")
		})
	}
}

func TestValidatePayloadManifestMissingManifest(t *testing.T) {
	files := payloadFiles(fullLibmpvBytes())
	root, m := writePayload(t, files)
	if err := os.Remove(filepath.Join(root, manifestName)); err != nil {
		t.Fatalf("remove manifest: %v", err)
	}
	if _, err := validatePayloadManifest(root, planForManifest(m)); err == nil {
		t.Fatal("validatePayloadManifest succeeded without manifest, want error")
	}
}

func TestValidatePayloadManifestContentMismatch(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(t *testing.T, root string)
		wantErr string
	}{
		{
			name: "extra file on disk",
			mutate: func(t *testing.T, root string) {
				mustWriteString(t, filepath.Join(root, "extra.dll"), "EXTRA")
			},
			wantErr: "清单外多余文件：extra.dll",
		},
		{
			name: "extra nested file on disk",
			mutate: func(t *testing.T, root string) {
				mustWriteString(t, filepath.Join(root, "data", "extra.txt"), "EXTRA")
			},
			wantErr: "清单外多余文件：data/extra.txt",
		},
		{
			name: "hash mismatch same size",
			mutate: func(t *testing.T, root string) {
				mustWriteString(t, filepath.Join(root, "vela.exe"), "XEW-VELA")
			},
			wantErr: "SHA-256 不符：vela.exe",
		},
		{
			name: "size mismatch",
			mutate: func(t *testing.T, root string) {
				mustWriteString(t, filepath.Join(root, "vela.exe"), "NEW-VELA-EXTRA")
			},
			wantErr: "包内文件大小不符：vela.exe",
		},
		{
			name: "manifest file missing on disk",
			mutate: func(t *testing.T, root string) {
				if err := os.Remove(filepath.Join(root, "data", "app.so")); err != nil {
					t.Fatalf("remove: %v", err)
				}
			},
			wantErr: "包内缺少清单文件：data/app.so",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := payloadFiles(fullLibmpvBytes())
			root, m := writePayload(t, files)
			tc.mutate(t, root)
			got, err := validatePayloadManifest(root, planForManifest(m))
			if err == nil {
				t.Fatalf("validatePayloadManifest succeeded (%+v), want error containing %q", got, tc.wantErr)
			}
			mustContain(t, err.Error(), tc.wantErr, "validatePayloadManifest error")
		})
	}
}

func TestValidatePayloadManifestLibmpvSize(t *testing.T) {
	cases := []struct {
		name    string
		size    int
		wantErr string
	}{
		{"trimmed exact", trimmedLibmpvSize, "裁剪版"},
		{"trimmed minus one", trimmedLibmpvSize - 1, "裁剪版"},
		{"much smaller", 1024, "裁剪版"},
		{"full one byte larger", trimmedLibmpvSize + 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			libmpv := make([]byte, tc.size)
			if tc.size > 0 {
				copy(libmpv, "LIBMPV")
			}
			files := payloadFiles(libmpv)
			root, m := writePayload(t, files)
			got, err := validatePayloadManifest(root, planForManifest(m))
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("validatePayloadManifest: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("validatePayloadManifest succeeded (%+v), want error containing %q", got, tc.wantErr)
			}
			mustContain(t, err.Error(), tc.wantErr, "validatePayloadManifest error")
		})
	}
}

func TestValidatePayloadManifestPlanMismatch(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(plan *Pending)
		wantErr string
	}{
		{"version mismatch", func(p *Pending) { p.ToVersion = "3.0.0" }, "version"},
		{"build mismatch", func(p *Pending) { p.ToBuild = testNewBuild + 1 }, "build"},
		{"installed size mismatch", func(p *Pending) { p.InstalledSize++ }, "installed_size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := payloadFiles(fullLibmpvBytes())
			root, m := writePayload(t, files)
			plan := planForManifest(m)
			tc.mutate(plan)
			got, err := validatePayloadManifest(root, plan)
			if err == nil {
				t.Fatalf("validatePayloadManifest succeeded (%+v), want error", got)
			}
			mustContain(t, err.Error(), tc.wantErr, "validatePayloadManifest error")
		})
	}
}

func TestValidatePayloadManifestBadManifest(t *testing.T) {
	files := payloadFiles(fullLibmpvBytes())
	root, m := writePayload(t, files)
	mustWriteString(t, filepath.Join(root, manifestName), `{"schema_version": 1, "version": "2.0.0"`)
	if _, err := validatePayloadManifest(root, planForManifest(m)); err == nil {
		t.Fatal("validatePayloadManifest succeeded with corrupt manifest, want error")
	}
}

func TestScanPayloadFiles(t *testing.T) {
	root := t.TempDir()
	mustWriteString(t, filepath.Join(root, "vela.exe"), "V")
	mustWriteString(t, filepath.Join(root, "data", "app.so"), "SO")
	mustWriteString(t, filepath.Join(root, "data", "Sub", "File.TXT"), "TXT")
	mustWriteString(t, filepath.Join(root, manifestName), "{}")
	got, err := scanPayloadFiles(root)
	if err != nil {
		t.Fatalf("scanPayloadFiles: %v", err)
	}
	want := map[string]string{
		"vela.exe":              "vela.exe",
		"data/app.so":           "data/app.so",
		"data/sub/file.txt":     "data/Sub/File.TXT",
		"package-manifest.json": "package-manifest.json",
	}
	if len(got) != len(want) {
		t.Fatalf("scanPayloadFiles = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("scanPayloadFiles[%q] = %q, want %q", k, got[k], v)
		}
	}
}

func TestScanPayloadFilesRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	mustWriteString(t, filepath.Join(root, "vela.exe"), "V")
	target := filepath.Join(t.TempDir(), "outside.txt")
	mustWriteString(t, target, "OUTSIDE")
	if err := os.Symlink(target, filepath.Join(root, "link.txt")); err != nil {
		t.Skipf("cannot create symlink on this machine: %v", err)
	}
	if _, err := scanPayloadFiles(root); err == nil || !strings.Contains(err.Error(), "符号链接") {
		t.Fatalf("scanPayloadFiles err=%v, want symlink rejection", err)
	}
}

func TestLoadPackageManifest(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, manifestName)
	mustWrite(t, path, manifestFromFiles(t, testNewVersion, testNewBuild, map[string][]byte{"vela.exe": []byte("V")}))
	m, err := loadPackageManifest(path)
	if err != nil {
		t.Fatalf("loadPackageManifest: %v", err)
	}
	if m.Version != testNewVersion || m.Build != testNewBuild || len(m.Files) != 1 {
		t.Errorf("unexpected manifest: %+v", m)
	}
	if _, err := loadPackageManifest(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("loadPackageManifest(missing) succeeded, want error")
	}
}
