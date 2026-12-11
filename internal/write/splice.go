package write

import (
	"bytes"
	"errors"
	"sort"
)

// Edit 表示把 content[Start:End) 替换为 Replacement。
type Edit struct {
	Start       int
	End         int
	Replacement []byte
}

// Splice 按偏移拼接受管区间，区间之外的字节保持完全不变。
// edits 会先按 Start 排序；区间必须有序、不重叠且落在 content 内。
func Splice(content []byte, edits []Edit) ([]byte, error) {
	sorted := make([]Edit, len(edits))
	copy(sorted, edits)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	var buf bytes.Buffer
	last := 0
	for _, e := range sorted {
		// 重叠/越界区间会让写入错位，宁可报错也不静默拼接。
		if e.Start < last || e.Start > e.End || e.End > len(content) {
			return nil, errors.New("非法的编辑区间")
		}
		buf.Write(content[last:e.Start])
		buf.Write(e.Replacement)
		last = e.End
	}
	buf.Write(content[last:])
	return buf.Bytes(), nil
}
