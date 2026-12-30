package controller

import (
	"slices"
	"testing"
)

func TestSplitCommandArgs(t *testing.T) {
	got, err := SplitCommandArgs(`gh auth login --hostname "github.com" -p 'https'`)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	want := []string{"gh", "auth", "login", "--hostname", "github.com", "-p", "https"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q want %q", got, want)
	}
	if _, err := SplitCommandArgs("   "); err == nil {
		t.Fatal("expected error for blank command")
	}
	if _, err := SplitCommandArgs(`echo "unclosed`); err == nil {
		t.Fatal("expected error for unclosed quote")
	}
}
