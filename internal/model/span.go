package model

// Span 是文件内的半开字节区间 [Start, End)。
type Span struct {
	// Start 是区间起始偏移（包含）。
	Start int
	// End 是区间结束偏移（不包含）。
	End int
}
