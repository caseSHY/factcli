package config_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
	"unicode/utf8"

	"github.com/caseSHY/factcli/internal/config"
)

// TestSchemaMatchesExamples 用内置的最小 JSON Schema 校验器核查：
// 1) 仓库内真实事实文件符合 schema；2) 典型非法配置会被 schema 拒绝。
//
// 项目零第三方依赖，因此这里实现本 schema 用到的 JSON Schema 子集
// （type/required/properties/additionalProperties/items/enum/const/pattern/
// minLength/maxLength/propertyNames/allOf/if/then/not/anyOf）。
func TestSchemaMatchesExamples(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "schema", "facts.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema any
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("schema 不是合法 JSON: %v", err)
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	valid := []string{
		filepath.Join(root, "facts.json5"),
		filepath.Join(root, "examples", "basic", "facts.json5"),
		filepath.Join(root, "examples", "large-multiformat", "facts.json5"),
	}
	for _, path := range valid {
		c, err := config.LoadFile(path)
		if err != nil {
			t.Fatalf("%s 应能被解析: %v", path, err)
		}
		doc := decodeJSON(t, config.MarshalCanonical(c))
		if errs := validateSchema(schema, doc, "$"); len(errs) != 0 {
			t.Fatalf("%s 不符合 schema: %v", path, errs)
		}
	}

	invalid := map[string]string{
		"marker format":        `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"marker"}]}`,
		"inline encode json":   `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f.md","format":"inline","encode":"json"}]}`,
		"pattern two stars":    `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"pattern","pattern":"a*b*"}]}`,
		"pattern with path":    `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"pattern","pattern":"a*","path":"a"}]}`,
		"json with pattern":    `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"a","pattern":"a*"}]}`,
		"unknown target field": `{"version":1,"facts":{"a":"x"},"targets":[{"fact":"a","file":"f","format":"json","path":"a","z":1}]}`,
		"bad fact key":         `{"version":1,"facts":{"a b":"x"}}`,
		"root extra field":     `{"version":1,"facts":{},"extra":1}`,
		"missing facts":        `{"version":1}`,
	}
	for name, src := range invalid {
		if errs := validateSchema(schema, decodeJSON(t, []byte(src)), "$"); len(errs) == 0 {
			t.Fatalf("%s: 非法配置未被 schema 拒绝", name)
		}
	}
}

func decodeJSON(t *testing.T, data []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatalf("非法 JSON 文档: %v\n%s", err, data)
	}
	return v
}

// validateSchema 返回所有校验错误；空切片表示通过。
func validateSchema(schema, value any, path string) []string {
	var errs []string
	validateAt(schema, value, path, &errs)
	return errs
}

func validateAt(schema, value any, path string, errs *[]string) {
	s, ok := schema.(map[string]any)
	if !ok {
		// true/false schema：本 schema 未使用，忽略。
		return
	}
	fail := func(format string, args ...any) { *errs = append(*errs, path+": "+fmt.Sprintf(format, args...)) }

	if rawTypes, ok := s["type"]; ok {
		types := schemaTypes(rawTypes)
		if !matchesAnyType(types, value) {
			fail("类型应为 %v，实际 %T", types, value)
			return
		}
	}
	if c, ok := s["const"]; ok && !jsonEqual(c, value) {
		fail("值应为常量 %v，实际 %v", c, value)
	}
	if enum, ok := s["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if jsonEqual(e, value) {
				found = true
				break
			}
		}
		if !found {
			fail("值 %v 不在枚举 %v 中", value, enum)
		}
	}

	switch v := value.(type) {
	case string:
		if min, ok := s["minLength"].(float64); ok && utf8.RuneCountInString(v) < int(min) {
			fail("字符串长度小于 %v", min)
		}
		if max, ok := s["maxLength"].(float64); ok && utf8.RuneCountInString(v) > int(max) {
			fail("字符串长度大于 %v", max)
		}
		if pat, ok := s["pattern"].(string); ok {
			re, err := regexp.Compile(pat)
			if err != nil {
				fail("schema pattern 非法: %v", err)
			} else if !re.MatchString(v) {
				fail("字符串 %q 不匹配 %q", v, pat)
			}
		}
	case map[string]any:
		validateObject(s, v, path, errs)
	case []any:
		if itemSchema, ok := s["items"]; ok {
			for i, item := range v {
				validateAt(itemSchema, item, fmt.Sprintf("%s[%d]", path, i), errs)
			}
		}
	}

	// allOf / anyOf / not / if-then-else。
	if all, ok := s["allOf"].([]any); ok {
		for _, sub := range all {
			validateAt(sub, value, path, errs)
		}
	}
	if anyOf, ok := s["anyOf"].([]any); ok && len(anyOf) > 0 {
		matched := false
		for _, sub := range anyOf {
			var subErrs []string
			validateAt(sub, value, path, &subErrs)
			if len(subErrs) == 0 {
				matched = true
				break
			}
		}
		if !matched {
			fail("不满足 anyOf 的任一分支")
		}
	}
	if not, ok := s["not"]; ok {
		var subErrs []string
		validateAt(not, value, path, &subErrs)
		if len(subErrs) == 0 {
			fail("触发了 not 约束")
		}
	}
	if cond, ok := s["if"]; ok {
		var condErrs []string
		validateAt(cond, value, path, &condErrs)
		if len(condErrs) == 0 {
			if then, ok := s["then"]; ok {
				validateAt(then, value, path, errs)
			}
		} else if elseSchema, ok := s["else"]; ok {
			validateAt(elseSchema, value, path, errs)
		}
	}
}

func validateObject(schema, obj map[string]any, path string, errs *[]string) {
	if required, ok := schema["required"].([]any); ok {
		for _, r := range required {
			name, _ := r.(string)
			if _, exists := obj[name]; !exists {
				*errs = append(*errs, fmt.Sprintf("%s: 缺少必填字段 %q", path, name))
			}
		}
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		for name, propSchema := range props {
			if value, exists := obj[name]; exists {
				validateAt(propSchema, value, path+"."+name, errs)
			}
		}
	}
	if pn, ok := schema["propertyNames"]; ok {
		for name := range obj {
			validateAt(pn, name, path+"{key}", errs)
		}
	}
	if ap, ok := schema["additionalProperties"]; ok {
		if allowed, isBool := ap.(bool); isBool {
			if !allowed {
				props, _ := schema["properties"].(map[string]any)
				for name := range obj {
					if _, known := props[name]; !known {
						*errs = append(*errs, fmt.Sprintf("%s: 不允许的字段 %q", path, name))
					}
				}
			}
		} else {
			props, _ := schema["properties"].(map[string]any)
			for name, value := range obj {
				if _, known := props[name]; !known {
					validateAt(ap, value, path+"."+name, errs)
				}
			}
		}
	}
}

func schemaTypes(raw any) []string {
	switch v := raw.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func matchesAnyType(types []string, value any) bool {
	if len(types) == 0 {
		return true
	}
	for _, typ := range types {
		switch typ {
		case "object":
			if _, ok := value.(map[string]any); ok {
				return true
			}
		case "array":
			if _, ok := value.([]any); ok {
				return true
			}
		case "string":
			if _, ok := value.(string); ok {
				return true
			}
		case "number":
			if _, ok := value.(float64); ok {
				return true
			}
		case "integer":
			if f, ok := value.(float64); ok && f == float64(int64(f)) {
				return true
			}
		case "boolean":
			if _, ok := value.(bool); ok {
				return true
			}
		case "null":
			if value == nil {
				return true
			}
		}
	}
	return false
}

func jsonEqual(a, b any) bool {
	if reflect.DeepEqual(a, b) {
		return true
	}
	// JSON 数字统一为 float64；避免 1 与 1.0 的边界差异。
	af, aok := a.(float64)
	bf, bok := b.(float64)
	return aok && bok && af == bf
}
