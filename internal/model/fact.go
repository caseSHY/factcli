// Package model 定义各内部包共享的数据结构。
//
// 这里的类型只描述事实、目标与槽位等数据，不包含 I/O 与定位逻辑。
package model

import (
	"math/big"
	"strconv"
	"strings"
)

// Kind 是事实值的类型。
type Kind uint8

// 事实值支持的三种类型。
const (
	// KindString 表示字符串值。
	KindString Kind = iota
	// KindNumber 表示数字值，以 JSON 数字字面量形式保存文本。
	KindNumber
	// KindBool 表示布尔值。
	KindBool
)

// Value 表示单个权威事实值：字符串、数字或布尔。
type Value struct {
	// Kind 决定下面哪个字段有效。
	Kind Kind
	// Str 是字符串值，仅当 Kind 为 KindString 时有效。
	Str string
	// Num 是数字值的 JSON 字面量，仅当 Kind 为 KindNumber 时有效。
	Num string
	// Bool 是布尔值，仅当 Kind 为 KindBool 时有效。
	Bool bool
}

// String 返回字符串事实值。
func String(s string) Value { return Value{Kind: KindString, Str: s} }

// Number 返回数字事实值，n 必须是 JSON 数字字面量。
func Number(n string) Value { return Value{Kind: KindNumber, Num: n} }

// Boolean 返回布尔事实值。
func Boolean(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// Literal 按 facts.json 中的书写形式渲染值：字符串带引号并转义，
// 数字与布尔原样输出。
func (v Value) Literal() string {
	switch v.Kind {
	case KindNumber:
		return v.Num
	case KindBool:
		return strconv.FormatBool(v.Bool)
	default:
		return strconv.Quote(v.Str)
	}
}

// RawLiteral 按 encode=raw 渲染值：不加引号、不做转义。
func (v Value) RawLiteral() string {
	switch v.Kind {
	case KindNumber:
		return v.Num
	case KindBool:
		return strconv.FormatBool(v.Bool)
	default:
		return v.Str
	}
}

// ParseNumber 把 JSON / JSON5 数字字面量解析为精确有理数，解析失败返回 false。
// 解析时忽略下划线分组，并接受十六进制字面量与指数写法；分数写法（含 '/'）
// 以及 0b/0o 前缀不属于 JSON5 数字语法，直接拒绝。
func ParseNumber(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsRune(s, '/') {
		return nil, false
	}
	s = strings.ReplaceAll(s, "_", "")
	for _, p := range []string{"0b", "0B", "0o", "0O"} {
		if strings.HasPrefix(s, p) {
			return nil, false
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false
	}
	return r, true
}
