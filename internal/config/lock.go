//go:build unix

package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/caseSHY/factcli/internal/errs"
)

// Lock 是事实文件的进程级排他锁。
//
// 锁文件放在系统临时目录（按事实文件绝对路径哈希命名），不会污染仓库；
// 进程异常退出时内核会自动释放 flock，不留下“死锁”。
type Lock struct {
	f *os.File
}

// Acquire 在 timeout 内尝试获取 cfgPath 对应的排他锁。
func Acquire(cfgPath string, timeout time.Duration) (*Lock, error) {
	// 锁文件名取事实文件绝对路径哈希的前 8 字节：既能区分不同仓库，
	// 又不会把仓库路径直接暴露在系统临时目录的文件名中。
	sum := sha256.Sum256([]byte(cfgPath))
	lockPath := filepath.Join(os.TempDir(), "factcli-"+hex.EncodeToString(sum[:8])+".lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, errs.New(errs.EIO, "无法创建配置锁文件: %v", err)
	}
	// 非阻塞 flock + 轮询直到超时：拿不到锁说明另有 factcli 正在改配置。
	// 进程异常退出时内核会自动释放 flock，不会留下需要手工清理的“死锁”。
	deadline := time.Now().Add(timeout)
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return &Lock{f: f}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) {
			_ = f.Close()
			return nil, errs.New(errs.EIO, "获取配置锁失败: %v", err)
		}
		if !time.Now().Before(deadline) {
			_ = f.Close()
			return nil, errs.New(errs.EIO, "配置文件正被其他 factcli 进程修改，请稍后重试")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Release 释放锁并关闭锁文件。
func (l *Lock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN)
	_ = l.f.Close()
	l.f = nil
}
