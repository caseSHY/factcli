package model

// Span is a half-open byte interval [Start, End) inside a file.
type Span struct {
	Start int
	End   int
}
