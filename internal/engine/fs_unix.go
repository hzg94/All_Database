//go:build !windows

package engine

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func isPathWritable(dirPath string) bool {
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		return false
	}
	// POSIX W_OK = 0x2
	return syscall.Access(dirPath, 0x2) == nil
}

func statDiskSpaceBytes(dirPath string) (freeBytes uint64, totalBytes uint64, ok bool) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(dirPath, &stat); err == nil && stat.Blocks > 0 {
		totalBytes = stat.Blocks * uint64(stat.Bsize)
		freeBytes = stat.Bavail * uint64(stat.Bsize)
		return freeBytes, totalBytes, true
	}
	return 0, 0, false
}

func fileDevInoKey(st os.FileInfo) (string, bool) {
	if st == nil {
		return "", false
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat == nil {
		return "", false
	}
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino), true
}

func isCrossDeviceErr(err error) bool {
	if err == nil {
		return false
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) && errors.Is(linkErr.Err, syscall.EXDEV) {
		return true
	}
	return errors.Is(err, syscall.EXDEV)
}
