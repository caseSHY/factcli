// Package model defines the data structures shared by all internal packages.
package model

import (
	"math/big"
	"strconv"
	"strings"
)

// Kind is the type of a fact value.
type Kind uint8

const (
	KindString Kind = iota
	KindNumber
	KindBool
)

// Value is a single authoritative fact value: string, number, or bool.
type Value struct {
	Kind Kind
	Str  string
	Num  string
	Bool bool
}

// String returns a string fact value.
func String(s string) Value { return Value{Kind: KindString, Str: s} }

// Number returns a number fact value. n must be a JSON number literal.
func Number(n string) Value { return Value{Kind: KindNumber, Num: n} }

// Boolean returns a bool fact value.
func Boolean(b bool) Value { return Value{Kind: KindBool, Bool: b} }

// Literal renders the value as it appears in facts.json.
func (v Value) Literal() string {
	switch v.Kind {
	case KindNumber:
		return v.Num
	case KindBool:
		return strconv.FormatBool(v.Bool)
	default:
		return strconv.Quote(v.Str)
	}
}

// RawLiteral renders the value for encode=raw (no quotes, no escaping).
func (v Value) RawLiteral() string {
	switch v.Kind {
	case KindNumber:
		return v.Num
	case KindBool:
		return strconv.FormatBool(v.Bool)
	default:
		return v.Str
	}
}

// ParseNumber parses a JSON / JSON5 number literal into an exact rational.
// Underscores are ignored, hex literals and exponents are accepted.
func ParseNumber(s string) (*big.Rat, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsRune(s, '/') {
		return nil, false
	}
	s = strings.ReplaceAll(s, "_", "")
	for _, p := range []string{"0b", "0B", "0o", "0O"} {
		if strings.HasPrefix(s, p) {
			return nil, false
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, false
	}
	return r, true
}
