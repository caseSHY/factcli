package locate

import (
	"bytes"
	"path"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/model"
)

// InlinePrefix 是内联事实标记的固定前缀：{facts.<key>:<value>}。
const InlinePrefix = "{facts."

// inlineLocator 定位形如 {facts.<fact-key>:<value>} 的自描述标记。
//
// 内联标记自带事实 key，不要求位于注释中，适合 Markdown、
// 代码、配置等任意文本；同一 fact 可出现多次且共享一个 Slot（全部必须一致）。
type inlineLocator struct{}

// Locate 返回所有 {facts.<key>:<value>} 中 value 的字节区间（去除两侧空白）。
func (inlineLocator) Locate(content []byte, t model.Target) ([]model.Span, error) {
	if t.Fact == "" {
		return nil, errs.New(errs.EConfig, "inline 标记需要 fact key")
	}
	open := []byte(InlinePrefix + t.Fact + ":")
	var spans []model.Span
	search := 0
	for search < len(content) {
		idx := bytes.Index(content[search:], open)
		if idx < 0 {
			break
		}
		valueStart := search + idx + len(open)
		closeIdx := bytes.IndexByte(content[valueStart:], '}')
		if closeIdx < 0 {
			// 出现 fact 前缀却没有闭合符：按结构歧义阻断，避免猜测范围。
			return nil, ambiguousMsg("内联事实标记缺少 '}'")
		}
		valueEnd := valueStart + closeIdx
		if bytes.ContainsAny(content[valueStart:valueEnd], "\r\n") {
			return nil, ambiguousMsg("内联事实标记的值不能跨行")
		}
		spans = append(spans, trimSpan(content, valueStart, valueEnd))
		search = valueEnd + 1
	}
	if len(spans) == 0 {
		return nil, missingMsg("未找到内联事实标记")
	}
	return spans, nil
}

// AppendInlineLine 生成一行内联标记文本，供 attach --append 使用。
//
// 对已知注释语法的文件用注释包裹标记，避免破坏源码/文档渲染；无法识别扩展名时
// 退化为裸标记行。JSON/JSON5 文件不能直接追加裸标记，返回 E_FORMAT。
func AppendInlineLine(file, fact, raw string) ([]byte, error) {
	ext := strings.ToLower(path.Ext(file))
	if ext == ".json" || ext == ".json5" || ext == ".jsonc" {
		return nil, errs.New(errs.EFormat, "inline 标记不能直接追加到 %s；请在字符串值中手写标记", file)
	}
	token := "{" + InlinePrefix[1:] + fact + ":" + raw + "}"
	style, err := commentStyleFor(file)
	if err != nil {
		// 无注释表约定的文本文件：直接写裸标记行。
		return []byte(token), nil
	}
	if style.html {
		return []byte("<!-- " + token + " -->"), nil
	}
	return []byte(style.line + " " + token), nil
}

// trimSpan 去掉值区间首尾空白，返回收紧后的 Span。
func trimSpan(c []byte, start, end int) model.Span {
	isSpace := func(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }
	for start < end && isSpace(c[start]) {
		start++
	}
	for end > start && isSpace(c[end-1]) {
		end--
	}
	return model.Span{Start: start, End: end}
}
