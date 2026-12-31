package controller

import (
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestFuzzyMatchTextAndRankIndices(t *testing.T) {
	if !FuzzyMatchText("", "anything") {
		t.Fatal("empty query should match everything")
	}
	if !FuzzyMatchText("dtab", "desktop-native/views/diff_tab.go") {
		t.Fatal("expected fuzzy subsequence match for dtab")
	}
	if !FuzzyMatchText("diff tab", "desktop-native/views/diff_tab.go") {
		t.Fatal("expected multi-token match for 'diff tab'")
	}
	if FuzzyMatchText("diff zzz", "desktop-native/views/diff_tab.go") {
		t.Fatal("expected non-matching token to fail")
	}
	if !MatchDiffPath(`desktop-native\views\diff_tab.go`, "views/diff") {
		t.Fatal("expected Windows backslash path normalized before matching")
	}

	targets := []string{"internal/app/session.go", "desktop-native/views/diff_tab.go", "desktop-native/views/files_tab.go"}
	got := FuzzyRankIndices("dtab", targets)
	if len(got) == 0 || got[0] != 1 {
		t.Fatalf("expected diff_tab.go ranked first for dtab, got %v", got)
	}
	multi := FuzzyRankIndices("views tab", targets)
	if !slices.Equal(multi, []int{1, 2}) && !slices.Equal(multi, []int{2, 1}) {
		t.Fatalf("expected both views/*_tab.go matched, got %v", multi)
	}
}

func TestPartitionStagedIndicesAndFilterModelChoices(t *testing.T) {
	staged, unstaged := PartitionStagedIndices([]bool{false, true, false, true})
	if !slices.Equal(staged, []int{1, 3}) || !slices.Equal(unstaged, []int{0, 2}) {
		t.Fatalf("unexpected partition: staged=%v unstaged=%v", staged, unstaged)
	}

	choices := []workflow.ConfigOptionChoice{
		{Value: "gpt-5", Name: "GPT 5", Group: "OpenAI"},
		{Value: "claude-sonnet-4", Name: "Claude Sonnet 4", Group: "Anthropic"},
		{Value: "claude-opus-4", Name: "Claude Opus 4", Group: "Anthropic"},
	}
	matched := FilterModelChoices(choices, "cson")
	if len(matched) == 0 || matched[0].Value != "claude-sonnet-4" {
		t.Fatalf("expected claude-sonnet-4 first for cson, got %+v", matched)
	}
	all := FilterModelChoices(choices, "  ")
	if len(all) != len(choices) {
		t.Fatalf("empty query should return all choices, got %d", len(all))
	}
}
