// Package config loads, validates, and canonically rewrites facts.json.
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
	"facts/internal/model"
)

// FileName is the single configuration file, always at the repository root.
const FileName = "facts.json"

// Config is the parsed facts.json.
type Config struct {
	Version int
	Facts   map[string]model.Value
	Targets []model.Target
}

// Path returns the configuration path for a repository root.
func Path(root string) string { return filepath.Join(root, FileName) }

// Load reads and validates root/facts.json.
func Load(root string) (*Config, error) {
	data, err := os.ReadFile(Path(root))
	if err != nil {
		return nil, errs.New(errs.EIO, "读取 facts.json 失败: %v", err)
	}
	return Parse(data)
}

// Clone returns a deep copy suitable for maintenance commands.
func (c *Config) Clone() *Config {
	cp := &Config{Version: c.Version, Facts: make(map[string]model.Value, len(c.Facts)), Targets: append([]model.Target(nil), c.Targets...)}
	for k, v := range c.Facts {
		cp.Facts[k] = v
	}
	return cp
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

// Parse decodes and validates configuration bytes.
func Parse(data []byte) (*Config, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	dec.DisallowUnknownFields()
	var raw rawConfig
	if err := dec.Decode(&raw); err != nil {
		return nil, errs.New(errs.EConfig, "facts.json 非法: %v", err)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	if raw.Version == nil {
		return nil, errs.New(errs.EConfig, "facts.json 缺少 version")
	}
	if n, err := raw.Version.Int64(); err != nil || n != 1 {
		return nil, errs.New(errs.EConfig, "version 必须是整数 1")
	}
	if raw.Facts == nil {
		return nil, errs.New(errs.EConfig, "facts.json 缺少 facts 对象")
	}
	c := &Config{Version: 1, Facts: make(map[string]model.Value, len(*raw.Facts))}
	for key, rawValue := range *raw.Facts {
		v, err := parseValue(rawValue)
		if err != nil {
			return nil, errs.New(errs.EConfig, "facts.%s: %v", key, err)
		}
		c.Facts[key] = v
	}
	for i, rt := range raw.Targets {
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
		if err := ValidateTarget(c, t); err != nil {
			return nil, errs.New(errs.EConfig, "targets[%d]: %v", i, err)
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
			return errs.New(errs.EConfig, "facts.json 之后存在多余内容")
		}
		return errs.New(errs.EConfig, "facts.json 非法: %v", err)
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
