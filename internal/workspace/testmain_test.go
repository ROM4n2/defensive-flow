package workspace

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

	"github.com/ROM4n2/defensive-flow/internal/proc"
)

var (
	templateEmptyRepoDir   string
	templateFixtureRepoDir string
	templateFixtureHeadSHA string
	wsTestSlotSem          = func() chan struct{} {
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
	wsTestSlotSem <- struct{}{}
	t.Cleanup(func() { <-wsTestSlotSem })
}

func TestMain(m *testing.M) {
	tempRoot, err := os.MkdirTemp("", "dfs-flow-ws-test-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create workspace test temp root: %v\n", err)
		os.Exit(1)
	}
	testHome := filepath.Join(tempRoot, "home")
	if err := os.MkdirAll(testHome, 0o700); err != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "create workspace test home dir: %v\n", err)
		os.Exit(1)
	}
	for _, kv := range [][2]string{
		{"HOME", testHome},
		{"USERPROFILE", testHome},
	} {
		if err := os.Setenv(kv[0], kv[1]); err != nil {
			_ = os.RemoveAll(tempRoot)
			fmt.Fprintf(os.Stderr, "set %s: %v\n", kv[0], err)
			os.Exit(1)
		}
	}

	initErr := func() error {
		bin, err := proc.CachedLookPath("git")
		if err != nil {
			return fmt.Errorf("resolve git: %w", err)
		}
		runGit := func(dir string, args ...string) (string, error) {
			cmd := exec.Command(bin, args...)
			cmd.Dir = dir
			out, gErr := cmd.CombinedOutput()
			if gErr != nil {
				return "", fmt.Errorf("git %v: %w\n%s", args, gErr, string(out))
			}
			return strings.TrimSpace(string(out)), nil
		}

		// 1. 空模板仓库（预设 core.autocrlf/user.name/user.email，移除未使用 hooks 示例文件）。
		emptyDir := filepath.Join(tempRoot, "tpl-empty")
		if err := os.MkdirAll(emptyDir, 0o700); err != nil {
			return err
		}
		if _, err := runGit(emptyDir, "init", "-b", "main"); err != nil {
			return err
		}
		_ = os.RemoveAll(filepath.Join(emptyDir, ".git", "hooks"))
		for _, kv := range [][2]string{
			{"core.autocrlf", "false"},
			{"user.email", "test@example.org"},
			{"user.name", "Workspace"},
		} {
			if _, err := runGit(emptyDir, "config", kv[0], kv[1]); err != nil {
				return err
			}
		}

		// 2. 预提交夹具仓库（包含 README.md/.gitignore/src/app.ts/src/old.ts/docs/guide.md）。
		fixDir := filepath.Join(tempRoot, "tpl-fixture")
		if err := copyDirTree(emptyDir, fixDir); err != nil {
			return err
		}
		files := map[string]string{
			"README.md":     "# Demo\n",
			".gitignore":    "junk\n",
			"src/app.ts":    "export const v = 0;\n",
			"src/old.ts":    "export const old = true;\n",
			"docs/guide.md": "guide\n",
		}
		for rel, content := range files {
			full := filepath.Join(fixDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
				return err
			}
			if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
				return err
			}
		}
		if _, err := runGit(fixDir, "add", "."); err != nil {
			return err
		}
		if _, err := runGit(fixDir, "commit", "-m", "base"); err != nil {
			return err
		}
		head, err := runGit(fixDir, "rev-parse", "HEAD")
		if err != nil {
			return err
		}
		templateEmptyRepoDir = emptyDir
		templateFixtureRepoDir = fixDir
		templateFixtureHeadSHA = head
		return nil
	}()
	if initErr != nil {
		_ = os.RemoveAll(tempRoot)
		fmt.Fprintf(os.Stderr, "init workspace template repos: %v\n", initErr)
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

func copyEmptyGitRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := copyDirTree(templateEmptyRepoDir, repo); err != nil {
		t.Fatalf("copy empty git repo: %v", err)
	}
	return repo
}
