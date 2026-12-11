// Package config loads, validates, and canonically rewrites the facts file.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"facts/internal/errs"
	"facts/internal/json5"
	"facts/internal/model"
)

// CandidateNames are the recognized facts filenames, in discovery order.
var CandidateNames = []string{"facts.json5", "facts.json"}

// DefaultName is the preferred (JSON5) facts filename.
const DefaultName = "facts.json5"

// Config is the parsed facts file.
type Config struct {
	Version int
	Facts   map[string]model.Value
	Targets []model.Target
}

// Clone returns a deep copy suitable for maintenance commands.
func (c *Config) Clone() *Config {
	cp := &Config{Version: c.Version, Facts: make(map[string]model.Value, len(c.Facts)), Targets: append([]model.Target(nil), c.Targets...)}
	for k, v := range c.Facts {
		cp.Facts[k] = v
	}
	return cp
}

// LoadFile reads and validates one facts file. The file may be JSON5:
// comments, unquoted keys, single quotes and trailing commas are accepted.
func LoadFile(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.New(errs.EIO, "读取 %s 失败: %v", path, err)
	}
	c, err := Parse(data)
	if err != nil {
		var ee *errs.Error
		if errors.As(err, &ee) {
			return nil, errs.New(ee.Code, "%s: %s", path, ee.Msg)
		}
		return nil, err
	}
	return c, nil
}

// Find walks up from startDir looking for the first facts file.
func Find(startDir string) (string, bool) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	for {
		for _, name := range CandidateNames {
			path := filepath.Join(dir, name)
			if st, err := os.Stat(path); err == nil && !st.IsDir() {
				return path, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

type rawConfig struct {
	Version *json.Number                `json:"version"`
	Facts   *map[string]json.RawMessage `json:"facts"`
	Targets []rawTarget                 `json:"targets"`
}

type rawTarget struct {
	Fact    string  `json:"fact"`
	File    string  `json:"file"`
	Format  string  `json:"format"`
	Path    *string `json:"path"`
	Marker  *string `json:"marker"`
	Pattern *string `json:"pattern"`
	Encode  *string `json:"encode"`
}

// Parse normalizes JSON5 to strict JSON, then decodes and validates it.
func Parse(data []byte) (*Config, error) {
	// Strict JSON (including our own canonical output) skips the JSON5
	// normalization pass entirely.
	normalized := data
	if !json.Valid(data) {
		var err error
		normalized, err = json5.Normalize(data)
		if err != nil {
			return nil, errs.New(errs.EConfig, "facts 配置非法: %v", err)
		}
	}
	dec := json.NewDecoder(bytes.NewReader(normalized))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var raw rawConfig
	if err := dec.Decode(&raw); err != nil {
		return nil, errs.New(errs.EConfig, "facts 配置非法: %v", err)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	if raw.Version == nil {
		return nil, errs.New(errs.EConfig, "facts 配置缺少 version")
	}
	if n, err := raw.Version.Int64(); err != nil || n != 1 {
		return nil, errs.New(errs.EConfig, "version 必须是整数 1")
	}
	if raw.Facts == nil {
		return nil, errs.New(errs.EConfig, "facts 配置缺少 facts 对象")
	}
	c := &Config{Version: 1, Facts: make(map[string]model.Value, len(*raw.Facts))}
	for key, rawValue := range *raw.Facts {
		v, err := parseValue(rawValue)
		if err != nil {
			return nil, errs.New(errs.EConfig, "facts.%s: %v", key, err)
		}
		c.Facts[key] = v
	}
	for _, rt := range raw.Targets {
		t := model.Target{
			Fact: rt.Fact, File: rt.File, Format: rt.Format,
			MarkerSet: rt.Marker != nil, EncodeSet: rt.Encode != nil,
		}
		if rt.Path != nil {
			t.Path = *rt.Path
		}
		if rt.Marker != nil {
			t.Marker = *rt.Marker
		}
		if rt.Pattern != nil {
			t.Pattern = *rt.Pattern
		}
		if rt.Encode != nil {
			t.Encode = *rt.Encode
		}
		c.Targets = append(c.Targets, t)
	}
	if err := Validate(c); err != nil {
		return nil, errs.New(errs.EConfig, "%v", err)
	}
	return c, nil
}

func ensureEOF(dec *json.Decoder) error {
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errs.New(errs.EConfig, "facts 配置之后存在多余内容")
		}
		return errs.New(errs.EConfig, "facts 配置非法: %v", err)
	}
	return nil
}

func parseValue(raw json.RawMessage) (model.Value, error) {
	trim := bytes.TrimSpace(raw)
	if len(trim) == 0 {
		return model.Value{}, errors.New("值为空")
	}
	switch trim[0] {
	case '"':
		var s string
		if err := json.Unmarshal(trim, &s); err != nil {
			return model.Value{}, err
		}
		v := model.String(s)
		if err := ValidateValue(v); err != nil {
			return model.Value{}, err
		}
		return v, nil
	case 't', 'f':
		var b bool
		if err := json.Unmarshal(trim, &b); err != nil {
			return model.Value{}, err
		}
		return model.Boolean(b), nil
	default:
		var n json.Number
		if err := json.Unmarshal(trim, &n); err != nil {
			return model.Value{}, errors.New("值只能是 string / number / bool")
		}
		v := model.Number(n.String())
		if err := ValidateValue(v); err != nil {
			return model.Value{}, err
		}
		return v, nil
	}
}

func looksLikeSecret(s string) bool {
	for _, p := range []string{"AKIA", "ghp_", "gho_", "sk-"} {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return strings.Contains(s, "-----BEGIN ") && strings.Contains(s, "PRIVATE KEY-----")
}
