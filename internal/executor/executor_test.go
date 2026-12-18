package executor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const fixedContent = "package p\nfunc F()int{return 2}\n"

func TestMain(m *testing.M) {
	mode := os.Getenv("DFS_EXEC_TEST_CHILD")
	if mode == "" {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	if strings.HasPrefix(mode, "claude-") {
		os.Exit(runFakeClaude(mode, args))
	}
	os.Exit(runFakeCodex(mode, args))
}

func runFakeClaude(mode string, args []string) int {
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("2.1.346 (Claude Code)")
	case slices.Equal(args, []string{"auth", "status"}):
		fmt.Printf(`{"loggedIn":%t}`, mode != "claude-off")
	default:
		want := []string{
			"-p", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands",
			"--permission-mode", "dontAsk",
			"--tools", "Read,Edit",
			"--allowedTools", "Read(./p.go)", "Read(./p_test.go)", "Edit(./p.go)",
		}
		if !slices.Equal(args, want) {
			return 2
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil || !strings.Contains(string(data), "test_failed") {
			return 3
		}
		if mode == "claude-error" {
			return 4
		}
		if err = os.WriteFile("p.go", []byte(fixedContent), 0o600); err != nil {
			return 5
		}
		fmt.Println("claude-edited")
	}
	return 0
}

func runFakeCodex(mode string, args []string) int {
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("codex-cli 1.0.0")
	case slices.Equal(args, []string{"login", "status"}):
		if mode == "codex-logout" {
			return 1
		}
	default:
		dir, err := os.Getwd()
		if err != nil || !slices.Equal(args, []string{"exec", "--ephemeral", "--sandbox", "workspace-write", "-C", dir, "-"}) {
			return 3
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil || !strings.Contains(string(data), "test_failed") {
			return 4
		}
		switch mode {
		case "codex-fail":
			return 2
		case "codex-wait":
			time.Sleep(time.Minute)
		case "codex-ok":
			if os.WriteFile("p.go", []byte(fixedContent), 0o600) != nil {
				return 5
			}
			fmt.Println("codex-edited")
		}
	}
	return 0
}

type stubExecutor struct{ name string }

func (s stubExecutor) Name() string                               { return s.name }
func (s stubExecutor) Execute(context.Context, Request) (Outcome, error) { return Outcome{}, nil }

func TestRegistry(t *testing.T) {
	reg := DefaultRegistry(nil)
	names := reg.Names()
	if !slices.Equal(names, []string{"claude", "codex"}) {
		t.Fatalf("unexpected default executors: %v", names)
	}
	if _, err := reg.Get("missing"); err == nil {
		t.Fatal("expected unknown executor error")
	}
	if err := reg.Register(stubExecutor{name: "claude"}); err == nil {
		t.Fatal("expected duplicate registration error")
	}
	if err := reg.Register(stubExecutor{name: " "}); err == nil {
		t.Fatal("expected invalid name error")
	}
	if err := reg.Register(stubExecutor{name: "acp"}); err != nil {
		t.Fatal(err)
	}
	if got, err := reg.Get("acp"); err != nil || got.Name() != "acp" {
		t.Fatalf("expected acp executor, got %v err=%v", got, err)
	}
}

func TestClaudeAdapterAndArgsValidation(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := NewClaudeWithBinary(exe, proc.NewOSRunner())

	for _, bad := range []string{"../a.go", "a*.go", "a) Edit(./x.go", "a_test.go", "-x.go", "x/../p.go"} {
		if _, err := claudeArgs(bad); err == nil {
			t.Fatalf("expected bad edit path %q to fail", bad)
		}
	}

	t.Run("ok", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "claude-ok")
		dir := t.TempDir()
		var diag bytes.Buffer
		out, err := c.Execute(t.Context(), Request{
			WorkDir:       dir,
			Task:          workflow.Task{EditPath: "p.go"},
			Feedback:      "test_failed TestF",
			DiagnosticLog: &diag,
		})
		if err != nil {
			t.Fatal(err)
		}
		if out.Version != "2.1.346 (Claude Code)" || !strings.Contains(diag.String(), "claude-edited") {
			t.Fatalf("unexpected outcome=%+v diag=%q", out, diag.String())
		}
	})

	for _, mode := range []string{"claude-off", "claude-error"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DFS_EXEC_TEST_CHILD", mode)
			dir := t.TempDir()
			_, err := c.Execute(t.Context(), Request{
				WorkDir:  dir,
				Task:     workflow.Task{EditPath: "p.go"},
				Feedback: "test_failed TestF",
			})
			if err == nil || (mode == "claude-off" && !strings.Contains(err.Error(), "auth")) {
				t.Fatalf("mode=%s unexpected err=%v", mode, err)
			}
			if _, serr := os.Stat(filepath.Join(dir, "p.go")); !os.IsNotExist(serr) {
				t.Fatal("unexpected file edit on failure")
			}
		})
	}
}

func TestCodexAdapterAndCancel(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := NewCodexWithBinary(exe, proc.NewOSRunner())

	for _, mode := range []string{"codex-ok", "codex-logout", "codex-fail", "codex-wait"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DFS_EXEC_TEST_CHILD", mode)
			dir := t.TempDir()
			ctx := t.Context()
			if mode == "codex-wait" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}
			var diag bytes.Buffer
			out, err := c.Execute(ctx, Request{
				WorkDir:       dir,
				Task:          workflow.Task{Brief: "fix", EditPath: "p.go"},
				Feedback:      "test_failed",
				DiagnosticLog: &diag,
			})
			if (err == nil) != (mode == "codex-ok") {
				t.Fatalf("mode=%s err=%v", mode, err)
			}
			if mode == "codex-ok" && (out.Version != "codex-cli 1.0.0" || !strings.Contains(diag.String(), "codex-edited")) {
				t.Fatalf("unexpected outcome=%+v diag=%q", out, diag.String())
			}
		})
	}
}

func TestExecutorsStatelessConcurrent(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "claude-ok")
	c := NewClaudeWithBinary(exe, proc.NewOSRunner())

	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for i := 0; i < 6; i++ {
		dir := t.TempDir()
		wg.Add(1)
		go func() {
			defer wg.Done()
			var diag bytes.Buffer
			out, err := c.Execute(t.Context(), Request{
				WorkDir:       dir,
				Task:          workflow.Task{EditPath: "p.go"},
				Feedback:      "test_failed",
				DiagnosticLog: &diag,
			})
			if err != nil {
				errs <- err
				return
			}
			if out.Version != "2.1.346 (Claude Code)" || !strings.Contains(diag.String(), "claude-edited") {
				errs <- fmt.Errorf("unexpected out=%+v diag=%q", out, diag.String())
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}
