package app

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

var (
	templateGitRepoDir string
	templateGitHeadSHA string
	testSlotSem        = func() chan struct{} {
		limit := 8
		if procs := runtime.GOMAXPROCS(0); procs < limit {
			limit = procs
		}
		if limit < 2 {
			limit = 2
		}
		return make(chan struct{}, limit)
	}()
)

func runParallel(t *testing.T) {
	t.Helper()
	t.Parallel()
	testSlotSem <- struct{}{}
	t.Cleanup(func() { <-testSlotSem })
}

func TestMain(m *testing.M) {
	if mode := os.Getenv("DFS_APP_ACP_FIXTURE"); mode != "" {
		os.Exit(runAppCompactACPFakeAgent(mode))
	}
	if os.Getenv("DFS_INTERACTIVE_HELPER") == "1" {
		os.Exit(m.Run())
	}
	tempRoot, err := os.MkdirTemp("", "dfs-flow-app-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create test temp root: %v\n", err)
		os.Exit(1)
	}
	// 默认隔离配置目录与 HOME/USERPROFILE，防止并行测试污染宿主 %APPDATA% 与 ~/.dfs-flow/worktrees。
	testHome := filepath.Join(tempRoot, "home")
	if err := os.MkdirAll(testHome, 0o700); err != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "create test home dir: %v\n", err)
		os.Exit(1)
	}
	for _, kv := range [][2]string{
		{"HOME", testHome},
		{"USERPROFILE", testHome},
		{"DFS_FLOW_CONFIG_DIR", filepath.Join(tempRoot, "default-cfg")},
	} {
		if err := os.Setenv(kv[0], kv[1]); err != nil {
			_ = os.RemoveAll(tempRoot)
			fmt.Fprintf(os.Stderr, "set %s: %v\n", kv[0], err)
			os.Exit(1)
		}
	}
	tplDir := filepath.Join(tempRoot, "template-repo")
	if err := os.MkdirAll(tplDir, 0o700); err != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "create template repo dir: %v\n", err)
		os.Exit(1)
	}
	runGit := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = tplDir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, gErr := cmd.CombinedOutput()
		if gErr != nil {
			return "", fmt.Errorf("git %v: %w\n%s", args, gErr, string(out))
		}
		return strings.TrimSpace(string(out)), nil
	}
	initErr := func() error {
		if _, err := runGit("init", "-b", "main"); err != nil {
			return err
		}
		_ = os.RemoveAll(filepath.Join(tplDir, ".git", "hooks"))
		if _, err := runGit("config", "user.name", "Test"); err != nil {
			return err
		}
		if _, err := runGit("config", "user.email", "test@example.com"); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(tplDir, "hello.txt"), []byte("hello\n"), 0o600); err != nil {
			return err
		}
		if _, err := runGit("add", "hello.txt"); err != nil {
			return err
		}
		if _, err := runGit("commit", "-m", "init"); err != nil {
			return err
		}
		head, err := runGit("rev-parse", "HEAD")
		if err != nil {
			return err
		}
		templateGitRepoDir = tplDir
		templateGitHeadSHA = head
		return nil
	}()
	if initErr != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "init template git repo: %v\n", initErr)
		os.Exit(1)
	}

	code := m.Run()
	_ = os.RemoveAll(tempRoot)
	os.Exit(code)
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := dst
		if rel != "." {
			target = filepath.Join(dst, rel)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		// 统一以可写权限落盘，避免 Windows 清理 .git/objects 只读文件失败。
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
}

func newIsolatedTestService(t *testing.T, deps Dependencies) *Service {
	t.Helper()
	base := t.TempDir()
	cfgDir := filepath.Join(base, "cfg")
	if strings.TrimSpace(deps.SessionsDir) == "" {
		deps.SessionsDir = filepath.Join(base, "sessions")
	}
	if deps.IndexStore == nil {
		deps.IndexStore = NewFileRunIndexStore(filepath.Join(cfgDir, "workbench-index.json"))
	}
	if deps.AgentStore == nil {
		deps.AgentStore = NewFileAgentConfigStore(filepath.Join(cfgDir, "agents.json"))
	}
	if deps.DiagLog == nil {
		deps.DiagLog = NewFileDiagLogStore(filepath.Join(cfgDir, "logs", diagLogFileName))
	}
	return NewServiceWithDeps(deps)
}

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
	base := t.TempDir()
	cfgDir := filepath.Join(base, "cfg")
	sessDir := filepath.Join(base, "sessions")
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
	if err := copyDirTree(templateGitRepoDir, repo); err != nil {
		t.Fatalf("copy template git repo: %v", err)
	}
	return repo, templateGitHeadSHA
}
