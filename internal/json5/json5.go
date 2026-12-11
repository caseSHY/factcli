// Package json5 扫描、归一化并遍历 JSON5，全程不构建文档树。
//
// 目标文件定位器与事实配置加载器共用这一套引擎：所有函数只读写字节偏移，
// 因此既能用于只读定位，也能把 JSON5 归一化为严格 JSON 后再交给 encoding/json。
package json5

import (
	"fmt"
	"regexp"
)

// Span 是文件内的半开字节区间 [Start, End)。
type Span struct {
	// Start 是区间起始偏移（包含）。
	Start int
	// End 是区间结束偏移（不包含）。
	End int
}

// Member 表示对象中的一个成员。
//
// KeyRaw 是 key 的源 token（带引号时保留引号）；只有需要比较或排序时
// 才通过 DecodeKey 解码，避免为未命中的成员做无谓解码。
type Member struct {
	// KeyRaw 是 key 的原始字节（可能带引号与转义）。
	KeyRaw []byte
	// KeyStart 是 key token 的起始偏移。
	KeyStart int
	// KeyEnd 是 key token 的结束偏移。
	KeyEnd int
	// Value 是成员值的区间。
	Value Span
}

// SyntaxError 表示 JSON5 输入格式错误。
type SyntaxError struct {
	// Msg 是给人看的语法错误描述。
	Msg string
}

// Error 实现 error 接口。
func (e *SyntaxError) Error() string { return e.Msg }

func syntax(format string, args ...any) error {
	return &SyntaxError{Msg: fmt.Sprintf(format, args...)}
}

// BOMLen 返回 c 开头的 UTF-8 BOM 长度；没有 BOM 时返回 0。
func BOMLen(c []byte) int {
	if len(c) >= 3 && c[0] == 0xEF && c[1] == 0xBB && c[2] == 0xBF {
		return 3
	}
	return 0
}

// IsSpace 报告 ch 是否为 JSON5 接受的 ASCII 空白字符。
func IsSpace(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '\f', '\v':
		return true
	}
	return false
}

var numberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
