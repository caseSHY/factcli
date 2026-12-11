// 本文件负责 JSON5 文本扫描：字符串、数字、对象/数组遍历与 key 比较。
package json5

import (
	"bytes"
	"strings"
)

// spaceLen 返回 i 处 JSON5 空白序列的长度；不是空白则返回 0。
//
// 除 ASCII 空白外，JSON5 还允许 NBSP（U+00A0）、U+2028/U+2029 与 U+FEFF，
// 这里按 UTF-8 字节判断，避免把多字节空白的后半段误认成普通字节。
func spaceLen(c []byte, i int) int {
	if IsSpace(c[i]) {
		return 1
	}
	if i+1 < len(c) {
		switch c[i] {
		case 0xC2: // U+00A0
			if c[i+1] == 0xA0 {
				return 2
			}
		case 0xE2: // U+2028 / U+2029
			if i+2 < len(c) && c[i+1] == 0x80 && (c[i+2] == 0xA8 || c[i+2] == 0xA9) {
				return 3
			}
		case 0xEF: // U+FEFF
			if i+2 < len(c) && c[i+1] == 0xBB && c[i+2] == 0xBF {
				return 3
			}
		}
	}
	return 0
}

// SkipTrivia 从 i 起跳过空白以及 // 与 /* */ 注释，返回第一个非 trivia 的偏移。
//
// 未闭合的行注释会吞掉文件剩余部分，未闭合的块注释同样返回文件末尾；
// 是否合法由上层扫描函数在遇到文件结束时统一报错。
func SkipTrivia(c []byte, i int) int {
	for i < len(c) {
		if n := spaceLen(c, i); n > 0 {
			i += n
			continue
		}
		if c[i] == '/' && i+1 < len(c) {
			switch c[i+1] {
			case '/':
				n := bytes.IndexByte(c[i+2:], '\n')
				if n < 0 {
					return len(c)
				}
				i += n + 3
				continue
			case '*':
				n := bytes.Index(c[i+2:], []byte("*/"))
				if n < 0 {
					return len(c)
				}
				i += n + 4
				continue
			}
		}
		return i
	}
	return i
}

func hexVal(ch byte) int {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0')
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10
	}
	return -1
}

// scanStringRaw 只定位字符串字面量的结束引号，不解码内容，返回闭合引号之后的偏移。
func scanStringRaw(c []byte, i int) (int, error) {
	q := c[i]
	i++
	for i < len(c) {
		switch c[i] {
		case '\\':
			i += 2
		case q:
			return i + 1, nil
		case '\n', '\r':
			return 0, syntax("字符串未闭合")
		default:
			i++
		}
	}
	return 0, syntax("字符串未闭合")
}

// ReadString 解码从 i 开始的字符串字面量，返回解码文本与结束偏移，
// 支持 JSON5 的单/双引号、\x、\u、续行转义等写法。
func ReadString(c []byte, i int) (string, int, error) {
	if i >= len(c) {
		return "", 0, syntax("字符串意外结束")
	}
	q := c[i]
	if q != '"' && q != '\'' {
		return "", 0, syntax("应为字符串")
	}
	i++
	var b strings.Builder
	for i < len(c) {
		ch := c[i]
		if ch == q {
			return b.String(), i + 1, nil
		}
		if ch != '\\' {
			if ch == '\n' || ch == '\r' {
				return "", 0, syntax("字符串未闭合")
			}
			b.WriteByte(ch)
			i++
			continue
		}
		if i+1 >= len(c) {
			return "", 0, syntax("字符串转义不完整")
		}
		switch esc := c[i+1]; esc {
		case 'n':
			b.WriteByte('\n')
			i += 2
		case 'r':
			b.WriteByte('\r')
			i += 2
		case 't':
			b.WriteByte('\t')
			i += 2
		case 'b':
			b.WriteByte('\b')
			i += 2
		case 'f':
			b.WriteByte('\f')
			i += 2
		case 'v':
			b.WriteByte('\v')
			i += 2
		case '0':
			b.WriteByte(0)
			i += 2
		case '\n':
			i += 2
		case '\r':
			i += 2
			if i < len(c) && c[i] == '\n' {
				i++
			}
		case 'x':
			if i+3 >= len(c) {
				return "", 0, syntax("\\x 转义不完整")
			}
			v1, v2 := hexVal(c[i+2]), hexVal(c[i+3])
			if v1 < 0 || v2 < 0 {
				return "", 0, syntax("\\x 转义含非十六进制字符")
			}
			b.WriteByte(byte(v1*16 + v2))
			i += 4
		case 'u':
			r, next, err := readUnicodeEscape(c, i)
			if err != nil {
				return "", 0, err
			}
			b.WriteRune(r)
			i = next
		default:
			b.WriteByte(esc)
			i += 2
		}
	}
	return "", 0, syntax("字符串未闭合")
}

// readUnicodeEscape 解码 i 处的 \uXXXX 转义，返回码点与结束偏移。
// 若高位代理后面紧跟 \u 低位代理，会合并为一个增补（非 BMP）码点。
func readUnicodeEscape(c []byte, i int) (rune, int, error) {
	if i+5 >= len(c) {
		return 0, 0, syntax("\\u 转义不完整")
	}
	r := rune(0)
	for k := i + 2; k < i+6; k++ {
		d := hexVal(c[k])
		if d < 0 {
			return 0, 0, syntax("\\u 转义含非十六进制字符")
		}
		r = r*16 + rune(d)
	}
	i += 6
	// 代理对处理：只有高位代理（D800–DBFF）后紧跟 \u 低位代理（DC00–DFFF）才合并；
	// 孤立的代理码点按原值返回，由上层决定是否接受。
	if r >= 0xD800 && r <= 0xDBFF && i+5 < len(c) && c[i] == '\\' && c[i+1] == 'u' {
		low := rune(0)
		ok := true
		for k := i + 2; k < i+6; k++ {
			d := hexVal(c[k])
			if d < 0 {
				ok = false
				break
			}
			low = low*16 + rune(d)
		}
		if ok && low >= 0xDC00 && low <= 0xDFFF {
			return 0x10000 + (r-0xD800)*0x400 + (low - 0xDC00), i + 6, nil
		}
	}
	return r, i, nil
}

// ReadKey 读取一个对象 key token。KeyRaw 保留原始字节（含引号与转义），
// 只有比较或排序需要时才解码。
func ReadKey(c []byte, i int) (raw []byte, start, end int, err error) {
	start = i
	if i >= len(c) {
		return nil, 0, 0, syntax("缺少 key")
	}
	if c[i] == '"' || c[i] == '\'' {
		end, err = scanStringRaw(c, i)
		if err != nil {
			return nil, 0, 0, err
		}
		return c[start:end], start, end, nil
	}
	for i < len(c) {
		ch := c[i]
		if IsSpace(ch) || ch == ':' || ch == '{' || ch == '}' || ch == '[' || ch == ']' || ch == ',' || ch == '/' {
			break
		}
		if spaceLen(c, i) > 0 {
			break
		}
		i++
	}
	if i == start {
		return nil, 0, 0, syntax("缺少 key")
	}
	return c[start:i], start, i, nil
}

// equalBytesString 在不分配内存的前提下比较字节切片与字符串。
func equalBytesString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range b {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// DecodeKey 解码 ReadKey 返回的 key token；无引号的裸 key 直接返回。
func DecodeKey(raw []byte) (string, error) {
	if len(raw) > 0 && (raw[0] == '"' || raw[0] == '\'') {
		s, end, err := ReadString(raw, 0)
		if err != nil {
			return "", err
		}
		if end != len(raw) {
			return "", syntax("key 之后的字节非法")
		}
		return s, nil
	}
	return string(raw), nil
}

// KeyEqual 报告原始 key token 是否等于 key。
//
// 带引号但无转义的 key 走字节比较快路径，只有含转义的 key 才真正解码，
// 这样定位大型 JSON5 文件时大多数成员比较都不需要分配内存。
func KeyEqual(raw []byte, key string) bool {
	if len(raw) < 2 {
		return len(raw) > 0 && raw[0] != '"' && raw[0] != '\'' && equalBytesString(raw, key)
	}
	if raw[0] != '"' && raw[0] != '\'' {
		return equalBytesString(raw, key)
	}
	inner := raw[1 : len(raw)-1]
	if bytes.IndexByte(inner, '\\') < 0 {
		return equalBytesString(inner, key)
	}
	s, err := DecodeKey(raw)
	return err == nil && s == key
}

// ScanPrimitive 返回从 i 开始的裸 token（数字、true/false/null，或 Infinity
// 这类 JSON5 允许的非引号字面量）的结束偏移。
func ScanPrimitive(c []byte, i int) (int, error) {
	start := i
	for i < len(c) {
		ch := c[i]
		if IsSpace(ch) || ch == ',' || ch == '}' || ch == ']' {
			break
		}
		if spaceLen(c, i) > 0 {
			break
		}
		if ch == '/' && i+1 < len(c) && (c[i+1] == '/' || c[i+1] == '*') {
			break
		}
		i++
	}
	if i == start {
		return 0, syntax("无法识别的值")
	}
	return i, nil
}

// ScanValue 返回从 i 开始的值（对象、数组、字符串或裸 token）的结束偏移。
func ScanValue(c []byte, i int) (int, error) {
	i = SkipTrivia(c, i)
	if i >= len(c) {
		return 0, syntax("文件意外结束")
	}
	switch c[i] {
	case '{':
		return WalkObject(c, i, nil)
	case '[':
		return WalkArray(c, i, nil)
	case '"', '\'':
		return scanStringRaw(c, i)
	default:
		return ScanPrimitive(c, i)
	}
}

// WalkObject 遍历 i 处对象的每个成员并回调 fn；fn 为 nil 时只做结构跳过。
// 返回 '}' 之后的偏移。JSON5 允许尾随逗号，因此逗号后紧跟 '}' 是合法的。
func WalkObject(c []byte, i int, fn func(Member) error) (int, error) {
	if i >= len(c) || c[i] != '{' {
		return 0, syntax("应为对象")
	}
	i++
	for {
		i = SkipTrivia(c, i)
		if i >= len(c) {
			return 0, syntax("对象未闭合")
		}
		if c[i] == '}' {
			return i + 1, nil
		}
		raw, ks, ke, err := ReadKey(c, i)
		if err != nil {
			return 0, err
		}
		i = SkipTrivia(c, ke)
		if i >= len(c) || c[i] != ':' {
			return 0, syntax("key %q 后缺少 ':'", string(raw))
		}
		i = SkipTrivia(c, i+1)
		start := i
		end, err := ScanValue(c, i)
		if err != nil {
			return 0, err
		}
		if fn != nil {
			if err := fn(Member{KeyRaw: raw, KeyStart: ks, KeyEnd: ke, Value: Span{Start: start, End: end}}); err != nil {
				return 0, err
			}
		}
		i = SkipTrivia(c, end)
		if i >= len(c) {
			return 0, syntax("对象未闭合")
		}
		// 成员之间用逗号分隔；允许尾随逗号，所以逗号后可能直接遇到 '}'。
		switch c[i] {
		case ',':
			i++
		case '}':
			return i + 1, nil
		default:
			return 0, syntax("对象中缺少 ',' 或 '}'")
		}
	}
}

// WalkArray 遍历 i 处数组的每个元素并回调 fn；fn 为 nil 时只做结构跳过。
// 返回 ']' 之后的偏移。JSON5 允许尾随逗号，因此逗号后紧跟 ']' 是合法的。
func WalkArray(c []byte, i int, fn func(Span) error) (int, error) {
	if i >= len(c) || c[i] != '[' {
		return 0, syntax("应为数组")
	}
	i++
	for {
		i = SkipTrivia(c, i)
		if i >= len(c) {
			return 0, syntax("数组未闭合")
		}
		if c[i] == ']' {
			return i + 1, nil
		}
		start := i
		end, err := ScanValue(c, i)
		if err != nil {
			return 0, err
		}
		if fn != nil {
			if err := fn(Span{Start: start, End: end}); err != nil {
				return 0, err
			}
		}
		i = SkipTrivia(c, end)
		if i >= len(c) {
			return 0, syntax("数组未闭合")
		}
		// 元素之间用逗号分隔；允许尾随逗号，所以逗号后可能直接遇到 ']'。
		switch c[i] {
		case ',':
			i++
		case ']':
			return i + 1, nil
		default:
			return 0, syntax("数组中缺少 ',' 或 ']'")
		}
	}
}
