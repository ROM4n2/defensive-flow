package bridge

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/wailsapp/wails/v3/pkg/application"
)

type desktopStubBuilder struct {
	source string
	fn     func(context.Context, string, workflow.Task, string) error
}

func (b *desktopStubBuilder) Source() string { return b.source }
func (b *desktopStubBuilder) Edit(ctx context.Context, dir string, q workflow.Task, feedback string) error {
	return b.fn(ctx, dir, q, feedback)
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := trial.GitPath()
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

func makeDesktopFixture(t *testing.T) (string, string, workflow.Task) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)

	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-b", "main")
	runGit(t, repo, "config", "user.name", "DesktopTest")
	runGit(t, repo, "config", "user.email", "desktop@example.org")
	for name, body := range map[string]string{
		"go.mod":    "module example.org/desk\n\ngo 1.26\n",
		"p.go":      "package desk\nfunc Value() int { return 0 }\n",
		"p_test.go": "package desk\nimport \"testing\"\nfunc TestValue(t *testing.T){ if Value()!=2 { t.Fatalf(\"got %d\", Value()) } }\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "base")
	baseSHA := runGit(t, repo, "rev-parse", "HEAD")

	task := workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "return 2",
		Acceptance:    "TestValue passes",
		ADR:           "ADR-0004",
		Plan:          "update p.go",
		BaseSHA:       baseSHA,
		EditPath:      "p.go",
		Package:       "example.org/desk",
		Test:          "TestValue",
	}
	return repo, filepath.Join(root, "run-out"), task
}

func TestWorkbenchServiceFullFlowAndEvents(t *testing.T) {
	repo, outDir, task := makeDesktopFixture(t)

	var (
		mu     sync.Mutex
		events []string
	)
	svc := app.NewService(func(source string) (trial.Builder, error) {
		return &desktopStubBuilder{
			source: source,
			fn: func(_ context.Context, dir string, _ workflow.Task, _ string) error {
				return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package desk\nfunc Value() int { return 2 }\n"), 0o600)
			},
		}, nil
	})
	wb := NewWorkbenchService(svc)
	wb.SetEmitter(func(name string, _ any) {
		mu.Lock()
		events = append(events, name)
		mu.Unlock()
	})

	repoRes := wb.InspectRepo(repo)
	if repoRes.Error != nil || repoRes.Repo == nil || !repoRes.Repo.Clean || repoRes.Repo.HeadSHA != task.BaseSHA {
		t.Fatalf("unexpected repo inspect result: %+v", repoRes)
	}

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Builder: "claude", Task: &task})
	if initRes.Error != nil || initRes.View == nil || initRes.View.Gate != workflow.GateConfirmTask {
		t.Fatalf("unexpected init result: %+v", initRes)
	}

	confirmRes := wb.ConfirmTask(outDir, initRes.View.SpecSHA256)
	if confirmRes.Error != nil || confirmRes.View == nil || confirmRes.View.Stage != workflow.Build || !confirmRes.View.Actions.CanExecuteStep {
		t.Fatalf("unexpected confirm result: %+v", confirmRes)
	}

	stepRes := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if stepRes.Error != nil || stepRes.View == nil || stepRes.View.Stage != workflow.Verify || stepRes.View.Gate != workflow.GateReviewDelivery {
		t.Fatalf("unexpected step result: %+v", stepRes)
	}

	logRes := wb.ReadEvidenceLog(outDir, 1, "stdout", 0, 4096)
	if logRes.Error != nil || logRes.Chunk == nil || logRes.Chunk.Content == "" {
		t.Fatalf("unexpected log result: %+v", logRes)
	}

	deliverRes := wb.ConfirmDelivery(outDir, stepRes.View.Candidate)
	if deliverRes.Error != nil || deliverRes.View == nil || deliverRes.View.Stage != workflow.Complete {
		t.Fatalf("unexpected deliver result: %+v", deliverRes)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(events) == 0 {
		t.Fatal("expected progress/update events to be emitted")
	}
}

func TestWorkbenchServiceDoubleStartGuardAndCancelAll(t *testing.T) {
	repo, outDir, task := makeDesktopFixture(t)
	started := make(chan struct{})

	svc := app.NewService(func(source string) (trial.Builder, error) {
		return &desktopStubBuilder{
			source: source,
			fn: func(ctx context.Context, _ string, _ workflow.Task, _ string) error {
				close(started)
				<-ctx.Done()
				return ctx.Err()
			},
		}, nil
	})
	wb := NewWorkbenchService(svc)

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Builder: "claude", Task: &task})
	if initRes.Error != nil {
		t.Fatalf("init failed: %+v", initRes.Error)
	}
	if res := wb.ConfirmTask(outDir, initRes.View.SpecSHA256); res.Error != nil {
		t.Fatalf("confirm failed: %+v", res.Error)
	}

	done := make(chan RunResponse, 1)
	go func() {
		done <- wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	}()

	defer wb.CancelAllAndWait(5 * time.Second)
	select {
	case <-started:
	case res := <-done:
		t.Fatalf("step exited before the builder started: %+v", res)
	case <-time.After(10 * time.Second):
		t.Fatal("step did not start the builder within 10s")
	}
	if !wb.HasActiveSteps() {
		t.Fatal("expected active step while builder is running")
	}

	dup := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if dup.Error == nil || dup.Error.Code != "run_locked" || !dup.Error.Retryable {
		t.Fatalf("expected run_locked on duplicate ExecuteStep, got %+v", dup)
	}

	if !wb.CancelAllAndWait(5 * time.Second) {
		t.Fatal("expected CancelAllAndWait to finish within timeout")
	}
	var res RunResponse
	select {
	case res = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cancelled step did not return its result")
	}
	if res.Error == nil || res.Error.Code != "cancelled" {
		t.Fatalf("expected cancelled error, got %+v", res)
	}
	if res.View == nil || res.View.StopReason != "cancelled" || res.View.Lock.Held {
		t.Fatalf("expected unlocked cancelled view, got %+v", res.View)
	}
	if wb.HasActiveSteps() {
		t.Fatal("expected no active steps after cancel")
	}
}

func TestWorkbenchServiceDialogPickers(t *testing.T) {
	base := t.TempDir()
	wb := NewWorkbenchService(app.NewService(nil))
	wb.SetPickers(
		func(title string) (string, error) { return filepath.Join(base, title), nil },
		func(title, _, _ string) (string, error) { return filepath.Join(base, title+".json"), nil },
	)
	dirRes := wb.PickDirectory("runs")
	if dirRes.Error != nil || !strings.HasSuffix(dirRes.Path, "runs") {
		t.Fatalf("unexpected pick dir: %+v", dirRes)
	}
	fileRes := wb.PickSpecFile("task")
	if fileRes.Error != nil || !strings.HasSuffix(fileRes.Path, "task.json") {
		t.Fatalf("unexpected pick file: %+v", fileRes)
	}
}

func TestWorkbenchServiceWailsBindingFQN(t *testing.T) {
	_ = application.New(application.Options{Name: "test"})
	bindings := application.NewBindings(nil, nil)
	if err := bindings.Add(application.NewService(NewWorkbenchService(app.NewService(nil)))); err != nil {
		t.Fatalf("bindings.Add failed: %v", err)
	}
	const prefix = "github.com/ROM4n2/defensive-flow/desktop/bridge.WorkbenchService."
	methods := []string{
		"Inspect",
		"InspectRepo",
		"PreviewSpecFile",
		"ComputeTaskDigest",
		"Init",
		"ConfirmTask",
		"ReturnTask",
		"ExecuteStep",
		"CancelStep",
		"ConfirmDelivery",
		"ReturnCandidate",
		"ReadEvidenceLog",
		"ReadLog",
		"ReadCandidateDiff",
		"Unlock",
		"PickDirectory",
		"PickSpecFile",
	}
	for _, name := range methods {
		fqn := prefix + name
		if got := bindings.Get(&application.CallOptions{MethodName: fqn}); got == nil {
			t.Fatalf("Wails v3 binding method not found for FQN %q", fqn)
		}
	}
}
