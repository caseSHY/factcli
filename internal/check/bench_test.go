package check_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"facts/internal/check"
	"facts/internal/config"
	"facts/internal/model"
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
