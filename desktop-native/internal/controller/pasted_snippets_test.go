package controller

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestPastedSnippetsThresholdComposeAndUTF8Cap(t *testing.T) {
	if ShouldCollapsePastedText("short text\nline 2") {
		t.Fatal("short text should not collapse")
	}
	if !ShouldCollapsePastedText("1\r\n2\r\n3\r\n4\r\n5\r\n6") {
		t.Fatal("6 CRLF lines must collapse")
	}
	if !ShouldCollapsePastedText(strings.Repeat("中", PastedSnippetMinRunes)) {
		t.Fatal("500 runes must collapse")
	}

	raw := "first line\r\n\r\nline 3\r\nline 4\r\nline 5\r\nline 6"
	sn := NewPastedSnippet("sn-1", raw)
	if sn.Lines != 6 || sn.Label != "粘贴片段 · 6 行" || sn.Preview != "first line" {
		t.Fatalf("unexpected snippet: %+v", sn)
	}
	got := ComposePromptWithSnippets("请帮我看报错", []PastedSnippet{sn})
	if !strings.HasPrefix(got, "请帮我看报错\n\nfirst line\n\nline 3") {
		t.Fatalf("unexpected composed prompt: %q", got)
	}

	huge := strings.Repeat("测", MaxPastedSnippetBytes)
	capped := NewPastedSnippet("sn-2", huge)
	if len(capped.Text) > MaxPastedSnippetBytes || !utf8.ValidString(capped.Text) {
		t.Fatalf("expected valid UTF-8 capped snippet, len=%d", len(capped.Text))
	}
	if gotOnly := ComposePromptWithSnippets("   ", []PastedSnippet{sn}); gotOnly != sn.Text {
		t.Fatalf("snippet-only compose mismatch: %q", gotOnly)
	}
}
