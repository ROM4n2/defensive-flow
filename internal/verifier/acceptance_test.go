package verifier

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const suiteCandSHA = "0123456789abcdef0123456789abcdef01234567"

func suiteSpec(criteria ...workflow.CriterionSpec) workflow.AcceptanceSpec {
	return workflow.AcceptanceSpec{
		SchemaVersion: workflow.AcceptanceSpecSchemaVersion,
		SpecVersion:   1,
		CreatedAt:     time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC),
		Criteria:      criteria,
	}
}

func commandCriterion(id string) workflow.CriterionSpec {
	return workflow.CriterionSpec{
		ID:       id,
		Title:    "Command " + id,
		Required: true,
		Kind:     workflow.CriterionKindCommand,
		Command:  []string{"fake-tool", "run"},
	}
}

func setupSuiteEval(t *testing.T, spec workflow.AcceptanceSpec, files map[string]string) (root, worktree string, saved workflow.AcceptanceSpec) {
	t.Helper()
	root = t.TempDir()
	worktree = t.TempDir()
	for rel, content := range files {
		full := filepath.Join(worktree, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := evidence.SaveAcceptanceSpec(root, spec); err != nil {
		t.Fatalf("save spec: %v", err)
	}
	var err error
	saved, err = evidence.LoadAcceptanceSpec(root, spec.SpecVersion)
	if err != nil {
		t.Fatalf("load spec: %v", err)
	}
	return root, worktree, saved
}

func passingRunner(calls *int) fakeRunner {
	return fakeRunner{run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
		*calls = *calls + 1
		_, _ = spec.Stdout.Write([]byte("ok\n"))
		return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
	}}
}

func evalSuite(t *testing.T, root, worktree string, saved workflow.AcceptanceSpec, runner proc.Runner, checkClean func(context.Context, string, string) error) workflow.AcceptanceEvidenceTable {
	t.Helper()
	ev := NewSuiteEvaluator(runner)
	table, err := ev.Evaluate(t.Context(), SuiteRequest{
		Root:         root,
		TributaryID:  "trib-a1",
		CandidateSHA: suiteCandSHA,
		Spec:         saved,
		WorktreeDir:  worktree,
		CheckClean:   checkClean,
	})
	if err != nil {
		t.Fatalf("evaluate suite: %v", err)
	}
	// 模拟协调者完成清理后发布权威表，保留原测试的持久化校验。
	if err := evidence.SaveAcceptanceTable(root, table); err != nil {
		t.Fatalf("publish suite: %v", err)
	}
	return table
}

func suiteItem(t *testing.T, table workflow.AcceptanceEvidenceTable, id string) workflow.CriterionEvidence {
	t.Helper()
	for _, item := range table.Items {
		if item.CriterionID == id {
			return item
		}
	}
	t.Fatalf("criterion %q missing from table", id)
	return workflow.CriterionEvidence{}
}

func TestSuiteEvaluatorBlocksWhenArtifactOrManualIncomplete(t *testing.T) {
	spec := suiteSpec(
		commandCriterion("ac-tests"),
		workflow.CriterionSpec{ID: "ac-artifact", Title: "Bundle exists", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "dist/bundle.js"},
		workflow.CriterionSpec{ID: "ac-manual", Title: "Manual UX", Required: true, Kind: workflow.CriterionKindManual},
	)

	t.Run("missing required artifact", func(t *testing.T) {
		root, worktree, saved := setupSuiteEval(t, spec, nil)
		calls := 0
		table := evalSuite(t, root, worktree, saved, passingRunner(&calls), nil)
		if calls != 1 {
			t.Fatalf("expected command executed once, got %d", calls)
		}
		if table.AllRequiredPassed {
			t.Fatal("missing required artifact must block all-required pass")
		}
		if got := suiteItem(t, table, "ac-tests").Status; got != workflow.CriterionStatusPassed {
			t.Fatalf("expected command passed, got %q", got)
		}
		if got := suiteItem(t, table, "ac-artifact").Status; got != workflow.CriterionStatusFailed {
			t.Fatalf("expected missing artifact failed, got %q", got)
		}
		if got := suiteItem(t, table, "ac-manual").Status; got != workflow.CriterionStatusPendingManual {
			t.Fatalf("expected manual pending_manual, got %q", got)
		}
		if table.Counts != (workflow.AcceptanceCounts{Passed: 1, Failed: 1, PendingManual: 1}) {
			t.Fatalf("unexpected counts: %+v", table.Counts)
		}
	})

	t.Run("artifact present but manual unconfirmed", func(t *testing.T) {
		root, worktree, saved := setupSuiteEval(t, spec, map[string]string{"dist/bundle.js": "bundle-content"})
		calls := 0
		table := evalSuite(t, root, worktree, saved, passingRunner(&calls), nil)
		if table.AllRequiredPassed {
			t.Fatal("unconfirmed manual criterion must block all-required pass")
		}
		if got := suiteItem(t, table, "ac-artifact").Status; got != workflow.CriterionStatusPassed {
			t.Fatalf("expected artifact passed, got %q", got)
		}
		if got := suiteItem(t, table, "ac-manual").Status; got != workflow.CriterionStatusPendingManual {
			t.Fatalf("expected manual pending_manual, got %q", got)
		}
		if table.Counts != (workflow.AcceptanceCounts{Passed: 2, PendingManual: 1}) {
			t.Fatalf("unexpected counts: %+v", table.Counts)
		}
	})
}

func TestSuiteEvaluatorUnrelatedGreenCommandDoesNotSatisfyArtifact(t *testing.T) {
	spec := suiteSpec(
		commandCriterion("ac-tests"),
		workflow.CriterionSpec{ID: "ac-dist", Title: "Required artifact", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "dist/required.js"},
	)
	root, worktree, saved := setupSuiteEval(t, spec, map[string]string{"src/unrelated.js": "green"})
	calls := 0
	table := evalSuite(t, root, worktree, saved, passingRunner(&calls), nil)
	if table.AllRequiredPassed {
		t.Fatal("green command must not satisfy missing artifact criterion")
	}
	cmd := suiteItem(t, table, "ac-tests")
	artifact := suiteItem(t, table, "ac-dist")
	if cmd.Status != workflow.CriterionStatusPassed {
		t.Fatalf("expected command passed, got %q", cmd.Status)
	}
	if artifact.Status != workflow.CriterionStatusFailed {
		t.Fatalf("expected artifact failed, got %q", artifact.Status)
	}
	if table.Counts != (workflow.AcceptanceCounts{Passed: 1, Failed: 1}) {
		t.Fatalf("unexpected counts: %+v", table.Counts)
	}
}

func TestArtifactCheckerRejectsEscapeAndGitPaths(t *testing.T) {
	checker := NewArtifactChecker()
	root := t.TempDir()
	worktree := filepath.Join(root, "wt")
	if err := os.MkdirAll(filepath.Join(worktree, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	acceptanceRoot := t.TempDir()
	if _, err := evidence.SaveAcceptanceSpec(acceptanceRoot, suiteSpec(commandCriterion("ac-base"))); err != nil {
		t.Fatal(err)
	}
	saved, err := evidence.LoadAcceptanceSpec(acceptanceRoot, 1)
	if err != nil {
		t.Fatal(err)
	}
	eval := CriterionContext{
		Root:         acceptanceRoot,
		WorktreeDir:  worktree,
		CandidateSHA: suiteCandSHA,
		SpecVersion:  saved.SpecVersion,
		SpecSHA256:   saved.SpecSHA256,
	}
	for _, tc := range []struct {
		name string
		path string
	}{
		{"parent escape", "../outside.txt"},
		{"git head", ".git/HEAD"},
		{"uppercase git", ".GIT/HEAD"},
		{"absolute path", "/etc/passwd"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := workflow.CriterionSpec{ID: "ac-escape", Title: "escape", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: tc.path}
			_, err := checker.Check(t.Context(), c, eval)
			if err == nil || !errors.Is(err, ErrArtifactEscape) {
				t.Fatalf("expected ErrArtifactEscape for %q, got %v", tc.path, err)
			}
		})
	}
	linkPath := filepath.Join(worktree, "link.txt")
	if err := os.Symlink(filepath.Join(root, "outside.txt"), linkPath); err == nil {
		c := workflow.CriterionSpec{ID: "ac-link", Title: "link", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "link.txt"}
		if _, err := checker.Check(t.Context(), c, eval); err == nil || !errors.Is(err, ErrArtifactEscape) {
			t.Fatalf("expected symlink escape rejection, got %v", err)
		}
		dangling := filepath.Join(worktree, "dangling.txt")
		if err := os.Symlink(filepath.Join(root, "missing.txt"), dangling); err == nil {
			c = workflow.CriterionSpec{ID: "ac-dangling", Title: "dangling", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "dangling.txt"}
			if _, err := checker.Check(t.Context(), c, eval); err == nil || !errors.Is(err, ErrArtifactEscape) {
				t.Fatalf("expected dangling symlink rejection, got %v", err)
			}
		}
	}
}

func TestSuiteEvaluatorGlobMatchesNestedArtifactAndVerifiesConstraints(t *testing.T) {
	content := "console.log('nested bundle');\n"
	digest := evidence.Sum([]byte(content))
	globCriterion := func(minBytes int64, expected string) workflow.CriterionSpec {
		return workflow.CriterionSpec{
			ID:             "ac-glob",
			Title:          "Nested bundle",
			Required:       true,
			Kind:           workflow.CriterionKindArtifact,
			ArtifactGlob:   "dist/**/*.js",
			MinBytes:       minBytes,
			ExpectedSHA256: expected,
		}
	}
	files := map[string]string{"dist/nested/app.js": content}

	t.Run("glob matches nested file with min bytes and sha", func(t *testing.T) {
		root, worktree, saved := setupSuiteEval(t, suiteSpec(globCriterion(10, digest)), files)
		table := evalSuite(t, root, worktree, saved, passingRunner(new(int)), nil)
		item := suiteItem(t, table, "ac-glob")
		if item.Status != workflow.CriterionStatusPassed || !table.AllRequiredPassed {
			t.Fatalf("expected glob artifact passed, got item=%+v table=%+v", item, table)
		}
	})

	t.Run("glob fails min bytes", func(t *testing.T) {
		root, worktree, saved := setupSuiteEval(t, suiteSpec(globCriterion(int64(len(content)+1), digest)), files)
		table := evalSuite(t, root, worktree, saved, passingRunner(new(int)), nil)
		item := suiteItem(t, table, "ac-glob")
		if item.Status != workflow.CriterionStatusFailed || table.AllRequiredPassed {
			t.Fatalf("expected min_bytes failure, got item=%+v", item)
		}
	})

	t.Run("glob fails sha mismatch", func(t *testing.T) {
		root, worktree, saved := setupSuiteEval(t, suiteSpec(globCriterion(10, strings.Repeat("f", 64))), files)
		table := evalSuite(t, root, worktree, saved, passingRunner(new(int)), nil)
		item := suiteItem(t, table, "ac-glob")
		if item.Status != workflow.CriterionStatusFailed || table.AllRequiredPassed {
			t.Fatalf("expected sha256 mismatch failure, got item=%+v", item)
		}
	})
}

func TestSuiteEvaluatorReusesCommandEvidenceWithinSameTuple(t *testing.T) {
	spec := suiteSpec(
		commandCriterion("ac-tests"),
		workflow.CriterionSpec{ID: "ac-artifact", Title: "Artifact", Required: true, Kind: workflow.CriterionKindArtifact, ArtifactPath: "dist/app.js"},
	)
	root, worktree, saved := setupSuiteEval(t, spec, map[string]string{"dist/app.js": "ok"})
	calls := 0
	runner := passingRunner(&calls)
	first := evalSuite(t, root, worktree, saved, runner, nil)
	if calls != 1 {
		t.Fatalf("expected 1 command execution, got %d", calls)
	}
	if !first.AllRequiredPassed {
		t.Fatalf("expected first evaluation passed: %+v", first)
	}
	cmd1 := suiteItem(t, first, "ac-tests")
	if cmd1.EvidenceRef == "" {
		t.Fatal("expected command evidence ref")
	}
	second := evalSuite(t, root, worktree, saved, runner, nil)
	if calls != 1 {
		t.Fatalf("expected command reused without re-run, got %d executions", calls)
	}
	cmd2 := suiteItem(t, second, "ac-tests")
	if cmd2.Status != workflow.CriterionStatusPassed || cmd2.ReusedFrom != cmd1.EvidenceRef {
		t.Fatalf("expected reused evidence, got %+v (original ref %q)", cmd2, cmd1.EvidenceRef)
	}
	if !second.AllRequiredPassed {
		t.Fatalf("expected second evaluation passed: %+v", second)
	}
}

func TestCommandCheckerDriftDuringRunBlocksCriterion(t *testing.T) {
	spec := suiteSpec(commandCriterion("ac-tests"))
	root, worktree, saved := setupSuiteEval(t, spec, nil)
	runner := fakeRunner{run: func(_ context.Context, procSpec proc.Spec) (proc.Result, error) {
		if err := os.WriteFile(filepath.Join(procSpec.Dir, "drift.txt"), []byte("dirty"), 0o600); err != nil {
			return proc.Result{Fault: proc.FaultProcess}, err
		}
		return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
	}}
	checkCalls := 0
	checkClean := func(_ context.Context, dir, _ string) error {
		checkCalls++
		if _, err := os.Stat(filepath.Join(dir, "drift.txt")); err == nil {
			return errors.New("worktree dirty")
		}
		return nil
	}
	table := evalSuite(t, root, worktree, saved, runner, checkClean)
	if checkCalls != 2 {
		t.Fatalf("expected pre/post CheckClean (2 calls), got %d", checkCalls)
	}
	item := suiteItem(t, table, "ac-tests")
	if item.Status != workflow.CriterionStatusBlocked || !strings.Contains(item.Summary, "drift") {
		t.Fatalf("expected blocked drift evidence, got %+v", item)
	}
	if table.AllRequiredPassed || table.Counts.Blocked != 1 {
		t.Fatalf("expected blocked table, got %+v", table)
	}
}

func TestSuiteEvaluatorFormalProofStaysUnverified(t *testing.T) {
	spec := suiteSpec(
		commandCriterion("ac-tests"),
		workflow.CriterionSpec{ID: "ac-formal", Title: "Formal proof reserved", Required: true, Kind: workflow.CriterionKindFormalProof},
	)
	root, worktree, saved := setupSuiteEval(t, spec, nil)
	calls := 0
	table := evalSuite(t, root, worktree, saved, passingRunner(&calls), nil)
	cmd := suiteItem(t, table, "ac-tests")
	formal := suiteItem(t, table, "ac-formal")
	if cmd.Status != workflow.CriterionStatusPassed || cmd.Kind != workflow.CriterionKindCommand {
		t.Fatalf("expected command criterion passed as command, got %+v", cmd)
	}
	if formal.Status != workflow.CriterionStatusUnverified || formal.Kind != workflow.CriterionKindFormalProof {
		t.Fatalf("expected formal_proof unverified, got %+v", formal)
	}
	if table.AllRequiredPassed {
		t.Fatal("formal_proof required criterion must block all-required pass")
	}
	if table.Counts != (workflow.AcceptanceCounts{Passed: 1, Unverified: 1}) {
		t.Fatalf("unexpected counts: %+v", table.Counts)
	}
}

func TestCommandCheckerCancelledRunBlocksCriterion(t *testing.T) {
	spec := suiteSpec(commandCriterion("ac-tests"))
	root, worktree, saved := setupSuiteEval(t, spec, nil)
	runner := fakeRunner{run: func(context.Context, proc.Spec) (proc.Result, error) {
		return proc.Result{Fault: proc.FaultCancelled}, context.Canceled
	}}
	table := evalSuite(t, root, worktree, saved, runner, nil)
	item := suiteItem(t, table, "ac-tests")
	if item.Status != workflow.CriterionStatusBlocked || !strings.Contains(item.Summary, "cancelled") {
		t.Fatalf("expected blocked cancelled evidence, got %+v", item)
	}
}
