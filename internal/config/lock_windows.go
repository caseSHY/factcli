//go:build windows

package config

import (
	"errors"
	"os"
	"syscall"
	"time"
	"unsafe"

	"github.com/caseSHY/factcli/internal/errs"
)

// Windows 的进程级排他锁使用 kernel32!LockFileEx。
// 与 Unix flock 对应：进程异常退出时由内核释放，不需要手工清理锁文件。
const (
	lockfileExclusiveLock   = 0x00000002
	lockfileFailImmediately = 0x00000001
	errorLockViolation      = syscall.Errno(33)
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procLockFileEx   = kernel32.NewProc("LockFileEx")
	procUnlockFileEx = kernel32.NewProc("UnlockFileEx")
)

// Lock 是事实文件的进程级排他锁（Windows）。
type Lock struct {
	f *os.File
}

// Acquire 在 timeout 内获取锁；锁被占用时轮询重试。
func Acquire(cfgPath string, timeout time.Duration) (*Lock, error) {
	f, err := os.OpenFile(lockPath(cfgPath), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errs.New(errs.EIO, "无法创建配置锁文件: %v", err)
	}
	deadline := time.Now().Add(timeout)
	for {
		var overlapped syscall.Overlapped
		r1, _, callErr := procLockFileEx.Call(
			uintptr(f.Fd()),
			uintptr(lockfileExclusiveLock|lockfileFailImmediately),
			0,
			1,
			0,
			uintptr(unsafe.Pointer(&overlapped)),
		)
		if r1 != 0 {
			return &Lock{f: f}, nil
		}
		if callErr != nil && !errors.Is(callErr, errorLockViolation) {
			_ = f.Close()
			return nil, errs.New(errs.EIO, "获取配置锁失败: %v", callErr)
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, errs.New(errs.EIO, "配置锁被占用（超时 %s）", timeout)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Release 释放锁文件与内核锁；重复调用是安全的。
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	var overlapped syscall.Overlapped
	_, _, _ = procUnlockFileEx.Call(
		uintptr(l.f.Fd()), 0,
		1, 0,
		uintptr(unsafe.Pointer(&overlapped)),
	)
	_ = l.f.Close()
	l.f = nil
}
