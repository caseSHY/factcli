package locate_test

import (
	"errors"
	"testing"

	"facts/internal/errs"
	"facts/internal/locate"
	"facts/internal/model"
)

func raw(content string, spans []model.Span) []string {
	out := make([]string, len(spans))
	for i, sp := range spans {
		out[i] = content[sp.Start:sp.End]
	}
	return out
}

func locateOne(t *testing.T, content string, target model.Target) []string {
	t.Helper()
	spans, err := locate.Locate([]byte(content), target)
	if err != nil {
		t.Fatalf("locate: %v", err)
	}
	return raw(content, spans)
}

func locateErrCode(t *testing.T, content string, target model.Target) string {
	t.Helper()
	_, err := locate.Locate([]byte(content), target)
	if err == nil {
		t.Fatal("expected error")
	}
	var le *locate.Error
	if errors.As(err, &le) {
		return le.Code
	}
	return errs.CodeOf(err)
}

func jsonTarget(path string) model.Target {
	return model.Target{Fact: "app.version", File: "package.json", Format: model.FormatJSON, Path: path}
}

func TestJSONPath(t *testing.T) {
	cases := []struct {
		name    string
		content string
		path    string
		want    []string
	}{
		{"simple", `{"version": "2.4.0"}`, "version", []string{`"2.4.0"`}},
		{"nested", `{"app": {"version": "2.4.0"}}`, "app.version", []string{`"2.4.0"`}},
		{"json5", "{\n// c\napp: {versionName: '1.9.0',}, /* x */\n}", "app.versionName", []string{`'1.9.0'`}},
		{"selector name", `{"string": [{"name": "a", "value": "x"}, {"name": "api_base", "value": "https://a"}]}`, "string[api_base].value", []string{`"https://a"`}},
		{"selector index", `{"arr": [{"v": 1}, {"v": 2}]}`, "arr[#1].v", []string{`2`}},
		{"selector field", `{"arr": [{"k": "v", "name": "n1"}]}`, "arr[k=v].name", []string{`"n1"`}},
		{"multiline value", "{\"a\": \"x\\u0041\"}", "a", []string{`"x\u0041"`}},
		{"bom", "\xef\xbb\xbf{\"a\": 1}", "a", []string{`1`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := locateOne(t, tc.content, jsonTarget(tc.path))
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
	if got := locateOne(t, `{"string": ["a", "b"]}`, jsonTarget("string[b]")); len(got) != 1 || got[0] != `"b"` {
		t.Fatalf("string element selector = %v", got)
	}
}

func TestJSONPathBlocked(t *testing.T) {
	if code := locateErrCode(t, `{"a": {"b": 1}}`, jsonTarget("a.c")); code != locate.CodeMissing {
		t.Fatalf("missing code = %s", code)
	}
	if code := locateErrCode(t, `{"a": 1, "a": 2}`, jsonTarget("a")); code != locate.CodeAmbiguous {
		t.Fatalf("duplicate key code = %s", code)
	}
	// bare-name selector over array of objects without "name"
	target := jsonTarget("list[x]")
	target.Format = model.FormatJSON5
	if code := locateErrCode(t, `{"list": [{"id": "x"}]}`, target); code != errs.EConfig {
		t.Fatalf("missing name field code = %s", code)
	}
	if code := locateErrCode(t, `{"a": [1]}`, jsonTarget("a.b")); code != errs.EConfig {
		t.Fatalf("array pass-through code = %s", code)
	}
}

func TestValidatePath(t *testing.T) {
	valid := []string{"a", "a.b.c", "string[api_base].value", "arr[#2].x", "arr[k=v]", "a-b.c_d"}
	for _, p := range valid {
		if err := locate.ValidatePath(p); err != nil {
			t.Fatalf("ValidatePath(%q) = %v", p, err)
		}
	}
	invalid := []string{"", ".a", "a.", "a..b", "a[", "a[]", "a[x", "a[#x]", "a[x=]", "a]"}
	for _, p := range invalid {
		if err := locate.ValidatePath(p); err == nil {
			t.Fatalf("ValidatePath(%q) should fail", p)
		}
	}
}

func markerTarget(file, marker string) model.Target {
	return model.Target{Fact: "app.version", File: file, Format: model.FormatMarker, Marker: marker, MarkerSet: marker != ""}
}

func TestMarkerHTML(t *testing.T) {
	content := "# v\n<!--[app.version]-->1.9.0<!--[/app.version]-->\n<!--[app.version]--> 2.4.0 <!--[/app.version]-->\n"
	got := locateOne(t, content, markerTarget("README.md", ""))
	if len(got) != 2 || got[0] != "1.9.0" || got[1] != "2.4.0" {
		t.Fatalf("spans = %v", got)
	}
	if code := locateErrCode(t, "<!--[app.version]-->1.9.0\n", markerTarget("README.md", "")); code != locate.CodeAmbiguous {
		t.Fatalf("unpaired code = %s", code)
	}
	if code := locateErrCode(t, "no marker", markerTarget("README.md", "")); code != locate.CodeMissing {
		t.Fatalf("missing code = %s", code)
	}
	if code := locateErrCode(t, "<!--[a]--><!--[a]-->x<!--[/a]--><!--[/a]-->", markerTarget("README.md", "a")); code != locate.CodeAmbiguous {
		t.Fatalf("nested code = %s", code)
	}
}

func TestMarkerLine(t *testing.T) {
	content := "#!/bin/sh\n# [app.version] 1.9.0 [/app.version]\necho v\n"
	got := locateOne(t, content, markerTarget("scripts/release.sh", ""))
	if len(got) != 1 || got[0] != "1.9.0" {
		t.Fatalf("spans = %v", got)
	}
	if code := locateErrCode(t, "x\n", markerTarget("LICENSE.unknown", "")); code != errs.EFormat {
		t.Fatalf("unknown extension code = %s", code)
	}
}

func TestPattern(t *testing.T) {
	target := model.Target{Fact: "app.version", File: "LICENSE", Format: model.FormatPattern, Pattern: "Copyright (c) *"}
	got := locateOne(t, "MIT\nCopyright (c) 2020-2026 Globex\n", target)
	if len(got) != 1 || got[0] != "2020-2026 Globex" {
		t.Fatalf("spans = %v", got)
	}
	trailing := model.Target{Fact: "app.version", File: ".env", Format: model.FormatPattern, Pattern: "APP_VERSION=*"}
	got = locateOne(t, "APP_VERSION=1.9.0\nOTHER=1\n", trailing)
	if len(got) != 1 || got[0] != "1.9.0" {
		t.Fatalf("trailing spans = %v", got)
	}
	if code := locateErrCode(t, "a = 1\na = 1\n", model.Target{File: "x", Format: model.FormatPattern, Pattern: "a = *"}); code != locate.CodeAmbiguous {
		t.Fatalf("ambiguous code = %s", code)
	}
	if code := locateErrCode(t, "nothing", target); code != locate.CodeMissing {
		t.Fatalf("missing code = %s", code)
	}
	if code := locateErrCode(t, "x", model.Target{File: "x", Format: model.FormatPattern, Pattern: "a*b*"}); code != errs.EConfig {
		t.Fatalf("bad template code = %s", code)
	}
}

// TestMarkerStandaloneCommentOnly 验证 marker 行注释只接受独立注释行，
// 避免把代码字符串里的伪标记误判为受管位置。
func TestMarkerStandaloneCommentOnly(t *testing.T) {
	if code := locateErrCode(t, "x = \"# [app.version]1.0[/app.version]\"\n", markerTarget("demo.py", "")); code != locate.CodeMissing {
		t.Fatalf("字符串中的伪标记应为 missing，实际 %s", code)
	}
	if code := locateErrCode(t, "echo hi # [app.version]1.0[/app.version]\n", markerTarget("scripts/a.sh", "")); code != locate.CodeMissing {
		t.Fatalf("代码行尾注释中的标记应为 missing，实际 %s", code)
	}
	got := locateOne(t, "    # [app.version]1.9.0[/app.version]\n", markerTarget("scripts/a.sh", ""))
	if len(got) != 1 || got[0] != "1.9.0" {
		t.Fatalf("缩进的独立注释行应命中，实际 %v", got)
	}
}

// TestInlineLocator 验证 {facts.<key>:<value>} 内联标记的定位规则。
func TestInlineLocator(t *testing.T) {
	target := model.Target{Fact: "app.version", File: "NOTICE.md", Format: model.FormatInline}
	content := "版本 {facts.app.version:1.9.0}，空格 {facts.app.version: 1.9.0 }，" +
		"别的 {facts.other:2}，无冒号 {facts.app.version}"
	got := locateOne(t, content, target)
	if len(got) != 2 || got[0] != "1.9.0" || got[1] != "1.9.0" {
		t.Fatalf("inline spans = %v", got)
	}
	// 空值合法（事实为空字符串时用于占位）。
	if got := locateOne(t, "{facts.app.version:}", target); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty inline span = %v", got)
	}
	if code := locateErrCode(t, "没有标记", target); code != locate.CodeMissing {
		t.Fatalf("missing code = %s", code)
	}
	if code := locateErrCode(t, "{facts.app.version:1.0", target); code != locate.CodeAmbiguous {
		t.Fatalf("未闭合 code = %s", code)
	}
	if code := locateErrCode(t, "{facts.app.version:1\n.0}", target); code != locate.CodeAmbiguous {
		t.Fatalf("跨行 code = %s", code)
	}
}
