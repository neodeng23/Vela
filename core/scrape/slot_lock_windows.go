//go:build windows

package scrape

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

const lockfileExclusiveLock = 0x00000002

// lockSlotFile blocks until it holds an exclusive lock on the whole file.
func lockSlotFile(f *os.File) error {
	var ol syscall.Overlapped
	r1, _, errno := procLockFileEx.Call(
		f.Fd(), lockfileExclusiveLock, 0,
		uintptr(0xffffffff), uintptr(0xffffffff),
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		if e, ok := errno.(syscall.Errno); ok && e != 0 {
			return e
		}
		return syscall.EINVAL
	}
	return nil
}

func unlockSlotFile(f *os.File) error {
	var ol syscall.Overlapped
	r1, _, errno := procUnlockFileEx.Call(
		f.Fd(), 0,
		uintptr(0xffffffff), uintptr(0xffffffff),
		uintptr(unsafe.Pointer(&ol)),
	)
	if r1 == 0 {
		if e, ok := errno.(syscall.Errno); ok && e != 0 {
			return e
		}
		return syscall.EINVAL
	}
	return nil
}
