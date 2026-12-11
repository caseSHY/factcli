// Package errs 定义全仓库稳定的错误码，以及携带错误码的错误类型。
//
// 每个失败都必须映射到恰好一个稳定错误码；CLI 的文本错误行与 JSON 输出
// 都直接暴露这些常量，因此其取值属于对外契约，不应随版本变化。
package errs

import (
	"errors"
	"fmt"
)

// 稳定错误码，每个失败恰好映射到其中一个。
const (
	// EConfig 表示事实配置文件内容或语义有误。
	EConfig = "E_CONFIG"
	// EArgs 表示命令行参数不合法。
	EArgs = "E_ARGS"
	// ENotFound 表示请求的事实 key 不存在。
	ENotFound = "E_NOT_FOUND"
	// EDuplicate 表示登记项重复。
	EDuplicate = "E_DUPLICATE"
	// EInUse 表示对象仍被引用，不能直接删除。
	EInUse = "E_IN_USE"
	// EFormat 表示格式或定位语法不受支持。
	EFormat = "E_FORMAT"
	// EEnv 表示运行环境不满足命令要求（例如缺少 git 仓库）。
	EEnv = "E_ENV"
	// EIO 表示文件读写等 I/O 失败；未知错误也归入此码。
	EIO = "E_IO"
)

// Error 是附带稳定错误码的错误。
type Error struct {
	// Code 是稳定错误码，取值见上面的 E* 常量。
	Code string
	// Msg 是面向用户的错误描述。
	Msg string
}

// Error 实现 error 接口，只返回可读消息。
func (e *Error) Error() string { return e.Msg }

// New 构造一个带格式化消息的 Error。
func New(code, format string, args ...any) *Error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, args...)}
}

// CodeOf 返回 err 携带的稳定错误码；err 不是 *Error 时回退为 EIO。
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return EIO
}

// Blocked 错误码说明一个槽位为何无法被安全处理。
const (
	// BlockMissing 表示定位目标缺失（文件不存在、标记或通配符无命中）。
	BlockMissing = "missing"
	// BlockAmbiguous 表示定位结果不唯一或文件结构有歧义（如重复 key、内联标记未闭合/跨行）。
	BlockAmbiguous = "ambiguous"
	// BlockTampered 表示受管区间在 HEAD 之后被人为修改，--require-clean 下拒绝覆盖。
	BlockTampered = "tampered"
	// BlockProtected 表示文件受保护（锁文件、依赖目录、版本库元数据、生成物、二进制等）。
	BlockProtected = "protected"
	// BlockEncoding 表示文件不是合法 UTF-8，无法安全定位与改写。
	BlockEncoding = "encoding"
	// BlockTooLarge 表示文件超过定位大小上限。
	BlockTooLarge = "too_large"
)
