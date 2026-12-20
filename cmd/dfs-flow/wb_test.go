package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestMain(m *testing.M) {
	mode := os.Getenv("DFS_WB_CLI_FAKE_CODEX")
	if mode == "" {
		cleanup := func() {}
		if os.Getenv("DFS_FLOW_CONFIG_DIR") == "" || os.Getenv("DFS_FLOW_RUNS_DIR") == "" {
			if dir, err := os.MkdirTemp("", "dfs-cli-test-home-*"); err == nil {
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
	switch {
	case slices.Equal(args, []string{"--version"}):
		fmt.Println("codex-cli 1.0.0")
	case slices.Equal(args, []string{"login", "status"}):
		fmt.Println("logged in")
	default:
		prompt, _ := io.ReadAll(os.Stdin)
		p := string(prompt)
		switch {
		case strings.Contains(p, "Planner"):
			fmt.Println("# Plan\nUpdate p.go so F() returns 2.")
		case strings.Contains(p, "Reviewer"):
			fmt.Println(`{"verdict":"approve","summary":"minimal clean fix","issues":[]}`)
		case strings.Contains(p, "Builder"):
			if err := os.WriteFile("p.go", []byte("package p\nfunc F() int { return 2 }\n"), 0o600); err != nil {
				os.Exit(5)
			}
			fmt.Println("edited p.go")
		default:
			fmt.Fprintln(os.Stderr, "unknown role prompt")
			os.Exit(9)
		}
	}
	os.Exit(0)
}

func installFakeCodexOnPath(t *testing.T) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	binDir := t.TempDir()
	if runtime.GOOS == "windows" {
		shim := filepath.Join(binDir, "codex.cmd")
		body := fmt.Sprintf("@echo off\r\nset DFS_WB_CLI_FAKE_CODEX=1\r\n\"%s\" %%*\r\n", exe)
		if err := os.WriteFile(shim, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	} else {
		shim := filepath.Join(binDir, "codex")
		body := fmt.Sprintf("#!/bin/sh\nDFS_WB_CLI_FAKE_CODEX=1 exec %q \"$@\"\n", exe)
		if err := os.WriteFile(shim, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Fake codex.exe resolution on Windows tries codex.exe first then codex; put binDir first on PATH.
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func gitCLI(t *testing.T, dir string, args ...string) string {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initCLITestRepo(t *testing.T) (repo, specPath, baseSHA string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)
	repo = filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitCLI(t, repo, "init", "-b", "main")
	gitCLI(t, repo, "config", "user.email", "test@example.org")
	gitCLI(t, repo, "config", "user.name", "CLITest")
	for name, body := range map[string]string{
		"go.mod":    "module example.org/p\n\ngo 1.26\n",
		"p.go":      "package p\nfunc F() int { return 0 }\n",
		"p_test.go": "package p\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() != 2 { t.Fatalf(\"got %d\", F()) } }\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitCLI(t, repo, "add", ".")
	gitCLI(t, repo, "commit", "-m", "base")
	baseSHA = gitCLI(t, repo, "rev-parse", "HEAD")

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
			Planner:  "codex-cli",
			Builder:  "codex-cli",
			Reviewer: "codex-cli",
		},
		MaxAttempts: 3,
	}
	raw, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	specPath = filepath.Join(root, "task.json")
	if err := os.WriteFile(specPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return repo, specPath, baseSHA
}

func decodeSingleEnvelope[T any](t *testing.T, raw []byte) app.Envelope[T] {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	var env app.Envelope[T]
	if err := dec.Decode(&env); err != nil {
		t.Fatalf("decode envelope failed: %v\nraw=%s", err, string(raw))
	}
	if env.ProtocolVersion != app.ProtocolVersion {
		t.Fatalf("unexpected protocol version: %d", env.ProtocolVersion)
	}
	return env
}

func TestWorkbenchCLIV4EndToEndEnvelopeContract(t *testing.T) {
	installFakeCodexOnPath(t)
	repo, specPath, baseSHA := initCLITestRepo(t)
	outDir := filepath.Join(filepath.Dir(specPath), "run-v4")
	svc := app.NewService()

	var buf bytes.Buffer
	runJSON := func(args ...string) []byte {
		t.Helper()
		buf.Reset()
		if err := executeWithService(append(args, "--json"), &buf, svc); err != nil {
			t.Fatalf("cli %v failed: %v\nstdout=%s", args, err, buf.String())
		}
		return bytes.Clone(buf.Bytes())
	}

	// wb agents
	agentsEnv := decodeSingleEnvelope[[]app.AgentAvailability](t, runJSON("wb", "agents"))
	if !agentsEnv.OK || agentsEnv.Data == nil || len(*agentsEnv.Data) < 4 {
		t.Fatalf("unexpected wb agents: %+v", agentsEnv)
	}

	// wb repo
	repoEnv := decodeSingleEnvelope[app.RepoInfo](t, runJSON("wb", "repo", "--repo", repo))
	if !repoEnv.OK || repoEnv.Data == nil || repoEnv.Data.HeadSHA != baseSHA || !repoEnv.Data.Clean {
		t.Fatalf("unexpected wb repo: %+v", repoEnv)
	}

	// wb init
	initEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "init", "--repo", repo, "--spec", specPath, "--out", outDir))
	if !initEnv.OK || initEnv.Data == nil || initEnv.Data.SchemaVersion != 4 || initEnv.Data.Stage != workflow.Intake {
		t.Fatalf("unexpected wb init: %+v", initEnv)
	}

	// wb plan
	planEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "plan", "--dir", outDir))
	if !planEnv.OK || planEnv.Data.Stage != workflow.Plan || planEnv.Data.Gate != workflow.GateConfirmPlan {
		t.Fatalf("unexpected wb plan: %+v", planEnv)
	}

	// wb return-plan -> wb plan (rev 2) -> wb confirm-plan
	retPlanEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "return-plan", "--dir", outDir, "--reason", "clarify risk"))
	if !retPlanEnv.OK || retPlanEnv.Data.Stage != workflow.Plan || retPlanEnv.Data.Gate != workflow.GateNone {
		t.Fatalf("unexpected wb return-plan: %+v", retPlanEnv)
	}
	plan2Env := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "plan", "--dir", outDir))
	if !plan2Env.OK || plan2Env.Data.Progress.PlanRevision != 2 {
		t.Fatalf("unexpected wb plan rev2: %+v", plan2Env)
	}
	confirmEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "confirm-plan", "--dir", outDir, "--note", "ok"))
	if !confirmEnv.OK || confirmEnv.Data.Stage != workflow.Build {
		t.Fatalf("unexpected wb confirm-plan: %+v", confirmEnv)
	}

	// wb step (build -> commit -> verify -> review approve)
	stepEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "step", "--dir", outDir, "--builder", "codex-cli", "--reviewer", "codex-cli"))
	if !stepEnv.OK || stepEnv.Data.Stage != workflow.Review || stepEnv.Data.Gate != workflow.GateReviewDelivery {
		t.Fatalf("unexpected wb step: %+v", stepEnv)
	}
	cand := stepEnv.Data.Candidate

	// wb diff & wb logs
	diffEnv := decodeSingleEnvelope[app.DiffView](t, runJSON("wb", "diff", "--dir", outDir))
	if !diffEnv.OK || diffEnv.Data.ToSHA != cand || len(diffEnv.Data.Files) != 1 {
		t.Fatalf("unexpected wb diff: %+v", diffEnv)
	}
	logEnv := decodeSingleEnvelope[app.LogChunk](t, runJSON("wb", "logs", "--dir", outDir, "--stream", "stdout"))
	if !logEnv.OK || logEnv.Data.Total == 0 {
		t.Fatalf("unexpected wb logs: %+v", logEnv)
	}

	// wb deliver
	delEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "deliver", "--dir", outDir, "--candidate", cand))
	if !delEnv.OK || delEnv.Data.Stage != workflow.Complete {
		t.Fatalf("unexpected wb deliver: %+v", delEnv)
	}

	// wb inspect
	inspEnv := decodeSingleEnvelope[app.RunView](t, runJSON("wb", "inspect", "--dir", outDir))
	if !inspEnv.OK || inspEnv.Data.Stage != workflow.Complete {
		t.Fatalf("unexpected wb inspect: %+v", inspEnv)
	}

	// Error path returns silentExitError + valid JSON envelope with ok=false.
	buf.Reset()
	err := executeWithService([]string{"wb", "inspect", "--dir", filepath.Join(t.TempDir(), "missing"), "--json"}, &buf, svc)
	var silent silentExitError
	if !errors.As(err, &silent) {
		t.Fatalf("expected silentExitError on --json error, got %v", err)
	}
	errEnv := decodeSingleEnvelope[app.RunView](t, buf.Bytes())
	if errEnv.OK || errEnv.Error == nil {
		t.Fatalf("expected ok=false envelope, got %+v", errEnv)
	}
}

func TestWorkbenchCLIDefaultOutDirAndListContract(t *testing.T) {
	base := t.TempDir()
	runsDir := filepath.Join(base, "runs")
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", runsDir)

	repo, specPath, _ := initCLITestRepo(t)
	svc := app.NewService()

	var buf bytes.Buffer
	if err := executeWithService([]string{"wb", "init", "--repo", repo, "--spec", specPath, "--json"}, &buf, svc); err != nil {
		t.Fatalf("wb init without --out failed: %v\n%s", err, buf.String())
	}
	initEnv := decodeSingleEnvelope[app.RunView](t, buf.Bytes())
	if !initEnv.OK || initEnv.Data == nil {
		t.Fatalf("unexpected wb init envelope: %+v", initEnv)
	}
	if !strings.HasPrefix(strings.ToLower(initEnv.Data.RunDir), strings.ToLower(runsDir)) {
		t.Fatalf("expected run dir under %q, got %q", runsDir, initEnv.Data.RunDir)
	}

	buf.Reset()
	if err := executeWithService([]string{"wb", "list", "--repo", repo, "--json"}, &buf, svc); err != nil {
		t.Fatalf("wb list failed: %v\n%s", err, buf.String())
	}
	listEnv := decodeSingleEnvelope[app.ListRunsResult](t, buf.Bytes())
	if !listEnv.OK || listEnv.Data == nil || len(listEnv.Data.Runs) != 1 || listEnv.Data.Runs[0].Source != "both" {
		t.Fatalf("unexpected wb list envelope: %+v", listEnv)
	}
}
