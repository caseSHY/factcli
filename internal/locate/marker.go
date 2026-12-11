package locate

import (
	"bytes"
	"path"
	"strings"

	"facts/internal/errs"
	"facts/internal/json5"
	"facts/internal/model"
)

type markerStyle struct {
	html bool
	line string
}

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

type markerLocator struct{}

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
		if ci := bytes.Index(c[lineStart:lineEnd], []byte(prefix)); ci >= 0 {
			base := lineStart + ci + len(prefix)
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

func trimSpan(c []byte, start, end int) model.Span {
	for start < end && json5.IsSpace(c[start]) {
		start++
	}
	for end > start && json5.IsSpace(c[end-1]) {
		end--
	}
	return model.Span{Start: start, End: end}
}

// SupportsMarker reports whether file has a known comment style for markers.
func SupportsMarker(file string) bool {
	_, err := markerStyleFor(file)
	return err == nil
}

// AppendMarkerLine returns the marker line (without newline) to append to file.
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
