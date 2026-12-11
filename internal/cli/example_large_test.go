package cli_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestLargeMultiformatExample 校验 examples/large-multiformat 的确定性、规模与幂等性。
func TestLargeMultiformatExample(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "examples", "large-multiformat"))
	if err != nil {
		t.Fatal(err)
	}

	// 规模：100 个受管文件（根目录的 facts.json5 / README.md 不计入）。
	managed := 0
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel != "facts.json5" && rel != "README.md" {
			managed++
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if managed != 100 {
		t.Fatalf("受管文件数 = %d，期望 100", managed)
	}

	stdout, stderr, code := runIn(root, "check", "--json")
	if code != 0 {
		t.Fatalf("check 退出码 = %d，stderr=%s", code, stderr)
	}
	var out struct {
		OK      bool `json:"ok"`
		Summary struct {
			OK      int `json:"ok"`
			Drift   int `json:"drift"`
			Blocked int `json:"blocked"`
		} `json:"summary"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("解析 check JSON: %v\n%s", err, stdout)
	}
	if !out.OK || out.Summary.OK != 100 || out.Summary.Drift != 0 || out.Summary.Blocked != 0 {
		t.Fatalf("check 结果 = ok:%v summary:%+v", out.OK, out.Summary)
	}

	// sync 必须零写入：整棵目录哈希前后一致（无关内容也不能被改写）。
	before, err := hashTree(root)
	if err != nil {
		t.Fatal(err)
	}
	syncOut, syncErr, syncCode := runIn(root, "sync")
	if syncCode != 0 || syncOut != "all consistent\n" {
		t.Fatalf("sync 退出码 = %d, stdout=%q, stderr=%q", syncCode, syncOut, syncErr)
	}
	after, err := hashTree(root)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("无 drift 时 sync 修改了文件：before=%s after=%s", before, after)
	}
}

// TestLargeMultiformatDriftRepair 在副本中注入一处 drift，验证 sync 只修复目标文件、
// 其它 99 个文件（含所有无关内容）字节不变。
func TestLargeMultiformatDriftRepair(t *testing.T) {
	src, err := filepath.Abs(filepath.Join("..", "..", "examples", "large-multiformat"))
	if err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	if err := copyTree(src, work); err != nil {
		t.Fatal(err)
	}
	targetFile := filepath.Join(work, "docs", "infra", "release-infra.md")
	original, err := os.ReadFile(targetFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytesContains(original, []byte("{facts.infra.version:1.6.6}")) {
		t.Fatalf("示例文件缺少预期 inline 标记: %s", targetFile)
	}
	drifted := bytesReplace(original, []byte("{facts.infra.version:1.6.6}"), []byte("{facts.infra.version:0.0.0}"))
	if err := os.WriteFile(targetFile, drifted, 0o644); err != nil {
		t.Fatal(err)
	}

	beforeHashes, err := fileHashes(work)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, code := runIn(work, "check"); code != 1 {
		t.Fatalf("注入 drift 后 check 退出码 = %d，期望 1", code)
	}
	if _, stderr, code := runIn(work, "sync"); code != 1 {
		t.Fatalf("sync 退出码 = %d，stderr=%s", code, stderr)
	}
	if got, _ := os.ReadFile(targetFile); !bytesContains(got, []byte("{facts.infra.version:1.6.6}")) {
		t.Fatalf("sync 未修复目标值: %s", got)
	}
	afterHashes, err := fileHashes(work)
	if err != nil {
		t.Fatal(err)
	}
	for rel, sum := range beforeHashes {
		if rel == "docs/infra/release-infra.md" {
			continue
		}
		if afterHashes[rel] != sum {
			t.Fatalf("sync 修改了无关文件: %s", rel)
		}
	}
	if _, _, code := runIn(work, "check"); code != 0 {
		t.Fatalf("修复后 check 退出码 = %d，期望 0", code)
	}
}

// fileHashes 返回“相对路径 → 内容哈希”的快照。
func fileHashes(root string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = fmt.Sprintf("%x", sha256.Sum256(data))
		return nil
	})
	return out, err
}

func bytesContains(b, sub []byte) bool {
	return searchBytes(b, sub) >= 0
}

func bytesReplace(b, old, new []byte) []byte {
	i := searchBytes(b, old)
	if i < 0 {
		return b
	}
	out := make([]byte, 0, len(b)-len(old)+len(new))
	out = append(out, b[:i]...)
	out = append(out, new...)
	out = append(out, b[i+len(old):]...)
	return out
}

func searchBytes(b, sub []byte) int {
	for i := 0; i+len(sub) <= len(b); i++ {
		match := true
		for j := range sub {
			if b[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// hashTree 对目录内所有文件（路径+内容）做确定性哈希。
func hashTree(root string) (string, error) {
	type entry struct{ rel, sum string }
	var entries []entry
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entries = append(entries, entry{filepath.ToSlash(rel), fmt.Sprintf("%x", sha256.Sum256(data))})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })
	h := sha256.New()
	for _, e := range entries {
		fmt.Fprintf(h, "%s\x00%s\n", e.rel, e.sum)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
