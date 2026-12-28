package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// errBadZipPackage marks a zip whose structure, entries, or decompressed
// contents are invalid; the caller deletes such a zip. I/O errors while
// creating or writing staging are intentionally not wrapped, so a verified zip
// is kept for retry after fixing the environment (e.g. disk full).
var errBadZipPackage = errors.New("更新包内容非法")

type zipEntry struct {
	file *zip.File
	rel  string // path relative to stagingVersionRoot, slash separated
	dir  bool
}

// extractZip validates every entry before writing anything, then extracts into
// stagingVersionRoot. Only a single top-level directory
// Vela-<version>-windows-x64/ is accepted. The returned payload root is
// stagingVersionRoot/Vela-<version>-windows-x64.
func extractZip(zipPath, stagingVersionRoot, version string) (string, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return "", fmt.Errorf("%w：打开 zip 失败：%v", errBadZipPackage, err)
	}
	defer zr.Close()

	topDir := "Vela-" + version + "-windows-x64"
	prefix := topDir + "/"
	entries := make([]zipEntry, 0, len(zr.File))
	seen := make(map[string]bool, len(zr.File))
	var total int64
	hasManifest := false

	for _, f := range zr.File {
		raw := f.Name
		if raw == "" || strings.ContainsRune(raw, 0) || strings.Contains(raw, "\\") {
			return "", fmt.Errorf("%w：zip 条目路径非法：%q", errBadZipPackage, raw)
		}
		dir := strings.HasSuffix(raw, "/")
		trimmed := strings.TrimSuffix(raw, "/")
		clean, err := cleanRelativePath(trimmed)
		if err != nil {
			return "", fmt.Errorf("%w：zip 条目路径非法：%v", errBadZipPackage, err)
		}
		if dir {
			raw = clean + "/"
		} else {
			raw = clean
		}
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w：zip 条目是符号链接，拒绝：%s", errBadZipPackage, clean)
		}
		if !dir && !mode.IsRegular() {
			return "", fmt.Errorf("%w：zip 条目不是普通文件，拒绝：%s", errBadZipPackage, clean)
		}
		if clean == topDir {
			if !dir {
				return "", fmt.Errorf("%w：zip 顶层条目不是目录：%s", errBadZipPackage, clean)
			}
			// The top-level directory entry itself is fine.
			continue
		}
		if !strings.HasPrefix(clean, prefix) {
			return "", fmt.Errorf("%w：zip 必须只有唯一顶层目录 %s/：%s", errBadZipPackage, topDir, clean)
		}
		rel := strings.TrimPrefix(clean, prefix)
		top := topLevel(rel)
		if isProtectedTop(top) {
			return "", fmt.Errorf("%w：zip 包含受保护路径 %s，拒绝", errBadZipPackage, top)
		}
		lower := strings.ToLower(clean)
		if seen[lower] {
			return "", fmt.Errorf("%w：zip 条目大小写不敏感重复：%s", errBadZipPackage, clean)
		}
		seen[lower] = true
		if lower == strings.ToLower(prefix+manifestName) {
			hasManifest = true
		}
		if dir {
			entries = append(entries, zipEntry{file: f, rel: clean, dir: true})
			continue
		}
		if f.UncompressedSize64 > uint64(maxSingleFileSize) {
			return "", fmt.Errorf("%w：zip 单文件过大：%s", errBadZipPackage, clean)
		}
		total += int64(f.UncompressedSize64)
		if total > maxInstalledSize {
			return "", fmt.Errorf("%w：zip 解压总大小超过上限", errBadZipPackage)
		}
		entries = append(entries, zipEntry{file: f, rel: clean})
	}
	if !hasManifest {
		return "", fmt.Errorf("%w：zip 顶层目录内缺少 %s", errBadZipPackage, manifestName)
	}

	// Fresh staging directory.
	if err := os.RemoveAll(stagingVersionRoot); err != nil {
		return "", fmt.Errorf("清理 staging 失败：%w", err)
	}
	if err := os.MkdirAll(stagingVersionRoot, 0o755); err != nil {
		return "", fmt.Errorf("创建 staging 失败：%w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(stagingVersionRoot)
	}

	for _, e := range entries {
		target := filepath.Join(stagingVersionRoot, filepath.FromSlash(e.rel))
		relCheck, err := filepath.Rel(stagingVersionRoot, target)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) || filepath.IsAbs(relCheck) {
			cleanup()
			return "", fmt.Errorf("%w：zip 条目逃逸 staging：%s", errBadZipPackage, e.rel)
		}
		if e.dir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				cleanup()
				return "", fmt.Errorf("创建目录失败 %s：%w", e.rel, err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			cleanup()
			return "", fmt.Errorf("创建目录失败 %s：%w", e.rel, err)
		}
		if info, err := os.Lstat(target); err == nil {
			cleanup()
			return "", fmt.Errorf("%w：zip 条目与目录/文件冲突：%s（%s）", errBadZipPackage, e.rel, info.Mode())
		}
		if err := extractZipFile(e, target); err != nil {
			cleanup()
			return "", err
		}
	}
	root := filepath.Join(stagingVersionRoot, topDir)
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		cleanup()
		return "", fmt.Errorf("%w：zip 缺少顶层目录 %s/", errBadZipPackage, topDir)
	}
	return root, nil
}

func extractZipFile(e zipEntry, target string) error {
	rc, err := e.file.Open()
	if err != nil {
		return fmt.Errorf("%w：打开 zip 条目失败 %s：%v", errBadZipPackage, e.rel, err)
	}
	defer rc.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return fmt.Errorf("创建文件失败 %s：%w", e.rel, err)
	}
	declared := int64(e.file.UncompressedSize64)
	written, copyErr := copyZipEntry(out, rc, declared)
	closeErr := out.Close()
	if copyErr != nil {
		return fmt.Errorf("解压失败 %s：%w", e.rel, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("写入失败 %s：%w", e.rel, closeErr)
	}
	if written != declared {
		return fmt.Errorf("%w：解压长度不符 %s：期望 %d 实际 %d", errBadZipPackage, e.rel, declared, written)
	}
	return nil
}

// copyZipEntry copies at most declared+1 bytes so a stream that expands past
// its declared size cannot fill the disk before the mismatch is detected.
// Read/decompression errors are bad-package errors; write errors are not.
func copyZipEntry(dst io.Writer, src io.Reader, declared int64) (int64, error) {
	limit := declared + 1
	buf := make([]byte, 32*1024)
	var written int64
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if int64(n) > limit-written {
				n = int(limit - written)
			}
			if n > 0 {
				if _, werr := dst.Write(buf[:n]); werr != nil {
					return written, fmt.Errorf("写入失败：%w", werr)
				}
				written += int64(n)
			}
			if written >= limit {
				return written, fmt.Errorf("%w：解压长度超过声明值 %d 字节", errBadZipPackage, declared)
			}
		}
		if rerr == io.EOF {
			return written, nil
		}
		if rerr != nil {
			return written, fmt.Errorf("%w：读取压缩数据失败：%v", errBadZipPackage, rerr)
		}
	}
}
