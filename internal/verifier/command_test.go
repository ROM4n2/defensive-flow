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

func setupCommandVerifyFixture(t *testing.T, cmd []string) (outDir string, key workflow.Key, task workflow.Task) {
	t.Helper()
	outDir = t.TempDir()
	cand := strings.Repeat("a", 40)
	task = workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "run command verifier",
		Acceptance:    "exits 0",
		BaseSHA:       strings.Repeat("1", 40),
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: cmd,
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

func TestCommandVerifierClassifications(t *testing.T) {
	cases := []struct {
		name        string
		run         func(context.Context, proc.Spec) (proc.Result, error)
		cleanBefore error
		cleanAfter  error
		wantOutcome string
		wantReason  string
	}{
		{
			name: "pass",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte("all checks passed\n"))
				return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
			},
			wantOutcome: "accepted",
			wantReason:  "",
		},
		{
			name: "reject_nonzero",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stderr.Write([]byte("unit test failed\n"))
				return proc.Result{ExitCode: 2, Exited: true, Fault: proc.FaultNone}, errors.New("exit 2")
			},
			wantOutcome: "rejected",
			wantReason:  "command_failed",
		},
		{
			name: "drift_after_run",
			run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
				_, _ = spec.Stdout.Write([]byte("wrote temp file\n"))
				return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
			},
			cleanAfter:  errors.New("dirty worktree"),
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
			outDir, key, task := setupCommandVerifyFixture(t, []string{"custom-tool", "--flag", "value"})
			v := NewRouter(fakeRunner{run: tc.run})
			calls := 0
			outcome, err := v.Verify(t.Context(), Request{
				OutDir:      outDir,
				WorktreeDir: filepath.Join(t.TempDir(), "verify-1"),
				Key:         key,
				Task:        task,
				CheckClean: func(context.Context, string, string) error {
					calls++
					if calls == 1 {
						return tc.cleanBefore
					}
					return tc.cleanAfter
				},
			})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if calls != 2 {
				t.Fatalf("expected CheckClean called before and after (2 times), got %d", calls)
			}
			if outcome.Report.Outcome != tc.wantOutcome || outcome.Report.Reason != tc.wantReason {
				t.Fatalf("got %+v, want outcome=%q reason=%q", outcome.Report, tc.wantOutcome, tc.wantReason)
			}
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

func TestCommandVerifierPreDirtyAndCancel(t *testing.T) {
	t.Run("dirty_before_run_fails", func(t *testing.T) {
		outDir, key, task := setupCommandVerifyFixture(t, []string{"echo", "ok"})
		called := false
		v := NewCommandVerifier(fakeRunner{run: func(context.Context, proc.Spec) (proc.Result, error) {
			called = true
			return proc.Result{ExitCode: 0, Exited: true}, nil
		}})
		_, err := v.Verify(t.Context(), Request{
			OutDir:      outDir,
			WorktreeDir: filepath.Join(t.TempDir(), "verify-1"),
			Key:         key,
			Task:        task,
			CheckClean:  func(context.Context, string, string) error { return errors.New("dirty before") },
		})
		if err == nil || called {
			t.Fatalf("expected pre-dirty rejection without executing command (err=%v, called=%v)", err, called)
		}
	})

	t.Run("cancelled_does_not_write_result", func(t *testing.T) {
		outDir, key, task := setupCommandVerifyFixture(t, []string{"echo", "ok"})
		v := NewCommandVerifier(fakeRunner{run: func(context.Context, proc.Spec) (proc.Result, error) {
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
	})

	t.Run("tampered_result_detected_by_read_detail", func(t *testing.T) {
		outDir, key, task := setupCommandVerifyFixture(t, []string{"echo", "ok"})
		v := NewCommandVerifier(fakeRunner{run: func(_ context.Context, spec proc.Spec) (proc.Result, error) {
			_, _ = spec.Stdout.Write([]byte("ok\n"))
			return proc.Result{ExitCode: 0, Exited: true}, nil
		}})
		if _, err := v.Verify(t.Context(), Request{
			OutDir:      outDir,
			WorktreeDir: filepath.Join(t.TempDir(), "verify-1"),
			Key:         key,
			Task:        task,
			CheckClean:  func(context.Context, string, string) error { return nil },
		}); err != nil {
			t.Fatal(err)
		}
		// 篡改 stdout.log 必须被 ReadDetail 拦截。
		if err := os.WriteFile(filepath.Join(outDir, "attempts", "1", "stdout.log"), []byte("forged\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := evidence.ReadDetail(outDir, key); err == nil {
			t.Fatal("expected tampered stdout.log to fail ReadDetail")
		}
	})
}
