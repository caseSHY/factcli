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
	// keyPattern 约束事实 key：字母数字段用 '.' 连接，且每段非空。
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9]+(\.[A-Za-z0-9]+)*$`)
	// jsonNumberRe 是严格 JSON 数字字面量：不允许前导 '+'、下划线与十六进制。
	jsonNumberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// Validate 校验整份配置：版本、事实表、目标清单，以及登记项是否重复。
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
	// 同一文件 + 同一 locator 只能登记一次；重复登记会让 sync 对同一区间
	// 写两次，也可能出现两条互相矛盾的登记。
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

// ValidateKey 校验事实 key 的语法。
func ValidateKey(key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("事实 key %q 不合法，必须匹配 ^[A-Za-z0-9]+(\\.[A-Za-z0-9]+)*$", key)
	}
	return nil
}

// ValidateValue 校验事实值：字符串不得含换行、控制字符或疑似密钥，
// 数字必须是严格 JSON 数字字面量。
func ValidateValue(v model.Value) error {
	switch v.Kind {
	case model.KindString:
		if strings.ContainsAny(v.Str, "\r\n") {
			return errors.New("值不得包含换行")
		}
		// 控制字符在 raw 编码下会原样写入目标文件，可能破坏文件文本结构；
		// 统一在配置层拒绝（JSON 编码虽可转义，但 raw 无法安全表达）。
		for _, r := range v.Str {
			if r < 0x20 || r == 0x7f {
				return errors.New("值不得包含控制字符")
			}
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

// ValidateTarget 校验单个目标与配置的一致性：事实存在、文件路径安全、
// 格式与 path/marker/pattern 字段组合合法。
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
		name := t.MarkerName()
		if err := validateMarkerName(name); err != nil {
			return err
		}
		// marker 值中不能包含闭合标记，否则 append/写入会制造“标记不成对”的坏文件。
		if v, ok := c.Facts[t.Fact]; ok && v.Kind == model.KindString && strings.Contains(v.Str, "[/"+name+"]") {
			return fmt.Errorf("事实值包含标记闭合符 [/%s]，会破坏 marker 语法", name)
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
	case model.FormatInline:
		if t.Path != "" || t.Pattern != "" || t.MarkerSet {
			return errors.New("inline 目标不能带 path / pattern / marker 字段")
		}
		if t.EncodeSet && t.Encode != model.EncodeRaw {
			return errors.New("inline 目标只支持 encode raw")
		}
		// inline 的 value 以 '}' 结束；事实值本身不能包含 '}'。
		if v, ok := c.Facts[t.Fact]; ok && v.Kind == model.KindString && strings.Contains(v.Str, "}") {
			return fmt.Errorf("事实值包含 '}'，不能用于 inline 标记")
		}
	default:
		return fmt.Errorf("未知 format %q", t.Format)
	}
	if t.EncodeSet && t.Encode != model.EncodeJSON && t.Encode != model.EncodeRaw {
		return fmt.Errorf("未知 encode %q", t.Encode)
	}
	return nil
}

// validateFilePath 校验 file 是仓库内、用 '/' 分隔的安全相对路径。
func validateFilePath(p string) error {
	if p == "" {
		return errors.New("缺少 file")
	}
	if strings.ContainsAny(p, "\\\x00\r\n") {
		return errors.New("file 必须是使用 '/' 分隔的相对路径")
	}
	// 拒绝绝对路径：Unix 的 '/' 前缀与 Windows 盘符（如 C:）都不允许。
	if strings.HasPrefix(p, "/") || (len(p) > 1 && p[1] == ':') {
		return errors.New("file 必须是仓库内相对路径")
	}
	// path.Clean 后仍要防越界（如 "a/../../b" 会被归一化到仓库外）。
	clean := path.Clean(p)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return errors.New("file 不能越出仓库根")
	}
	return nil
}

// validateMarkerName 校验 marker 名不含会破坏标记语法的字符。
func validateMarkerName(name string) error {
	if name == "" {
		return errors.New("marker 名字不能为空")
	}
	if strings.ContainsAny(name, "[]\r\n") {
		return errors.New("marker 名字不能包含 '[' ']' 或换行")
	}
	return nil
}

// ValidNumberLiteral 报告 s 是否为严格 JSON 数字字面量。
func ValidNumberLiteral(s string) bool {
	return jsonNumberRe.MatchString(s)
}

// ParseBoolLiteral 解析 set --type boolean 接受的字面量。
func ParseBoolLiteral(s string) (bool, error) {
	switch s {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("boolean 值必须是 true 或 false")
}

// FormatNumberLiteral 校验并原样规范 set --type number 的输入值。
func FormatNumberLiteral(s string) (string, error) {
	s = strings.TrimSpace(s)
	// 双保险：ParseFloat 拒绝超出浮点范围的字面量，正则保证语法符合严格 JSON。
	if _, err := strconv.ParseFloat(s, 64); err != nil || !jsonNumberRe.MatchString(s) {
		return "", fmt.Errorf("number 值 %q 非法", s)
	}
	return s, nil
}
