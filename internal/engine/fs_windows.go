//go:build windows

package engine

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

var (
	modKernel32           = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceW = modKernel32.NewProc("GetDiskFreeSpaceExW")
)

const winErrNotSameDevice = syscall.Errno(0x11)

func isPathWritable(dirPath string) bool {
	info, err := os.Stat(dirPath)
	if err != nil || !info.IsDir() {
		return false
	}
	probe, err := os.CreateTemp(dirPath, ".jumai-write-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

func statDiskSpaceBytes(dirPath string) (freeBytes uint64, totalBytes uint64, ok bool) {
	ptr, err := syscall.UTF16PtrFromString(dirPath)
	if err != nil {
		return 0, 0, false
	}
	var freeAvail, total, freeTotal uint64
	r1, _, _ := procGetDiskFreeSpaceW.Call(
		uintptr(unsafe.Pointer(ptr)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&freeTotal)),
	)
	if r1 == 0 || total == 0 {
		return 0, 0, false
	}
	return freeAvail, total, true
}

func fileDevInoKey(_ os.FileInfo) (string, bool) {
	return "", false
}

func isCrossDeviceErr(err error) bool {
	if err == nil {
		return false
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		if errors.Is(linkErr.Err, winErrNotSameDevice) || errors.Is(linkErr.Err, syscall.EXDEV) {
			return true
		}
	}
	return errors.Is(err, winErrNotSameDevice) || errors.Is(err, syscall.EXDEV)
}
