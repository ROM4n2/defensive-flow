package trial

import (
	"context"
	"fmt"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	mode := os.Getenv("DFS_TRIAL_TEST_CHILD")
	if mode == "" {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	if strings.HasPrefix(mode, "claude-") {
		os.Exit(claudeChild(mode, args))
	}
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("codex-cli 1.0.0")
	case slices.Equal(args, []string{"login", "status"}):
		if mode == "logout" {
			os.Exit(1)
		}
	default:
		dir, e := os.Getwd()
		if e != nil || !slices.Equal(args, []string{"exec", "--ephemeral", "--sandbox", "workspace-write", "-C", dir, "-"}) {
			os.Exit(3)
		}
		data, e := io.ReadAll(os.Stdin)
		if mode == "unchanged" {
			fmt.Println("no changes")
			os.Exit(0)
		}
		if e != nil || !strings.Contains(string(data), "fix; echo not-shell") || !strings.Contains(string(data), "test_failed") {
			os.Exit(4)
		}
		switch mode {
		case "fail":
			os.Exit(2)
		case "wait":
			time.Sleep(time.Minute)
		case "success":
			if os.WriteFile("p.go", []byte(fixed), 0600) != nil {
				os.Exit(5)
			}
		}
	}
	os.Exit(0)
}

func TestCodexAdapter(t *testing.T) {
	exe, e := os.Executable()
	must(t, e)
	for _, mode := range []string{"success", "logout", "fail", "wait"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DFS_TRIAL_TEST_CHILD", mode)
			dir := t.TempDir()
			c := &Codex{binary: exe}
			ctx := t.Context()
			if mode == "wait" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 500*time.Millisecond)
				defer cancel()
			}
			err := c.Edit(ctx, dir, workflow.Task{Brief: "fix; echo not-shell", EditPath: "p.go"}, "test_failed")
			if (err == nil) != (mode == "success") {
				t.Fatal(err)
			}
			if mode == "success" {
				data, e := os.ReadFile(filepath.Join(dir, "p.go"))
				must(t, e)
				if string(data) != fixed || c.Version != "codex-cli 1.0.0" {
					t.Fatal(c.Version)
				}
			}
		})
	}
}

func TestCodexNoEdit(t *testing.T) {
	o, _ := options(t, true)
	exe, e := os.Executable()
	must(t, e)
	t.Setenv("DFS_TRIAL_TEST_CHILD", "unchanged")
	r, e := Run(t.Context(), o, &Codex{binary: exe})
	if e == nil || r.StopReason != "executor" || !strings.Contains(e.Error(), "no edit") {
		t.Fatalf("stop=%s err=%v", r.StopReason, e)
	}
	data, e := os.ReadFile(filepath.Join(o.Out, "codex-2.local.log"))
	must(t, e)
	if !strings.Contains(string(data), "no changes") {
		t.Fatal("missing diagnostic")
	}
}
