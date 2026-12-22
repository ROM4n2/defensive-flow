package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func makeRepoFixture(t *testing.T) (repo, outDir string, task workflow.Task) {
	t.Helper()
	repo, baseSHA := makeGitRepoFixture(t)
	outDir = filepath.Join(t.TempDir(), "run")
	task = workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         "test brief",
		Acceptance:    "tests pass",
		BaseSHA:       baseSHA,
		Scope:         []string{"hello.txt"},
		Verify: workflow.VerifySpec{
			Kind:    workflow.VerifyKindCommand,
			Command: []string{"git", "status"},
		},
		Roles: workflow.RoleBindings{
			Planner: "codex-cli",
			Builder: "opencode-acp",
		},
		MaxAttempts: workflow.DefaultMaxAttempts,
	}
	return repo, outDir, task
}

func newIsolatedCatalogService(t *testing.T) (*Service, string, string) {
	t.Helper()
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	t.Setenv("DFS_FLOW_CONFIG_DIR", cfgDir)
	sessDir := filepath.Join(t.TempDir(), "sessions")
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: sessDir,
		IndexStore:  NewFileRunIndexStore(filepath.Join(cfgDir, "workbench-index.json")),
		AgentStore:  NewFileAgentConfigStore(filepath.Join(cfgDir, "agents.json")),
		DiagLog:     NewFileDiagLogStore(filepath.Join(cfgDir, "logs", diagLogFileName)),
	})
	return svc, cfgDir, sessDir
}

func makeGitRepoFixture(t *testing.T) (repo string, headSHA string) {
	t.Helper()
	repo = t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-b", "main")
	runGit("config", "user.name", "Test")
	runGit("config", "user.email", "test@example.com")
	if err := os.WriteFile(filepath.Join(repo, "hello.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "hello.txt")
	runGit("commit", "-m", "init")
	headSHA = runGit("rev-parse", "HEAD")
	return repo, headSHA
}
