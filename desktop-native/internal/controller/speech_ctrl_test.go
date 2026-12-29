package controller

import "testing"

func TestAppendTranscriptToDraft(t *testing.T) {
	cases := []struct {
		draft, text, want string
	}{
		{"", "你好世界", "你好世界"},
		{"   ", "fix bug", "fix bug"},
		{"请检查", "diff_tab.go", "请检查 diff_tab.go"},
		{"请检查 ", "diff_tab.go", "请检查 diff_tab.go"},
		{"hello", "   ", "hello"},
	}
	for _, tc := range cases {
		if got := AppendTranscriptToDraft(tc.draft, tc.text); got != tc.want {
			t.Fatalf("AppendTranscriptToDraft(%q, %q) = %q, want %q", tc.draft, tc.text, got, tc.want)
		}
	}
}
