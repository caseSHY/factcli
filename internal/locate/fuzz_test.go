package locate_test

import (
	"testing"

	"facts/internal/locate"
	"facts/internal/model"
)

// FuzzLocateMarker 验证定位器面对任意输入不会 panic。
func FuzzLocateMarker(f *testing.F) {
	seeds := []string{
		"",
		"<!--[a]-->x<!--[/a]-->",
		"# [a]x[/a]\n",
		"<!--[a]-->x",
		"# [a]x[/a] trailing\n",
		"/* [a]x[/a] */",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		targets := []model.Target{
			{Fact: "a", File: "README.md", Format: model.FormatMarker, Marker: "a", MarkerSet: true},
			{Fact: "a", File: "x.sh", Format: model.FormatMarker, Marker: "a", MarkerSet: true},
			{Fact: "a", File: "LICENSE", Format: model.FormatPattern, Pattern: "Copyright (c) *"},
			{Fact: "a", File: "data.json", Format: model.FormatJSON5, Path: "values.k[#0]"},
		}
		for _, target := range targets {
			_, _ = locate.Locate(data, target)
		}
	})
}
