package config

import (
	"bytes"
	"strings"

	"github.com/caseSHY/factcli/internal/json5"
	"github.com/caseSHY/factcli/internal/model"
)

// commentSet 保存事实文件中可以重新附着到条目的注释行。
//
// 维护命令仍按规范形重写文件（排序/缩进统一），但会把这些注释按
// “文件头 / 条目上方 / 行尾 / 文件尾部”重新输出，避免人工说明丢失。
// 对于无法归属的注释（例如两个顶层成员之间的注释），不保证保留。
type commentSet struct {
	header       []string
	facts        map[string][]string
	factInline   map[string]string
	targets      map[string][]string
	targetInline map[string]string
	footer       []string
}

// targetCommentKey 是 target 注释的稳定键：file + 规范 locator。
func targetCommentKey(t model.Target) string {
	return t.File + "\x00" + t.SortLocator()
}

// extractComments 用 JSON5 扫描器定位顶层 facts/targets 与各条目位置，
// 提取其上方连续注释行及行尾注释。解析失败时返回 nil（不影响配置读取）。
func extractComments(raw []byte, cfg *Config) *commentSet {
	cs := &commentSet{
		facts: map[string][]string{}, factInline: map[string]string{},
		targets: map[string][]string{}, targetInline: map[string]string{},
	}
	start := json5.SkipTrivia(raw, json5.BOMLen(raw))
	var factsSpan, targetsSpan json5.Span
	haveFacts, haveTargets := false, false
	if _, err := json5.WalkObject(raw, start, func(m json5.Member) error {
		key, err := json5.DecodeKey(m.KeyRaw)
		if err != nil {
			return err
		}
		switch key {
		case "facts":
			factsSpan, haveFacts = m.Value, true
		case "targets":
			targetsSpan, haveTargets = m.Value, true
		}
		return nil
	}); err != nil {
		return nil
	}
	end, err := json5.ScanValue(raw, start)
	if err != nil {
		return nil
	}
	cs.header = leadingComments(raw[:lineStart(raw, start)])
	cs.footer = trailingComments(raw, end)

	if haveFacts && factsSpan.Start < len(raw) && raw[factsSpan.Start] == '{' {
		if _, err := json5.WalkObject(raw, factsSpan.Start, func(m json5.Member) error {
			key, err := json5.DecodeKey(m.KeyRaw)
			if err != nil {
				return err
			}
			cs.facts[key] = commentsAbove(raw, m.KeyStart)
			cs.factInline[key] = commentAfter(raw, m.Value.End)
			return nil
		}); err != nil {
			return nil
		}
	}
	if haveTargets && targetsSpan.Start < len(raw) && raw[targetsSpan.Start] == '[' {
		index := 0
		if _, err := json5.WalkArray(raw, targetsSpan.Start, func(el json5.Span) error {
			// Parse 按文件顺序追加 targets，因此下标与 cfg.Targets 一一对应。
			if index < len(cfg.Targets) {
				key := targetCommentKey(cfg.Targets[index])
				cs.targets[key] = commentsAbove(raw, el.Start)
				cs.targetInline[key] = commentAfter(raw, el.End)
			}
			index++
			return nil
		}); err != nil {
			return nil
		}
	}
	return cs
}

// lineStart 返回 pos 所在行的起始偏移。
func lineStart(data []byte, pos int) int {
	if pos > len(data) {
		pos = len(data)
	}
	for pos > 0 && data[pos-1] != '\n' {
		pos--
	}
	return pos
}

// lineEnd 返回 pos 所在行换行符之前的位置。
func lineEnd(data []byte, pos int) int {
	for pos < len(data) && data[pos] != '\n' {
		pos++
	}
	return pos
}

// isCommentLine 判断整行是否为注释（支持 //、/* */ 以及块注释续行）。
func isCommentLine(line []byte) bool {
	t := strings.TrimSpace(string(line))
	return strings.HasPrefix(t, "//") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "*")
}

// commentsAbove 收集 pos 所在行上方连续的注释行（遇到空行或普通行停止）。
func commentsAbove(data []byte, pos int) []string {
	line := lineStart(data, pos)
	var out []string
	for line > 0 {
		prev := lineStart(data, line-1)
		rawLine := data[prev:line]
		if !isCommentLine(rawLine) {
			break
		}
		out = append([]string{strings.TrimSpace(string(rawLine))}, out...)
		line = prev
	}
	return out
}

// leadingComments 收集文件开头（顶层对象之前）的注释行，允许空行。
func leadingComments(data []byte) []string {
	var out []string
	for pos := 0; pos < len(data); {
		end := lineEnd(data, pos)
		line := data[pos:end]
		t := strings.TrimSpace(string(line))
		if t == "" {
			pos = end + 1
			continue
		}
		if !isCommentLine(line) {
			break
		}
		out = append(out, t)
		pos = end + 1
	}
	return out
}

// trailingComments 收集顶层对象结束后的行尾注释与后续注释行。
func trailingComments(data []byte, end int) []string {
	var out []string
	if c := commentAfter(data, end); c != "" {
		out = append(out, c)
	}
	pos := lineEnd(data, end)
	if pos < len(data) {
		pos++
	}
	for pos < len(data) {
		lineEndPos := lineEnd(data, pos)
		t := strings.TrimSpace(string(data[pos:lineEndPos]))
		if t == "" {
			pos = lineEndPos + 1
			continue
		}
		if !isCommentLine(data[pos:lineEndPos]) {
			break
		}
		out = append(out, t)
		pos = lineEndPos + 1
	}
	return out
}

// commentAfter 提取 pos 之后同一行剩余部分的注释文本；不是注释则返回空。
// 条目值后面通常还跟着一个逗号，这里会跳过逗号与空白再判断。
func commentAfter(data []byte, pos int) string {
	if pos >= len(data) {
		return ""
	}
	rest := bytes.TrimSpace(data[pos:lineEnd(data, pos)])
	if len(rest) > 0 && rest[0] == ',' {
		rest = bytes.TrimSpace(rest[1:])
	}
	t := string(rest)
	if strings.HasPrefix(t, "//") {
		return t
	}
	if strings.HasPrefix(t, "/*") && strings.HasSuffix(t, "*/") {
		return t
	}
	return ""
}
