package model_test

import (
	"testing"

	"github.com/caseSHY/factcli/internal/model"
)

func TestParseNumberEquality(t *testing.T) {
	equal := [][2]string{
		{"1000000", "1_000_000"},
		{"1e3", "1000"},
		{"1.50", "1.5"},
		{"0x10", "16"},
		{".5", "0.5"},
		{"5.", "5"},
		{"+3", "3"},
		{"-0", "0"},
	}
	for _, pair := range equal {
		a, okA := model.ParseNumber(pair[0])
		b, okB := model.ParseNumber(pair[1])
		if !okA || !okB || a.Cmp(b) != 0 {
			t.Fatalf("%q should equal %q", pair[0], pair[1])
		}
	}
	invalid := []string{"", "abc", "1/2", "Infinity", "NaN", "1..2", "0b101"}
	for _, s := range invalid {
		if _, ok := model.ParseNumber(s); ok {
			t.Fatalf("%q should not parse", s)
		}
	}
}

func TestValueLiterals(t *testing.T) {
	if got := model.String("a b").Literal(); got != `"a b"` {
		t.Fatalf("Literal = %s", got)
	}
	if got := model.String("a b").RawLiteral(); got != "a b" {
		t.Fatalf("RawLiteral = %s", got)
	}
	if got := model.Number("1e3").Literal(); got != "1e3" {
		t.Fatalf("number literal = %s", got)
	}
	if got := model.Boolean(true).RawLiteral(); got != "true" {
		t.Fatalf("bool literal = %s", got)
	}
}
