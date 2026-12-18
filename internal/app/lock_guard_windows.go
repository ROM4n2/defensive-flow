package app

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func lockRunGuard(f *os.File) error {
	const (
		lockfileFailImmediately = 1
		lockfileExclusiveLock   = 2
		errorLockViolation      = syscall.Errno(33)
	)
	var offset syscall.Overlapped
	ok, _, err := lockFileEx.Call(
		f.Fd(), lockfileFailImmediately|lockfileExclusiveLock, 0, 1, 0,
		uintptr(unsafe.Pointer(&offset)),
	)
	runtime.KeepAlive(f)
	if ok != 0 {
		return nil
	}
	if errors.Is(err, errorLockViolation) {
		return errRunGuardBusy
	}
	return err
}
