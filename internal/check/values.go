// 本文件负责值比较、编码、篡改基线比较与 JSON 字符串处理。
package check

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/caseSHY/factcli/internal/locate"
	"github.com/caseSHY/factcli/internal/model"
	"github.com/caseSHY/factcli/internal/vcs"
)

// isTampered 判断受管区间自 HEAD 之后是否被手工修改。
//
// 未跟踪（不在 HEAD 中）的文件没有基线，视为干净；基线定位失败或区间数量
// 发生变化都按“已篡改”处理（宁可阻止，也不覆盖用户内容）。
func (e *engine) isTampered(content []byte, spans []model.Span, t model.Target) bool {
	baseline, tracked := vcs.ShowHEAD(e.root, t.File)
	if !tracked {
		return false
	}
	baseSpans, err := locate.Locate(baseline, t)
	if err != nil || len(baseSpans) != len(spans) {
		return true
	}
	trim := t.Format == model.FormatInline
	for i := range spans {
		cur := tokenKey(content[spans[i].Start:spans[i].End], t.EncodeKind(), trim)
		base := tokenKey(baseline[baseSpans[i].Start:baseSpans[i].End], t.EncodeKind(), trim)
		if cur != base {
			return true
		}
	}
	return false
}

// matchValue 报告原始 token 是否等于事实值。
func matchValue(raw []byte, v model.Value, encode string, trim bool) bool {
	s := bytes.TrimSpace(raw)
	switch v.Kind {
	case model.KindString:
		if encode == model.EncodeJSON {
			if len(s) < 2 || (s[0] != '"' && s[0] != '\'') {
				return false
			}
			text, ok := decodeJSONString(s)
			return ok && text == v.Str
		}
		if trim {
			return string(s) == v.Str
		}
		return string(raw) == v.Str
	case model.KindNumber:
		if encode == model.EncodeJSON && len(s) > 0 && (s[0] == '"' || s[0] == '\'') {
			return false
		}
		if bytesEqualString(s, v.Num) {
			return true
		}
		// 数字先比字面量，再退化为精确有理数比较（容忍 1e2 与 100 等等价写法）。
		a, ok := model.ParseNumber(string(s))
		b, ok2 := model.ParseNumber(v.Num)
		return ok && ok2 && a.Cmp(b) == 0
	default:
		lit := strconv.FormatBool(v.Bool)
		if encode == model.EncodeJSON || trim {
			return string(s) == lit
		}
		return string(raw) == lit
	}
}

// bytesEqualString 在不分配内存的前提下比较字节切片与字符串。
func bytesEqualString(b []byte, s string) bool {
	if len(b) != len(s) {
		return false
	}
	for i := range b {
		if b[i] != s[i] {
			return false
		}
	}
	return true
}

// encodeValue 把一个事实值渲染到目标区间，遵循 encode 设置并沿用样本的引号风格。
func encodeValue(v model.Value, sample []byte, encode string) []byte {
	if encode != model.EncodeJSON {
		return []byte(v.RawLiteral())
	}
	switch v.Kind {
	case model.KindString:
		return jsonQuote(v.Str, quoteOf(sample))
	case model.KindNumber:
		return []byte(v.Num)
	default:
		return []byte(strconv.FormatBool(v.Bool))
	}
}

// quoteOf 从样本值推断引号风格，沿用文件中已有的单/双引号，减少无谓 diff。
func quoteOf(sample []byte) byte {
	s := bytes.TrimSpace(sample)
	if len(s) >= 2 && (s[0] == '\'' || s[0] == '"') && s[len(s)-1] == s[0] {
		return s[0]
	}
	return '"'
}

// jsonQuote 用指定引号把字符串编码为 JSON 字符串字面量（含控制字符转义）。
func jsonQuote(s string, q byte) []byte {
	var b bytes.Buffer
	b.WriteByte(q)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case ch == '\\' || ch == q:
			b.WriteByte('\\')
			b.WriteByte(ch)
		case ch == '\n':
			b.WriteString(`\n`)
		case ch == '\r':
			b.WriteString(`\r`)
		case ch == '\t':
			b.WriteString(`\t`)
		case ch == '\b':
			b.WriteString(`\b`)
		case ch == '\f':
			b.WriteString(`\f`)
		case ch < 0x20:
			fmt.Fprintf(&b, `\u%04x`, ch)
		default:
			b.WriteByte(ch)
		}
	}
	b.WriteByte(q)
	return b.Bytes()
}

// decodeJSONString 解码目标文件中的 JSON 字符串 token（支持单/双引号）。
func decodeJSONString(s []byte) (string, bool) {
	if len(s) < 2 {
		return "", false
	}
	q := s[0]
	if s[len(s)-1] != q {
		return "", false
	}
	var b strings.Builder
	for i := 1; i < len(s)-1; i++ {
		ch := s[i]
		if ch != '\\' {
			b.WriteByte(ch)
			continue
		}
		i++
		if i >= len(s)-1 {
			return "", false
		}
		switch esc := s[i]; esc {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+4 >= len(s) {
				return "", false
			}
			var r rune
			for k := i + 1; k <= i+4; k++ {
				d := hexVal(s[k])
				if d < 0 {
					return "", false
				}
				r = r*16 + rune(d)
			}
			b.WriteRune(r)
			i += 4
		default:
			b.WriteByte(esc)
		}
	}
	return b.String(), true
}

// hexVal 返回十六进制字符的数值；非法字符返回 -1。
func hexVal(ch byte) int {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0')
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10
	}
	return -1
}

// tokenKey 把原始 token 规范化为可比较的 key，用于与 HEAD 基线比较。
//
// JSON 编码下字符串解码后带 "s:" 前缀、数字化为有理数带 "n:" 前缀，
// 其余字面量带 "l:"；raw 编码则保留原始字节（inline 值先 trim），
// 这样等价写法（如不同引号、1e2 与 100）不会被误判为人工修改。
func tokenKey(raw []byte, encode string, trim bool) string {
	s := bytes.TrimSpace(raw)
	if encode == model.EncodeJSON {
		if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') {
			if text, ok := decodeJSONString(s); ok {
				return "s:" + text
			}
		}
		if n, ok := model.ParseNumber(string(s)); ok {
			return "n:" + n.RatString()
		}
		return "l:" + string(s)
	}
	if trim {
		s = bytes.TrimSpace(raw)
	}
	return "r:" + string(s)
}
