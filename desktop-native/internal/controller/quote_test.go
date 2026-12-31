package controller

import (
	"strings"
	"testing"
)

func TestFormatEvidenceQuoteFileSource(t *testing.T) {
	q := EvidenceQuote{
		ID:        "file:a.go:10-20",
		Source:    QuoteSourceFile,
		Path:      "internal/app/a.go",
		StartLine: 10,
		EndLine:   20,
		Snippet:   "func hello() {}",
	}
	got := FormatEvidenceQuote(q)
	for _, want := range []string{"引用 文件", "internal/app/a.go", "L10-L20", "func hello() {}"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in formatted file quote:\n%s", want, got)
		}
	}
}
