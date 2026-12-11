package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeJSONFixture(t *testing.T, dir, rel, data string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func decodeJSONOutput(t *testing.T, s string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		t.Fatalf("非法 JSON 输出: %v\n%s", err, s)
	}
	return out
}

// TestSyncJSONSemantics 核查 sync JSON 的 before/written/after 与 ok 语义。
func TestSyncJSONSemantics(t *testing.T) {
	work := t.TempDir()
	writeJSONFixture(t, work, "facts.json", `{"version":1,"facts":{"v":"1"},"targets":[{"fact":"v","file":"a.json","format":"json","path":"v"}]}`)
	writeJSONFixture(t, work, "a.json", `{"v":"0"}`)
	stdout, stderr, code := runIn(work, "sync", "--json")
	if code != 1 {
		t.Fatalf("sync 退出码 = %d，期望 1（写入前有 drift）; stderr=%s", code, stderr)
	}
	out := decodeJSONOutput(t, stdout)
	if out["ok"] != true || out["command"] != "sync" {
		t.Fatalf("sync ok/command = %v/%v", out["ok"], out["command"])
	}
	before, _ := out["before"].(map[string]any)
	after, _ := out["after"].(map[string]any)
	written, _ := out["written"].(map[string]any)
	if before["drift"] != float64(1) || after["ok"] != float64(1) || after["drift"] != float64(0) {
		t.Fatalf("before=%v after=%v", before, after)
	}
	if written["files"] != float64(1) || written["slots"] != float64(1) {
		t.Fatalf("written=%v", written)
	}
	slots, _ := out["slots"].([]any)
	if len(slots) != 1 {
		t.Fatalf("slots=%v", slots)
	}
}

// TestSyncJSONBlocked 核查 blocked 时 sync 不写入且 ok=false。
func TestSyncJSONBlocked(t *testing.T) {
	work := t.TempDir()
	writeJSONFixture(t, work, "facts.json", `{"version":1,"facts":{"v":"1"},"targets":[{"fact":"v","file":"README.md","format":"inline"}]}`)
	writeJSONFixture(t, work, "README.md", "# no inline token\n")
	out := runJSON(t, work, "sync", "--json")
	if out["ok"] != false {
		t.Fatalf("blocked 时 ok 应为 false: %v", out["ok"])
	}
	after, _ := out["after"].(map[string]any)
	written, _ := out["written"].(map[string]any)
	if after["blocked"] != float64(1) || written["slots"] != float64(0) {
		t.Fatalf("after=%v written=%v", after, written)
	}
}

// TestSyncJSONDryRun 核查 dry-run 不落盘：written 为 0，after 保持写入前状态。
func TestSyncJSONDryRun(t *testing.T) {
	work := t.TempDir()
	writeJSONFixture(t, work, "facts.json", `{"version":1,"facts":{"v":"1"},"targets":[{"fact":"v","file":"a.json","format":"json","path":"v"}]}`)
	writeJSONFixture(t, work, "a.json", `{"v":"0"}`)
	out := runJSON(t, work, "sync", "--dry-run", "--json")
	written, _ := out["written"].(map[string]any)
	after, _ := out["after"].(map[string]any)
	if written["slots"] != float64(0) || after["drift"] != float64(1) {
		t.Fatalf("dry-run written=%v after=%v", written, after)
	}
	if got, _ := os.ReadFile(filepath.Join(work, "a.json")); string(got) != `{"v":"0"}` {
		t.Fatalf("dry-run 修改了目标文件: %q", got)
	}
}

// runJSON 在 dir 执行命令并解析 stdout 为 JSON。
func runJSON(t *testing.T, dir string, args ...string) map[string]any {
	t.Helper()
	stdout, stderr, _ := runIn(dir, args...)
	if stdout == "" && stderr != "" {
		t.Fatalf("命令无 JSON 输出: %s", stderr)
	}
	return decodeJSONOutput(t, stdout)
}
