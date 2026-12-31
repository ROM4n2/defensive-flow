package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type stubDupProcRunner struct {
	lastSpec proc.Spec
	stdout   string
	stderr   string
	err      error
}

func (r *stubDupProcRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	r.lastSpec = spec
	if spec.Stdout != nil && r.stdout != "" {
		_, _ = spec.Stdout.Write([]byte(r.stdout))
	}
	if spec.Stderr != nil && r.stderr != "" {
		_, _ = spec.Stderr.Write([]byte(r.stderr))
	}
	return proc.Result{}, r.err
}

func TestExtractIssueSearchKeywordsSanitizesPathsAndSecrets(t *testing.T) {
	samplePath := "C:" + `\Users\alice\secret\repo`
	sampleSecret := "sk" + "-1234567890abcdef1234567890"
	kw := ExtractIssueSearchKeywords(
		"[Systemic] git stash fails on "+samplePath,
		"Token "+sampleSecret+" triggers literal-pathspecs bug in workspace",
	)
	if kw == "" {
		t.Fatal("expected non-empty keywords")
	}
	if strings.Contains(kw, "alice") || strings.Contains(kw, "sk-123456") {
		t.Fatalf("expected sanitized keywords, got %q", kw)
	}
	if !strings.Contains(kw, "stash") || !strings.Contains(kw, "literal-pathspecs") {
		t.Fatalf("expected meaningful keywords preserved, got %q", kw)
	}
}

func TestCheckSystemicIssueDuplicatesSuccessAndGracefulFallback(t *testing.T) {
	runner := &stubDupProcRunner{
		stdout: `[{"number":21,"title":"Workbench roadmap","url":"https://github.com/ROM4n2/defensive-flow/issues/21","state":"OPEN"}]`,
	}
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: filepath.Join(t.TempDir(), "sessions"),
		Proc:        runner,
	})
	svc.dfsLookPath = func(bin string) (string, error) {
		if bin == "gh" {
			return "/usr/bin/gh", nil
		}
		return "", errors.New("not found")
	}

	repo := t.TempDir()
	res, err := svc.CheckSystemicIssueDuplicates(context.Background(), CheckSystemicIssueDuplicatesRequest{
		Title:      "ACP fork timeout",
		Suggestion: "Avoid blocking on busy session",
		Repo:       repo,
		Limit:      5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !res.Available || len(res.Hits) != 1 || res.Hits[0].Number != 21 {
		t.Fatalf("unexpected hits: %+v", res)
	}
	if runner.lastSpec.Dir != repo || !slices.Contains(runner.lastSpec.Args, "list") || !slices.Contains(runner.lastSpec.Args, "open") {
		t.Fatalf("unexpected gh invocation: %+v", runner.lastSpec)
	}

	// Missing gh degrades gracefully.
	svc.dfsLookPath = func(string) (string, error) { return "", errors.New("missing") }
	miss, err := svc.CheckSystemicIssueDuplicates(context.Background(), CheckSystemicIssueDuplicatesRequest{Title: "ACP fork"})
	if err != nil || miss.Available || !strings.Contains(miss.Note, "gh") {
		t.Fatalf("expected graceful missing gh fallback, got err=%v res=%+v", err, miss)
	}

	// gh failure degrades gracefully.
	svc.dfsLookPath = func(string) (string, error) { return "/usr/bin/gh", nil }
	runner.err = errors.New("exit 1")
	runner.stderr = "not logged into github"
	failRes, err := svc.CheckSystemicIssueDuplicates(context.Background(), CheckSystemicIssueDuplicatesRequest{Title: "ACP fork"})
	if err != nil || failRes.Available || !strings.Contains(failRes.Note, "not logged") {
		t.Fatalf("expected graceful gh error fallback, got err=%v res=%+v", err, failRes)
	}
}
