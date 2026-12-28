package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

type PackageFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type PackageManifest struct {
	SchemaVersion int           `json:"schema_version"`
	Version       string        `json:"version"`
	Build         int           `json:"build"`
	Files         []PackageFile `json:"files"`
	InstalledSize int64         `json:"installed_size"`
}

var requiredPayloadFiles = []string{
	"vela.exe",
	"vela-server.exe",
	"vela-updater.exe",
	"data/app.so",
	"libmpv-2.dll",
	manifestName,
}

func parsePackageManifestBytes(data []byte) (*PackageManifest, error) {
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return nil, errors.New("package-manifest.json 含 UTF-8 BOM")
	}
	if !utf8.Valid(data) {
		return nil, errors.New("package-manifest.json 不是合法 UTF-8")
	}
	var m PackageManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析 package-manifest.json 失败：%w", err)
	}
	if err := validatePackageManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func loadPackageManifest(path string) (*PackageManifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parsePackageManifestBytes(data)
}

func validatePackageManifest(m *PackageManifest) error {
	if m.SchemaVersion != schemaVersion {
		return fmt.Errorf("不支持的 package-manifest schema_version：%d", m.SchemaVersion)
	}
	sv, err := parseSemver(m.Version)
	if err != nil {
		return fmt.Errorf("package-manifest version：%w", err)
	}
	_ = sv
	if m.Build < 0 {
		return errors.New("package-manifest build 不能为负")
	}
	if len(m.Files) == 0 {
		return errors.New("package-manifest files 为空")
	}
	if m.InstalledSize <= 0 || m.InstalledSize > maxInstalledSize {
		return fmt.Errorf("package-manifest installed_size 超出合理范围：%d", m.InstalledSize)
	}
	seen := make(map[string]struct{}, len(m.Files))
	var sum int64
	for i := range m.Files {
		f := &m.Files[i]
		clean, err := cleanRelativePath(f.Path)
		if err != nil {
			return fmt.Errorf("package-manifest files[%d]：%w", i, err)
		}
		if clean != f.Path {
			return fmt.Errorf("package-manifest 文件路径不是规范形式：%q", f.Path)
		}
		lower := strings.ToLower(clean)
		if lower == manifestName {
			return errors.New("package-manifest 不应把自身列入 files")
		}
		if isProtectedTop(topLevel(clean)) {
			return fmt.Errorf("package-manifest 列出了受保护路径：%s", clean)
		}
		if _, dup := seen[lower]; dup {
			return fmt.Errorf("package-manifest 路径大小写不敏感重复：%s", clean)
		}
		seen[lower] = struct{}{}
		if f.Size < 0 || f.Size > maxSingleFileSize {
			return fmt.Errorf("package-manifest 文件大小非法：%s (%d)", clean, f.Size)
		}
		if !sha256Re.MatchString(f.SHA256) {
			return fmt.Errorf("package-manifest 文件 sha256 非法：%s", clean)
		}
		sum += f.Size
		if sum > maxInstalledSize {
			return errors.New("package-manifest 文件总大小超过上限")
		}
	}
	if sum != m.InstalledSize {
		return fmt.Errorf("package-manifest installed_size(%d) 与文件大小总和(%d)不一致", m.InstalledSize, sum)
	}
	return nil
}

// manifestTopLevels returns sorted lower-case top-level names: every file's
// first segment plus package-manifest.json.
func manifestTopLevels(m *PackageManifest) []string {
	set := map[string]struct{}{manifestName: {}}
	for _, f := range m.Files {
		set[topLevel(f.Path)] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for name := range set {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// readOldManifest loads <app>\package-manifest.json. A missing file degrades
// to old = new (first update with no old manifest); a present but invalid
// manifest fails so we never mis-clean old files.
func readOldManifest(appDir string, newTop []string) (oldTop []string, existed bool, err error) {
	path := filepath.Join(appDir, manifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			out := append([]string(nil), newTop...)
			sort.Strings(out)
			return out, false, nil
		}
		return nil, false, fmt.Errorf("读取旧 package-manifest.json 失败：%w", err)
	}
	m, err := parsePackageManifestBytes(data)
	if err != nil {
		return nil, true, fmt.Errorf("旧 package-manifest.json 非法：%w", err)
	}
	return manifestTopLevels(m), true, nil
}

// validatePayloadManifest verifies the extracted payload against its manifest
// and the plan. It returns the parsed new manifest.
func validatePayloadManifest(payloadRoot string, plan *Pending) (*PackageManifest, error) {
	manifestFile := filepath.Join(payloadRoot, manifestName)
	m, err := loadPackageManifest(manifestFile)
	if err != nil {
		return nil, err
	}
	if m.Version != plan.ToVersion {
		return nil, fmt.Errorf("包清单 version(%s) 与 plan to_version(%s)不一致", m.Version, plan.ToVersion)
	}
	if m.Build != plan.ToBuild {
		return nil, fmt.Errorf("包清单 build(%d) 与 plan to_build(%d)不一致", m.Build, plan.ToBuild)
	}
	if m.InstalledSize != plan.InstalledSize {
		return nil, fmt.Errorf("包清单 installed_size(%d) 与 plan installed_size(%d)不一致", m.InstalledSize, plan.InstalledSize)
	}
	if err := verifyPayloadFiles(payloadRoot, m); err != nil {
		return nil, err
	}
	return m, nil
}

func verifyPayloadFiles(payloadRoot string, m *PackageManifest) error {
	expected := make(map[string]PackageFile, len(m.Files))
	for _, f := range m.Files {
		expected[strings.ToLower(f.Path)] = f
	}
	actual, err := scanPayloadFiles(payloadRoot)
	if err != nil {
		return err
	}
	for lower, rel := range actual {
		if lower == manifestName {
			continue
		}
		if _, ok := expected[lower]; !ok {
			return fmt.Errorf("包内存在清单外多余文件：%s", rel)
		}
	}
	for lower, f := range expected {
		rel, ok := actual[lower]
		if !ok {
			return fmt.Errorf("包内缺少清单文件：%s", f.Path)
		}
		full := filepath.Join(payloadRoot, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			return fmt.Errorf("读取包内文件失败 %s：%w", rel, err)
		}
		if info.Size() != f.Size {
			return fmt.Errorf("包内文件大小不符：%s（清单 %d 实际 %d）", f.Path, f.Size, info.Size())
		}
		sum, n, err := fileSHA256(full)
		if err != nil {
			return fmt.Errorf("计算包内文件哈希失败 %s：%w", rel, err)
		}
		if n != f.Size || sum != f.SHA256 {
			return fmt.Errorf("包内文件 SHA-256 不符：%s", f.Path)
		}
	}
	// Required payload files.
	for _, req := range requiredPayloadFiles {
		if req == manifestName {
			if st, err := os.Stat(filepath.Join(payloadRoot, manifestName)); err != nil || !st.Mode().IsRegular() {
				return fmt.Errorf("包内缺少必需文件：%s", manifestName)
			}
			continue
		}
		if _, ok := actual[strings.ToLower(req)]; !ok {
			return fmt.Errorf("包内缺少必需文件：%s", req)
		}
	}
	// libmpv must be the full build, not the trimmed one. The exact hash is
	// intentionally not hard-coded here; the release script and manifest hashes
	// pin it.
	libmpv, ok := actual["libmpv-2.dll"]
	if !ok {
		return errors.New("包内缺少 libmpv-2.dll")
	}
	st, err := os.Stat(filepath.Join(payloadRoot, filepath.FromSlash(libmpv)))
	if err != nil {
		return err
	}
	if st.Size() <= trimmedLibmpvSize {
		return fmt.Errorf("libmpv-2.dll 看起来是裁剪版（%d 字节，需大于 %d）", st.Size(), trimmedLibmpvSize)
	}
	return nil
}

// scanPayloadFiles walks root and returns lower-case slash relative path ->
// actual relative path for every regular file. Symlinks/reparse points and
// other non-regular files are rejected.
func scanPayloadFiles(root string) (map[string]string, error) {
	out := make(map[string]string)
	var walk func(dir, rel string) error
	walk = func(dir, rel string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			childRel := e.Name()
			if rel != "" {
				childRel = rel + "/" + e.Name()
			}
			full := filepath.Join(dir, e.Name())
			info, err := os.Lstat(full)
			if err != nil {
				return err
			}
			if info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("解压结果包含符号链接/重解析点：%s", childRel)
			}
			if info.IsDir() {
				if err := walk(full, childRel); err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("解压结果包含非普通文件：%s", childRel)
			}
			lower := strings.ToLower(childRel)
			if _, dup := out[lower]; dup {
				return fmt.Errorf("解压结果路径大小写不敏感重复：%s", childRel)
			}
			out[lower] = childRel
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	return out, nil
}
