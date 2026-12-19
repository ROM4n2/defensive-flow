package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

type fakeWorkspaceManager struct {
	repoInfo workspace.RepoHead
	session  workspace.Session
}

func (f fakeWorkspaceManager) InspectRepo(context.Context, string) (workspace.RepoHead, error) {
	return f.repoInfo, nil
}
func (f fakeWorkspaceManager) Prepare(context.Context, string, string, string, workflow.Task) (workspace.Session, error) {
	return f.session, nil
}
func (f fakeWorkspaceManager) Open(context.Context, string, string, int) (workspace.Session, error) {
	return f.session, nil
}
func (f fakeWorkspaceManager) ReadCommitDiff(_ context.Context, _, fromSHA, toSHA string, _ workspace.DiffOptions) (workspace.DiffResult, error) {
	return workspace.DiffResult{FromSHA: fromSHA, ToSHA: toSHA, Files: []workspace.DiffFileStat{{Path: "p.go", Status: "M"}}}, nil
}

type fakeSession struct {
	root   string
	dir    string
	parent string
	child  string
}

func (s *fakeSession) Root() string                                { return s.root }
func (s *fakeSession) BuilderDir() string                          { return s.dir }
func (s *fakeSession) Parent() string                              { return s.parent }
func (s *fakeSession) CheckSource(context.Context) error           { return nil }
func (s *fakeSession) CheckBuilder(context.Context, string) error  { return nil }
func (s *fakeSession) CheckClean(context.Context, string, string) error { return nil }
func (s *fakeSession) Commit(context.Context, string) (string, error) {
	s.parent = s.child
	return s.child, nil
}
func (s *fakeSession) Checkout(context.Context, workflow.Key) (string, error) {
	return filepath.Join(s.root, "verify-1"), nil
}

type fakeExec struct{ name string }

func (f fakeExec) Name() string { return f.name }
func (fakeExec) Execute(_ context.Context, req executor.Request) (executor.Outcome, error) {
	if req.DiagnosticLog != nil {
		_, _ = req.DiagnosticLog.Write([]byte("fake-diag\n"))
	}
	return executor.Outcome{Version: "fake-1.0"}, nil
}

type fakeVerifier struct{}

func (fakeVerifier) Name() string { return "fake" }
func (fakeVerifier) Verify(_ context.Context, req verifier.Request) (verifier.Outcome, error) {
	attemptDir := filepath.Join(req.OutDir, "attempts", "1")
	if err := os.MkdirAll(attemptDir, 0o700); err != nil {
		return verifier.Outcome{}, err
	}
	stdout := []byte(strings.Join([]string{
		`{"Action":"start","Package":"example.org/p"}`,
		`{"Action":"run","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"pass","Package":"example.org/p","Test":"TestF"}`,
		`{"Action":"pass","Package":"example.org/p"}`,
	}, "\n") + "\n")
	stderr := []byte{}
	if err := os.WriteFile(filepath.Join(attemptDir, "stdout.log"), stdout, 0o600); err != nil {
		return verifier.Outcome{}, err
	}
	if err := os.WriteFile(filepath.Join(attemptDir, "stderr.log"), stderr, 0o600); err != nil {
		return verifier.Outcome{}, err
	}
	code := 0
	start := time.Date(2026, 12, 19, 1, 0, 0, 0, time.UTC)
	r := evidence.Result{
		Key:         req.Key,
		Package:     req.Task.Package,
		Test:        req.Task.Test,
		Argv:        evidence.GoTestArgv(),
		Tree:        "verify-1",
		Before:      req.Key.Candidate,
		After:       req.Key.Candidate,
		CleanBefore: true,
		CleanAfter:  true,
		Start:       start,
		End:         start.Add(time.Second),
		Code:        &code,
		Stdout:      "stdout.log",
		Stderr:      "stderr.log",
		OutHash:     evidence.Sum(stdout),
		ErrHash:     evidence.Sum(stderr),
	}
	r.Assessment = r.Assess(stdout)
	if err := evidence.WriteCanonicalJSON(filepath.Join(attemptDir, "result.json"), r); err != nil {
		return verifier.Outcome{}, err
	}
	detail, hash, err := evidence.ReadResultDetail(req.OutDir, req.Key, req.Task.Package, req.Task.Test)
	if err != nil {
		return verifier.Outcome{}, err
	}
	return verifier.Outcome{Report: detail.Report, ResultHash: hash}, nil
}

func TestServiceWithInjectedFakePortsNoGit(t *testing.T) {
	root := t.TempDir()
	fakeRepo := filepath.Join(root, "repo")
	outDir := filepath.Join(root, "out")
	baseSHA := strings.Repeat("1", 40)
	childSHA := strings.Repeat("a", 40)

	svc := NewServiceWithDeps(Dependencies{
		Workspaces: fakeWorkspaceManager{
			repoInfo: workspace.RepoHead{Root: fakeRepo, Branch: "refs/heads/main", HeadSHA: baseSHA, Clean: true, HasGoMod: true, EditPaths: []string{"p.go"}},
			session:  &fakeSession{root: filepath.Join(root, "wt"), dir: filepath.Join(root, "wt", "builder"), parent: baseSHA, child: childSHA},
		},
		Executors: executor.NewRegistry(fakeExec{name: "custom-acp"}),
		Verifiers: fakeVerifier{},
	})

	task := workflow.Task{
		SchemaVersion: 1, Revision: "1", Brief: "b", Acceptance: "a", ADR: "d", Plan: "p",
		BaseSHA: baseSHA, EditPath: "p.go", Package: "example.org/p", Test: "TestF",
	}
	view, err := svc.Init(t.Context(), InitRequest{Repo: fakeRepo, OutDir: outDir, Builder: "custom-acp", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if view.Builder != "custom-acp" || view.Gate != workflow.GateConfirmTask {
		t.Fatalf("unexpected init view: %+v", view)
	}
	if _, err := svc.ConfirmTask(t.Context(), outDir, view.SpecSHA256); err != nil {
		t.Fatal(err)
	}
	stepView, err := svc.ExecuteStep(t.Context(), StepRequest{RunDir: outDir}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stepView.Stage != workflow.Verify || stepView.Gate != workflow.GateReviewDelivery || stepView.Candidate != childSHA {
		t.Fatalf("unexpected step view: %+v", stepView)
	}
	// 验证自定义执行器也能读取诊断日志。
	diag, err := svc.ReadLog(LogRequest{RunDir: outDir, Attempt: 1, Stream: "diagnostic"})
	if err != nil || !strings.Contains(diag.Content, "fake-diag") {
		t.Fatalf("expected custom executor diagnostic log, got %+v err=%v", diag, err)
	}
}

type cancelOnReturnExec struct{ cancel context.CancelFunc }

func (cancelOnReturnExec) Name() string { return "cancel-on-return" }
func (e cancelOnReturnExec) Execute(context.Context, executor.Request) (executor.Outcome, error) {
	e.cancel()
	return executor.Outcome{Version: "1.0"}, nil
}

type failIfCalledVerifier struct{ t *testing.T }

func (failIfCalledVerifier) Name() string { return "never" }
func (v failIfCalledVerifier) Verify(context.Context, verifier.Request) (verifier.Outcome, error) {
	v.t.Fatal("verifier must not be called after context cancellation")
	return verifier.Outcome{}, nil
}

type cancelOnReturnBuilder struct {
	source string
	cancel context.CancelFunc
}

func (b cancelOnReturnBuilder) Source() string { return b.source }
func (b cancelOnReturnBuilder) Edit(context.Context, string, workflow.Task, string) error {
	b.cancel()
	return nil
}

type cancelOnReturnVerifier struct{ cancel context.CancelFunc }

func (cancelOnReturnVerifier) Name() string { return "cancel-on-return-verifier" }
func (v cancelOnReturnVerifier) Verify(context.Context, verifier.Request) (verifier.Outcome, error) {
	v.cancel()
	return verifier.Outcome{}, nil
}

func TestExecuteStepStopsCancelledWhenCtxExpiresOnNilEditErr(t *testing.T) {
	baseSHA := strings.Repeat("1", 40)
	childSHA := strings.Repeat("b", 40)
	task := workflow.Task{
		SchemaVersion: 1, Revision: "1", Brief: "b", Acceptance: "a", ADR: "d", Plan: "p",
		BaseSHA: baseSHA, EditPath: "p.go", Package: "example.org/p", Test: "TestF",
	}

	t.Run("executor_registry", func(t *testing.T) {
		root := t.TempDir()
		fakeRepo := filepath.Join(root, "repo")
		outDir := filepath.Join(root, "out")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		svc := NewServiceWithDeps(Dependencies{
			Workspaces: fakeWorkspaceManager{
				repoInfo: workspace.RepoHead{Root: fakeRepo, Branch: "refs/heads/main", HeadSHA: baseSHA, Clean: true, HasGoMod: true, EditPaths: []string{"p.go"}},
				session:  &fakeSession{root: filepath.Join(root, "wt"), dir: filepath.Join(root, "wt", "builder"), parent: baseSHA, child: childSHA},
			},
			Executors: executor.NewRegistry(cancelOnReturnExec{cancel: cancel}),
			Verifiers: failIfCalledVerifier{t: t},
		})
		v, err := svc.Init(t.Context(), InitRequest{Repo: fakeRepo, OutDir: outDir, Builder: "cancel-on-return", Task: &task})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmTask(t.Context(), outDir, v.SpecSHA256); err != nil {
			t.Fatal(err)
		}
		stepView, err := svc.ExecuteStep(ctx, StepRequest{RunDir: outDir}, nil)
		if err == nil {
			t.Fatal("expected cancelled error")
		}
		if stepView.StopReason != "cancelled" {
			t.Fatalf("expected stop_reason=cancelled, got %+v (err=%v)", stepView, err)
		}
		if stepView.LastError == nil || !strings.Contains(stepView.LastError.Detail, "context canceled") {
			t.Fatalf("expected LastError.Detail to contain context canceled, got %+v", stepView.LastError)
		}
	})

	t.Run("builder_factory", func(t *testing.T) {
		root := t.TempDir()
		fakeRepo := filepath.Join(root, "repo")
		outDir := filepath.Join(root, "out")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		svc := NewServiceWithDeps(Dependencies{
			Workspaces: fakeWorkspaceManager{
				repoInfo: workspace.RepoHead{Root: fakeRepo, Branch: "refs/heads/main", HeadSHA: baseSHA, Clean: true, HasGoMod: true, EditPaths: []string{"p.go"}},
				session:  &fakeSession{root: filepath.Join(root, "wt"), dir: filepath.Join(root, "wt", "builder"), parent: baseSHA, child: childSHA},
			},
			Verifiers: failIfCalledVerifier{t: t},
		})
		svc.builderFactory = func(source string) (Builder, error) {
			return cancelOnReturnBuilder{source: source, cancel: cancel}, nil
		}
		v, err := svc.Init(t.Context(), InitRequest{Repo: fakeRepo, OutDir: outDir, Builder: "claude", Task: &task})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmTask(t.Context(), outDir, v.SpecSHA256); err != nil {
			t.Fatal(err)
		}
		stepView, err := svc.ExecuteStep(ctx, StepRequest{RunDir: outDir}, nil)
		if err == nil {
			t.Fatal("expected cancelled error")
		}
		if stepView.StopReason != "cancelled" {
			t.Fatalf("expected stop_reason=cancelled, got %+v (err=%v)", stepView, err)
		}
		if stepView.LastError == nil || !strings.Contains(stepView.LastError.Detail, "context canceled") {
			t.Fatalf("expected LastError.Detail to contain context canceled, got %+v", stepView.LastError)
		}
	})

	t.Run("verifier_nil_err_after_cancel", func(t *testing.T) {
		root := t.TempDir()
		fakeRepo := filepath.Join(root, "repo")
		outDir := filepath.Join(root, "out")
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()

		svc := NewServiceWithDeps(Dependencies{
			Workspaces: fakeWorkspaceManager{
				repoInfo: workspace.RepoHead{Root: fakeRepo, Branch: "refs/heads/main", HeadSHA: baseSHA, Clean: true, HasGoMod: true, EditPaths: []string{"p.go"}},
				session:  &fakeSession{root: filepath.Join(root, "wt"), dir: filepath.Join(root, "wt", "builder"), parent: baseSHA, child: childSHA},
			},
			Executors: executor.NewRegistry(fakeExec{name: "custom-acp"}),
			Verifiers: cancelOnReturnVerifier{cancel: cancel},
		})
		v, err := svc.Init(t.Context(), InitRequest{Repo: fakeRepo, OutDir: outDir, Builder: "custom-acp", Task: &task})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := svc.ConfirmTask(t.Context(), outDir, v.SpecSHA256); err != nil {
			t.Fatal(err)
		}
		stepView, err := svc.ExecuteStep(ctx, StepRequest{RunDir: outDir}, nil)
		if err == nil {
			t.Fatal("expected cancelled error")
		}
		if stepView.StopReason != "cancelled" {
			t.Fatalf("expected stop_reason=cancelled, got %+v (err=%v)", stepView, err)
		}
		if stepView.LastError == nil || !strings.Contains(stepView.LastError.Detail, "context canceled") {
			t.Fatalf("expected LastError.Detail to contain context canceled, got %+v", stepView.LastError)
		}
	})
}
