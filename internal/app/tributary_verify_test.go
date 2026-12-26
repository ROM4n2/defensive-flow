package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

// 回归：Builder 的忽略文件可令候选原本失败的命令通过，但不应进入独立验收。
func TestTributaryAutoVerifyUsesOnlyCommittedCandidate(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		for path, content := range map[string]string{
			".gitignore":     "local-only.txt\n",
			"local-only.txt": "builder-only-pass\n",
			"hello.txt":      "candidate\n",
		} {
			if err := os.WriteFile(filepath.Join(req.WorkDir, path), []byte(content), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
		}
		return executor.InvokeResult{Text: "候选已完成"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	argv := []string{"git", "grep", "--untracked", "--no-exclude-standard", "-q", "builder-only-pass", "--", "local-only.txt"}
	result, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: created.Session.ID, Brief: "verify ignored artifact",
		WorkerProfile: "codex-cli", VerifyCommand: argv,
	})
	if err != nil {
		t.Fatal(err)
	}
	trib := result.View.Tributary
	if trib.LatestCommitSHA == "" {
		t.Fatalf("expected a committed candidate: %+v", trib)
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = trib.WorktreePath
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture should pass inside the Builder worktree: %v %s", err, out)
	}
	if !trib.VerifyRan || trib.VerifyPassed || trib.ConfluenceTier != TierL1 {
		t.Fatalf("candidate must fail despite Builder ignored artifact: %+v", trib)
	}
	if got, err := os.ReadFile(filepath.Join(trib.WorktreePath, "local-only.txt")); err != nil || string(got) != "builder-only-pass\n" {
		t.Fatalf("verification modified Builder worktree: %q %v", got, err)
	}
	for _, msg := range result.View.Messages {
		if msg.VerifyResult != nil {
			card := msg.VerifyResult
			if card.CommitSHA != trib.LatestCommitSHA || card.WorktreeDir == trib.WorktreePath {
				t.Fatalf("verification must be bound to independent candidate: %+v", card)
			}
			return
		}
	}
	t.Fatal("expected verification evidence")
}

// 回归：手动重复验收仍以同一提交为准，不能读 Builder 未提交的修改；命令造成漂移时也不能通过。
func TestTributaryManualVerifyDoesNotUseDirtyBuilder(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		err := os.WriteFile(filepath.Join(req.WorkDir, "hello.txt"), []byte("committed-candidate\n"), 0o600)
		return executor.InvokeResult{Text: "候选已完成"}, err
	})
	svc, _ := newSessionTestService(t, rt)
	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: created.Session.ID, Brief: "manual verify",
		WorkerProfile: "codex-cli", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	trib := result.View.Tributary
	if trib.LatestCommitSHA == "" {
		t.Fatalf("expected committed candidate: %+v", trib)
	}
	path := filepath.Join(trib.WorktreePath, "hello.txt")
	if err := os.WriteFile(path, []byte("uncommitted-pass\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(argv ...string) SessionVerifyCard {
		t.Helper()
		r, err := svc.RunTributaryVerify(t.Context(), RunTributaryVerifyRequest{
			SessionID: trib.SessionID, TributaryID: trib.ID, Command: argv,
		})
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		if r.Card.CommitSHA != trib.LatestCommitSHA || r.Card.WorktreeDir == trib.WorktreePath {
			t.Fatalf("wrong verification evidence: %+v", r.Card)
		}
		if got, err := os.ReadFile(path); err != nil || !strings.Contains(string(got), "uncommitted-pass") {
			t.Fatalf("Builder worktree changed: %q %v", got, err)
		}
		return r.Card
	}
	if card := run("git", "grep", "-q", "uncommitted-pass", "--", "hello.txt"); card.Passed {
		t.Fatalf("dirty Builder produced false pass: %+v", card)
	}
	first := run("git", "grep", "-q", "committed-candidate", "--", "hello.txt")
	second := run("git", "grep", "-q", "committed-candidate", "--", "hello.txt")
	if !first.Passed || !second.Passed || first.WorktreeDir == second.WorktreeDir {
		t.Fatalf("repeat verify must use fresh clean worktrees: %+v %+v", first, second)
	}
	if card := run("git", "rm", "-f", "--", "hello.txt"); card.Passed {
		t.Fatalf("command changed candidate checkout but reported pass: %+v", card)
	}
	for _, dir := range []string{first.WorktreeDir, second.WorktreeDir} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("completed temporary verification worktree was not cleaned: %s %v", dir, err)
		}
	}
}
