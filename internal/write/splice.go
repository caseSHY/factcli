// Package write implements byte-range splicing and atomic file replacement.
package write

import (
	"bytes"
	"errors"
	"sort"
)

// Edit replaces content[Start:End) with Replacement.
type Edit struct {
	Start       int
	End         int
	Replacement []byte
}

// Splice applies edits to content without touching bytes outside the ranges.
func Splice(content []byte, edits []Edit) ([]byte, error) {
	sorted := make([]Edit, len(edits))
	copy(sorted, edits)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Start < sorted[j].Start })
	var buf bytes.Buffer
	last := 0
	for _, e := range sorted {
		if e.Start < last || e.Start > e.End || e.End > len(content) {
			return nil, errors.New("invalid edit range")
		}
		buf.Write(content[last:e.Start])
		buf.Write(e.Replacement)
		last = e.End
	}
	buf.Write(content[last:])
	return buf.Bytes(), nil
}
