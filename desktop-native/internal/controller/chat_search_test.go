package controller

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestChatSearchMatchesAndWrap(t *testing.T) {
	msgs := []app.SessionMessage{
		{ID: "1", Content: "Hello World"},
		{ID: "2", Thinking: "checking timeout error"},
		{ID: "3", Tools: []app.SessionToolEvent{{Title: "read config.go"}}},
		{ID: "4", Content: "all green"},
	}
	m := ChatSearchMatches(msgs, "TIMEOUT")
	if len(m) != 1 || m[0] != 1 {
		t.Fatalf("expected [1], got %+v", m)
	}
	m2 := ChatSearchMatches(msgs, "config.go")
	if len(m2) != 1 || m2[0] != 2 {
		t.Fatalf("expected [2], got %+v", m2)
	}
	if len(ChatSearchMatches(msgs, "   ")) != 0 {
		t.Fatal("blank query should return no matches")
	}
	if NextSearchIndex(0, 3, -1) != 2 || NextSearchIndex(2, 3, 1) != 0 {
		t.Fatal("NextSearchIndex did not wrap properly")
	}
}
