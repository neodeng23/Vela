package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseSemver(t *testing.T) {
	good := []struct {
		in   string
		want semver
	}{
		{"0.0.0", semver{0, 0, 0}},
		{"1.2.3", semver{1, 2, 3}},
		{"2.0.0", semver{2, 0, 0}},
		{"10.20.30", semver{10, 20, 30}},
		{"1.10.2", semver{1, 10, 2}},
	}
	for _, tc := range good {
		got, err := parseSemver(tc.in)
		if err != nil {
			t.Errorf("parseSemver(%q) unexpected error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseSemver(%q) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
	bad := []string{
		"", "1", "1.2", "1.2.3.4", "v1.2.3", "1.2.3-beta", "1.2.3+build",
		"1.2.3 ", " 1.2.3", "1..3", "a.b.c", "-1.2.3", "1.2.3\n", "1.2.3\t",
		"99999999999999999999.0.0", "1.99999999999999999999.0", "1.2.99999999999999999999",
	}
	for _, in := range bad {
		if got, err := parseSemver(in); err == nil {
			t.Errorf("parseSemver(%q) = %+v, want error", in, got)
		}
	}
}

func TestSemverNewerThan(t *testing.T) {
	cases := []struct {
		a, b semver
		want bool
	}{
		{semver{2, 0, 0}, semver{1, 9, 9}, true},
		{semver{1, 10, 0}, semver{1, 9, 99}, true},
		{semver{1, 2, 10}, semver{1, 2, 9}, true},
		{semver{1, 2, 3}, semver{1, 2, 3}, false},
		{semver{1, 2, 3}, semver{1, 2, 4}, false},
		{semver{1, 9, 0}, semver{2, 0, 0}, false},
		{semver{0, 0, 0}, semver{0, 0, 1}, false},
	}
	for _, tc := range cases {
		if got := tc.a.newerThan(tc.b); got != tc.want {
			t.Errorf("%+v.newerThan(%+v) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCleanRelativePathValid(t *testing.T) {
	valid := []string{
		"vela.exe",
		"data/app.so",
		"a/b/c.txt",
		"libmpv-2.dll",
		"file name.txt",
		"中文/文件.txt",
		".hidden",
		"a/.hidden",
		"COM0",
		"COM10",
		"LPT0",
		"LPT10",
		"console.txt",
		"nul_file",
		"a..b/c",
		"bin.txt",
		"vela-data.txt",
	}
	for _, in := range valid {
		got, err := cleanRelativePath(in)
		if err != nil {
			t.Errorf("cleanRelativePath(%q) unexpected error: %v", in, err)
			continue
		}
		if got != in {
			t.Errorf("cleanRelativePath(%q) = %q, want unchanged", in, got)
		}
	}
}

func TestCleanRelativePathInvalid(t *testing.T) {
	bad := []string{
		"",
		"a\\b",
		"\\a",
		"/a",
		"//server/share/x",
		"C:/a",
		"C:a",
		"a:b",
		"data/app.so:stream",
		"a//b",
		"a/",
		"/",
		".",
		"..",
		"a/./b",
		"a/../b",
		"../a",
		"a/..",
		"a/b/",
		"a/b.",
		"a/b ",
		"a /b",
		"a/b ",
		"a/ /b",
		"...",
		"CON",
		"con.txt",
		"PRN",
		"prn.log",
		"AUX",
		"NUL",
		"nul.txt",
		"COM1",
		"com9.txt",
		"LPT1",
		"LPT9.log",
		"a/CON/b",
		"a/nul.txt/b",
		"a\x00b",
		"bad\xffutf8",
	}
	for _, in := range bad {
		if got, err := cleanRelativePath(in); err == nil {
			t.Errorf("cleanRelativePath(%q) = %q, want error", in, got)
		}
	}
}

func TestTopLevelAndProtected(t *testing.T) {
	cases := []struct {
		path string
		top  string
	}{
		{"vela.exe", "vela.exe"},
		{"VELA.EXE", "vela.exe"},
		{"data/app.so", "data"},
		{"Data/Sub/File.txt", "data"},
		{"ffmpeg.exe", "ffmpeg.exe"},
	}
	for _, tc := range cases {
		if got := topLevel(tc.path); got != tc.top {
			t.Errorf("topLevel(%q) = %q, want %q", tc.path, got, tc.top)
		}
	}
	protected := []string{"vela-data", "VELA-DATA", "ffmpeg.exe", "FFMPEG.EXE", "ffprobe.exe", "bin", "Bin"}
	for _, name := range protected {
		if !isProtectedTop(name) {
			t.Errorf("isProtectedTop(%q) = false, want true", name)
		}
	}
	notProtected := []string{"data", "libmpv-2.dll", "vela.exe", "bin.txt", "vela-data.txt", "ffmpeg", "package-manifest.json"}
	for _, name := range notProtected {
		if isProtectedTop(name) {
			t.Errorf("isProtectedTop(%q) = true, want false", name)
		}
	}
}

func TestExtractZipSuccess(t *testing.T) {
	for _, withTopDir := range []bool{true, false} {
		name := "without-top-dir-entry"
		if withTopDir {
			name = "with-top-dir-entry"
		}
		t.Run(name, func(t *testing.T) {
			version := testNewVersion
			work := t.TempDir()
			staging := filepath.Join(work, "staging", version)
			// Stale staging content must be wiped by a successful extraction.
			mustWriteString(t, filepath.Join(staging, "old-junk.txt"), "JUNK")

			files := map[string][]byte{
				"vela.exe":            []byte("VELA"),
				"data/app.so":         []byte("SO"),
				"nested/dir/file.txt": []byte("NESTED"),
				"data/中文 文件名.txt":     []byte("UTF8"),
			}
			manifest := manifestFromFiles(t, version, testNewBuild, files)
			entries := zipPayloadEntries(version, files, manifest, withTopDir)
			entries = append(entries, zipSpec{name: zipTopDir(version) + "/emptydir/", mode: os.ModeDir | 0o755})
			zipPath := filepath.Join(work, "pkg.zip")
			writeZipFile(t, zipPath, entries)

			root, err := extractZip(zipPath, staging, version)
			if err != nil {
				t.Fatalf("extractZip: %v", err)
			}
			wantRoot := filepath.Join(staging, zipTopDir(version))
			mustEqual(t, root, wantRoot, "payload root")
			mustNotExist(t, filepath.Join(staging, "old-junk.txt"))
			for _, rel := range sortedKeys(files) {
				got := mustReadString(t, filepath.Join(root, filepath.FromSlash(rel)))
				mustEqual(t, got, string(files[rel]), "extracted "+rel)
			}
			gotManifest := mustReadString(t, filepath.Join(root, manifestName))
			mustEqual(t, gotManifest, string(manifest), "extracted manifest")
			mustExist(t, filepath.Join(root, "emptydir"))
		})
	}
}

func TestExtractZipRejects(t *testing.T) {
	top := zipTopDir(testNewVersion)
	manifest := manifestFromFiles(t, testNewVersion, testNewBuild, map[string][]byte{"vela.exe": []byte("V")})
	okManifest := zipSpec{name: top + "/" + manifestName, data: manifest}
	cases := []struct {
		name    string
		entries []zipSpec
		wantErr string
	}{
		{
			name:    "missing manifest",
			entries: []zipSpec{{name: top + "/vela.exe", data: []byte("V")}},
			wantErr: "缺少 package-manifest.json",
		},
		{
			name:    "wrong top dir",
			entries: []zipSpec{{name: "Other-2.0.0-windows-x64/vela.exe", data: []byte("V")}, {name: "Other-2.0.0-windows-x64/" + manifestName, data: manifest}},
			wantErr: "唯一顶层目录",
		},
		{
			name:    "file at zip root",
			entries: []zipSpec{{name: "vela.exe", data: []byte("V")}, okManifest},
			wantErr: "唯一顶层目录",
		},
		{
			name:    "top dir as file entry",
			entries: []zipSpec{{name: top, data: []byte("V")}, okManifest},
			wantErr: "顶层条目不是目录",
		},
		{
			name:    "wrong version top dir",
			entries: []zipSpec{{name: "Vela-9.9.9-windows-x64/" + manifestName, data: manifest}},
			wantErr: "唯一顶层目录",
		},
		{
			name:    "dotdot segment",
			entries: []zipSpec{{name: top + "/../evil.txt", data: []byte("E")}, okManifest},
			wantErr: "非法段",
		},
		{
			name:    "dotdot nested",
			entries: []zipSpec{{name: top + "/data/../../evil.txt", data: []byte("E")}, okManifest},
			wantErr: "非法段",
		},
		{
			name:    "dot segment",
			entries: []zipSpec{{name: top + "/./vela.exe", data: []byte("V")}, okManifest},
			wantErr: "非法段",
		},
		{
			name:    "empty segment",
			entries: []zipSpec{{name: top + "//vela.exe", data: []byte("V")}, okManifest},
			wantErr: "非法段",
		},
		{
			name:    "absolute path",
			entries: []zipSpec{{name: "/evil.txt", data: []byte("E")}, okManifest},
			wantErr: "相对路径",
		},
		{
			name:    "drive letter path",
			entries: []zipSpec{{name: "C:/evil.txt", data: []byte("E")}, okManifest},
			wantErr: "盘符或冒号",
		},
		{
			name:    "drive letter backslash",
			entries: []zipSpec{{name: `C:\evil.txt`, data: []byte("E")}, okManifest},
			wantErr: "zip 条目路径非法",
		},
		{
			name:    "backslash entry",
			entries: []zipSpec{{name: top + `\vela.exe`, data: []byte("V")}, okManifest},
			wantErr: "zip 条目路径非法",
		},
		{
			name:    "reserved device name",
			entries: []zipSpec{{name: top + "/CON", data: []byte("V")}, okManifest},
			wantErr: "保留设备名",
		},
		{
			name:    "reserved device name with extension",
			entries: []zipSpec{{name: top + "/data/nul.txt", data: []byte("V")}, okManifest},
			wantErr: "保留设备名",
		},
		{
			name:    "case insensitive duplicate files",
			entries: []zipSpec{{name: top + "/vela.exe", data: []byte("A")}, {name: top + "/VELA.EXE", data: []byte("B")}, okManifest},
			wantErr: "大小写不敏感重复",
		},
		{
			name:    "case insensitive duplicate dir and file",
			entries: []zipSpec{{name: top + "/data/", mode: os.ModeDir | 0o755}, {name: top + "/DATA", data: []byte("D")}, okManifest},
			wantErr: "大小写不敏感重复",
		},
		{
			name:    "symlink entry",
			entries: []zipSpec{{name: top + "/link", data: []byte("target"), mode: os.ModeSymlink | 0o777}, okManifest},
			wantErr: "符号链接",
		},
		{
			name:    "non regular entry",
			entries: []zipSpec{{name: top + "/pipe", data: []byte("x"), mode: os.ModeNamedPipe | 0o644}, okManifest},
			wantErr: "不是普通文件",
		},
		{
			name:    "protected vela-data",
			entries: []zipSpec{{name: top + "/vela-data/db", data: []byte("D")}, okManifest},
			wantErr: "受保护路径 vela-data",
		},
		{
			name:    "protected vela-data case",
			entries: []zipSpec{{name: top + "/Vela-Data/db", data: []byte("D")}, okManifest},
			wantErr: "受保护路径 vela-data",
		},
		{
			name:    "protected ffmpeg.exe",
			entries: []zipSpec{{name: top + "/ffmpeg.exe", data: []byte("F")}, okManifest},
			wantErr: "受保护路径 ffmpeg.exe",
		},
		{
			name:    "protected ffprobe.exe uppercase",
			entries: []zipSpec{{name: top + "/FFPROBE.EXE", data: []byte("F")}, okManifest},
			wantErr: "受保护路径 ffprobe.exe",
		},
		{
			name:    "protected bin dir",
			entries: []zipSpec{{name: top + "/bin/tool.exe", data: []byte("T")}, okManifest},
			wantErr: "受保护路径 bin",
		},
		{
			name:    "trailing dot segment",
			entries: []zipSpec{{name: top + "/bad./x", data: []byte("X")}, okManifest},
			wantErr: "点或空格结尾",
		},
		{
			name:    "trailing space segment",
			entries: []zipSpec{{name: top + "/bad /x", data: []byte("X")}, okManifest},
			wantErr: "点或空格结尾",
		},
		{
			name:    "alternate data stream colon",
			entries: []zipSpec{{name: top + "/vela.exe:stream", data: []byte("X")}, okManifest},
			wantErr: "盘符或冒号",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			work := t.TempDir()
			zipPath := filepath.Join(work, "pkg.zip")
			writeZipFile(t, zipPath, tc.entries)
			staging := filepath.Join(work, "staging", testNewVersion)
			root, err := extractZip(zipPath, staging, testNewVersion)
			if err == nil {
				t.Fatalf("extractZip succeeded (root=%q), want error containing %q", root, tc.wantErr)
			}
			mustContain(t, err.Error(), tc.wantErr, "extractZip error")
			mustNotExist(t, staging)
			// Nothing may escape the staging directory.
			entries, _ := os.ReadDir(work)
			for _, e := range entries {
				if e.Name() != "pkg.zip" && e.Name() != "staging" {
					t.Errorf("unexpected entry escaped into work dir: %s", e.Name())
				}
			}
		})
	}
}

func TestExtractZipOpenFailure(t *testing.T) {
	work := t.TempDir()
	staging := filepath.Join(work, "staging", testNewVersion)
	if _, err := extractZip(filepath.Join(work, "missing.zip"), staging, testNewVersion); err == nil || !strings.Contains(err.Error(), "打开 zip 失败") {
		t.Errorf("missing zip: err=%v, want 打开 zip 失败", err)
	}
	notZip := filepath.Join(work, "notzip.zip")
	mustWriteString(t, notZip, "this is not a zip")
	if _, err := extractZip(notZip, staging, testNewVersion); err == nil || !strings.Contains(err.Error(), "打开 zip 失败") {
		t.Errorf("non-zip: err=%v, want 打开 zip 失败", err)
	}
	mustNotExist(t, staging)
}

func TestExtractZipCleansStagingOnExtractFailure(t *testing.T) {
	work := t.TempDir()
	staging := filepath.Join(work, "staging", testNewVersion)
	mustWriteString(t, filepath.Join(staging, "old-junk.txt"), "JUNK")
	top := zipTopDir(testNewVersion)
	manifest := manifestFromFiles(t, testNewVersion, testNewBuild, map[string][]byte{"vela.exe": []byte("V")})
	zipPath := filepath.Join(work, "pkg.zip")
	writeZipFile(t, zipPath, []zipSpec{
		{name: top + "/a", data: []byte("file")},
		{name: top + "/a/b", data: []byte("nested under file")},
		{name: top + "/" + manifestName, data: manifest},
	})
	root, err := extractZip(zipPath, staging, testNewVersion)
	if err == nil {
		t.Fatalf("extractZip succeeded (root=%q), want conflict error", root)
	}
	mustContain(t, err.Error(), "创建目录失败", "extractZip error")
	mustNotExist(t, staging)
}

type failingWriter struct{}

func (failingWriter) Write(p []byte) (int, error) { return 0, errors.New("disk full") }

func TestCopyZipEntryRejectsOversizedStream(t *testing.T) {
	var dst bytes.Buffer
	written, err := copyZipEntry(&dst, strings.NewReader("0123456789"), 4)
	if !errors.Is(err, errBadZipPackage) {
		t.Fatalf("copyZipEntry oversized: err=%v, want errBadZipPackage", err)
	}
	if written != 5 || dst.Len() != 5 {
		t.Errorf("oversized stream wrote %d bytes (buffer %d), want at most declared+1 = 5", written, dst.Len())
	}
}

func TestCopyZipEntryWriterErrorIsNotBadPackage(t *testing.T) {
	written, err := copyZipEntry(failingWriter{}, strings.NewReader("abc"), 3)
	if err == nil {
		t.Fatal("copyZipEntry with failing writer returned nil error")
	}
	if errors.Is(err, errBadZipPackage) {
		t.Errorf("writer error must not be classified as bad package: %v", err)
	}
	if written > 0 {
		t.Errorf("written = %d, want 0 when the first Write fails", written)
	}
}
