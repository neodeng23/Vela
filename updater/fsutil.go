package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDirContents(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		src := filepath.Join(srcDir, e.Name())
		dst := filepath.Join(dstDir, e.Name())
		info, err := os.Lstat(src)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("不支持复制符号链接：%s", src)
		}
		if info.IsDir() {
			if err := copyDirContents(src, dst); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("不支持复制非普通文件：%s", src)
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

// resolveVolume resolves an existing path (or its nearest existing ancestor)
// through symlinks/junctions and returns the volume name in lower case.
func resolveVolume(path string) (string, error) {
	existing := filepath.Clean(path)
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	resolved, err := filepath.EvalSymlinks(existing)
	if err != nil {
		resolved = existing
	}
	return strings.ToLower(filepath.VolumeName(resolved)), nil
}

// ensureSameVolume rejects a layout where vela-data/updates/staging/backup
// live on a different volume from the app dir (for example a junction or
// symlink), because backup/swap rely on same-volume renames.
func ensureSameVolume(appDir string) error {
	paths := []string{
		appDir,
		updatesDir(appDir),
		stagingRootDir(appDir),
		backupRootDir(appDir),
	}
	var base string
	for i, p := range paths {
		v, err := resolveVolume(p)
		if err != nil {
			return fmt.Errorf("解析卷失败 %s：%w", p, err)
		}
		if i == 0 {
			base = v
			continue
		}
		if v != base {
			return errors.New("app_dir、vela-data\\updates、staging、backup 必须在同一卷（备份/交换使用 rename；不支持跨卷或 junction 到其他卷）")
		}
	}
	return nil
}

// diskFreeBytes returns the free bytes available to the current user on the
// volume containing path. Implemented per platform in free_*.go.
var diskFreeBytes = platformDiskFreeBytes
