package write

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// withHooks 临时替换文件系统操作钩子，测试结束后恢复。
func withHooks(t *testing.T, fn func()) {
	t.Helper()
	oldCreate, oldRename, oldRemove, oldSync, oldWrite := createTemp, renameFile, removeFile, syncFile, writeToFile
	t.Cleanup(func() {
		createTemp, renameFile, removeFile, syncFile, writeToFile = oldCreate, oldRename, oldRemove, oldSync, oldWrite
	})
	fn()
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// TestPrepareAtomicFailuresCleanUp 覆盖临时文件创建/写入/fsync 失败：
// 目标文件不得被修改，临时文件不得残留。
func TestPrepareAtomicFailuresCleanUp(t *testing.T) {
	cases := map[string]func(){
		"create temp": func() {
			createTemp = func(string, string) (*os.File, error) { return nil, errors.New("inject create") }
		},
		"write": func() { writeToFile = func(*os.File, []byte) (int, error) { return 0, errors.New("inject write") } },
		"fsync": func() { syncFile = func(*os.File) error { return errors.New("inject sync") } },
	}
	for name, hook := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			target := filepath.Join(dir, "a.txt")
			if err := os.WriteFile(target, []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
			var err error
			withHooks(t, func() {
				hook()
				_, err = PrepareAtomic(target, []byte("new"), []byte("old"), 0o644)
			})
			if err == nil {
				t.Fatal("期望注入失败")
			}
			if got, _ := os.ReadFile(target); string(got) != "old" {
				t.Fatalf("失败后目标被修改: %q", got)
			}
			if entries := dirEntries(t, dir); len(entries) != 1 || entries[0] != "a.txt" {
				t.Fatalf("临时文件未清理: %v", entries)
			}
		})
	}
}

// TestCommitAllRenameFailureRollsBack 覆盖第二个文件 rename 失败：
// 第一个文件必须回滚为原内容，所有临时文件清理。
func TestCommitAllRenameFailureRollsBack(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	if err := os.WriteFile(a, []byte("old-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("old-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	pa, err := PrepareAtomic(a, []byte("new-a"), []byte("old-a"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := PrepareAtomic(b, []byte("new-b"), []byte("old-b"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	var errCommit error
	withHooks(t, func() {
		calls := 0
		renameFile = func(oldpath, newpath string) error {
			calls++
			if calls == 2 {
				return errors.New("inject rename")
			}
			return os.Rename(oldpath, newpath)
		}
		errCommit = CommitAll([]*Pending{pa, pb})
	})
	if errCommit == nil || !strings.Contains(errCommit.Error(), "inject rename") {
		t.Fatalf("期望 rename 错误，实际 %v", errCommit)
	}
	if got, _ := os.ReadFile(a); string(got) != "old-a" {
		t.Fatalf("a 未回滚: %q", got)
	}
	if got, _ := os.ReadFile(b); string(got) != "old-b" {
		t.Fatalf("b 被修改: %q", got)
	}
	if entries := dirEntries(t, dir); len(entries) != 2 {
		t.Fatalf("临时文件未清理: %v", entries)
	}
}

// TestCommitAllRollbackFailureReportsResidual 覆盖回滚本身失败：
// 必须汇总残余文件并提示可能残留新内容，而不是笼统报错。
func TestCommitAllRollbackFailureReportsResidual(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.txt"), filepath.Join(dir, "b.txt")
	if err := os.WriteFile(a, []byte("old-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("old-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	pa, err := PrepareAtomic(a, []byte("new-a"), []byte("old-a"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := PrepareAtomic(b, []byte("new-b"), []byte("old-b"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	var errCommit error
	withHooks(t, func() {
		calls := 0
		renameFile = func(oldpath, newpath string) error {
			calls++
			if calls == 2 {
				return errors.New("inject rename")
			}
			return os.Rename(oldpath, newpath)
		}
		// 回滚使用 replaceFile，其 CreateTemp 被注入失败。
		createTemp = func(string, string) (*os.File, error) { return nil, errors.New("inject rollback") }
		errCommit = CommitAll([]*Pending{pa, pb})
	})
	if errCommit == nil {
		t.Fatal("期望提交失败")
	}
	msg := errCommit.Error()
	if !strings.Contains(msg, "回滚失败") || !strings.Contains(msg, a) {
		t.Fatalf("回滚失败报告缺少残余文件: %v", msg)
	}
	// 回滚失败时 a 残留新内容；b 未提交保持原内容。
	if got, _ := os.ReadFile(a); string(got) != "new-a" {
		t.Fatalf("预期 a 残留新内容，实际 %q", got)
	}
	if got, _ := os.ReadFile(b); string(got) != "old-b" {
		t.Fatalf("b 被修改: %q", got)
	}
}
