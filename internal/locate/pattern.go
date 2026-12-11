package locate

import (
	"bytes"
	"strings"

	"github.com/caseSHY/factcli/internal/errs"
	"github.com/caseSHY/factcli/internal/model"
)

// MaxPatternFileBytes 是 pattern 定位器接受的最大文件大小（1 MiB）。
// 定位本身是线性扫描；限制文件与模板长度是为了给“歧义计数”与极端输入设上界。
const MaxPatternFileBytes = 1 << 20

// MaxPatternChars 是 pattern 模板的最大长度。
const MaxPatternChars = 256

// patternLocator 按“恰好一个 '*'”的模板定位取值区间。
type patternLocator struct{}

// Locate 在文件中查找模板 prefix*suffix 的唯一命中区间。
//
// 模板必须恰好含一个 '*'；suffix 为空时匹配到行尾。命中 0 处按 missing、
// 多处按 ambiguous 处理，保证 pattern 定位不会静默改写错误位置。
//
// 复杂度：时间 O(n)（n 为文件字节数）。前缀搜索单调前进；suffix 搜索区间
// 在成功命中后不重叠；一旦某次 suffix 缺失即结束。空间 O(命中数)，
// 用于在报告中给出精确的歧义计数。
func (patternLocator) Locate(content []byte, t model.Target) ([]model.Span, error) {
	tmpl := t.Pattern
	if len(tmpl) > MaxPatternChars || strings.Count(tmpl, "*") != 1 {
		return nil, errs.New(errs.EConfig, "pattern 必须恰好包含一个 '*' 且不超过 %d 字符", MaxPatternChars)
	}
	if len(content) > MaxPatternFileBytes {
		return nil, errs.New(errs.EConfig, "%s 超过 1 MiB，pattern 定位不支持", t.File)
	}
	star := strings.IndexByte(tmpl, '*')
	prefix, suffix := tmpl[:star], tmpl[star+1:]
	var spans []model.Span
	search := 0
	// 从上次命中之后继续搜索；零宽匹配必须前进一步，否则会无限循环。
	for search <= len(content) {
		pi := bytes.Index(content[search:], []byte(prefix))
		if pi < 0 {
			break
		}
		matchStart := search + pi + len(prefix)
		var matchEnd int
		if suffix == "" {
			matchEnd = matchStart
			for matchEnd < len(content) && content[matchEnd] != '\n' && content[matchEnd] != '\r' {
				matchEnd++
			}
		} else {
			si := bytes.Index(content[matchStart:], []byte(suffix))
			if si < 0 {
				// 当前前缀之后已经没有 suffix；后续前缀起点只会更靠后，
				// 同样不可能命中，因此直接结束扫描。
				// 这消除了“大量前缀 + 无 suffix”时重复扫描文件尾部的最坏 O(n²) 情况。
				break
			}
			matchEnd = matchStart + si
		}
		spans = append(spans, model.Span{Start: matchStart, End: matchEnd})
		// 有宽度时从命中末尾继续，避免同一段文本被重复计数；
		// 零宽命中则前进一个字节，保证循环收敛。
		if matchEnd > matchStart {
			search = matchEnd
		} else {
			search = matchStart + 1
		}
	}
	if len(spans) == 0 {
		return nil, missingMsg("通配符无命中")
	}
	if len(spans) > 1 {
		return nil, ambiguousMsg("命中 %d 处", len(spans))
	}
	return spans, nil
}
