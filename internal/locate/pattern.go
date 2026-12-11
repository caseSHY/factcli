package locate

import (
	"bytes"
	"strings"

	"facts/internal/errs"
	"facts/internal/model"
)

// MaxPatternFileBytes is the largest file a pattern locator accepts (1 MiB).
const MaxPatternFileBytes = 1 << 20

// MaxPatternChars is the pattern template length limit.
const MaxPatternChars = 256

type patternLocator struct{}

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
				search += pi + 1
				continue
			}
			matchEnd = matchStart + si
		}
		spans = append(spans, model.Span{Start: matchStart, End: matchEnd})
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
