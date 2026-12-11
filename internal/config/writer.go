package config

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"strconv"
	"strings"

	"facts/internal/errs"
	"facts/internal/model"
	"facts/internal/write"
)

// MarshalCanonical renders cfg in the canonical form: facts sorted by key,
// targets sorted by (file, fact, locator), two-space indent, LF, final newline.
func MarshalCanonical(c *Config) []byte {
	var b bytes.Buffer
	b.WriteString("{\n  \"version\": 1,\n  \"facts\": {")
	keys := make([]string, 0, len(c.Facts))
	for k := range c.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		b.WriteByte('\n')
		for i, k := range keys {
			b.WriteString("    ")
			b.WriteString(quote(k))
			b.WriteString(": ")
			b.WriteString(factLiteral(c.Facts[k]))
			if i < len(keys)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ")
	}
	b.WriteString("},\n  \"targets\": [")
	targets := append([]model.Target(nil), c.Targets...)
	sort.Slice(targets, func(i, j int) bool {
		a, b := targets[i], targets[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Fact != b.Fact {
			return a.Fact < b.Fact
		}
		return a.SortLocator() < b.SortLocator()
	})
	if len(targets) > 0 {
		b.WriteByte('\n')
		for i, t := range targets {
			b.WriteString("    ")
			b.WriteString(targetJSON(t))
			if i < len(targets)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ")
	}
	b.WriteString("]\n}\n")
	return b.Bytes()
}

func quote(s string) string {
	q, _ := json.Marshal(s)
	return string(q)
}

func factLiteral(v model.Value) string {
	switch v.Kind {
	case model.KindString:
		return quote(v.Str)
	case model.KindNumber:
		return v.Num
	default:
		return strconv.FormatBool(v.Bool)
	}
}

func targetJSON(t model.Target) string {
	var b strings.Builder
	b.WriteString("{ \"fact\": " + quote(t.Fact) + ", \"file\": " + quote(t.File) + ", \"format\": " + quote(t.Format))
	if t.Path != "" {
		b.WriteString(", \"path\": " + quote(t.Path))
	}
	if t.Pattern != "" {
		b.WriteString(", \"pattern\": " + quote(t.Pattern))
	}
	if t.Marker != "" || t.MarkerSet {
		b.WriteString(", \"marker\": " + quote(t.MarkerName()))
	}
	if t.Encode != "" || t.EncodeSet {
		b.WriteString(", \"encode\": " + quote(t.EncodeKind()))
	}
	b.WriteString(" }")
	return b.String()
}

// SaveFile validates cfg, then writes the canonical form to root/facts.json.
// It reports whether the file actually changed.
func SaveFile(root string, c *Config) (bool, error) {
	if err := Validate(c); err != nil {
		return false, errs.New(errs.EConfig, "%v", err)
	}
	next := MarshalCanonical(c)
	p := Path(root)
	old, err := os.ReadFile(p)
	if err != nil && !os.IsNotExist(err) {
		return false, errs.New(errs.EIO, "读取 facts.json 失败: %v", err)
	}
	if bytes.Equal(old, next) {
		return false, nil
	}
	if err := write.WriteFileAtomic(p, next, write.ModeOf(p)); err != nil {
		return false, errs.New(errs.EIO, "写入 facts.json 失败: %v", err)
	}
	return true, nil
}

// Diff renders the pending change between the current file and cfg, for --dry-run.
func Diff(root string, c *Config) (string, error) {
	old, err := os.ReadFile(Path(root))
	if err != nil && !os.IsNotExist(err) {
		return "", errs.New(errs.EIO, "读取 facts.json 失败: %v", err)
	}
	return LineDiff(string(old), string(MarshalCanonical(c))), nil
}

// LineDiff is a deterministic, minimal-ish line diff: common prefix and suffix
// lines are elided, changed lines are shown with -/+ prefixes.
func LineDiff(old, next string) string {
	if old == next {
		return ""
	}
	split := func(s string) []string {
		lines := strings.Split(s, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		return lines
	}
	a, b := split(old), split(next)
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out strings.Builder
	out.WriteString("--- facts.json\n+++ facts.json\n")
	for _, line := range a[pre : len(a)-suf] {
		out.WriteString("- " + line + "\n")
	}
	for _, line := range b[pre : len(b)-suf] {
		out.WriteString("+ " + line + "\n")
	}
	return out.String()
}
