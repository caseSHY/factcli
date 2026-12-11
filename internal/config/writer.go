package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/model"
	"github.com/caseSHY/factcli/internal/write"
)

// MarshalCanonical 以规范形式渲染配置（不附带注释），用于工具/测试。
func MarshalCanonical(c *Config) []byte { return marshalCanonical(c, nil) }

// marshalCanonical 渲染规范形；cs 非 nil 时按条目键重新附着注释。
//
// facts 按 key 排序，targets 按 (file, fact, locator) 排序，两空格缩进、LF、
// 末尾换行；注释作为合法 JSON5 行内/行上注释输出，保证文件仍可被解析。
func marshalCanonical(c *Config, cs *commentSet) []byte {
	var b bytes.Buffer
	if cs != nil {
		for _, line := range cs.header {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	b.WriteString("{\n  \"version\": 1,\n  \"facts\": {")
	keys := make([]string, 0, len(c.Facts))
	for k := range c.Facts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		b.WriteByte('\n')
		for i, k := range keys {
			if cs != nil {
				for _, line := range cs.facts[k] {
					b.WriteString("    ")
					b.WriteString(line)
					b.WriteByte('\n')
				}
			}
			b.WriteString("    ")
			b.WriteString(quote(k))
			b.WriteString(": ")
			b.WriteString(factLiteral(c.Facts[k]))
			if i < len(keys)-1 {
				b.WriteByte(',')
			}
			if cs != nil {
				if inline := cs.factInline[k]; inline != "" {
					b.WriteByte(' ')
					b.WriteString(inline)
				}
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ")
	}
	b.WriteString("},\n  \"targets\": [")
	targets := append([]model.Target(nil), c.Targets...)
	sort.Slice(targets, func(i, j int) bool {
		a, b := targets[i], targets[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Fact != b.Fact {
			return a.Fact < b.Fact
		}
		return a.SortLocator() < b.SortLocator()
	})
	if len(targets) > 0 {
		b.WriteByte('\n')
		for i, t := range targets {
			if cs != nil {
				for _, line := range cs.targets[targetCommentKey(t)] {
					b.WriteString("    ")
					b.WriteString(line)
					b.WriteByte('\n')
				}
			}
			b.WriteString("    ")
			b.WriteString(targetJSON(t))
			if i < len(targets)-1 {
				b.WriteByte(',')
			}
			if cs != nil {
				if inline := cs.targetInline[targetCommentKey(t)]; inline != "" {
					b.WriteByte(' ')
					b.WriteString(inline)
				}
			}
			b.WriteByte('\n')
		}
		b.WriteString("  ")
	}
	b.WriteString("]\n}\n")
	if cs != nil {
		for _, line := range cs.footer {
			b.WriteString(line)
			b.WriteByte('\n')
		}
	}
	return b.Bytes()
}

// quote 把字符串编码为 JSON 字符串字面量（string 的 json.Marshal 不会失败）。
func quote(s string) string {
	q, _ := json.Marshal(s)
	return string(q)
}

// factLiteral 按事实值类型渲染 JSON 字面量。
func factLiteral(v model.Value) string {
	switch v.Kind {
	case model.KindString:
		return quote(v.Str)
	case model.KindNumber:
		return v.Num
	default:
		return strconv.FormatBool(v.Bool)
	}
}

// targetJSON 手写单个 target 的紧凑 JSON 对象，保证字段顺序与省略规则稳定。
func targetJSON(t model.Target) string {
	var b strings.Builder
	b.WriteString("{ \"fact\": " + quote(t.Fact) + ", \"file\": " + quote(t.File) + ", \"format\": " + quote(t.Format))
	if t.Path != "" {
		b.WriteString(", \"path\": " + quote(t.Path))
	}
	if t.Pattern != "" {
		b.WriteString(", \"pattern\": " + quote(t.Pattern))
	}
	if t.Encode != "" || t.EncodeSet {
		b.WriteString(", \"encode\": " + quote(t.EncodeKind()))
	}
	b.WriteString(" }")
	return b.String()
}

// SaveFile 先校验 cfg，再把规范形式写入 path，并报告文件是否实际发生变化。
//
// 内容相同就不落盘，避免只读命令产生无意义 mtime 变化；写入使用原子替换。
func SaveFile(path string, c *Config) (bool, error) {
	if err := Validate(c); err != nil {
		return false, errs.New(errs.EConfig, "%v", err)
	}
	next := marshalCanonical(c, c.comments)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return false, errs.New(errs.EIO, "读取 %s 失败: %v", path, err)
	}
	// 外部编辑竞态保护：LoadFile 记录的源哈希必须与当前文件一致。
	if c.hasSource && sha256.Sum256(old) != c.sourceHash {
		return false, errs.New(errs.EIO,
			"事实文件在读取后被外部修改，已放弃写入: %s（请重新执行命令）", path)
	}
	if bytes.Equal(old, next) {
		return false, nil
	}
	if err := write.WriteFileAtomic(path, next, write.ModeOf(path)); err != nil {
		return false, errs.New(errs.EIO, "写入 %s 失败: %v", path, err)
	}
	return true, nil
}

// Diff 渲染当前文件与 cfg 之间的待提交变化，供 --dry-run 使用。
func Diff(path string, c *Config) (string, error) {
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return "", errs.New(errs.EIO, "读取 %s 失败: %v", path, err)
	}
	return LineDiff(filepath.Base(path), string(old), string(marshalCanonical(c, c.comments))), nil
}

// LineDiff 生成确定性、尽量精简的行级 diff：省略公共前后缀行，
// 变化行分别以 '-' / '+' 前缀展示。
func LineDiff(name, old, next string) string {
	if old == next {
		return ""
	}
	split := func(s string) []string {
		lines := strings.Split(s, "\n")
		// 末尾换行会产生一个空元素，这里去掉以统一行数计算。
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		return lines
	}
	a, b := split(old), split(next)
	// 先找公共前缀，再从剩余部分尾部找公共后缀，只输出真正变化的中段。
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var out strings.Builder
	out.WriteString("--- " + name + "\n+++ " + name + "\n")
	for _, line := range a[pre : len(a)-suf] {
		out.WriteString("- " + line + "\n")
	}
	for _, line := range b[pre : len(b)-suf] {
		out.WriteString("+ " + line + "\n")
	}
	return out.String()
}
