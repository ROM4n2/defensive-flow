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
	switch {
	case mode == "acp-compaction":
		os.Exit(runFakeCompactionACPAgent())
	case mode == "acp-stop-reason":
		os.Exit(runFakeACPStopReasonAgent())
	case mode == "acp-controls" || mode == "acp-controls-legacy":
		os.Exit(runFakeControlsACPAgent(mode))
	case mode == "acp-audio-ok" || mode == "acp-audio-off":
		os.Exit(runFakeAudioACPAgent(mode == "acp-audio-ok"))
	case mode == "acp-perm":
		os.Exit(runFakePermACPAgent())
	case strings.HasPrefix(mode, "acp-"):
		os.Exit(runFakeACPAgent(mode))
	case strings.HasPrefix(mode, "claude-"):
		os.Exit(runFakeClaude(mode, args))
	case strings.HasPrefix(mode, "cli-"):
		os.Exit(runFakeCLITemplate(mode, args))
	default:
		os.Exit(runFakeCodex(mode, args))
	}
}

func runFakeClaude(mode string, args []string) int {
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("2.1.346 (Claude Code)")
	case slices.Equal(args, []string{"auth", "status"}):
		fmt.Printf(`{"loggedIn":%t}`, mode != "claude-off")
	default:
		data, err := io.ReadAll(os.Stdin)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			return 3
		}
		if mode == "claude-error" {
			return 4
		}
		if slices.Contains(args, "Read,Edit,Write,Grep,Glob") {
			if err = os.WriteFile("p.go", []byte(fixedContent), 0o600); err != nil {
				return 5
			}
			fmt.Println("claude-edited")
			return 0
		}
		if slices.Contains(args, "Read,Grep,Glob") {
			fmt.Println(`{"verdict":"approve","summary":"clean","issues":[]}`)
			return 0
		}
		return 2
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
		if err != nil {
			return 3
		}
		data, err := io.ReadAll(os.Stdin)
		if err != nil || len(strings.TrimSpace(string(data))) == 0 {
			return 4
		}
		switch mode {
		case "codex-fail":
			return 2
		case "codex-wait":
			time.Sleep(time.Minute)
		case "codex-build":
			if !slices.Equal(args, []string{"exec", "--ephemeral", "--sandbox", "workspace-write", "-C", dir, "-"}) {
				return 6
			}
			if os.WriteFile("p.go", []byte(fixedContent), 0o600) != nil {
				return 5
			}
			fmt.Println("codex-edited")
		case "codex-readonly":
			if !slices.Equal(args, []string{"exec", "--ephemeral", "--sandbox", "read-only", "-C", dir, "--no-subagents", "-"}) {
				return 7
			}
			fmt.Println("# Plan\n- update p.go")
		}
	}
	return 0
}

func runFakeCLITemplate(mode string, args []string) int {
	data, _ := io.ReadAll(os.Stdin)
	if mode == "cli-ok" {
		fmt.Printf("cli:%s:%s", strings.Join(args, ","), strings.TrimSpace(string(data)))
		return 0
	}
	return 2
}

func TestClaudeInvokerRoles(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := NewClaude(proc.NewOSRunner())
	prof := AgentProfile{ID: "claude-cli", Protocol: ProtocolCLI, Driver: "claude", Command: exe}

	t.Run("build", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "claude-ok")
		dir := t.TempDir()
		var diag bytes.Buffer
		res, err := c.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RoleBuilder, Profile: prof, WorkDir: dir, Prompt: "edit p.go", DiagnosticLog: &diag,
		})
		if err != nil {
			t.Fatal(err)
		}
		if res.Version != "2.1.346 (Claude Code)" || !strings.Contains(res.Text, "claude-edited") {
			t.Fatalf("unexpected res=%+v", res)
		}
		if _, err := os.Stat(filepath.Join(dir, "p.go")); err != nil {
			t.Fatal("expected p.go created")
		}
	})

	t.Run("review_readonly", func(t *testing.T) {
		t.Setenv("DFS_EXEC_TEST_CHILD", "claude-ok")
		dir := t.TempDir()
		res, err := c.Invoke(t.Context(), InvokeRequest{
			Role: workflow.RoleReviewer, Profile: prof, WorkDir: dir, Prompt: "review diff",
		})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(res.Text, `"verdict":"approve"`) {
			t.Fatalf("unexpected review text: %q", res.Text)
		}
	})

	for _, mode := range []string{"claude-off", "claude-error"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("DFS_EXEC_TEST_CHILD", mode)
			_, err := c.Invoke(t.Context(), InvokeRequest{
				Role: workflow.RoleBuilder, Profile: prof, WorkDir: t.TempDir(), Prompt: "edit",
			})
			if err == nil || (mode == "claude-off" && !strings.Contains(err.Error(), "auth")) {
				t.Fatalf("mode=%s unexpected err=%v", mode, err)
			}
		})
	}
}

func TestCodexInvokerRolesAndCancel(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := NewCodex(proc.NewOSRunner())
	prof := AgentProfile{ID: "codex-cli", Protocol: ProtocolCLI, Driver: "codex", Command: exe}

	cases := []struct {
		mode   string
		role   workflow.Role
		wantOK bool
	}{
		{"codex-build", workflow.RoleBuilder, true},
		{"codex-readonly", workflow.RolePlanner, true},
		{"codex-readonly", workflow.RoleReviewer, true},
		{"codex-logout", workflow.RoleBuilder, false},
		{"codex-fail", workflow.RoleBuilder, false},
		{"codex-wait", workflow.RoleBuilder, false},
	}
	for _, tc := range cases {
		t.Run(tc.mode+"_"+string(tc.role), func(t *testing.T) {
			t.Setenv("DFS_EXEC_TEST_CHILD", tc.mode)
			ctx := t.Context()
			if tc.mode == "codex-wait" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
			}
			res, err := c.Invoke(ctx, InvokeRequest{
				Role: tc.role, Profile: prof, WorkDir: t.TempDir(), Prompt: "task payload",
			})
			if (err == nil) != tc.wantOK {
				t.Fatalf("mode=%s role=%s err=%v", tc.mode, tc.role, err)
			}
			if tc.wantOK && res.Version != "codex-cli 1.0.0" {
				t.Fatalf("unexpected version: %+v", res)
			}
		})
	}
}

func TestCLITemplateAndStatelessConcurrent(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DFS_EXEC_TEST_CHILD", "cli-ok")
	router := NewRoleRouter(proc.NewOSRunner(), proc.NewOSStarter())
	prof := AgentProfile{
		ID:       "custom-cli",
		Protocol: ProtocolCLI,
		Driver:   "cli-template",
		Command:  exe,
		Args:     []string{"--mode", "plan"},
	}

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := router.Invoke(t.Context(), InvokeRequest{
				Role: workflow.RolePlanner, Profile: prof, WorkDir: t.TempDir(), Prompt: fmt.Sprintf("p%d", idx),
			})
			if err != nil {
				errs <- err
				return
			}
			want := fmt.Sprintf("cli:--mode,plan:p%d", idx)
			if res.Text != want {
				errs <- fmt.Errorf("got %q, want %q", res.Text, want)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

func TestProfileRegistryCustomCRUDAndBuiltinProtection(t *testing.T) {
	reg := DefaultProfileRegistry()
	if !reg.IsBuiltin("claude-cli") {
		t.Fatal("expected claude-cli to be builtin")
	}
	if err := reg.Delete("claude-cli"); err == nil {
		t.Fatal("expected deleting builtin profile to fail")
	}
	if err := reg.Delete("missing-agent"); err == nil {
		t.Fatal("expected deleting missing profile to fail")
	}

	custom := AgentProfile{
		ID:       "my-acp",
		Label:    "My ACP",
		Protocol: ProtocolACP,
		Driver:   "acp",
		Command:  "my-agent",
		Args:     []string{"acp"},
		Roles:    []workflow.Role{workflow.RolePlanner, workflow.RoleReviewer},
		Env:      map[string]string{"FOO": "bar"},
	}
	if err := reg.Upsert(custom); err != nil {
		t.Fatalf("Upsert create failed: %v", err)
	}
	if reg.IsBuiltin("my-acp") {
		t.Fatal("custom profile must not be marked builtin")
	}
	// Mutating caller slice/map must not affect stored profile.
	custom.Args[0] = "mutated"
	custom.Env["FOO"] = "mutated"
	got, err := reg.Get("my-acp")
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if got.Args[0] != "acp" || got.Env["FOO"] != "bar" {
		t.Fatalf("expected cloned args/env, got %+v", got)
	}

	// Upsert updates existing custom profile.
	custom.Label = "My ACP v2"
	custom.Args = []string{"acp", "--fast"}
	if err := reg.Upsert(custom); err != nil {
		t.Fatalf("Upsert update failed: %v", err)
	}
	got, err = reg.Get("my-acp")
	if err != nil || got.Label != "My ACP v2" || !slices.Equal(got.Args, []string{"acp", "--fast"}) {
		t.Fatalf("unexpected updated profile: %+v err=%v", got, err)
	}

	if err := reg.Delete("my-acp"); err != nil {
		t.Fatalf("Delete custom failed: %v", err)
	}
	if _, err := reg.Get("my-acp"); err == nil {
		t.Fatal("expected deleted profile to be absent")
	}
}

func TestProbeUsesDriverFallbackForClaude(t *testing.T) {
	tmp := t.TempDir()
	// 清空 PATH，确保仅通过驱动兜底路径命中。
	t.Setenv("PATH", tmp)
	if filepath.Separator == '\\' {
		binDir := filepath.Join(tmp, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin")
		if err := os.MkdirAll(binDir, 0o700); err != nil {
			t.Fatal(err)
		}
		fakeExe := filepath.Join(binDir, "claude.exe")
		if err := os.WriteFile(fakeExe, []byte("fake"), 0o700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("APPDATA", tmp)
		t.Setenv("USERPROFILE", tmp)

		reg := DefaultProfileRegistry()
		probed := reg.Probe(t.Context())
		var found bool
		for _, entry := range probed {
			if entry.Profile.ID == "claude-cli" {
				found = true
				if !entry.Available || entry.ResolvedPath != fakeExe {
					t.Fatalf("expected claude-cli resolved to %q, got %+v", fakeExe, entry)
				}
			}
		}
		if !found {
			t.Fatal("claude-cli missing from Probe output")
		}
	}
}
