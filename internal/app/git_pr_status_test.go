package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
)

type stubPRRunner struct {
	stdout string
	stderr string
	err    error
}

func (s *stubPRRunner) Run(_ context.Context, spec proc.Spec) (proc.Result, error) {
	if spec.Stdout != nil && s.stdout != "" {
		_, _ = spec.Stdout.Write([]byte(s.stdout))
	}
	if spec.Stderr != nil && s.stderr != "" {
		_, _ = spec.Stderr.Write([]byte(s.stderr))
	}
	return proc.Result{Exited: true}, s.err
}

func TestInspectRepoPRStatusAndSanitizedDraft(t *testing.T) {
	runParallel(t)
	repo, _, _ := makeRepoFixture(t)
	secret := strings.Join([]string{"sk", "synthetic", "prsecret", "123456"}, "-")

	// 1. 正常 PR + 混合检查状态。
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: t.TempDir(),
		Proc: &stubPRRunner{
			stdout: `{"number":75,"title":"feat: test ` + secret + `","url":"https://github.com/example/repo/pull/75","state":"OPEN","headRefName":"feat/x","baseRefName":"main","reviewDecision":"APPROVED","statusCheckRollup":[{"name":"gate","status":"COMPLETED","conclusion":"SUCCESS"},{"name":"lint","status":"COMPLETED","conclusion":"FAILURE"},{"context":"ci/pending","state":"PENDING"}]}`,
		},
	})
	svc.dfsLookPath = func(name string) (string, error) { return name, nil }
	st, err := svc.InspectRepoPRStatus(t.Context(), repo)
	if err != nil || !st.Available || !st.HasPR || st.Number != 75 || st.PassCount != 1 || st.FailCount != 1 || st.PendingCount != 1 {
		t.Fatalf("unexpected PR status: st=%+v err=%v", st, err)
	}
	if strings.Contains(st.Title, secret) {
		t.Fatalf("PR title leaked secret: %q", st.Title)
	}

	// 2. 无关联 PR。
	svc.proc = &stubPRRunner{stderr: "no pull requests found for branch \"feat/x\"", err: errors.New("exit 1")}
	noPR, err := svc.InspectRepoPRStatus(t.Context(), repo)
	if err != nil || !noPR.Available || noPR.HasPR {
		t.Fatalf("expected graceful no-PR result, got %+v err=%v", noPR, err)
	}

	// 3. gh 缺失。
	svc.dfsLookPath = func(string) (string, error) { return "", errors.New("not found") }
	missing, err := svc.InspectRepoPRStatus(t.Context(), repo)
	if err != nil || missing.Available {
		t.Fatalf("expected graceful missing gh, got %+v err=%v", missing, err)
	}

	// 4. 脱敏 PR 草稿。
	draftSvc := NewServiceWithDeps(Dependencies{SessionsDir: t.TempDir()})
	draft, err := draftSvc.BuildSanitizedPRDraft(t.Context(), repo)
	if err != nil || !strings.Contains(draft, "## PR 草稿") || !strings.Contains(draft, "绝不自动合并") {
		t.Fatalf("unexpected PR draft: err=%v draft=%q", err, draft)
	}
}

func TestStartTributaryFromHistoricalBaseSHA(t *testing.T) {
	runParallel(t)
	repo, _, task := makeRepoFixture(t)
	firstSHA := task.BaseSHA
	if err := os.WriteFile(filepath.Join(repo, "later.txt"), []byte("later\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGitInDir(t, repo, "add", "later.txt")
	runGitInDir(t, repo, "commit", "-m", "second commit")
	headSHA := runGitInDir(t, repo, "rev-parse", "HEAD")
	if headSHA == firstSHA {
		t.Fatal("expected distinct commits")
	}

	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{Text: "forked"}, nil
	})
	svc, _ := newSessionTestService(t, rt)
	sess, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sess.Session.ID, Brief: "bad sha", BaseSHA: "not-a-sha", WorkerProfile: "codex-cli", SkipAutoVerify: true,
	}); err == nil {
		t.Fatal("expected invalid BaseSHA rejected")
	}
	res, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID: sess.Session.ID, Title: "rewind fork", Brief: "inspect old base", BaseSHA: firstSHA, WorkerProfile: "codex-cli", SkipAutoVerify: true,
	})
	if err != nil {
		t.Fatalf("StartTributary with BaseSHA failed: %v", err)
	}
	if res.View.Tributary.BaseSHA != firstSHA {
		t.Fatalf("expected BaseSHA=%s, got %s", firstSHA, res.View.Tributary.BaseSHA)
	}
	if _, err := os.Stat(filepath.Join(res.View.Tributary.WorktreePath, "later.txt")); !os.IsNotExist(err) {
		t.Fatalf("forked worktree should not contain commit after BaseSHA: err=%v", err)
	}
}
