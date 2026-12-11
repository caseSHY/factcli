package config

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"facts/internal/locate"
	"facts/internal/model"
)

var (
	keyPattern   = regexp.MustCompile(`^[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`)
	jsonNumberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// Validate checks the whole configuration.
func Validate(c *Config) error {
	if c.Version != 1 {
		return errors.New("version 必须是整数 1")
	}
	if c.Facts == nil {
		return errors.New("缺少 facts 对象")
	}
	for key, v := range c.Facts {
		if err := ValidateKey(key); err != nil {
			return err
		}
		if err := ValidateValue(v); err != nil {
			return fmt.Errorf("facts.%s: %v", key, err)
		}
	}
	seen := make(map[string]bool, len(c.Targets))
	for i := range c.Targets {
		t := c.Targets[i]
		if err := ValidateTarget(c, t); err != nil {
			return fmt.Errorf("targets[%d]: %v", i, err)
		}
		key := t.File + "\x00" + t.SortLocator()
		if seen[key] {
			return fmt.Errorf("重复登记: %s#%s", t.File, t.Locator())
		}
		seen[key] = true
	}
	return nil
}

// ValidateKey checks a fact key.
func ValidateKey(key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("事实 key %q 不合法，必须匹配 ^[A-Za-z0-9]+(\\.[A-Za-z0-9]+)*$", key)
	}
	return nil
}

// ValidateValue checks a fact value.
func ValidateValue(v model.Value) error {
	switch v.Kind {
	case model.KindString:
		if strings.ContainsAny(v.Str, "\r\n") {
			return errors.New("值不得包含换行")
		}
		if looksLikeSecret(v.Str) {
			return errors.New("值形似密钥，拒绝写入仓库")
		}
	case model.KindNumber:
		if !jsonNumberRe.MatchString(v.Num) {
			return fmt.Errorf("数字字面量 %q 非法", v.Num)
		}
	case model.KindBool:
	default:
		return errors.New("值只能是 string / number / bool")
	}
	return nil
}

// ValidateTarget checks one target against the configuration.
func ValidateTarget(c *Config, t model.Target) error {
	if t.Fact == "" {
		return errors.New("缺少 fact")
	}
	if _, ok := c.Facts[t.Fact]; !ok {
		return fmt.Errorf("事实 %q 不存在", t.Fact)
	}
	if err := validateFilePath(t.File); err != nil {
		return err
	}
	switch t.Format {
	case model.FormatJSON, model.FormatJSON5:
		if t.Path == "" {
			return errors.New("json/json5 目标必须给 path")
		}
		if err := locate.ValidatePath(t.Path); err != nil {
			return fmt.Errorf("path %q 非法: %v", t.Path, err)
		}
		if t.Pattern != "" || t.MarkerSet {
			return errors.New("json/json5 目标不能带 pattern / marker 字段")
		}
	case model.FormatMarker:
		if t.Path != "" || t.Pattern != "" {
			return errors.New("marker 目标不能带 path / pattern 字段")
		}
		if err := validateMarkerName(t.MarkerName()); err != nil {
			return err
		}
	case model.FormatPattern:
		if t.Pattern == "" {
			return errors.New("pattern 目标必须给 pattern")
		}
		if strings.Count(t.Pattern, "*") != 1 {
			return errors.New("pattern 必须恰好包含一个 '*'")
		}
		if len(t.Pattern) > 256 {
			return errors.New("pattern 长度不得超过 256 字符")
		}
		if t.Path != "" || t.MarkerSet {
			return errors.New("pattern 目标不能带 path / marker 字段")
		}
	default:
		return fmt.Errorf("未知 format %q", t.Format)
	}
	if t.EncodeSet && t.Encode != model.EncodeJSON && t.Encode != model.EncodeRaw {
		return fmt.Errorf("未知 encode %q", t.Encode)
	}
	return nil
}

func validateFilePath(p string) error {
	if p == "" {
		return errors.New("缺少 file")
	}
	if strings.ContainsAny(p, "\\\x00\r\n") {
		return errors.New("file 必须是使用 '/' 分隔的相对路径")
	}
	if strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return errors.New("file 必须是仓库内相对路径")
	}
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.New("file 不能越出仓库根")
	}
	return nil
}

func validateMarkerName(name string) error {
	if name == "" {
		return errors.New("marker 名字不能为空")
	}
	if strings.ContainsAny(name, "[]\r\n") {
		return errors.New("marker 名字不能包含 '[' ']' 或换行")
	}
	return nil
}

// ValidNumberLiteral reports whether s is a JSON number literal.
func ValidNumberLiteral(s string) bool {
	return jsonNumberRe.MatchString(s)
}

// ParseBoolLiteral parses the literal values accepted by set --type boolean.
func ParseBoolLiteral(s string) (bool, error) {
	switch s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("boolean 值必须是 true 或 false")
}

// FormatNumberLiteral validates and normalizes a set --type number value.
func FormatNumberLiteral(s string) (string, error) {
	s = strings.TrimSpace(s)
	if _, err := strconv.ParseFloat(s, 64); err != nil || !jsonNumberRe.MatchString(s) {
		return "", fmt.Errorf("number 值 %q 非法", s)
	}
	return s, nil
}
