package locate

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"facts/internal/errs"
	"facts/internal/json5"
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
	start := json5.SkipTrivia(content, json5.BOMLen(content))
	span, err := resolvePath(content, start, segs)
	if err != nil {
		return nil, err
	}
	return []model.Span{{Start: span.Start, End: span.End}}, nil
}

// locateError keeps blocked/config errors intact and wraps parser failures as
// structural ambiguity.
func locateError(err error) error {
	var le *Error
	if errors.As(err, &le) {
		return err
	}
	var ee *errs.Error
	if errors.As(err, &ee) {
		return err
	}
	return ambiguousMsg("文件结构无法解析: %v", err)
}

func resolvePath(c []byte, i int, segs []pathSegment) (json5.Span, error) {
	if len(segs) == 0 {
		end, err := json5.ScanValue(c, i)
		if err != nil {
			return json5.Span{}, locateError(err)
		}
		return json5.Span{Start: i, End: end}, nil
	}
	seg := segs[0]
	if i >= len(c) {
		return json5.Span{}, missingMsg("路径不存在")
	}
	if c[i] == '[' {
		return json5.Span{}, errs.New(errs.EConfig, "路径段 %q 穿过数组但未给选择器", seg.key)
	}
	if c[i] != '{' {
		return json5.Span{}, missingMsg("路径不存在")
	}
	var value json5.Span
	matches := 0
	if _, err := json5.WalkObject(c, i, func(m json5.Member) error {
		if json5.KeyEqual(m.KeyRaw, seg.key) {
			matches++
			if matches == 1 {
				value = m.Value
			}
		}
		return nil
	}); err != nil {
		return json5.Span{}, locateError(err)
	}
	if matches == 0 {
		return json5.Span{}, missingMsg("路径不存在")
	}
	if matches > 1 {
		return json5.Span{}, ambiguousMsg("重复 key %q", seg.key)
	}
	if seg.sel == nil {
		return resolvePath(c, value.Start, segs[1:])
	}
	if value.Start >= len(c) || c[value.Start] != '[' {
		return json5.Span{}, missingMsg("路径不存在")
	}
	selected, err := selectElements(c, value.Start, seg.sel)
	if err != nil {
		return json5.Span{}, err
	}
	if len(selected) == 0 {
		return json5.Span{}, missingMsg("路径不存在")
	}
	if len(selected) > 1 {
		return json5.Span{}, ambiguousMsg("命中 %d 处", len(selected))
	}
	return resolvePath(c, selected[0], segs[1:])
}

func selectElements(c []byte, i int, sel *selector) ([]int, error) {
	var starts []int
	index := 0
	if _, err := json5.WalkArray(c, i, func(el json5.Span) error {
		var matched bool
		var err error
		switch sel.kind {
		case selectorIndex:
			matched = index == sel.index
		case selectorName:
			matched, err = elementNameEquals(c, el, sel.name)
		case selectorField:
			matched, err = elementFieldEquals(c, el, sel.field, sel.value)
		}
		index++
		if err != nil {
			return err
		}
		if matched {
			starts = append(starts, el.Start)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return starts, nil
}

func elementNameEquals(c []byte, el json5.Span, name string) (bool, error) {
	i := json5.SkipTrivia(c, el.Start)
	if i >= el.End {
		return false, locateError(fmt.Errorf("数组元素为空"))
	}
	if c[i] == '{' {
		var value json5.Span
		count := 0
		if _, err := json5.WalkObject(c, i, func(m json5.Member) error {
			if json5.KeyEqual(m.KeyRaw, "name") {
				count++
				if count == 1 {
					value = m.Value
				}
			}
			return nil
		}); err != nil {
			return false, locateError(err)
		}
		if count == 0 {
			return false, errs.New(errs.EConfig, "裸名匹配的数组元素缺少 name 字段")
		}
		if count > 1 {
			return false, ambiguousMsg("重复 key %q", "name")
		}
		text, ok := scalarText(c, value.Start, value.End)
		return ok && text == name, nil
	}
	text, ok := scalarText(c, i, el.End)
	return ok && text == name, nil
}

func elementFieldEquals(c []byte, el json5.Span, field, value string) (bool, error) {
	i := json5.SkipTrivia(c, el.Start)
	if i >= el.End || c[i] != '{' {
		return false, nil
	}
	var fieldValue json5.Span
	count := 0
	if _, err := json5.WalkObject(c, i, func(m json5.Member) error {
		if json5.KeyEqual(m.KeyRaw, field) {
			count++
			if count == 1 {
				fieldValue = m.Value
			}
		}
		return nil
	}); err != nil {
		return false, locateError(err)
	}
	if count == 0 {
		return false, nil
	}
	if count > 1 {
		return false, ambiguousMsg("重复 key %q", field)
	}
	text, ok := scalarText(c, fieldValue.Start, fieldValue.End)
	return ok && text == value, nil
}

// scalarText decodes a scalar token to comparable text.
func scalarText(c []byte, start, end int) (string, bool) {
	i := json5.SkipTrivia(c, start)
	if i >= end || i >= len(c) {
		return "", false
	}
	if c[i] == '"' || c[i] == '\'' {
		s, _, err := json5.ReadString(c, i)
		return s, err == nil
	}
	return string(bytes.TrimSpace(c[i:end])), true
}
