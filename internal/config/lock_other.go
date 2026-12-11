//go:build !unix && !windows

package config

import "time"

// Lock 在无操作系统锁实现的平台是占位实现（macOS/Linux/Windows 走真实锁）。
type Lock struct{}

// Acquire 在无锁平台仅返回占位对象。
func Acquire(string, time.Duration) (*Lock, error) { return &Lock{}, nil }

// Release 释放占位锁。
func (l *Lock) Release() {}
