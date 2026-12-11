package write_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/caseSHY/factcli/internal/write"
)

// TestCommitAllRollback 验证两阶段提交在 rename 失败时回滚已提交文件。
// Windows 不把 0555 目录视为不可写，失败注入由 failure_internal_test.go 覆盖。
func TestCommitAllRollback(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows 不使用 Unix 目录权限制造 rename 失败；已有失败注入测试")
	}
	base := t.TempDir()
	dirA := filepath.Join(base, "a")
	dirB := filepath.Join(base, "b")
	for _, d := range []string{dirA, dirB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fileA := filepath.Join(dirA, "x.json")
	fileB := filepath.Join(dirB, "y.json")
	if err := os.WriteFile(fileA, []byte("old-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fileB, []byte("old-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	pA, err := write.PrepareAtomic(fileA, []byte("new-a"), []byte("old-a"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pB, err := write.PrepareAtomic(fileB, []byte("new-b"), []byte("old-b"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	// 让第二个目录不可写，制造 rename 失败；第一个文件应被回滚。
	if err := os.Chmod(dirB, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dirB, 0o755) }()
	if err := write.CommitAll([]*write.Pending{pA, pB}); err == nil {
		t.Fatal("第二个文件 rename 失败时应返回错误")
	}
	if got, _ := os.ReadFile(fileA); string(got) != "old-a" {
		t.Fatalf("回滚后 fileA = %q，应为 old-a", got)
	}
	if got, _ := os.ReadFile(fileB); string(got) != "old-b" {
		t.Fatalf("fileB = %q，应为 old-b", got)
	}
	// 临时文件应被清理。
	entries, _ := os.ReadDir(dirA)
	for _, e := range entries {
		if e.Name() != "x.json" {
			t.Fatalf("目录 A 残留临时文件: %s", e.Name())
		}
	}
}

// TestWriteFileAtomic 验证单文件原子写保留权限并写入内容。
func TestWriteFileAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "facts.json5")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := write.WriteFileAtomic(path, []byte("new"), write.ModeOf(path)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "new" {
		t.Fatalf("内容 = %q, err = %v", data, err)
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows 的权限位只表达只读属性，不保留 Unix 0600 语义。
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("权限 = %v, err = %v", st.Mode().Perm(), err)
	}
}
