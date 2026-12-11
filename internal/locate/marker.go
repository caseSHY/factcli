package locate

import (
	"bytes"
	"path"
	"strings"

	"facts/internal/errs"
	"facts/internal/json5"
	"facts/internal/model"
)

// markerStyle 描述某类文件接受哪种 marker 注释语法。
type markerStyle struct {
	// html 为 true 时使用 <!--[name]--> 形式，否则用行注释前缀。
	html bool
	// line 是行注释前缀，如 "//" 或 "#"；html 为 true 时为空。
	line string
}

// markerStyleFor 按文件扩展名（少量无扩展名文件名特判）查 marker 注释表。
//
// 扩展名不在表内说明 marker 写法没有共识，直接返回 E_FORMAT，避免生成
// 目标文件语法无法识别的标记行。
func markerStyleFor(file string) (markerStyle, error) {
	base := path.Base(file)
	switch strings.ToLower(path.Ext(base)) {
	case ".md", ".html", ".htm", ".xml", ".svg", ".vue":
		return markerStyle{html: true}, nil
	case ".js", ".ts", ".ets", ".jsx", ".java", ".kt", ".rs", ".go", ".c", ".cpp", ".cs", ".swift", ".php":
		return markerStyle{line: "//"}, nil
	case ".py", ".rb", ".sh", ".yaml", ".yml", ".toml", ".ini", ".conf", ".properties", ".mk":
		return markerStyle{line: "#"}, nil
	}
	if base == "Dockerfile" || base == "Makefile" {
		return markerStyle{line: "#"}, nil
	}
	return markerStyle{}, errs.New(errs.EFormat, "%s 的扩展名不在 marker 注释表内", file)
}

// markerLocator 按成对的注释标记定位取值区间。
type markerLocator struct{}

// Locate 根据文件类型选择 HTML 或行注释标记扫描。
func (markerLocator) Locate(content []byte, t model.Target) ([]model.Span, error) {
	name := t.MarkerName()
	if name == "" {
		return nil, errs.New(errs.EConfig, "%s: marker 名字为空", t.File)
	}
	style, err := markerStyleFor(t.File)
	if err != nil {
		return nil, err
	}
	if style.html {
		return htmlMarkers(content, name)
	}
	return lineMarkers(content, style.line, name)
}

// htmlMarkers 扫描形如 <!--[name]-->value<!--[/name]--> 的 HTML 注释标记。
//
// 逐个配对开闭标记：先遇到闭标记说明不成对；值里不允许嵌套开标记，也不允许
// 跨行，防止把多个标记误连成一个大区间。
func htmlMarkers(c []byte, name string) ([]model.Span, error) {
	open := []byte("<!--[" + name + "]-->")
	closeTag := []byte("<!--[/" + name + "]-->")
	var spans []model.Span
	pos := 0
	for {
		oi := bytes.Index(c[pos:], open)
		ci := bytes.Index(c[pos:], closeTag)
		if oi < 0 && ci < 0 {
			break
		}
		if oi < 0 || (ci >= 0 && ci < oi) {
			return nil, ambiguousMsg("标记不成对")
		}
		valueStart := pos + oi + len(open)
		rel := bytes.Index(c[valueStart:], closeTag)
		if rel < 0 {
			return nil, ambiguousMsg("标记不成对")
		}
		value := c[valueStart : valueStart+rel]
		// 值内再出现开标记说明标记嵌套，无法确定边界，按歧义处理。
		if bytes.Contains(value, open) {
			return nil, ambiguousMsg("标记嵌套")
		}
		if bytes.ContainsAny(value, "\r\n") {
			return nil, ambiguousMsg("标记值跨行")
		}
		spans = append(spans, trimSpan(c, valueStart, valueStart+rel))
		pos = valueStart + rel + len(closeTag)
	}
	if len(spans) == 0 {
		return nil, missingMsg("未找到标记")
	}
	return spans, nil
}

// lineMarkers 扫描行注释形式的标记，例如 "# [name]value[/name]" 或
// "// [name]value[/name]"；只扫描注释前缀出现在本行第一个非空白位置的行。
func lineMarkers(c []byte, prefix, name string) ([]model.Span, error) {
	open := []byte("[" + name + "]")
	closeTag := []byte("[/" + name + "]")
	var spans []model.Span
	lineStart := 0
	for lineStart <= len(c) {
		lineEnd := lineStart
		for lineEnd < len(c) && c[lineEnd] != '\n' {
			lineEnd++
		}
		// 只接受“独立注释行”：注释前缀必须是本行第一个非空白 token。
		// 这样可以避免把代码字符串里的 "# [name]..." 误判为受管标记；
		// 标记应写在注释行内，而不是拼接在代码后面。
		i := lineStart
		for i < lineEnd && (c[i] == ' ' || c[i] == '\t') {
			i++
		}
		if bytes.HasPrefix(c[i:lineEnd], []byte(prefix)) {
			base := i + len(prefix)
			// 同一行内可能有多组标记，用 offset 依次向后推进；
			// 任何一组不成对或嵌套都让整行（乃至整个文件）按歧义失败。
			offset := 0
			for {
				rest := c[base:lineEnd]
				oi := bytes.Index(rest[offset:], open)
				ci2 := bytes.Index(rest[offset:], closeTag)
				if oi < 0 && ci2 < 0 {
					break
				}
				if oi < 0 || (ci2 >= 0 && ci2 < oi) {
					return nil, ambiguousMsg("标记不成对")
				}
				valueStart := base + offset + oi + len(open)
				rel := bytes.Index(c[valueStart:lineEnd], closeTag)
				if rel < 0 {
					return nil, ambiguousMsg("标记不成对")
				}
				if bytes.Contains(c[valueStart:valueStart+rel], open) {
					return nil, ambiguousMsg("标记嵌套")
				}
				spans = append(spans, trimSpan(c, valueStart, valueStart+rel))
				offset += oi + len(open) + rel + len(closeTag)
			}
		}
		if lineEnd == len(c) {
			break
		}
		lineStart = lineEnd + 1
	}
	if len(spans) == 0 {
		return nil, missingMsg("未找到标记")
	}
	return spans, nil
}

// trimSpan 去掉区间首尾的 JSON5 空白，返回收紧后的值区间。
func trimSpan(c []byte, start, end int) model.Span {
	for start < end && json5.IsSpace(c[start]) {
		start++
	}
	for end > start && json5.IsSpace(c[end-1]) {
		end--
	}
	return model.Span{Start: start, End: end}
}

// SupportsMarker 报告 file 是否有已知的注释语法可用于 marker 定位。
func SupportsMarker(file string) bool {
	_, err := markerStyleFor(file)
	return err == nil
}

// AppendMarkerLine 返回要追加到文件末尾的 marker 行（不含换行符）。
// value 按 raw 形式原样拼接，调用方负责校验值中不含会破坏标记的字符。
func AppendMarkerLine(file, name, value string) ([]byte, error) {
	style, err := markerStyleFor(file)
	if err != nil {
		return nil, err
	}
	if style.html {
		return []byte("<!--[" + name + "]-->" + value + "<!--[/" + name + "]-->"), nil
	}
	return []byte(style.line + " [" + name + "]" + value + "[/" + name + "]"), nil
}
