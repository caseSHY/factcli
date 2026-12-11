package check_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/caseSHY/factcli/internal/check"
	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/model"
)

// benchRepo builds a synthetic repository with the given number of files and
// facts-per-file. Every target points at a distinct nested key in one file.
func benchRepo(b *testing.B, files, factsPerFile int) (string, *config.Config) {
	b.Helper()
	root := b.TempDir()
	cfg := &config.Config{Version: 1, Facts: map[string]model.Value{"app.version": model.String("2.4.0")}}
	for i := 0; i < files; i++ {
		var buf bytes.Buffer
		buf.WriteString("{\n  \"meta\": {\"owner\": \"team\", \"index\": 0},\n  \"values\": {\n")
		for j := 0; j < factsPerFile; j++ {
			if j > 0 {
				buf.WriteString(",\n")
			}
			fmt.Fprintf(&buf, "    \"k%d\": \"2.4.0\"", j)
			cfg.Targets = append(cfg.Targets, model.Target{
				Fact: "app.version", File: fmt.Sprintf("pkg/%02d/data.json", i),
				Format: model.FormatJSON, Path: fmt.Sprintf("values.k%d", j),
			})
		}
		buf.WriteString("\n  }\n}\n")
		path := filepath.Join(root, "pkg", fmt.Sprintf("%02d", i))
		if err := os.MkdirAll(path, 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "data.json"), buf.Bytes(), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "facts.json"), config.MarshalCanonical(cfg), 0o644); err != nil {
		b.Fatal(err)
	}
	loaded, err := config.LoadFile(filepath.Join(root, "facts.json"))
	if err != nil {
		b.Fatal(err)
	}
	return root, loaded
}

// BenchmarkCheck measures a full check over 50 files / 500 slots.
func BenchmarkCheck(b *testing.B) {
	root, cfg := benchRepo(b, 50, 10)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := check.Run(root, cfg, check.Options{})
		if err != nil {
			b.Fatal(err)
		}
		if _, _, _ = res.Counts(); len(res.Slots) != 500 {
			b.Fatalf("slots = %d", len(res.Slots))
		}
	}
}

// BenchmarkConfigLoad measures loading and validating facts.json.
func BenchmarkConfigLoad(b *testing.B) {
	root, _ := benchRepo(b, 50, 10)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := config.LoadFile(filepath.Join(root, "facts.json")); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkCheckLargeFiles 用于观察判定过程的空间复杂度：
// 每个文件都很大时，引擎不应把所有文件内容同时留在内存里。
func BenchmarkCheckLargeFiles(b *testing.B) {
	const files = 8
	const size = 256 << 10
	root := b.TempDir()
	cfg := &config.Config{Version: 1, Facts: map[string]model.Value{"app.version": model.String("2.4.0")}}
	payload := make([]byte, size)
	for i := range payload {
		payload[i] = 'x'
	}
	for i := 0; i < files; i++ {
		rel := fmt.Sprintf("big/%02d.json", i)
		// 构造一个大 JSON：前面填充一个长字符串，末尾放受管字段。
		var buf []byte
		buf = append(buf, `{"pad":"`...)
		buf = append(buf, payload...)
		buf = append(buf, `","version":"2.4.0"}`...)
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.Fatal(err)
		}
		if err := os.WriteFile(path, buf, 0o644); err != nil {
			b.Fatal(err)
		}
		cfg.Targets = append(cfg.Targets, model.Target{Fact: "app.version", File: rel, Format: model.FormatJSON, Path: "version"})
	}
	if err := os.WriteFile(filepath.Join(root, "facts.json"), config.MarshalCanonical(cfg), 0o644); err != nil {
		b.Fatal(err)
	}
	loaded, err := config.LoadFile(filepath.Join(root, "facts.json"))
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := check.Run(root, loaded, check.Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
