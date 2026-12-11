package locate

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/json5"
	"github.com/caseSHY/factcli/internal/model"
)

// --- 路径语法：a.b.c、arr[name]、arr[k=v]、arr[#2] ---

// selectorKind 是数组选择器的三种形式。
type selectorKind uint8

const (
	// selectorName 按元素的 name 字段或裸值匹配，例如 arr[foo]。
	selectorName selectorKind = iota
	// selectorIndex 按数组下标匹配，例如 arr[#2]。
	selectorIndex
	// selectorField 按元素的某个字段值匹配，例如 arr[k=v]。
	selectorField
)

// selector 描述一个数组选择器；具体使用哪些字段由 kind 决定。
type selector struct {
	kind  selectorKind
	name  string
	index int
	field string
	value string
}

// pathSegment 是一个路径段：对象 key，附带可选的数组选择器。
type pathSegment struct {
	key string
	sel *selector
}

// badPath 构造路径语法错误。
func badPath(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}

// ValidatePath 校验目标路径表达式的语法。
func ValidatePath(p string) error {
	_, err := parsePath(p)
	return err
}

// parsePath 把路径表达式解析为路径段列表。
// 语法：对象 key 用 '.' 连接，数组选择器紧跟在 key 之后，如 a.b[#0].c。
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
			// 空路径段（如 "a..b" 或开头的 '.'）非法。
			return nil, badPath("路径段为空")
		}
		seg := pathSegment{key: p[start:i]}
		if i < len(p) && p[i] == '[' {
			// 选择器紧跟在 key 后，形如 '[...]'，先找到配对的 ']'。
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

// parseSelector 解析选择器主体：'#N' 为下标，'k=v' 为字段匹配，
// 其余形式按 name 匹配。
func parseSelector(body string) (*selector, error) {
	if body == "" {
		return nil, badPath("选择器为空")
	}
	if body[0] == '#' {
		// '#N'：N 必须是非负整数。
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
		// 'k=v'：eq 必须大于 0，'=v' 这种缺字段名的形式按 name 选择器处理。
		field := body[:eq]
		value := body[eq+1:]
		if value == "" {
			return nil, badPath("字段选择器的值为空")
		}
		return &selector{kind: selectorField, field: field, value: value}, nil
	}
	return &selector{kind: selectorName, name: body}, nil
}

// --- JSON / JSON5 定位器 ---

// jsonLocator 按路径表达式在 JSON/JSON5 中定位单个取值区间。
type jsonLocator struct{}

// Locate 解析路径，并从 BOM 与 trivia 之后开始逐段解析。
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

// locateError 保留 blocked/config 错误不动，只把解析器失败包装成结构歧义。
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

// resolvePath 从 i 开始逐段消费 segs，返回最终值的位置。
// 每层对象先扫描全部成员匹配 key；重复 key 或未给选择器就穿过数组都按失败处理。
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
		// 该段要求取对象成员，但当前位置是数组：路径缺少数组选择器或层级写错。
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
		// 同一对象出现重复 key 时取值不唯一，按 ambiguous 拒绝，避免静默取最后一个。
		return json5.Span{}, ambiguousMsg("重复 key %q", seg.key)
	}
	if seg.sel == nil {
		return resolvePath(c, value.Start, segs[1:])
	}
	// 带选择器时，该 key 的值必须是数组，否则路径不存在。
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
		// 选择器必须恰好命中一个元素，多命中同样按 ambiguous 处理。
		return json5.Span{}, ambiguousMsg("命中 %d 处", len(selected))
	}
	return resolvePath(c, selected[0], segs[1:])
}

// selectElements 遍历 i 处的数组，返回所有满足 sel 的元素起始偏移。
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

// elementNameEquals 判断数组元素是否以裸值或 name 字段匹配期望名字。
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

// elementFieldEquals 判断对象元素的指定字段是否等于期望字符串。
func elementFieldEquals(c []byte, el json5.Span, field, value string) (bool, error) {
	i := json5.SkipTrivia(c, el.Start)
	if i >= el.End || c[i] != '{' {
		// 非对象元素不可能带该字段，直接视为不匹配。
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

// scalarText 把标量 token 解码为可比较文本：字符串去引号解码，其余取原文。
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
