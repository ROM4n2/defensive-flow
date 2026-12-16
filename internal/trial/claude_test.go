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
)

func claudeChild(mode string, args []string) int {
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("2.1.346 (Claude Code)")
	case slices.Equal(args, []string{"auth", "status"}):
		fmt.Printf(`{"loggedIn":%t}`, mode != "claude-off")
	default:
		want := []string{"-p", "--no-session-persistence", "--strict-mcp-config", "--disable-slash-commands", "--permission-mode", "dontAsk", "--tools", "Read,Edit", "--allowedTools", "Read(./p.go)", "Read(./p_test.go)", "Edit(./p.go)"}
		if !slices.Equal(args, want) {
			return 2
		}
		data, e := io.ReadAll(os.Stdin)
		if e != nil || !strings.Contains(string(data), "test_failed") || !strings.Contains(string(data), "TestF") {
			return 3
		}
		if mode == "claude-error" {
			return 4
		}
		if e = os.WriteFile("p.go", []byte(fixed), 0600); e != nil {
			return 5
		}
		fmt.Println("edited")
	}
	return 0
}
func TestClaudeLoop(t *testing.T) {
	exe, e := os.Executable()
	must(t, e)
	t.Setenv("DFS_TRIAL_TEST_CHILD", "claude-ok")
	o, _ := options(t, true)
	r, e := Run(t.Context(), o, &Claude{binary: exe})
	must(t, e)
	if r.Stage != workflow.Complete || r.Attempts[1].Source != "claude" {
		t.Fatal(r)
	}
	_, e = Load(filepath.Join(o.Out, "run.json"))
	must(t, e)
	for _, file := range []string{"claude-2.local.log", "claude-2.json"} {
		data, e := os.ReadFile(filepath.Join(o.Out, file))
		must(t, e)
		if len(data) == 0 {
			t.Fatal(file)
		}
	}
}
func TestClaudeFailure(t *testing.T) {
	exe, e := os.Executable()
	must(t, e)
	for _, mode := range []string{"claude-off", "claude-error"} {
		t.Setenv("DFS_TRIAL_TEST_CHILD", mode)
		dir := t.TempDir()
		c := Claude{binary: exe}
		err := c.Edit(t.Context(), dir, workflow.Task{EditPath: "p.go"}, "test_failed TestF")
		if err == nil || mode == "claude-off" && !strings.Contains(err.Error(), "auth") {
			t.Fatal(mode, err)
		}
		if _, e = os.Stat(filepath.Join(dir, "p.go")); !os.IsNotExist(e) {
			t.Fatal("unexpected edit")
		}
	}
	for _, p := range []string{"../a.go", "a*.go", "a) Edit(./x.go", "a_test.go", "-x.go", "x/../p.go"} {
		if _, e := claudeArgs(p); e == nil {
			t.Fatal(p)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if (&Claude{binary: exe}).Edit(ctx, t.TempDir(), workflow.Task{EditPath: "p.go"}, "") == nil {
		t.Fatal("cancel")
	}
}
