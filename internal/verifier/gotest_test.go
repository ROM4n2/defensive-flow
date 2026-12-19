package verifier

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeRunner struct {
	run func(ctx context.Context, spec proc.Spec) (proc.Result, error)
}

func (f fakeRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	return f.run(ctx, spec)
}

func setupVerifyFixture(t *testing.T) (outDir string, key workflow.Key, task workflow.Task) {
	t.Helper()
	outDir = t.TempDir()
	cand := strings.Repeat("a", 40)
	task = workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "sort",
		Acceptance:    "works",
		BaseSHA:       strings.Repeat("1", 40),
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindGoTest,
			Package: "example.org/p",
			Test:    "TestF",
		},
		Roles: workflow.RoleBindings{
			Planner: "agy-acp",
			Builder: "opencode-acp",
		},
	}
	raw, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "task.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	key = workflow.Key{RunID: "wb-1", SpecSHA256: evidence.TaskDigest(raw), Attempt: 1, Candidate: cand}
	return outDir, key, task
}

func passStream() string {
	return strings.Join([]string{
		`{"Action":"start","Package":"example.org/p"}`,
		`{"Action":"run","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"pass","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"pass","Package":"example.org/p"}`,
	}, "\n") + "\n"
}

func failStream() string {
	return strings.Join([]string{
		`{"Action":"start","Package":"example.org/p"}`,
		`{"Action":"run","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"fail","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"fail","Package":"example.org/p"}`,
	}, "\n") + "\n"
}

func TestGoTestVerifierClassifications(t *testing.T) {
	cases := []struct {
		name        string
		run         func(context.Context, proc.Spec) (proc.Result, error)
		cleanErr    error
		wantOutcome string
		wantReason  string
	}{
		{
			name: "accepted",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte(passStream()))
				return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
			},
			wantOutcome: "accepted",
			wantReason:  "",
		},
		{
			name: "rejected",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte(failStream()))
				return proc.Result{ExitCode: 1, Exited: true, Fault: proc.FaultNone}, errors.New("exit 1")
			},
			wantOutcome: "rejected",
			wantReason:  "test_failed",
		},
		{
			name: "build_error",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte(`{"Action":"build-fail","Package":"example.org/p"}` + "\n"))
				return proc.Result{ExitCode: 1, Exited: true, Fault: proc.FaultNone}, errors.New("exit 1")
			},
			wantOutcome: "blocked",
			wantReason:  "build_error",
		},
		{
			name: "drift",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte(passStream()))
				return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
			},
			cleanErr:    errors.New("dirty tree"),
			wantOutcome: "blocked",
			wantReason:  "drift",
		},
		{
			name: "idle_timeout",
			run: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
				return proc.Result{Fault: proc.FaultIdleTimeout}, proc.ErrIdle
			},
			wantOutcome: "blocked",
			wantReason:  "idle_timeout",
		},
		{
			name: "ceiling_timeout",
			run: func(_ context.Context, _ proc.Spec) (proc.Result, error) {
				return proc.Result{Fault: proc.FaultCeilingTimeout}, proc.ErrCeiling
			},
			wantOutcome: "blocked",
			wantReason:  "ceiling_timeout",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			outDir, key, task := setupVerifyFixture(t)
			v := NewGoTestVerifier(fakeRunner{run: tc.run})
			cleanCalls := 0
			outcome, err := v.Verify(t.Context(), Request{
				OutDir:      outDir,
				WorktreeDir: filepath.Join(t.TempDir(), "verify-1"),
				Key:         key,
				Task:        task,
				CheckClean: func(context.Context, string, string) error {
					cleanCalls++
					if cleanCalls == 1 {
						return nil
					}
					return tc.cleanErr
				},
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if outcome.Report.Outcome != tc.wantOutcome || outcome.Report.Reason != tc.wantReason {
				t.Fatalf("got %+v, want outcome=%q reason=%q", outcome.Report, tc.wantOutcome, tc.wantReason)
			}
			// 闭环复读：evidence.ReadDetail 必须一致。
			detail, hash, err := evidence.ReadDetail(outDir, key)
			if err != nil {
				t.Fatalf("ReadDetail failed: %v", err)
			}
			if detail.Report != outcome.Report || hash != outcome.ResultHash {
				t.Fatalf("round-trip mismatch: detail=%+v hash=%q vs outcome=%+v", detail.Report, hash, outcome)
			}
		})
	}
}

func TestGoTestVerifierCancelledDoesNotWriteResult(t *testing.T) {
	outDir, key, task := setupVerifyFixture(t)
	v := NewGoTestVerifier(fakeRunner{run: func(context.Context, proc.Spec) (proc.Result, error) {
		return proc.Result{Fault: proc.FaultCancelled}, context.Canceled
	}})
	_, err := v.Verify(t.Context(), Request{
		OutDir:      outDir,
		WorktreeDir: filepath.Join(t.TempDir(), "verify-1"),
		Key:         key,
		Task:        task,
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if _, serr := os.Stat(filepath.Join(outDir, "attempts", "1", "result.json")); !os.IsNotExist(serr) {
		t.Fatal("cancelled verification must not persist result.json")
	}
}
