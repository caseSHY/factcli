//go:build !unix

package config

import "time"

// Lock 在非 unix 平台是占位实现。当前发布平台只包含 macOS / Linux。
type Lock struct{}

// Acquire 在非 unix 平台不提供进程锁，仅返回占位对象。
func Acquire(string, time.Duration) (*Lock, error) { return &Lock{}, nil }

// Release 释放占位锁。
func (l *Lock) Release() {}
