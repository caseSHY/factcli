package check

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/model"
)

// TestRunReleasesFileCache 核查“逐文件处理并释放”的空间复杂度保证：
// 求值结束后引擎不应继续持有任何文件内容。
func TestRunReleasesFileCache(t *testing.T) {
	root := t.TempDir()
	cfg := &config.Config{Version: 1, Facts: map[string]model.Value{"v": model.String("1")}}
	targets := make([]model.Target, 0, 4)
	for i := 0; i < 4; i++ {
		rel := filepath.Join("data", string(rune('a'+i))+".json")
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`{"v":"1"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		targets = append(targets, model.Target{Fact: "v", File: filepath.ToSlash(rel), Format: model.FormatJSON, Path: "v"})
	}
	e := newEngine(root, cfg, false)
	if _, err := e.run(targets); err != nil {
		t.Fatal(err)
	}
	if len(e.files) != 0 {
		t.Fatalf("求值结束后仍缓存了 %d 个文件内容", len(e.files))
	}
}
