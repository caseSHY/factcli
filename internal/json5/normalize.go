// 本文件负责 JSON5 归一化为严格 JSON，以及重复 key 检查。
package json5

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
)

// CheckDuplicateKeys 检查 JSON/JSON5 文本中是否存在重复的对象 key。
//
// 严格 JSON 本身允许重复 key（解析时静默 last-wins），这会掩盖配置歧义；
// 因此 config 的严格 JSON 快速路径也调用本函数，保证与 Normalize 的
// 重复 key 拒绝语义完全一致。
func CheckDuplicateKeys(data []byte) error {
	i := SkipTrivia(data, BOMLen(data))
	end, err := checkValueKeys(data, i)
	if err != nil {
		return err
	}
	if SkipTrivia(data, end) != len(data) {
		return syntax("值之后存在多余内容")
	}
	return nil
}

// checkValueKeys 递归遍历值并检查每一层对象的重复 key。
func checkValueKeys(c []byte, i int) (int, error) {
	i = SkipTrivia(c, i)
	if i >= len(c) {
		return 0, syntax("文件意外结束")
	}
	switch c[i] {
	case '{':
		var seen []string
		var seenSet map[string]struct{}
		return WalkObject(c, i, func(m Member) error {
			key, err := DecodeKey(m.KeyRaw)
			if err != nil {
				return err
			}
			if duplicateKey(&seen, &seenSet, key) {
				return syntax("重复 key %q", key)
			}
			_, err = checkValueKeys(c, m.Value.Start)
			return err
		})
	case '[':
		return WalkArray(c, i, func(el Span) error {
			_, err := checkValueKeys(c, el.Start)
			return err
		})
	case '"', '\'':
		return scanStringRaw(c, i)
	default:
		return ScanPrimitive(c, i)
	}
}

// Normalize 把 JSON5 归一化为严格 JSON：去掉注释、给 key 加引号、
// 重新转义字符串、规范化数字，并拒绝重复 key。
//
// 这里采用“重写而不是搬运”：输出由识别出的值重新序列化，因此配置加载方
// 看到的一定是合法严格 JSON；重复 key 在归一化阶段即报错，避免 last-wins。
func Normalize(data []byte) ([]byte, error) {
	i := SkipTrivia(data, BOMLen(data))
	var out bytes.Buffer
	out.Grow(len(data) + len(data)/8 + 16)
	end, err := writeValue(data, i, &out)
	if err != nil {
		return nil, err
	}
	if SkipTrivia(data, end) != len(data) {
		return nil, syntax("值之后存在多余内容")
	}
	return out.Bytes(), nil
}

// writeValue 把 i 处的 JSON5 值递归写成严格 JSON 并追加到 out，返回结束偏移。
func writeValue(c []byte, i int, out *bytes.Buffer) (int, error) {
	i = SkipTrivia(c, i)
	if i >= len(c) {
		return 0, syntax("文件意外结束")
	}
	switch ch := c[i]; {
	case ch == '{':
		out.WriteByte('{')
		first := true
		var seen []string
		seenSet := map[string]struct{}(nil)
		end, err := WalkObject(c, i, func(m Member) error {
			key, err := DecodeKey(m.KeyRaw)
			if err != nil {
				return err
			}
			if duplicateKey(&seen, &seenSet, key) {
				return syntax("重复 key %q", key)
			}
			if !first {
				out.WriteByte(',')
			}
			first = false
			writeJSONString(out, key)
			out.WriteByte(':')
			_, err = writeValue(c, m.Value.Start, out)
			return err
		})
		if err != nil {
			return 0, err
		}
		out.WriteByte('}')
		return end, nil
	case ch == '[':
		out.WriteByte('[')
		first := true
		end, err := WalkArray(c, i, func(el Span) error {
			if !first {
				out.WriteByte(',')
			}
			first = false
			_, err := writeValue(c, el.Start, out)
			return err
		})
		if err != nil {
			return 0, err
		}
		out.WriteByte(']')
		return end, nil
	case ch == '"' || ch == '\'':
		s, end, err := ReadString(c, i)
		if err != nil {
			return 0, err
		}
		writeJSONString(out, s)
		return end, nil
	default:
		end, err := ScanPrimitive(c, i)
		if err != nil {
			return 0, err
		}
		lit, err := normalizePrimitive(c[i:end])
		if err != nil {
			return 0, err
		}
		out.Write(lit)
		return end, nil
	}
}

// writeJSONString 把已解码字符串写成 JSON 字符串字面量。
// 含控制字符、引号或反斜杠时回退到 encoding/json，保证转义正确。
func writeJSONString(out *bytes.Buffer, s string) {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c == '"' || c == '\\' {
			quoted, _ := json.Marshal(s)
			out.Write(quoted)
			return
		}
	}
	out.WriteByte('"')
	out.WriteString(s)
	out.WriteByte('"')
}

// duplicateKey 记录 key，并报告它是否已经出现过。
//
// 小对象用切片线性扫描即可；键数超过阈值后才升级为 map，避免为常见的小
// 配置对象分配哈希表（延迟建表）。
func duplicateKey(seen *[]string, set *map[string]struct{}, key string) bool {
	if *set != nil {
		if _, ok := (*set)[key]; ok {
			return true
		}
		(*set)[key] = struct{}{}
		return false
	}
	for _, k := range *seen {
		if k == key {
			return true
		}
	}
	*seen = append(*seen, key)
	if len(*seen) > 32 {
		m := make(map[string]struct{}, len(*seen))
		for _, k := range *seen {
			m[k] = struct{}{}
		}
		*set = m
	}
	return false
}

// normalizePrimitive 把裸 token 规范化：true/false/null 原样保留，
// 其余一律按数字处理（JSON5 允许 Infinity/NaN，但严格 JSON 不允许，故拒绝）。
func normalizePrimitive(tok []byte) ([]byte, error) {
	switch string(tok) {
	case "true", "false", "null":
		return tok, nil
	}
	s, err := normalizeNumber(string(tok))
	return []byte(s), err
}

// normalizeNumber 把 JSON5 数字 token 规范化为严格 JSON 数字：
// 去掉下划线分隔符、处理正号与十六进制字面量、补全省略的整数/小数部分，
// 并拒绝 Infinity / NaN 等 JSON 无法表达的值。
func normalizeNumber(tok string) (string, error) {
	// 去掉下划线分隔符后只允许一个符号位；"--1" 之类的重复符号必须拒绝。
	s := strings.ReplaceAll(tok, "_", "")
	negative := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		negative = s[0] == '-'
		s = s[1:]
	}
	if s == "" || s[0] == '+' || s[0] == '-' {
		return "", syntax("非法数字 %q", tok)
	}
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		n, ok := new(big.Int).SetString(s[2:], 16)
		if !ok {
			return "", syntax("非法数字 %q", tok)
		}
		if negative {
			n.Neg(n)
		}
		return n.String(), nil
	}
	if strings.ContainsAny(s, "iInN") {
		return "", syntax("数字中不允许 Infinity / NaN: %q", tok)
	}
	// JSON5 允许 ".5" 与 "5."，严格 JSON 必须补全为 "0.5" 与 "5.0"。
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	}
	if strings.HasSuffix(s, ".") {
		s += "0"
	}
	if !numberRe.MatchString(s) {
		return "", syntax("非法数字 %q", tok)
	}
	if negative {
		return "-" + s, nil
	}
	return s, nil
}
