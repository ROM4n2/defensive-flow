package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type fakeReviewInvoker struct {
	fn func(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error)
}

func (f *fakeReviewInvoker) Invoke(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
	return f.fn(ctx, req)
}

func setupReviewFixture(t *testing.T, inv executor.Invoker) (*Service, string, string, string) {
	t.Helper()
	repo, headSHA := makeGitRepoFixture(t)
	sessionsDir := t.TempDir()
	profiles := executor.NewProfileRegistry(
		executor.AgentProfile{ID: "opencode-acp", Label: "OpenCode ACP", Protocol: executor.ProtocolACP, Driver: "acp", Command: "opencode", Roles: []workflow.Role{workflow.RoleReviewer}},
		executor.AgentProfile{ID: "codex-cli", Label: "Codex CLI", Protocol: executor.ProtocolCLI, Driver: "codex", Command: "codex", Roles: []workflow.Role{workflow.RoleReviewer}},
	)
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: sessionsDir,
		Profiles:    profiles,
		Invoker:     inv,
	})
	sid, tid := "sess-rev", "trib-rev"
	sessionDir := filepath.Join(sessionsDir, sid)
	tribDir := filepath.Join(sessionDir, tributariesDirName, tid)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := saveSessionRecord(sessionDir, SessionRecord{ID: sid, Title: "Rev", Repo: repo, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := saveTributaryRecord(tribDir, TributaryRecord{
		ID:                tid,
		SessionID:         sid,
		Title:             "Review Me",
		Status:            "completed",
		LatestCommitSHA:   headSHA,
		CurrentAttemptID:  "att-1",
		CurrentAttemptSeq: 1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}); err != nil {
		t.Fatal(err)
	}
	return svc, sid, tid, headSHA
}

func TestRunTributaryReview_StrictReadOnlyIsolatedLogs(t *testing.T) {
	var seenWorkDir string
	inv := &fakeReviewInvoker{
		fn: func(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			seenWorkDir = req.WorkDir
			if req.Guard == nil || req.Guard.Mode != workflow.GuardModeStrict {
				t.Fatalf("expected strict guard passed to reviewer invoker")
			}
			if req.Role != workflow.RoleReviewer || req.Permission != executor.PermReadOnly {
				t.Fatalf("expected reviewer read_only request, got role=%s perm=%s", req.Role, req.Permission)
			}
			g := executor.NewStrictGuard(req.Guard)
			// 读取候选文件允许；写入源码与协调者 MCP 均在可信边界被拒。
			if res := g.Evaluate(ctx, req, executor.GuardOperation{Operation: "read_file", TargetPath: filepath.Join(req.WorkDir, "README.md")}); res.Decision != workflow.GuardDecisionAllow {
				t.Fatalf("expected read README allowed, got %+v", res)
			}
			if res := g.Evaluate(ctx, req, executor.GuardOperation{Operation: "write_file", TargetPath: filepath.Join(req.WorkDir, "README.md"), Write: true}); res.Decision != workflow.GuardDecisionDeny {
				t.Fatalf("expected write README denied, got %+v", res)
			}
			if res := g.Evaluate(ctx, req, executor.GuardOperation{Operation: "mcp_call", IsCoordinatorMCP: true}); res.Decision != workflow.GuardDecisionDeny {
				t.Fatalf("expected coordinator MCP denied, got %+v", res)
			}
			if req.DiagnosticLog != nil {
				_, _ = req.DiagnosticLog.Write([]byte("reviewer diag sk-synthetic-review-secret-123456\n"))
			}
			return executor.InvokeResult{
				Text:           `{"verdict":"approve","summary":"clean read-only review"}`,
				DeniedRequests: 2,
			}, nil
		},
	}

	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	res, err := svc.RunTributaryReview(context.Background(), RunTributaryReviewRequest{
		SessionID:       sid,
		TributaryID:     tid,
		ReviewerProfile: "opencode-acp",
		CandidateSHA:    headSHA,
		Platform:        "windows",
	})
	if err != nil {
		t.Fatalf("RunTributaryReview failed: %v", err)
	}
	if !res.Summary.CleanBefore || !res.Summary.CleanAfter || res.Summary.Status != "completed" {
		t.Fatalf("unexpected review summary: %+v", res.Summary)
	}
	if res.Report == nil || res.Report.Verdict != "approve" {
		t.Fatalf("unexpected review report: %+v", res.Report)
	}
	if strings.HasPrefix(res.LogDir, seenWorkDir) {
		t.Fatalf("review logs must live outside detached checkout: logDir=%s workDir=%s", res.LogDir, seenWorkDir)
	}
	// 验证诊断日志已脱敏。
	diagData, err := os.ReadFile(filepath.Join(res.LogDir, "reviewer-diag.log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(diagData), "sk-synthetic-review-secret-123456") {
		t.Fatalf("secret leaked in reviewer-diag.log: %s", string(diagData))
	}
	// 验证临时 detached checkout 已清理。
	if _, err := os.Stat(seenWorkDir); !os.IsNotExist(err) {
		t.Fatalf("expected detached checkout %s to be cleaned up", seenWorkDir)
	}
}

func TestRunTributaryReview_RefusesUnsupportedCLIDriver(t *testing.T) {
	called := false
	inv := &fakeReviewInvoker{
		fn: func(context.Context, executor.InvokeRequest) (executor.InvokeResult, error) {
			called = true
			return executor.InvokeResult{}, nil
		},
	}
	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	_, err := svc.RunTributaryReview(context.Background(), RunTributaryReviewRequest{
		SessionID:       sid,
		TributaryID:     tid,
		ReviewerProfile: "codex-cli",
		CandidateSHA:    headSHA,
		Platform:        "windows",
	})
	var appE *AppError
	if err == nil || !errorsAsAppErr(err, &appE) || appE.Code != "unsupported_strict_guard" {
		t.Fatalf("expected unsupported_strict_guard, got %v", err)
	}
	if called {
		t.Fatal("unsupported driver must NEVER invoke subprocess")
	}
}

func TestRunTributaryReview_CancelledCleansDetachedCheckout(t *testing.T) {
	var seenWorkDir string
	inv := &fakeReviewInvoker{
		fn: func(ctx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
			seenWorkDir = req.WorkDir
			return executor.InvokeResult{}, context.Canceled
		},
	}
	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	ctx, cancel := context.WithCancel(context.Background())
	inv.fn = func(callCtx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		seenWorkDir = req.WorkDir
		cancel()
		return executor.InvokeResult{}, callCtx.Err()
	}
	res, err := svc.RunTributaryReview(ctx, RunTributaryReviewRequest{
		SessionID:       sid,
		TributaryID:     tid,
		ReviewerProfile: "opencode-acp",
		CandidateSHA:    headSHA,
		Platform:        "windows",
	})
	var appE *AppError
	if err == nil || !errorsAsAppErr(err, &appE) || appE.Code != "cancelled" {
		t.Fatalf("expected cancelled error, got %v", err)
	}
	if res.Summary.Status != "cancelled" {
		t.Fatalf("expected cancelled status in summary, got %+v", res.Summary)
	}
	if seenWorkDir != "" {
		if _, statErr := os.Stat(seenWorkDir); !os.IsNotExist(statErr) {
			t.Fatalf("expected detached checkout cleaned after cancel: %s", seenWorkDir)
		}
	}
}

func TestRunTributaryReview_DriftNotMaskedByCancel(t *testing.T) {
	inv := &fakeReviewInvoker{}
	svc, sid, tid, headSHA := setupReviewFixture(t, inv)
	ctx, cancel := context.WithCancel(context.Background())
	inv.fn = func(callCtx context.Context, req executor.InvokeRequest) (executor.InvokeResult, error) {
		_ = os.WriteFile(filepath.Join(req.WorkDir, "tampered.txt"), []byte("dirty"), 0o600)
		cancel()
		return executor.InvokeResult{}, callCtx.Err()
	}
	res, err := svc.RunTributaryReview(ctx, RunTributaryReviewRequest{
		SessionID:       sid,
		TributaryID:     tid,
		ReviewerProfile: "opencode-acp",
		CandidateSHA:    headSHA,
		Platform:        "windows",
	})
	var appE *AppError
	if err == nil || !errorsAsAppErr(err, &appE) || appE.Code != "drift" {
		t.Fatalf("expected drift error (not masked by cancel), got %v", err)
	}
	if res.Summary.CleanAfter || res.Summary.Status != "failed" {
		t.Fatalf("expected failed dirty summary, got %+v", res.Summary)
	}
}
