package workflow

import (
	"strings"
	"testing"
)

func TestValidProfileID(t *testing.T) {
	for _, good := range []string{"opencode-acp", "codex_cli", "a", "agent1"} {
		if !ValidProfileID(good) {
			t.Fatalf("expected %q valid", good)
		}
	}
	for _, bad := range []string{"", "-bad", "Bad", "a/b", strings.Repeat("a", 65)} {
		if ValidProfileID(bad) {
			t.Fatalf("expected %q invalid", bad)
		}
	}
}

func TestValidateScopePath(t *testing.T) {
	if err := ValidateScopePath("internal/app/fsutil.go"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, bad := range []string{"", "/abs", "a\\b", "../escape", "C:/win", "dir/"} {
		if err := ValidateScopePath(bad); err == nil {
			t.Fatalf("expected %q rejected", bad)
		}
	}
}

func TestValidateTaskAndReviewReport(t *testing.T) {
	digest := strings.Repeat("a", 64)
	sha := strings.Repeat("b", 40)
	task := Task{
		SchemaVersion: TaskSchemaVersion,
		Revision:      "1",
		Brief:         "demo",
		Acceptance:    "ok",
		BaseSHA:       sha,
		Scope:         []string{"internal/app"},
		Verify:        VerifySpec{Kind: VerifyKindCommand, Command: []string{"go", "test", "./..."}},
		Roles:         RoleBindings{Planner: "codex-cli", Builder: "opencode-acp"},
	}
	if err := ValidateTask(task, "run-1", digest); err != nil {
		t.Fatalf("expected valid task, got %v", err)
	}
	task.Scope = []string{"../bad"}
	if err := ValidateTask(task, "run-1", digest); err == nil {
		t.Fatal("expected invalid scope rejected")
	}

	rep := ReviewReport{Attempt: 1, Candidate: sha, ReviewerProfile: "codex-cli", Verdict: "approve", Summary: "ok"}
	if err := ValidateReviewReport(rep); err != nil {
		t.Fatalf("expected valid review report, got %v", err)
	}
	rep.Verdict = "maybe"
	if err := ValidateReviewReport(rep); err == nil {
		t.Fatal("expected invalid verdict rejected")
	}
}
