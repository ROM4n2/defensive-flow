package bridge

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestMain(m *testing.M) {
	if os.Getenv("DFS_BRIDGE_FAKE_CODEX") == "" {
		cleanup := func() {}
		if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" || os.Getenv("DFS_FLOW_RUNS_DIR") == "" {
			if dir, err := os.MkdirTemp("", "dfs-bridge-test-home-*"); err == nil {
				if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" {
					_ = os.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(dir, "config"))
				}
				if os.Getenv("DFS_FLOW_RUNS_DIR") == "" {
					_ = os.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(dir, "runs"))
				}
				cleanup = func() { _ = os.RemoveAll(dir) }
			}
		}
		code := m.Run()
		cleanup()
		os.Exit(code)
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--version" {
		fmt.Println("codex-cli 1.0.0")
		os.Exit(0)
	}
	if len(args) == 2 && args[0] == "login" && args[1] == "status" {
		fmt.Println("logged in")
		os.Exit(0)
	}
	if os.Getenv("DFS_BRIDGE_FAKE_CODEX") == "hang" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	data := make([]byte, 0, 4096)
	buf := make([]byte, 1024)
	for {
		n, err := os.Stdin.Read(buf)
		if n > 0 {
			data = append(data, buf[:n]...)
		}
		if err != nil {
			break
		}
	}
	p := string(data)
	switch {
	case strings.Contains(p, "Planner"):
		fmt.Println("# Plan\nUpdate p.go to return 2.")
	case strings.Contains(p, "Reviewer"):
		fmt.Println(`{"verdict":"approve","summary":"ok","issues":[]}`)
	case strings.Contains(p, "Builder"):
		_ = os.WriteFile("p.go", []byte("package desk\nfunc Value() int { return 2 }\n"), 0o600)
		fmt.Println("edited")
	}
	os.Exit(0)
}

func installBridgeFakeCodex(t *testing.T, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	if runtime.GOOS == "windows" {
		shim := filepath.Join(binDir, "codex.cmd")
		body := fmt.Sprintf("@echo off\r\nset DFS_BRIDGE_FAKE_CODEX=%s\r\n\"%s\" %%*\r\n", mode, exe)
		if err := os.WriteFile(shim, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	} else {
		shim := filepath.Join(binDir, "codex")
		body := fmt.Sprintf("#!/bin/sh\nDFS_BRIDGE_FAKE_CODEX=%s exec %q \"$@\"\n", mode, exe)
		if err := os.WriteFile(shim, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := exec.LookPath("git")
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
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "return 2",
		Acceptance:    "go test ./... passes",
		BaseSHA:       baseSHA,
		Scope:         []string{"p.go"},
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: []string{"go", "test", "./..."},
		},
		Roles: workflow.RoleBindings{
			Planner:  "codex-cli",
			Builder:  "codex-cli",
			Reviewer: "codex-cli",
		},
		MaxAttempts: 3,
	}
	return repo, filepath.Join(root, "run-out"), task
}

func TestWorkbenchServiceFullFlowAndEvents(t *testing.T) {
	installBridgeFakeCodex(t, "ok")
	repo, outDir, task := makeDesktopFixture(t)

	var (
		mu     sync.Mutex
		events []string
	)
	wb := NewWorkbenchService(app.NewService())
	wb.SetEmitter(func(name string, _ any) {
		mu.Lock()
		events = append(events, name)
		mu.Unlock()
	})

	agentsRes := wb.ProbeAgents()
	if agentsRes.Error != nil || len(agentsRes.Agents) < 4 {
		t.Fatalf("unexpected ProbeAgents result: %+v", agentsRes)
	}

	repoRes := wb.InspectRepo(repo)
	if repoRes.Error != nil || repoRes.Repo == nil || !repoRes.Repo.Clean || repoRes.Repo.HeadSHA != task.BaseSHA {
		t.Fatalf("unexpected repo inspect result: %+v", repoRes)
	}

	initRes := wb.Init(app.InitRequest{Repo: repo, OutDir: outDir, Task: &task})
	if initRes.Error != nil || initRes.View == nil || initRes.View.SchemaVersion != 4 || initRes.View.Stage != workflow.Intake {
		t.Fatalf("unexpected init result: %+v", initRes)
	}

	planRes := wb.RunPlan(app.PlanRequest{RunDir: outDir})
	if planRes.Error != nil || planRes.View == nil || planRes.View.Stage != workflow.Plan || planRes.View.Gate != workflow.GateConfirmPlan {
		t.Fatalf("unexpected plan result: %+v", planRes)
	}

	confirmRes := wb.ConfirmPlan(app.ConfirmPlanRequest{RunDir: outDir, Note: "approved"})
	if confirmRes.Error != nil || confirmRes.View == nil || confirmRes.View.Stage != workflow.Build || !confirmRes.View.Actions.CanExecuteStep {
		t.Fatalf("unexpected confirm plan result: %+v", confirmRes)
	}

	stepRes := wb.ExecuteStep(app.StepRequest{RunDir: outDir})
	if stepRes.Error != nil || stepRes.View == nil || stepRes.View.Stage != workflow.Review || stepRes.View.Gate != workflow.GateReviewDelivery {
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

func TestWorkbenchServiceDialogPickers(t *testing.T) {
	base := t.TempDir()
	wb := NewWorkbenchService(app.NewService())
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
	if err := bindings.Add(application.NewService(NewWorkbenchService(app.NewService()))); err != nil {
		t.Fatalf("bindings.Add failed: %v", err)
	}
	const prefix = "github.com/ROM4n2/defensive-flow/desktop/bridge.WorkbenchService."
	methods := []string{
		"ProbeAgents",
		"Inspect",
		"InspectRepo",
		"PreviewSpecFile",
		"ComputeTaskDigest",
		"Init",
		"RunPlan",
		"ConfirmPlan",
		"ReturnPlan",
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
