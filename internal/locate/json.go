package locate

import (
	"bytes"
	"fmt"
	"strings"

	"facts/internal/errs"
	"facts/internal/model"
)

// --- Path grammar: a.b.c, arr[name], arr[k=v], arr[#2] ---

type selectorKind uint8

const (
	selectorName selectorKind = iota
	selectorIndex
	selectorField
)

type selector struct {
	kind  selectorKind
	name  string
	index int
	field string
	value string
}

type pathSegment struct {
	key string
	sel *selector
}

func badPath(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

// ValidatePath checks the target path grammar.
func ValidatePath(p string) error {
	_, err := parsePath(p)
	return err
}

func parsePath(p string) ([]pathSegment, error) {
	if p == "" {
		return nil, badPath("路径为空")
	}
	var segs []pathSegment
	for i := 0; ; {
		start := i
		for i < len(p) && p[i] != '.' && p[i] != '[' {
			if p[i] == ']' {
				return nil, badPath("路径段出现多余的 ']'")
			}
			i++
		}
		if i == start {
			return nil, badPath("路径段为空")
		}
		seg := pathSegment{key: p[start:i]}
		if i < len(p) && p[i] == '[' {
			rel := strings.IndexByte(p[i+1:], ']')
			if rel < 0 {
				return nil, badPath("选择器缺少 ']'")
			}
			sel, err := parseSelector(p[i+1 : i+1+rel])
			if err != nil {
				return nil, err
			}
			seg.sel = sel
			i = i + rel + 2
		}
		segs = append(segs, seg)
		if i == len(p) {
			return segs, nil
		}
		if p[i] != '.' {
			return nil, badPath("路径段之间缺少 '.'")
		}
		i++
		if i == len(p) {
			return nil, badPath("路径以 '.' 结尾")
		}
	}
}

func parseSelector(body string) (*selector, error) {
	if body == "" {
		return nil, badPath("选择器为空")
	}
	if body[0] == '#' {
		digits := body[1:]
		if digits == "" {
			return nil, badPath("下标选择器缺少数字")
		}
		n := 0
		for _, c := range digits {
			if c < '0' || c > '9' {
				return nil, badPath("下标选择器必须是非负整数")
			}
			n = n*10 + int(c-'0')
		}
		return &selector{kind: selectorIndex, index: n}, nil
	}
	if eq := strings.IndexByte(body, '='); eq > 0 {
		field := body[:eq]
		value := body[eq+1:]
		if value == "" {
			return nil, badPath("字段选择器的值为空")
		}
		return &selector{kind: selectorField, field: field, value: value}, nil
	}
	return &selector{kind: selectorName, name: body}, nil
}

// --- JSON / JSON5 locator ---

type jsonLocator struct{}

func (jsonLocator) Locate(content []byte, t model.Target) ([]model.Span, error) {
	segs, err := parsePath(t.Path)
	if err != nil {
		return nil, errs.New(errs.EConfig, "%s: 非法路径 %q: %v", t.File, t.Path, err)
	}
	return resolvePath(content, skipTrivia(content, bomLen(content)), segs)
}

func resolvePath(c []byte, i int, segs []pathSegment) ([]model.Span, error) {
	if len(segs) == 0 {
		end, err := scanValue(c, i)
		if err != nil {
			return nil, err
		}
		return []model.Span{{Start: i, End: end}}, nil
	}
	seg := segs[0]
	if i >= len(c) {
		return nil, missingMsg("路径不存在")
	}
	if c[i] == '[' {
		return nil, errs.New(errs.EConfig, "路径段 %q 穿过数组但未给选择器", seg.key)
	}
	if c[i] != '{' {
		return nil, missingMsg("路径不存在")
	}
	members, _, err := objectMembers(c, i)
	if err != nil {
		return nil, err
	}
	var valueStart int
	found := false
	for _, m := range members {
		if m.key == seg.key {
			valueStart, found = m.valStart, true
			break
		}
	}
	if !found {
		return nil, missingMsg("路径不存在")
	}
	if seg.sel == nil {
		return resolvePath(c, valueStart, segs[1:])
	}
	if valueStart >= len(c) || c[valueStart] != '[' {
		return nil, missingMsg("路径不存在")
	}
	starts, err := selectElements(c, valueStart, seg.sel)
	if err != nil {
		return nil, err
	}
	if len(starts) == 0 {
		return nil, missingMsg("路径不存在")
	}
	if len(starts) > 1 {
		return nil, ambiguousMsg("命中 %d 处", len(starts))
	}
	return resolvePath(c, starts[0], segs[1:])
}

func selectElements(c []byte, i int, sel *selector) ([]int, error) {
	elements, _, err := arrayElements(c, i)
	if err != nil {
		return nil, err
	}
	var starts []int
	for idx, el := range elements {
		var matched bool
		switch sel.kind {
		case selectorIndex:
			matched = idx == sel.index
		case selectorName:
			if matched, err = elementNameEquals(c, el, sel.name); err != nil {
				return nil, err
			}
		case selectorField:
			if matched, err = elementFieldEquals(c, el, sel.field, sel.value); err != nil {
				return nil, err
			}
		}
		if matched {
			starts = append(starts, el.Start)
		}
	}
	return starts, nil
}

func elementNameEquals(c []byte, el model.Span, name string) (bool, error) {
	i := skipTrivia(c, el.Start)
	if i >= el.End {
		return false, malformedJSON("数组元素为空")
	}
	if c[i] == '{' {
		members, _, err := objectMembers(c, i)
		if err != nil {
			return false, err
		}
		for _, m := range members {
			if m.key == "name" {
				text, ok := scalarText(c, m.valStart, m.valEnd)
				return ok && text == name, nil
			}
		}
		return false, errs.New(errs.EConfig, "裸名匹配的数组元素缺少 name 字段")
	}
	text, ok := scalarText(c, i, el.End)
	return ok && text == name, nil
}

func elementFieldEquals(c []byte, el model.Span, field, value string) (bool, error) {
	i := skipTrivia(c, el.Start)
	if i >= el.End || c[i] != '{' {
		return false, nil
	}
	members, _, err := objectMembers(c, i)
	if err != nil {
		return false, err
	}
	for _, m := range members {
		if m.key == field {
			text, ok := scalarText(c, m.valStart, m.valEnd)
			return ok && text == value, nil
		}
	}
	return false, nil
}

// scalarText decodes a scalar token to comparable text.
func scalarText(c []byte, start, end int) (string, bool) {
	i := skipTrivia(c, start)
	if i >= end || i >= len(c) {
		return "", false
	}
	if c[i] == '"' || c[i] == '\'' {
		s, _, err := decodeString(c, i)
		return s, err == nil
	}
	return string(bytes.TrimSpace(c[i:end])), true
}

// --- Tolerant JSON5 scanner: locates structure, never builds a document ---

type member struct {
	key      string
	valStart int
	valEnd   int
}

func bomLen(c []byte) int {
	if len(c) >= 3 && c[0] == 0xEF && c[1] == 0xBB && c[2] == 0xBF {
		return 3
	}
	return 0
}

func isSpace(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	}
	return false
}

func skipTrivia(c []byte, i int) int {
	for i < len(c) {
		ch := c[i]
		if isSpace(ch) {
			i++
			continue
		}
		if ch == '/' && i+1 < len(c) {
			switch c[i+1] {
			case '/':
				if n := bytes.IndexByte(c[i+2:], '\n'); n < 0 {
					return len(c)
				} else {
					i += n + 3
				}
				continue
			case '*':
				if n := bytes.Index(c[i+2:], []byte("*/")); n < 0 {
					return len(c)
				} else {
					i += n + 4
				}
				continue
			}
		}
		return i
	}
	return i
}

func decodeString(c []byte, i int) (string, int, error) {
	q := c[i]
	i++
	var b strings.Builder
	for i < len(c) {
		ch := c[i]
		if ch == '\\' {
			if i+1 >= len(c) {
				return "", 0, malformedJSON("字符串转义不完整")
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
			case 'u':
				if i+6 > len(c) {
					return "", 0, malformedJSON("\\u 转义不完整")
				}
				var r rune
				for k := i + 2; k < i+6; k++ {
					d := hexVal(c[k])
					if d < 0 {
						return "", 0, malformedJSON("\\u 转义含非十六进制字符")
					}
					r = r*16 + rune(d)
				}
				b.WriteRune(r)
				i += 6
			default:
				b.WriteByte(esc)
				i += 2
			}
			continue
		}
		if ch == q {
			return b.String(), i + 1, nil
		}
		if ch == '\n' || ch == '\r' {
			return "", 0, malformedJSON("字符串未闭合")
		}
		b.WriteByte(ch)
		i++
	}
	return "", 0, malformedJSON("字符串未闭合")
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

func readKey(c []byte, i int) (string, int, error) {
	if c[i] == '"' || c[i] == '\'' {
		return decodeString(c, i)
	}
	start := i
	for i < len(c) {
		ch := c[i]
		if isSpace(ch) || ch == ':' || ch == '{' || ch == '}' || ch == '[' || ch == ']' || ch == ',' {
			break
		}
		if ch == '/' && i+1 < len(c) && (c[i+1] == '/' || c[i+1] == '*') {
			break
		}
		i++
	}
	if i == start {
		return "", 0, malformedJSON("缺少 key")
	}
	return string(c[start:i]), i, nil
}

func scanValue(c []byte, i int) (int, error) {
	i = skipTrivia(c, i)
	if i >= len(c) {
		return 0, malformedJSON("文件意外结束")
	}
	switch c[i] {
	case '{':
		_, end, err := objectMembers(c, i)
		return end, err
	case '[':
		_, end, err := arrayElements(c, i)
		return end, err
	case '"', '\'':
		_, end, err := decodeString(c, i)
		return end, err
	default:
		return scanPrimitive(c, i)
	}
}

func scanPrimitive(c []byte, i int) (int, error) {
	start := i
	for i < len(c) {
		ch := c[i]
		if isSpace(ch) || ch == ',' || ch == '}' || ch == ']' {
			break
		}
		if ch == '/' && i+1 < len(c) && (c[i+1] == '/' || c[i+1] == '*') {
			break
		}
		i++
	}
	if i == start {
		return 0, malformedJSON("无法识别的值")
	}
	return i, nil
}

func objectMembers(c []byte, i int) ([]member, int, error) {
	if i >= len(c) || c[i] != '{' {
		return nil, 0, malformedJSON("应为对象")
	}
	i++
	seen := map[string]bool{}
	var members []member
	for {
		i = skipTrivia(c, i)
		if i >= len(c) {
			return nil, 0, malformedJSON("对象未闭合")
		}
		if c[i] == '}' {
			return members, i + 1, nil
		}
		key, end, err := readKey(c, i)
		if err != nil {
			return nil, 0, err
		}
		i = skipTrivia(c, end)
		if i >= len(c) || c[i] != ':' {
			return nil, 0, malformedJSON("key %q 后缺少 ':'", key)
		}
		i = skipTrivia(c, i+1)
		valStart := i
		valEnd, err := scanValue(c, i)
		if err != nil {
			return nil, 0, err
		}
		if seen[key] {
			return nil, 0, ambiguousMsg("重复 key %q", key)
		}
		seen[key] = true
		members = append(members, member{key: key, valStart: valStart, valEnd: valEnd})
		i = skipTrivia(c, valEnd)
		if i >= len(c) {
			return nil, 0, malformedJSON("对象未闭合")
		}
		switch c[i] {
		case ',':
			i++
		case '}':
			return members, i + 1, nil
		default:
			return nil, 0, malformedJSON("对象中缺少 ',' 或 '}'")
		}
	}
}

func arrayElements(c []byte, i int) ([]model.Span, int, error) {
	if i >= len(c) || c[i] != '[' {
		return nil, 0, malformedJSON("应为数组")
	}
	i++
	var elems []model.Span
	for {
		i = skipTrivia(c, i)
		if i >= len(c) {
			return nil, 0, malformedJSON("数组未闭合")
		}
		if c[i] == ']' {
			return elems, i + 1, nil
		}
		start := i
		end, err := scanValue(c, i)
		if err != nil {
			return nil, 0, err
		}
		elems = append(elems, model.Span{Start: start, End: end})
		i = skipTrivia(c, end)
		if i >= len(c) {
			return nil, 0, malformedJSON("数组未闭合")
		}
		switch c[i] {
		case ',':
			i++
		case ']':
			return elems, i + 1, nil
		default:
			return nil, 0, malformedJSON("数组中缺少 ',' 或 ']'")
		}
	}
}

func malformedJSON(format string, args ...any) *Error {
	return &Error{Code: CodeAmbiguous, Msg: "文件结构无法解析: " + fmt.Sprintf(format, args...)}
}
