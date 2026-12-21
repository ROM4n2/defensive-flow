package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

func TestSessionDispatchWorkerIsolatesInWorktreeAndCommitsDiff(t *testing.T) {
	repo, _, task := makeRepoFixture(t)
	baseSHA := task.BaseSHA
	turn := 0
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		turn++
		if req.Permission != executor.PermWorktreeWrite {
			t.Fatalf("expected PermWorktreeWrite for worker, got %s", req.Permission)
		}
		target := filepath.Join(req.WorkDir, "p.go")
		if turn == 1 {
			if err := os.WriteFile(target, []byte("package p\nfunc Value() int { return 2 }\n"), 0o600); err != nil {
				return executor.InvokeResult{}, err
			}
			return executor.InvokeResult{Text: "updated p.go to return 2"}, nil
		}
		if err := os.WriteFile(target, []byte("package p\nfunc Value() int { return 3 }\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "updated p.go to return 3"}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	res1, err := svc.DispatchWorker(t.Context(), DispatchWorkerRequest{
		SessionID:     created.Session.ID,
		Brief:         "把 Value 改成 2",
		WorkerProfile: "codex-cli",
	})
	if err != nil {
		t.Fatalf("DispatchWorker 1 failed: %v", err)
	}
	if res1.Card.NoEdit || res1.Card.CommitSHA == "" || res1.Card.BaseSHA != baseSHA {
		t.Fatalf("unexpected worker card 1: %+v", res1.Card)
	}
	if len(res1.Card.Files) != 1 || res1.Card.Files[0].Path != "p.go" {
		t.Fatalf("expected diff on p.go, got %+v", res1.Card.Files)
	}
	// 主仓库必须保持干净未修改。
	info, err := svc.workspaces.InspectRepo(t.Context(), repo)
	if err != nil || !info.Clean || info.HeadSHA != baseSHA {
		t.Fatalf("main repo must remain clean at baseSHA, got err=%v info=%+v", err, info)
	}

	// 第二次派工应复用同一个隔离 Worktree 并产出新提交。
	res2, err := svc.DispatchWorker(t.Context(), DispatchWorkerRequest{
		SessionID:     created.Session.ID,
		Brief:         "把 Value 改成 3",
		WorkerProfile: "codex-cli",
	})
	if err != nil {
		t.Fatalf("DispatchWorker 2 failed: %v", err)
	}
	if res2.Card.WorktreeDir != res1.Card.WorktreeDir || res2.Card.CommitSHA == res1.Card.CommitSHA {
		t.Fatalf("expected reused worktree and new commit SHA: %+v vs %+v", res1.Card, res2.Card)
	}
}

func TestSessionDispatchWorkerNoEditRecordedGracefully(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, _ executor.SessionTurnRequest) (executor.InvokeResult, error) {
		return executor.InvokeResult{Text: "no changes needed"}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.DispatchWorker(t.Context(), DispatchWorkerRequest{
		SessionID:     created.Session.ID,
		Brief:         "检查无需改动",
		WorkerProfile: "codex-cli",
	})
	if err != nil {
		t.Fatalf("DispatchWorker no-edit should succeed, got: %v", err)
	}
	if !res.Card.NoEdit || res.Card.CommitSHA != "" {
		t.Fatalf("expected NoEdit=true, got %+v", res.Card)
	}
}

func TestSessionRunOptionalVerifyPassAndFail(t *testing.T) {
	repo, _, _ := makeRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		target := filepath.Join(req.WorkDir, "p.go")
		_ = os.WriteFile(target, []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
		return executor.InvokeResult{Text: "edited"}, nil
	})
	svc, _ := newSessionTestService(t, rt)

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.DispatchWorker(t.Context(), DispatchWorkerRequest{
		SessionID:     created.Session.ID,
		Brief:         "make Value return 2",
		WorkerProfile: "codex-cli",
	}); err != nil {
		t.Fatal(err)
	}

	passRes, err := svc.RunSessionVerify(t.Context(), RunSessionVerifyRequest{
		SessionID: created.Session.ID,
		Command:   []string{"go", "test", "."},
	})
	if err != nil || !passRes.Card.Passed || passRes.Card.ExitCode != 0 {
		t.Fatalf("expected verify pass, err=%v card=%+v", err, passRes.Card)
	}

	failRes, err := svc.RunSessionVerify(t.Context(), RunSessionVerifyRequest{
		SessionID: created.Session.ID,
		Command:   []string{"go", "test", "-run", "NonExistentDoesNotMatch", "./no-such-pkg"},
	})
	if err != nil || failRes.Card.Passed || failRes.Card.ExitCode == 0 {
		t.Fatalf("expected verify fail card without hard error, err=%v card=%+v", err, failRes.Card)
	}
}
