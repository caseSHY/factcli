package locate_test

import (
	"testing"

	"github.com/caseSHY/factcli/internal/locate"
	"github.com/caseSHY/factcli/internal/model"
)

// FuzzLocateInline 验证定位器面对任意输入不会 panic。
func FuzzLocateInline(f *testing.F) {
	seeds := []string{
		"",
		"{facts.a:x}",
		"版本 {facts.a: 1.0 }",
		"{facts.a:x",
		"{facts.a:a}b}",
		"{facts.other:y}",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		targets := []model.Target{
			{Fact: "a", File: "README.md", Format: model.FormatInline},
			{Fact: "a", File: "LICENSE", Format: model.FormatPattern, Pattern: "Copyright (c) *"},
			{Fact: "a", File: "data.json", Format: model.FormatJSON5, Path: "values.k[#0]"},
		}
		for _, target := range targets {
			_, _ = locate.Locate(data, target)
		}
	})
}
