package engine

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

func nearestExistingDir(targetPath string) (string, bool) {
	cur := filepath.Clean(targetPath)
	for {
		if info, err := os.Stat(cur); err == nil && info.IsDir() {
			return cur, true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "/", false
}

func statDiskSpaceGB(targetPath string) (freeGB float64, totalGB float64, ok bool) {
	existing, found := nearestExistingDir(targetPath)
	if !found {
		return 0, 0, false
	}
	freeBytes, totalBytes, ok := statDiskSpaceBytes(existing)
	if !ok || totalBytes == 0 {
		return 0, 0, false
	}
	total := float64(totalBytes) / (1024 * 1024 * 1024)
	free := float64(freeBytes) / (1024 * 1024 * 1024)
	return math.Round(free*10) / 10, math.Round(total*10) / 10, true
}

func copyFileAtomic(srcPath, dstPath string, perm os.FileMode) error {
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = srcFile.Close() }()

	if perm == 0 {
		perm = 0o644
	}
	dstDir := filepath.Dir(dstPath)
	tmpFile, err := os.CreateTemp(dstDir, ".jumai-bind-*")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmpFile, srcFile); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpName, perm)
	if err := os.Rename(tmpName, dstPath); err != nil {
		return err
	}
	cleanupTmp = false
	return nil
}

func moveSingleFileSafe(srcPath, dstPath string) error {
	if srcPath == dstPath {
		return nil
	}
	srcInfo, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	// Case-only rename on case-insensitive filesystems (e.g. macOS APFS)
	if strings.EqualFold(srcPath, dstPath) {
		if dstInfo, dErr := os.Stat(dstPath); dErr == nil && os.SameFile(srcInfo, dstInfo) {
			tmpPath := dstPath + ".jumai_rename_tmp"
			if err := os.Rename(srcPath, tmpPath); err != nil {
				return err
			}
			return os.Rename(tmpPath, dstPath)
		}
	}

	if dstInfo, dErr := os.Stat(dstPath); dErr == nil {
		if !os.SameFile(srcInfo, dstInfo) {
			return fmt.Errorf("目标路径已存在同名文件: %s", dstPath)
		}
		return nil
	}

	err = os.Rename(srcPath, dstPath)
	if err == nil {
		return nil
	}

	// Cross-device fallback: atomic copy + fsync + remove
	if isCrossDeviceErr(err) {
		return copyAndRemoveFile(srcPath, dstPath, srcInfo.Mode())
	}
	return err
}

func copyAndRemoveFile(srcPath, dstPath string, mode os.FileMode) error {
	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	tmpDst := dstPath + ".jumai_copy_tmp"
	out, err := os.OpenFile(tmpDst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpDst)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	if err := os.Rename(tmpDst, dstPath); err != nil {
		_ = os.Remove(tmpDst)
		return err
	}
	return os.Remove(srcPath)
}

func cleanupEmptyParentDirs(oldDir string, stopRoot string) {
	cleanRoot := filepath.Clean(stopRoot)
	cur := filepath.Clean(oldDir)
	for range 5 {
		if cur == "" || cur == "/" || cur == "." || cur == cleanRoot || !strings.HasPrefix(cur, cleanRoot+"/") {
			return
		}
		entries, err := os.ReadDir(cur)
		if err != nil {
			return
		}
		// Ignore lonely .DS_Store when deciding if directory is empty
		realEntries := 0
		hasDSStore := false
		for _, e := range entries {
			if e.Name() == ".DS_Store" {
				hasDSStore = true
				continue
			}
			realEntries++
		}
		if realEntries > 0 {
			return
		}
		if hasDSStore {
			_ = os.Remove(filepath.Join(cur, ".DS_Store"))
		}
		if err := os.Remove(cur); err != nil {
			return
		}
		cur = filepath.Dir(cur)
	}
}
