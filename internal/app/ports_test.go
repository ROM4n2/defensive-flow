package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

type fakeWS struct {
	repoInfo workspace.RepoHead
	sess     workspace.Session
}

func (f fakeWS) InspectRepo(context.Context, string) (workspace.RepoHead, error) {
	return f.repoInfo, nil
}
func (f fakeWS) Prepare(context.Context, string, string, string, workflow.Task) (workspace.Session, error) {
	return f.sess, nil
}
func (f fakeWS) Open(context.Context, string, string, int) (workspace.Session, error) {
	return f.sess, nil
}
func (f fakeWS) ReadCommitDiff(context.Context, string, string, string, workspace.DiffOptions) (workspace.DiffResult, error) {
	return workspace.DiffResult{}, nil
}
func (f fakeWS) ReadCommitGraph(context.Context, string, workspace.GraphOptions) (workspace.CommitGraphResult, error) {
	return workspace.CommitGraphResult{}, nil
}
func (f fakeWS) ReadCommitDetail(context.Context, string, string, int64) (workspace.CommitDetail, error) {
	return workspace.CommitDetail{}, nil
}
func (f fakeWS) ReadWorkingTreeStatus(context.Context, string) ([]workspace.WorkingTreeFile, error) {
	return nil, nil
}
func (f fakeWS) ReadWorkingTreeDiff(context.Context, string, workspace.DiffOptions) (workspace.WorkingTreeDiffResult, error) {
	return workspace.WorkingTreeDiffResult{}, nil
}
func (f fakeWS) DiscardWorkingTreeFile(context.Context, string, string) error {
	return nil
}

type fakeSess struct {
	root   string
	bdir   string
	parent string
	cand   string
}

func (s fakeSess) Root() string                                { return s.root }
func (s fakeSess) BuilderDir() string                          { return s.bdir }
func (s fakeSess) Parent() string                              { return s.parent }
func (s fakeSess) Commit(context.Context, string, string) (string, error) { return s.cand, nil }
func (s fakeSess) Checkout(context.Context, workflow.Key) (string, error) {
	return filepath.Join(s.root, "verify-1"), nil
}
func (s fakeSess) CheckSource(context.Context) error               { return nil }
func (s fakeSess) CheckBuilder(context.Context, string) error      { return nil }
func (s fakeSess) CheckClean(context.Context, string, string) error { return nil }

func TestServiceCustomPortsInjection(t *testing.T) {
	root := t.TempDir()
	fakeRepo := filepath.Join(root, "repo")
	outDir := filepath.Join(root, "out")
	if err := os.Mkdir(fakeRepo, 0o700); err != nil {
		t.Fatal(err)
	}
	baseSHA := strings.Repeat("1", 40)
	candSHA := strings.Repeat("a", 40)

	profiles := executor.NewProfileRegistry(executor.AgentProfile{
		ID:       "custom-acp",
		Label:    "Custom ACP",
		Protocol: executor.ProtocolACP,
		Driver:   "acp",
		Command:  "custom-acp-bin",
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleBuilder, workflow.RoleReviewer},
	})
	svc := NewServiceWithDeps(Dependencies{
		Workspaces: fakeWS{
			repoInfo: workspace.RepoHead{Root: fakeRepo, Branch: "refs/heads/main", HeadSHA: baseSHA, Clean: true, HasGoMod: false},
			sess:     fakeSess{root: filepath.Join(root, "wt"), bdir: filepath.Join(root, "wt", "builder"), parent: baseSHA, cand: candSHA},
		},
		Profiles: profiles,
		Invoker: scriptedInvoker{fn: func(_ context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			if req.Role == workflow.RolePlanner {
				return executor.InvokeResult{Text: "# Plan\nEdit app.ts."}, nil
			}
			return executor.InvokeResult{Text: "done"}, nil
		}},
		Verifiers: verifier.NewRouter(fakeProcRunner{}),
	})

	task := workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "update non-go repo",
		Acceptance:    "pass",
		BaseSHA:       baseSHA,
		Verify:        workflow.VerifySpec{Kind: workflow.VerifyKindCommand, Command: []string{"echo", "ok"}},
		Roles:         workflow.RoleBindings{Planner: "custom-acp", Builder: "custom-acp"},
	}
	v, err := svc.Init(t.Context(), InitRequest{Repo: fakeRepo, OutDir: outDir, Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if v.Roles.Builder != "custom-acp" || v.SchemaVersion != 4 {
		t.Fatalf("unexpected custom init view: %+v", v)
	}
	if _, err := svc.RunPlan(t.Context(), PlanRequest{RunDir: outDir}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmPlan(t.Context(), ConfirmPlanRequest{RunDir: outDir}); err != nil {
		t.Fatal(err)
	}
	v, err = svc.ExecuteStep(t.Context(), StepRequest{RunDir: outDir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery || v.Candidate != candSHA {
		t.Fatalf("unexpected custom step view: %+v", v)
	}
	// 确认 run.json 规范解码。
	raw, _ := os.ReadFile(filepath.Join(outDir, "run.json"))
	var snap workbenchSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil || snap.SchemaVersion != 4 {
		t.Fatalf("unexpected snapshot: %v", err)
	}
}

type fakeProcRunner struct{}

func (fakeProcRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	if spec.Stdout != nil {
		_, _ = spec.Stdout.Write([]byte("ok\n"))
	}
	return proc.Result{ExitCode: 0, Exited: true, Fault: proc.FaultNone}, nil
}

func TestAcquireRunLockDoesNotBreakOnCorruptSnapshot(t *testing.T) {
	root := t.TempDir()
	outDir := filepath.Join(root, "out")
	if err := os.Mkdir(outDir, 0o700); err != nil {
		t.Fatal(err)
	}
	svc := NewService()
	unlock, err := svc.acquireRunLock(outDir, "test", "step")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if _, err := svc.acquireRunLock(outDir, "test", "step"); err == nil {
		t.Fatal("expected run_locked contention error")
	}
	var ae *AppError
	if _, err := svc.Inspect(outDir); !errors.As(err, &ae) || ae.Code != "evidence" {
		t.Fatalf("expected evidence error for missing run.json, got %v", err)
	}
}
