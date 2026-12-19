package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type scriptedInvoker struct {
	fn func(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error)
}

func (s scriptedInvoker) Invoke(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
	return s.fn(ctx, req)
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := proc.CachedLookPath("git")
	if err != nil {
		t.Fatalf("resolve git: %v", err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func makeRepoFixture(t *testing.T) (string, string, workflow.Task) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)

	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "init", "-b", "main")
	gitTest(t, repo, "config", "user.email", "test@example.org")
	gitTest(t, repo, "config", "user.name", "Workbench")
	for name, content := range map[string]string{
		"go.mod":     "module example.org/p\n\ngo 1.26\n",
		".gitignore": "junk\n",
		"p.go":       "package p\nfunc F() int { return 0 }\n",
		"p_test.go":  "package p\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() != 2 { t.Fatalf(\"got %d\", F()) } }\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "base")
	baseSHA := gitTest(t, repo, "rev-parse", "HEAD")

	task := workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "fix F to return 2",
		Acceptance:    "go test ./... passes",
		BaseSHA:       baseSHA,
		Scope:         []string{"p.go"},
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: []string{"go", "test", "./..."},
		},
		Roles: workflow.RoleBindings{
			Planner:  "agy-acp",
			Builder:  "opencode-acp",
			Reviewer: "codex-cli",
		},
		MaxAttempts: 3,
	}
	return repo, filepath.Join(root, "run-out"), task
}

func newV4Service(inv executor.Invoker) *Service {
	return NewServiceWithDeps(Dependencies{
		Invoker:   inv,
		Verifiers: verifier.NewRouter(proc.NewOSRunner()),
	})
}

func TestAppWorkbenchV4FullHeterogeneousLifecycle(t *testing.T) {
	repo, out, task := makeRepoFixture(t)
	ctx := t.Context()

	planCalls := 0
	buildCalls := 0
	reviewCalls := 0
	var seenBuilders []string
	var seenFeedback []string

	svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		switch req.Role {
		case workflow.RolePlanner:
			planCalls++
			if req.Permission != executor.PermReadOnly {
				return executor.InvokeResult{}, errors.New("planner must be read_only")
			}
			if planCalls == 2 && !strings.Contains(req.Prompt, "add edge cases") {
				return executor.InvokeResult{}, errors.New("expected plan return feedback in rev 2 prompt")
			}
			return executor.InvokeResult{Text: "# Plan rev\nUpdate p.go to return 2."}, nil
		case workflow.RoleBuilder:
			buildCalls++
			seenBuilders = append(seenBuilders, req.Profile.ID)
			seenFeedback = append(seenFeedback, req.Prompt)
			if req.Permission != executor.PermWorktreeWrite {
				return executor.InvokeResult{}, errors.New("builder must be worktree_write")
			}
			switch buildCalls {
			case 1:
				// 第 1 轮：opencode-acp 改成错误值 1，触发 Verify command_failed。
				return executor.InvokeResult{Text: "wrote 1"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 1 }\n"), 0o600)
			case 2:
				// 第 2 轮：换手给 codex-cli 改成正确值 2（带注释），触发 Review reject。
				return executor.InvokeResult{Text: "wrote 2 v1"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\n// draft\nfunc F() int { return 2 }\n"), 0o600)
			default:
				// 第 3 轮：继续修正后通过 Verify + Review approve。
				return executor.InvokeResult{Text: "wrote 2 clean"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			}
		case workflow.RoleReviewer:
			reviewCalls++
			if req.Permission != executor.PermReadOnly {
				return executor.InvokeResult{}, errors.New("reviewer must be read_only")
			}
			if reviewCalls == 1 {
				return executor.InvokeResult{Text: "```json\n{\"verdict\":\"reject\",\"summary\":\"remove draft comment\",\"issues\":[{\"severity\":\"low\",\"file\":\"p.go\",\"message\":\"drop draft comment\"}]}\n```"}, nil
			}
			return executor.InvokeResult{Text: `{"verdict":"approve","summary":"clean fix","issues":[]}`}, nil
		default:
			return executor.InvokeResult{}, errors.New("unexpected role")
		}
	}})

	// Init
	v, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if v.SchemaVersion != 4 || v.Stage != workflow.Intake || v.Gate != workflow.GateNone || !v.Actions.CanRunPlan {
		t.Fatalf("unexpected init view: %+v", v)
	}

	// RunPlan -> ReturnPlan -> RunPlan(override planner) -> ConfirmPlan
	v, err = svc.RunPlan(ctx, PlanRequest{RunDir: out}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Plan || v.Gate != workflow.GateConfirmPlan || v.Progress.PlanRevision != 1 {
		t.Fatalf("unexpected plan rev1 view: %+v", v)
	}
	v, err = svc.ReturnPlan(ctx, ReturnPlanRequest{RunDir: out, Reason: "add edge cases"})
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.RunPlan(ctx, PlanRequest{RunDir: out, OverridePlanner: "codex-cli"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Progress.PlanRevision != 2 || v.PlanRevisions[1].PlannerProfile != "codex-cli" {
		t.Fatalf("unexpected plan rev2 view: %+v", v)
	}
	v, err = svc.ConfirmPlan(ctx, ConfirmPlanRequest{RunDir: out, Note: "go ahead"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Build || !v.Actions.CanExecuteStep {
		t.Fatalf("unexpected confirm plan view: %+v", v)
	}

	// Step 1: opencode-acp -> Verify fail (command_failed) -> build / review_rejection
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil)
	if err != nil {
		t.Fatalf("step 1 should return business rejection view without error, got: %v", err)
	}
	if v.Stage != workflow.Build || v.Gate != workflow.GateReviewRejection || v.Attempts[0].Report.Reason != "command_failed" {
		t.Fatalf("unexpected step 1 view: %+v", v)
	}

	// Step 2: 显式换手 codex-cli -> Verify pass -> Review reject -> build / review_rejection
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out, OverrideBuilder: "codex-cli"}, nil)
	if err != nil {
		t.Fatalf("step 2 failed: %v", err)
	}
	if v.Stage != workflow.Build || v.Gate != workflow.GateReviewRejection || v.Attempts[1].BuilderProfile != "codex-cli" || v.Attempts[1].Review.Verdict != "reject" {
		t.Fatalf("unexpected step 2 view: %+v", v)
	}

	// Step 3: Verify pass -> Review approve -> review / review_delivery
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out, OverrideBuilder: "codex-cli"}, nil)
	if err != nil {
		t.Fatalf("step 3 failed: %v", err)
	}
	if v.Stage != workflow.Review || v.Gate != workflow.GateReviewDelivery || !v.Actions.CanConfirmDelivery {
		t.Fatalf("unexpected step 3 view: %+v", v)
	}

	// ConfirmDelivery -> complete
	v, err = svc.ConfirmDelivery(ctx, out, v.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Complete || v.Gate != workflow.GateNone {
		t.Fatalf("unexpected complete view: %+v", v)
	}

	// 核实跨调用重放 Inspect 字节一致。
	reloaded, err := svc.Inspect(out)
	if err != nil {
		t.Fatalf("Inspect replay failed: %v", err)
	}
	if reloaded.Stage != workflow.Complete || len(reloaded.Attempts) != 3 || len(reloaded.PlanRevisions) != 2 {
		t.Fatalf("unexpected reloaded view: %+v", reloaded)
	}
	if seenBuilders[0] != "opencode-acp" || seenBuilders[1] != "codex-cli" || seenBuilders[2] != "codex-cli" {
		t.Fatalf("unexpected builder handoff sequence: %v", seenBuilders)
	}
}

func TestAppWorkbenchV4CancelPersistsLastErrorAndUnlocks(t *testing.T) {
	repo, out, task := makeRepoFixture(t)
	started := make(chan struct{})
	svc := newV4Service(scriptedInvoker{fn: func(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		if req.Role == workflow.RolePlanner {
			return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
		}
		close(started)
		<-ctx.Done()
		return executor.InvokeResult{}, ctx.Err()
	}})

	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct {
		view RunView
		err  error
	}, 1)
	go func() {
		v, err := svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil)
		done <- struct {
			view RunView
			err  error
		}{view: v, err: err}
	}()

	select {
	case <-started:
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("builder did not start")
	}
	cancel()

	res := <-done
	var ae *AppError
	if !errors.As(res.err, &ae) || ae.Code != "cancelled" {
		t.Fatalf("expected cancelled AppError, got %+v (%v)", ae, res.err)
	}
	if res.view.StopReason != "cancelled" || res.view.LastError == nil || res.view.LastError.Code != "cancelled" || res.view.Lock.Held {
		t.Fatalf("expected detached persisted cancelled snapshot and released lock, got: stop=%q lastErr=%+v lock=%+v",
			res.view.StopReason, res.view.LastError, res.view.Lock)
	}
	// 确认 run.json 可通过 Inspect 完整重放且不含残留锁。
	reloaded, err := svc.Inspect(out)
	if err != nil {
		t.Fatalf("Inspect after cancel failed: %v", err)
	}
	if reloaded.LastError == nil || reloaded.LastError.Code != "cancelled" || reloaded.Lock.Held {
		t.Fatalf("unexpected reloaded cancelled state: %+v", reloaded)
	}
}

func TestAppWorkbenchV4ReviewProtocolFaultAndScopeViolation(t *testing.T) {
	t.Run("review_invalid_json_is_protocol_fault", func(t *testing.T) {
		repo, out, task := makeRepoFixture(t)
		svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			switch req.Role {
			case workflow.RolePlanner:
				return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
			case workflow.RoleBuilder:
				return executor.InvokeResult{Text: "done"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			default:
				return executor.InvokeResult{Text: "not valid json at all!"}, nil
			}
		}})
		if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
			t.Fatal(err)
		}
		v, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: out}, nil)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "protocol" {
			t.Fatalf("expected protocol fault on bad review JSON, got %+v (%v)", ae, err)
		}
		if v.StopReason != "protocol" || v.Stage != workflow.Review {
			t.Fatalf("expected stopped in Review with protocol fault, got stage=%s stop=%s", v.Stage, v.StopReason)
		}
	})

	t.Run("reviewer_invoke_error_is_executor_not_protocol", func(t *testing.T) {
		repo, out, task := makeRepoFixture(t)
		svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			switch req.Role {
			case workflow.RolePlanner:
				return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
			case workflow.RoleBuilder:
				return executor.InvokeResult{Text: "done"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			default:
				return executor.InvokeResult{}, errors.New("auth required (-32000)")
			}
		}})
		if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
			t.Fatal(err)
		}
		v, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: out}, nil)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "executor" {
			t.Fatalf("expected executor fault on reviewer invoke error, got %+v (%v)", ae, err)
		}
		if v.StopReason != "executor" || v.Stage != workflow.Review {
			t.Fatalf("expected stopped in Review with executor fault, got stage=%s stop=%s", v.Stage, v.StopReason)
		}
	})

	t.Run("skip_reviewer_is_per_attempt_only", func(t *testing.T) {
		repo, out, task := makeRepoFixture(t)
		reviewCalled := 0
		buildRound := 0
		svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			switch req.Role {
			case workflow.RolePlanner:
				return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
			case workflow.RoleBuilder:
				buildRound++
				code := "package p\nfunc F() int { return 2 }\n"
				if buildRound == 2 {
					code = "package p\n// r2\nfunc F() int { return 2 }\n"
				}
				return executor.InvokeResult{Text: "done"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte(code), 0o600)
			default:
				reviewCalled++
				return executor.InvokeResult{Text: `{"verdict":"approve","summary":"ok","issues":[]}`}, nil
			}
		}})
		if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
			t.Fatal(err)
		}
		// 第 1 轮传 SkipReviewer=true -> 跳过 review，但 run.Roles.Reviewer 必须保留 "codex-cli"。
		v, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: out, SkipReviewer: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery || v.Roles.Reviewer != "codex-cli" || reviewCalled != 0 {
			t.Fatalf("expected round 1 skip without clearing default reviewer, got stage=%s gate=%s reviewer=%q calls=%d", v.Stage, v.Gate, v.Roles.Reviewer, reviewCalled)
		}
		// 退回第 1 轮后第 2 轮不传 SkipReviewer -> 必须恢复执行默认 Reviewer。
		if _, err := svc.ReturnCandidate(t.Context(), ReturnRequest{RunDir: out, Candidate: v.Candidate, Reason: "re-run with reviewer"}); err != nil {
			t.Fatal(err)
		}
		v, err = svc.ExecuteStep(t.Context(), StepRequest{RunDir: out}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if v.Stage != workflow.Review || v.Gate != workflow.GateReviewDelivery || reviewCalled != 1 {
			t.Fatalf("expected round 2 to invoke default reviewer, got stage=%s gate=%s calls=%d", v.Stage, v.Gate, reviewCalled)
		}
	})

	t.Run("builder_scope_violation", func(t *testing.T) {
		repo, out, task := makeRepoFixture(t)
		svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			if req.Role == workflow.RolePlanner {
				return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
			}
			// 越界修改 go.mod。
			return executor.InvokeResult{Text: "oops"}, os.WriteFile(filepath.Join(req.WorkDir, "outside.txt"), []byte("bad"), 0o600)
		}})
		if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
			t.Fatal(err)
		}
		v, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: out}, nil)
		var ae *AppError
		if !errors.As(err, &ae) || ae.Code != "scope_violation" {
			t.Fatalf("expected scope_violation, got %+v (%v)", ae, err)
		}
		if v.StopReason != "scope_violation" {
			t.Fatalf("expected stop_reason=scope_violation, got %+v", v)
		}
	})
}

func TestAppWorkbenchV4SkipReviewerAndProbeAgents(t *testing.T) {
	repo, out, task := makeRepoFixture(t)
	task.Roles.Reviewer = ""
	svc := newV4Service(scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		if req.Role == workflow.RolePlanner {
			return executor.InvokeResult{Text: "# Plan\nEdit p.go."}, nil
		}
		return executor.InvokeResult{Text: "done"}, os.WriteFile(filepath.Join(req.WorkDir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
	}})
	avail := svc.ProbeAgents(t.Context())
	if len(avail) < 4 {
		t.Fatalf("expected at least 4 probed profiles, got %d", len(avail))
	}
	if _, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Task: &task}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: out}); err != nil {
		t.Fatal(err)
	}
	v, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: out}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery {
		t.Fatalf("expected Verify/GateReviewDelivery when reviewer skipped, got %+v", v)
	}
	v, err = svc.ConfirmDelivery(t.Context(), out, v.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Complete {
		t.Fatalf("expected Complete, got %+v", v)
	}
	// 确认 run.json 规范解码无误。
	raw, err := os.ReadFile(filepath.Join(out, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var snap workbenchSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.SchemaVersion != 4 {
		t.Fatalf("unexpected run.json: %v %+v", err, snap)
	}
}
