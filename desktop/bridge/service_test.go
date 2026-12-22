package bridge

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestMain(m *testing.M) {
	if os.Getenv("DFS_BRIDGE_FAKE_CODEX") == "" {
		cleanup := func() {}
		if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" {
			if dir, err := os.MkdirTemp("", "dfs-bridge-test-home-*"); err == nil {
				_ = os.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(dir, "config"))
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
	if err := os.WriteFile(filepath.Join(repo, "p.go"), []byte("package desk\nfunc Value() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "init", "-b", "main")
	runGit(t, repo, "config", "user.name", "Test")
	runGit(t, repo, "config", "user.email", "test@example.com")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-m", "init")
	headSHA := runGit(t, repo, "rev-parse", "HEAD")
	return repo, filepath.Join(root, "run"), workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "desktop test",
		Acceptance:    "ok",
		BaseSHA:       headSHA,
		Verify:        workflow.VerifySpec{Kind: workflow.VerifyKindCommand, Command: []string{"git", "status"}},
		Roles:         workflow.RoleBindings{Planner: "codex-cli", Builder: "codex-cli"},
	}
}

func TestWorkbenchServiceRegistrationAndInspectRepo(t *testing.T) {
	wb := NewWorkbenchService(app.NewService())
	_ = application.NewService(wb)

	repo, _, task := makeDesktopFixture(t)
	headSHA := task.BaseSHA
	res := wb.InspectRepo(repo)
	if res.Error != nil || res.Repo == nil {
		t.Fatalf("InspectRepo failed: %+v", res)
	}
	if res.Repo.HeadSHA != headSHA || !res.Repo.Clean {
		t.Fatalf("unexpected RepoInfo: %+v", res.Repo)
	}

	// 验证 PickDirectory 回调绑定与空回退错误。
	if noPicker := wb.PickDirectory("pick"); noPicker.Error == nil {
		t.Fatal("expected error when picker is unset")
	}
	wb.SetPickers(func(title string) (string, error) { return repo, nil }, nil)
	if picked := wb.PickDirectory("pick"); picked.Error != nil || picked.Path != repo {
		t.Fatalf("unexpected PickDirectory result: %+v", picked)
	}

	if wb.HasActiveSteps() {
		t.Fatal("expected no active steps initially")
	}
	if !wb.CancelAllAndWait(time.Second) {
		t.Fatal("expected CancelAllAndWait to return true when idle")
	}
}
