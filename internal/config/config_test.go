package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caseSHY/factcli/internal/config"
	"github.com/caseSHY/factcli/internal/model"
)

func parse(t *testing.T, src string) (*config.Config, error) {
	t.Helper()
	return config.Parse([]byte(src))
}

const base = `{"version":1,"facts":{"app.version":"2.4.0"},"targets":[{"fact":"app.version","file":"package.json","format":"json","path":"version"}]}`

func TestParseValid(t *testing.T) {
	c, err := parse(t, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Facts) != 1 || len(c.Targets) != 1 {
		t.Fatalf("parsed %+v", c)
	}
	if c.Targets[0].EncodeKind() != model.EncodeJSON {
		t.Fatalf("default encode = %s", c.Targets[0].EncodeKind())
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]string{
		"missing version":   `{"facts":{}}`,
		"wrong version":     `{"version":2,"facts":{}}`,
		"missing facts":     `{"version":1}`,
		"bad key":           `{"version":1,"facts":{"App Version":"x"}}`,
		"secret":            `{"version":1,"facts":{"app.version":"ghp_abcdef"}}`,
		"null value":        `{"version":1,"facts":{"a":null}}`,
		"array value":       `{"version":1,"facts":{"a":[1]}}`,
		"newline value":     "{\"version\":1,\"facts\":{\"a\":\"x\\ny\"}}",
		"unknown field":     `{"version":1,"facts":{},"extra":1}`,
		"target unknown f":  `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"x","z":1}]}`,
		"target missing f":  `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"b","file":"f","format":"json","path":"x"}]}`,
		"json without path": `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json"}]}`,
		"path escape":       `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"../f","format":"json","path":"x"}]}`,
		"abs path":          `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"/tmp/f","format":"json","path":"x"}]}`,
		"bad path":          `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"a["}]}`,
		"bad format":        `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"yaml","path":"x"}]}`,
		"old marker field":  `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","marker":"a"}]}`,
		"pattern two stars": `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"pattern","pattern":"a*b*"}]}`,
		"pattern missing":   `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"pattern"}]}`,
		"unknown format":    `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"xml","path":"x"}]}`,
		"bad encode":        `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"x","encode":"hex"}]}`,
		"duplicate target":  `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"x"},{"fact":"a","file":"f","format":"json","path":"x"}]}`,
	}
	for name, src := range cases {
		if _, err := parse(t, src); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
}

func TestCanonicalForm(t *testing.T) {
	c, err := parse(t, `{"version":1,"facts":{"b.x":"2","a.y":3},"targets":[{"fact":"b.x","file":"z.json","format":"json","path":"q"},{"fact":"a.y","file":"a.json","format":"json","path":"p"}]}`)
	if err != nil {
		t.Fatal(err)
	}
	got := string(config.MarshalCanonical(c))
	want := `{
  "version": 1,
  "facts": {
    "a.y": 3,
    "b.x": "2"
  },
  "targets": [
    { "fact": "a.y", "file": "a.json", "format": "json", "path": "p" },
    { "fact": "b.x", "file": "z.json", "format": "json", "path": "q" }
  ]
}
`
	if got != want {
		t.Fatalf("canonical form:\n%s\nwant:\n%s", got, want)
	}
	again, err := config.Parse([]byte(got))
	if err != nil {
		t.Fatalf("canonical form must parse: %v", err)
	}
	if string(config.MarshalCanonical(again)) != got {
		t.Fatal("canonical form is not a fixed point")
	}
}

func TestValidateValue(t *testing.T) {
	if err := config.ValidateValue(model.String("hello")); err != nil {
		t.Fatal(err)
	}
	if err := config.ValidateValue(model.String("line\nbreak")); err == nil {
		t.Fatal("newline should fail")
	}
	if !config.ValidNumberLiteral("1.5e-3") || config.ValidNumberLiteral("1_000") || config.ValidNumberLiteral("0x10") {
		t.Fatal("number literal validation wrong")
	}
	if !strings.Contains(string(config.MarshalCanonical(&config.Config{Version: 1, Facts: map[string]model.Value{}})), `"facts": {}`) {
		t.Fatal("empty facts should render as {}")
	}
}

func TestParseJSON5(t *testing.T) {
	src := `// factcli facts file (JSON5)
{
  version: 1, // schema version
  facts: {
    'app.version': "2.4.0",
    build.retries: 0x10,
    feature.newHome: true,
  },
  targets: [
    { fact: 'app.version', file: 'package.json', format: 'json', path: 'version', },
    // inline target
    { fact: 'app.version', file: 'README.md', format: 'inline', },
  ],
}`
	c, err := parse(t, src)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Facts) != 3 || len(c.Targets) != 2 {
		t.Fatalf("parsed %+v", c)
	}
	if got := c.Facts["build.retries"].Num; got != "16" {
		t.Fatalf("hex number normalized to %q, want 16", got)
	}
	if c.Targets[1].Format != model.FormatInline {
		t.Fatalf("format = %q", c.Targets[1].Format)
	}
}

func TestParseJSON5Rejects(t *testing.T) {
	cases := map[string]string{
		"comment only":     `// nothing here`,
		"duplicate key":    `{version:1, facts:{a:"x", a:"y"}}`,
		"Infinity":         `{version:1, facts:{a: Infinity}}`,
		"bad string quote": `{version:1, facts:{a:'x}}`,
		"trailing junk":    `{version:1, facts:{}} extra`,
	}
	for name, src := range cases {
		if _, err := parse(t, src); err == nil {
			t.Fatalf("%s: expected error", name)
		}
	}
}

func TestFindFactsFile(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := config.Find(nested); ok {
		t.Fatal("expected no facts file")
	}
	jsonPath := filepath.Join(root, "facts.json")
	if err := os.WriteFile(jsonPath, []byte(`{"version":1,"facts":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := config.Find(nested); !ok || got != jsonPath {
		t.Fatalf("Find = %q, %v; want %q", got, ok, jsonPath)
	}
	json5Path := filepath.Join(root, "facts.json5")
	if err := os.WriteFile(json5Path, []byte(`{version:1, facts:{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := config.Find(nested); !ok || got != json5Path {
		t.Fatalf("Find should prefer facts.json5, got %q", got)
	}
	if _, err := config.LoadFile(filepath.Join(root, "missing.json5")); err == nil {
		t.Fatal("LoadFile missing should fail")
	}
}

// TestParseDuplicateStrictJSON 验证严格 JSON 配置与 JSON5 配置都拒绝重复 key。
func TestParseDuplicateStrictJSON(t *testing.T) {
	if _, err := parse(t, `{"version":1,"facts":{"a":"x","a":"y"}}`); err == nil {
		t.Fatal("严格 JSON 重复 key 应报 E_CONFIG")
	}
	if _, err := parse(t, `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"x","path":"y"}]}`); err == nil {
		t.Fatal("target 内重复字段应报 E_CONFIG")
	}
}

// TestValidateValueRejectsControlChars 验证事实值不允许控制字符。
func TestValidateValueRejectsControlChars(t *testing.T) {
	if err := config.ValidateValue(model.String("a\x01b")); err == nil {
		t.Fatal("控制字符应被拒绝")
	}
	if err := config.ValidateValue(model.String("正常值 #/[]")); err != nil {
		t.Fatalf("普通字符不应被拒绝: %v", err)
	}
}

// TestLockExclusive 验证配置文件进程锁的互斥与释放。
func TestLockExclusive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "facts.json5")
	l1, err := config.Acquire(path, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := config.Acquire(path, 80*time.Millisecond); err == nil {
		t.Fatal("锁被占用时第二次 Acquire 应失败")
	}
	l1.Release()
	l2, err := config.Acquire(path, time.Second)
	if err != nil {
		t.Fatalf("释放后应能重新获取锁: %v", err)
	}
	l2.Release()
}

// TestInlineTargetValidation 验证 inline 目标的字段与值限制。
func TestInlineTargetValidation(t *testing.T) {
	base := `{"version":1,"facts":{"app.version":"2.4.0"},"targets":[{"fact":"app.version","file":"NOTICE.md","format":"inline"}]}`
	if _, err := parse(t, base); err != nil {
		t.Fatalf("合法 inline 目标被拒绝: %v", err)
	}
	bad := []string{
		// inline 不允许 path/pattern；旧 marker 字段已移除，出现即未知字段错误
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","path":"x"}]}`,
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","pattern":"x*"}]}`,
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","marker":"m"}]}`,
		// inline 只支持 raw 编码
		`{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","encode":"json"}]}`,
		// 事实值不能包含 '}'（会破坏 token 边界）
		`{"version":1,"facts":{"a":"x}y"},"targets":[{"fact":"a","file":"f.md","format":"inline"}]}`,
	}
	for _, src := range bad {
		if _, err := parse(t, src); err == nil {
			t.Fatalf("非法 inline 配置未拒绝: %s", src)
		}
	}
}

// TestSaveRejectsExternalEdit 验证读取后被外部修改的事实文件不会被覆盖。
func TestSaveRejectsExternalEdit(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "facts.json5")
	if err := os.WriteFile(path, []byte(`{"version":1,"facts":{"a":"1"},"targets":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := config.LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next := c.Clone()
	next.Facts["a"] = model.String("2")
	// 模拟外部编辑（内容变化但仍是合法配置）。
	if err := os.WriteFile(path, []byte(`{"version":1,"facts":{"a":"9"},"targets":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := config.SaveFile(path, next); err == nil || !strings.Contains(err.Error(), "外部修改") {
		t.Fatalf("期望外部编辑保护，实际 %v", err)
	}
	if got, _ := os.ReadFile(path); !strings.Contains(string(got), `"a":"9"`) {
		t.Fatalf("外部编辑被覆盖: %s", got)
	}
}
