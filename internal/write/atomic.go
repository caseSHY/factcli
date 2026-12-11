// Package write 提供受管文件的原子写入与多文件统一提交。
//
// 写入分两阶段：先把新内容写到同目录临时文件并 fsync，全部就绪后再统一
// rename 提交；任一步失败会回滚已替换的文件，避免出现“只改了一部分”的状态。
package write

import (
	"fmt"
	"os"
	"path/filepath"
)

// SyncDir 尽力把目录项（rename 结果）刷入磁盘。
// 部分文件系统不支持目录 fsync，此时忽略错误；文件内容本身已在临时文件阶段 fsync。
func SyncDir(dir string) {
	f, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = f.Sync()
	_ = f.Close()
}

// replaceFile 通过同目录临时文件 + fsync + rename 原子替换单个文件。
//
// 临时文件必须与目标同目录，rename 才是同一文件系统内的原子操作；
// 出错路径会清理临时文件，不留下垃圾。
func replaceFile(target string, data []byte, mode os.FileMode) (err error) {
	dir := filepath.Dir(target)
	f, err := os.CreateTemp(dir, ".facts-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
		}
	}()
	if err = f.Chmod(mode.Perm()); err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Sync(); err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// WriteFileAtomic 原子替换单个文件，并尽力同步目录项。
func WriteFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := replaceFile(path, data, mode); err != nil {
		return err
	}
	SyncDir(filepath.Dir(path))
	return nil
}

// Pending 是一个已写入临时文件、等待统一提交的目标文件。
// 两阶段提交用于保证 sync 涉及多个文件时不会出现“只写了一部分”的中间状态。
type Pending struct {
	target   string
	temp     string
	mode     os.FileMode
	original []byte
}

// PrepareAtomic 把新内容写入 target 同目录的临时文件并 fsync，但暂不替换 target。
// original 用于 rename 失败时回滚原内容。
func PrepareAtomic(target string, data, original []byte, mode os.FileMode) (*Pending, error) {
	f, err := os.CreateTemp(filepath.Dir(target), ".facts-*.tmp")
	if err != nil {
		return nil, err
	}
	tmp := f.Name()
	if err := f.Chmod(mode.Perm()); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return nil, err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return nil, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	return &Pending{target: target, temp: tmp, mode: mode, original: original}, nil
}

// Discard 丢弃所有尚未提交的临时文件。
func Discard(pending []*Pending) {
	for _, p := range pending {
		_ = os.Remove(p.temp)
	}
}

// CommitAll 统一提交所有 Pending：全部 rename 成功才算成功。
// 若中途 rename 失败，则尽力回滚已经替换的目标文件，并清理其余临时文件。
func CommitAll(pending []*Pending) error {
	for i, p := range pending {
		// rename 在同一目录内是原子的；逐个提交，失败时按逆序回滚已提交的部分。
		if err := os.Rename(p.temp, p.target); err != nil {
			// 回滚已提交的文件（逆序写回原始内容），避免部分写入。
			for j := i - 1; j >= 0; j-- {
				prev := pending[j]
				if rerr := replaceFile(prev.target, prev.original, prev.mode); rerr != nil {
					return fmt.Errorf("提交失败：%v；回滚 %s 也失败：%v", err, prev.target, rerr)
				}
			}
			// 清理尚未提交的临时文件。
			for j := i; j < len(pending); j++ {
				_ = os.Remove(pending[j].temp)
			}
			return err
		}
	}
	// 目录项 fsync（按目录去重）。
	seen := make(map[string]bool, len(pending))
	for _, p := range pending {
		dir := filepath.Dir(p.target)
		if !seen[dir] {
			seen[dir] = true
			SyncDir(dir)
		}
	}
	return nil
}

// ModeOf 返回文件权限位；文件不存在时返回 0644。
func ModeOf(path string) os.FileMode {
	st, err := os.Stat(path)
	if err != nil {
		return 0o644
	}
	return st.Mode().Perm()
}
