package config_test

import (
	"strings"
	"testing"

	"facts/internal/config"
	"facts/internal/model"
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
		"marker bad name":   `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"marker","marker":"a]b"}]}`,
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
