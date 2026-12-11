// Package locate 把目标解析为文件内的具体字节区间。
//
// 本包只负责“定位”：不把文档解析成 AST，也不写文件。命中语义上的歧义
// （标记不成对、重复 key、通配符多处命中）通过 Error 返回 blocked 原因码，
// 由上层决定如何报告。
package locate

import (
	"fmt"

	"facts/internal/errs"
	"facts/internal/model"
)

// Locator 返回某个目标在 content 中的取值字节区间。
type Locator interface {
	Locate(content []byte, target model.Target) ([]model.Span, error)
}

// 定位器产生的 blocked 原因码。
const (
	// CodeMissing 表示目标在文件中不存在。
	CodeMissing = "missing"
	// CodeAmbiguous 表示目标存在歧义（命中不唯一，或文件结构不合法）。
	CodeAmbiguous = "ambiguous"
)

// Error 是定位失败，携带会映射到 blocked 原因码的码值。
type Error struct {
	// Code 是 blocked 原因码，取值为 CodeMissing 或 CodeAmbiguous。
	Code string
	// Msg 是给人看的失败描述。
	Msg string
}

// Error 实现 error 接口。
func (e *Error) Error() string { return e.Msg }

// missingMsg 构造 missing 类定位错误。
func missingMsg(format string, args ...any) *Error {
	return &Error{Code: CodeMissing, Msg: fmt.Sprintf(format, args...)}
}

// ambiguousMsg 构造 ambiguous 类定位错误。
func ambiguousMsg(format string, args ...any) *Error {
	return &Error{Code: CodeAmbiguous, Msg: fmt.Sprintf(format, args...)}
}

// Locate 按 target.Format 分派到对应定位器。
func Locate(content []byte, target model.Target) ([]model.Span, error) {
	switch target.Format {
	case model.FormatJSON, model.FormatJSON5:
		return jsonLocator{}.Locate(content, target)
	case model.FormatMarker:
		return markerLocator{}.Locate(content, target)
	case model.FormatPattern:
		return patternLocator{}.Locate(content, target)
	case model.FormatInline:
		return inlineLocator{}.Locate(content, target)
	default:
		return nil, errs.New(errs.EFormat, "format %q is not supported", target.Format)
	}
}
