package json5_test

import (
	"strings"
	"testing"

	"github.com/caseSHY/factcli/internal/json5"
)

func TestNormalizeJSON5(t *testing.T) {
	src := "\xef\xbb\xbf// header\n" + `{
  // facts section
  version: 1,
  facts: {
    'app.version': '2.4.0',
    build.retries: 0x10,
    build.count: 1_000,
    feature.newHome: true,
  },
  targets: [
    { fact: 'app.version', file: "package.json", format: 'json', path: 'version', },
  ],
}`
	got, err := json5.Normalize([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"version":1,"facts":{"app.version":"2.4.0","build.retries":16,"build.count":1000,"feature.newHome":true},` +
		`"targets":[{"fact":"app.version","file":"package.json","format":"json","path":"version"}]}`
	if string(got) != want {
		t.Fatalf("normalize:\n got %s\nwant %s", got, want)
	}
}

func TestNormalizeNumbers(t *testing.T) {
	cases := map[string]string{
		"{a:+3}":        `{"a":3}`,
		"{a:-0x10}":     `{"a":-16}`,
		"{a:.5}":        `{"a":0.5}`,
		"{a:5.}":        `{"a":5.0}`,
		"{a:1e3}":       `{"a":1e3}`,
		"{a:1_000}":     `{"a":1000}`,
		"{a:-0}":        `{"a":-0}`,
		`{a:"x\u0041"}`: `{"a":"xA"}`,
		`{a:"\x41"}`:    `{"a":"A"}`,
	}
	for in, want := range cases {
		got, err := json5.Normalize([]byte(in))
		if err != nil {
			t.Fatalf("Normalize(%q): %v", in, err)
		}
		if string(got) != want {
			t.Fatalf("Normalize(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestNormalizeRejects(t *testing.T) {
	bad := []string{
		`{a:1, a:2}`,
		`{"a": Infinity}`,
		`{"a": NaN}`,
		`{"a": 1} extra`,
		`{"a": "unterminated}`,
		`{a 1}`,
		`{"a": 01}`,
		`{"a": --1}`,
		`{"a": +-1}`,
		`--0`,
	}
	for _, src := range bad {
		if _, err := json5.Normalize([]byte(src)); err == nil {
			t.Fatalf("Normalize(%q) should fail", src)
		}
	}
}

func TestReadString(t *testing.T) {
	src := []byte(`'a\n\u0041\x41\''`)
	got, end, err := json5.ReadString(src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got != "a\nAA'" || end != len(src) {
		t.Fatalf("ReadString = %q, %d", got, end)
	}
	pair := []byte(`"\uD83D\uDE00"`)
	got, _, err = json5.ReadString(pair, 0)
	if err != nil || got != "😀" {
		t.Fatalf("surrogate pair = %q, %v", got, err)
	}
	if _, _, err := json5.ReadString([]byte(`"x`), 0); err == nil {
		t.Fatal("unterminated string should fail")
	}
}

func TestKeyEqual(t *testing.T) {
	cases := []struct {
		raw  string
		key  string
		want bool
	}{
		{`"app.version"`, "app.version", true},
		{`'app.version'`, "app.version", true},
		{`app.version`, "app.version", true},
		{`"app\u002Eversion"`, "app.version", true},
		{`"app.version"`, "other", false},
		{`app.versions`, "app.version", false},
	}
	for _, tc := range cases {
		if got := json5.KeyEqual([]byte(tc.raw), tc.key); got != tc.want {
			t.Fatalf("KeyEqual(%s, %s) = %v", tc.raw, tc.key, got)
		}
	}
}

func TestWalkObjectAndArray(t *testing.T) {
	src := []byte(`/* c */ { a: {b: 1}, c: "x", d: [1, 2], }`)
	end, err := json5.WalkObject(src, json5.SkipTrivia(src, 0), func(m json5.Member) error {
		key, err := json5.DecodeKey(m.KeyRaw)
		if err != nil {
			return err
		}
		want := map[string]string{"a": "{b: 1}", "c": `"x"`, "d": "[1, 2]"}[key]
		if string(src[m.Value.Start:m.Value.End]) != want {
			t.Fatalf("member %s value = %q, want %q", key, src[m.Value.Start:m.Value.End], want)
		}
		if m.KeyStart >= m.KeyEnd {
			t.Fatalf("bad key span for %s", key)
		}
		return nil
	})
	if err != nil || end != len(src) {
		t.Fatalf("WalkObject end = %d, err = %v", end, err)
	}
	arr := []byte(`[1, {x: 2}, 'y']`)
	var count int
	if _, err := json5.WalkArray(arr, 0, func(el json5.Span) error {
		count++
		return nil
	}); err != nil || count != 3 {
		t.Fatalf("WalkArray count = %d, err = %v", count, err)
	}
}

func TestSkipTriviaAndScanValue(t *testing.T) {
	src := []byte("/*a*/ // b\n {x: 1}")
	i := json5.SkipTrivia(src, 0)
	if src[i] != '{' {
		t.Fatalf("SkipTrivia stopped at %q", src[i])
	}
	val := []byte("  /*c*/ [1, {a: 2}] // tail")
	end, err := json5.ScanValue(val, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(val[:end])); got != "/*c*/ [1, {a: 2}]" {
		t.Fatalf("ScanValue = %q", got)
	}
	if got := strings.TrimSpace(string(val[end:])); got != "// tail" {
		t.Fatalf("ScanValue end points at %q", got)
	}
}

// TestCheckDuplicateKeys 验证严格 JSON 快速路径的重复 key 检测。
func TestCheckDuplicateKeys(t *testing.T) {
	bad := []string{
		`{"a":1,"a":2}`,
		`{"x":{"a":1,"a":2}}`,
		`[{"a":1,"a":2}]`,
		`{"a":{"b":1},"a":{"b":2}}`,
	}
	for _, src := range bad {
		if err := json5.CheckDuplicateKeys([]byte(src)); err == nil {
			t.Fatalf("CheckDuplicateKeys(%q) 应报重复 key", src)
		}
	}
	good := `{"a":1,"b":{"c":2,"d":3},"e":[1,{"f":4}]}`
	if err := json5.CheckDuplicateKeys([]byte(good)); err != nil {
		t.Fatalf("合法 JSON 不应报错: %v", err)
	}
}
