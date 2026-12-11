package write_test

import (
	"bytes"
	"testing"

	"github.com/caseSHY/factcli/internal/write"
)

func TestSplice(t *testing.T) {
	content := []byte(`{"a": "1", "b": 2}`)
	edits := []write.Edit{
		{Start: 6, End: 9, Replacement: []byte(`"x"`)},
		{Start: 16, End: 17, Replacement: []byte(`3`)},
	}
	got, err := write.Splice(content, edits)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte(`{"a": "x", "b": 3}`)
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSplicePreservesOutsideBytes(t *testing.T) {
	content := []byte("\xef\xbb\xbfa\r\nb=1\r\nc")
	edits := []write.Edit{{Start: 8, End: 9, Replacement: []byte("2")}}
	got, err := write.Splice(content, edits)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte("\xef\xbb\xbfa\r\nb=2\r\nc")
	if !bytes.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestSpliceRejectsOverlap(t *testing.T) {
	if _, err := write.Splice([]byte("abcdef"), []write.Edit{{Start: 1, End: 4}, {Start: 3, End: 5}}); err == nil {
		t.Fatal("expected overlap error")
	}
	if _, err := write.Splice([]byte("abcdef"), []write.Edit{{Start: 2, End: 9}}); err == nil {
		t.Fatal("expected bounds error")
	}
}
