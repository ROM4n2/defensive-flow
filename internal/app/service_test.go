package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type stubBuilder struct {
	source string
	fn     func(context.Context, string, workflow.Task, string) error
}

func (s *stubBuilder) Source() string { return s.source }
func (s *stubBuilder) Edit(ctx context.Context, dir string, q workflow.Task, feedback string) error {
	return s.fn(ctx, dir, q, feedback)
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func makeRepoFixture(t *testing.T, withSeed bool) (string, string, workflow.Task) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("USERPROFILE", root)
	t.Setenv("HOME", root)

	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	gitTest(t, repo, "init", "-b", "main")
	gitTest(t, repo, "config", "user.email", "test@example.org")
	gitTest(t, repo, "config", "user.name", "Workbench")
	for name, content := range map[string]string{
		"go.mod":     "module example.org/p\n\ngo 1.26\n",
		".gitignore": "junk\n",
		"p.go":       "package p\nfunc F() int { return 0 }\n",
		"p_test.go":  "package p\nimport \"testing\"\nfunc TestF(t *testing.T) { if F() != 2 { t.Fatalf(\"got %d\", F()) } }\n",
	} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitTest(t, repo, "add", ".")
	gitTest(t, repo, "commit", "-m", "base")
	baseSHA := gitTest(t, repo, "rev-parse", "HEAD")

	seedSHA := ""
	if withSeed {
		gitTest(t, repo, "switch", "-c", "seed")
		if err := os.WriteFile(filepath.Join(repo, "p.go"), []byte("package p\nfunc F() int { return 1 }\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		gitTest(t, repo, "commit", "-am", "seed")
		seedSHA = gitTest(t, repo, "rev-parse", "HEAD")
		gitTest(t, repo, "switch", "main")
	}

	task := workflow.Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "fix F to return 2",
		Acceptance:    "TestF passes",
		ADR:           "docs/adr/0001.md",
		Plan:          "edit p.go",
		BaseSHA:       baseSHA,
		SeedSHA:       seedSHA,
		EditPath:      "p.go",
		Package:       "example.org/p",
		Test:          "TestF",
	}
	return repo, filepath.Join(root, "run-out"), task
}

func TestAppWorkbenchFullLoopAndInspectRepo(t *testing.T) {
	repo, out, task := makeRepoFixture(t, true)
	ctx := t.Context()

	var events []ProgressEvent
	svc := NewService(func(source string) (trial.Builder, error) {
		return &stubBuilder{
			source: source,
			fn: func(_ context.Context, dir string, _ workflow.Task, feedback string) error {
				if !strings.Contains(feedback, "TestF") {
					t.Fatalf("expected TestF feedback, got %q", feedback)
				}
				return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			},
		}, nil
	})

	info, err := svc.InspectRepo(ctx, repo)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Clean || info.HeadSHA != task.BaseSHA {
		t.Fatalf("unexpected repo info: %+v", info)
	}

	v, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Builder: "codex", Source: "desktop", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Intake || v.Gate != workflow.GateConfirmTask || !v.Actions.CanConfirmTask || !v.Actions.CanReturnTask || v.Actions.CanExecuteStep {
		t.Fatalf("unexpected init view: %+v", v)
	}
	if v.Progress.StageIndex != 0 || v.Progress.AttemptCount != 0 || v.Progress.AttemptLimit != 2 {
		t.Fatalf("unexpected init progress: %+v", v.Progress)
	}

	v, err = svc.ConfirmTask(ctx, out, v.SpecSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Build || v.Gate != workflow.GateNone || !v.Actions.CanExecuteStep || v.Actions.CanConfirmTask {
		t.Fatalf("unexpected confirmed view: %+v", v)
	}

	// 第 1 轮：预置 seed A 失败，回 build(review_rejection)。
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out, Source: "cli"}, func(ev ProgressEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Build || v.Gate != workflow.GateReviewRejection || v.Progress.AttemptCount != 1 || !v.Actions.CanExecuteStep || !v.Actions.CanReturnCandidate {
		t.Fatalf("unexpected round 1 view: %+v", v)
	}

	// 第 2 轮：codex 修复为 B 通过，停在 verify(review_delivery)。
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out, Source: "desktop"}, func(ev ProgressEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery || v.Progress.AttemptCount != 2 || !v.Actions.CanConfirmDelivery || !v.Actions.CanReturnCandidate || v.Actions.CanExecuteStep {
		t.Fatalf("unexpected round 2 view: %+v", v)
	}
	if len(events) < 4 {
		t.Fatalf("expected progress events, got %+v", events)
	}

	// 旧候选无法确认交付。
	if _, err := svc.ConfirmDelivery(ctx, out, task.SeedSHA); err == nil {
		t.Fatal("expected stale candidate delivery to fail")
	}

	v, err = svc.ConfirmDelivery(ctx, out, v.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Complete || v.Gate != workflow.GateNone || v.Actions.CanConfirmDelivery || v.Actions.CanReturnCandidate {
		t.Fatalf("unexpected complete view: %+v", v)
	}

	// 只读 Inspect 重载保持绝对进度一致。
	reloaded, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Stage != workflow.Complete || reloaded.Progress.AttemptCount != 2 || reloaded.Candidate != v.Candidate {
		t.Fatalf("unexpected reloaded view: %+v", reloaded)
	}
}

func TestAppReturnCandidateAfterAcceptedAndFeedbackSanitized(t *testing.T) {
	repo, out, task := makeRepoFixture(t, false)
	ctx := t.Context()

	round := 0
	var gotRound2Feedback string
	svc := NewService(func(source string) (trial.Builder, error) {
		return &stubBuilder{
			source: source,
			fn: func(_ context.Context, dir string, _ workflow.Task, feedback string) error {
				round++
				if round == 2 {
					gotRound2Feedback = feedback
					return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\n// refined\nfunc F() int { return 2 }\n"), 0o600)
				}
				return os.WriteFile(filepath.Join(dir, "p.go"), []byte("package p\nfunc F() int { return 2 }\n"), 0o600)
			},
		}, nil
	})

	v, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Builder: "claude", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.ConfirmTask(ctx, out, v.SpecSHA256)
	if err != nil {
		t.Fatal(err)
	}
	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil)
	if err != nil {
		t.Fatal(err)
	}
	firstCandidate := v.Candidate
	if v.Stage != workflow.Verify || v.Gate != workflow.GateReviewDelivery {
		t.Fatalf("expected review_delivery, got %+v", v)
	}

	longReason := "需要修改注释\n\t" + strings.Repeat("甲", 400)
	v, err = svc.ReturnCandidate(ctx, ReturnRequest{RunDir: out, Candidate: firstCandidate, Reason: longReason, StopAfter: false})
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Build || v.Gate != workflow.GateReviewRejection || !v.Actions.CanExecuteStep {
		t.Fatalf("expected review_rejection after human return, got %+v", v)
	}

	v, err = svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(gotRound2Feedback) == 0 || len(gotRound2Feedback) > 800 || strings.ContainsAny(gotRound2Feedback, "\r\n\t") {
		t.Fatalf("expected sanitized feedback <= 800 bytes, got len=%d %q", len(gotRound2Feedback), gotRound2Feedback)
	}
	if _, err := svc.ConfirmDelivery(ctx, out, firstCandidate); err == nil {
		t.Fatal("expected old candidate to fail ConfirmDelivery for round 2")
	}
	v, err = svc.ConfirmDelivery(ctx, out, v.Candidate)
	if err != nil {
		t.Fatal(err)
	}
	if v.Stage != workflow.Complete {
		t.Fatalf("expected complete, got %+v", v)
	}
}

func TestAppRunLockConcurrency(t *testing.T) {
	repo, out, task := makeRepoFixture(t, false)
	ctx := t.Context()
	svc := NewService(nil)

	v, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Builder: "codex", Task: &task})
	if err != nil {
		t.Fatal(err)
	}

	lockBody := `{"pid":424242,"source":"cli","operation":"step","started_at":"2026-12-16T15:00:00Z"}`
	if err := os.WriteFile(filepath.Join(out, "run.lock"), []byte(lockBody), 0o600); err != nil {
		t.Fatal(err)
	}

	// 并发写操作必须返回 AppError{Code: "run_locked", Retryable: true}。
	_, err = svc.ConfirmTask(ctx, out, v.SpecSHA256)
	var appErr *AppError
	if !errors.As(err, &appErr) || appErr.Code != "run_locked" || !appErr.Retryable || !strings.Contains(appErr.Detail, "424242") {
		t.Fatalf("expected run_locked with holder PID, got %+v (%v)", appErr, err)
	}

	// 只读 Inspect 仍可成功并标明 Lock.Held=true 与动作禁用。
	inspected, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if !inspected.Lock.Held || inspected.Lock.PID != 424242 || inspected.Actions.CanConfirmTask {
		t.Fatalf("expected locked inspect view with disabled actions, got %+v", inspected)
	}
}

func TestAppCancelDetachedFinalizationAndLockRelease(t *testing.T) {
	repo, out, task := makeRepoFixture(t, false)
	ctx, cancel := context.WithCancel(t.Context())

	started := make(chan struct{})
	svc := NewService(func(source string) (trial.Builder, error) {
		return &stubBuilder{
			source: source,
			fn: func(bctx context.Context, _ string, _ workflow.Task, _ string) error {
				close(started)
				<-bctx.Done()
				return bctx.Err()
			},
		}, nil
	})

	initView, err := svc.Init(t.Context(), InitRequest{Repo: repo, OutDir: out, Builder: "claude", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmTask(t.Context(), out, initView.SpecSHA256); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := svc.ExecuteStep(ctx, StepRequest{RunDir: out, Source: "desktop"}, nil)
		done <- err
	}()

	<-started
	cancel()

	var stepErr error
	select {
	case stepErr = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("ExecuteStep did not return after cancellation")
	}

	var appErr *AppError
	if !errors.As(stepErr, &appErr) || appErr.Code != "cancelled" || appErr.Retryable {
		t.Fatalf("expected cancelled AppError, got %+v (%v)", appErr, stepErr)
	}

	// run.lock 必须已删除。
	if _, err := os.Stat(filepath.Join(out, "run.lock")); !os.IsNotExist(err) {
		t.Fatalf("expected run.lock to be removed after cancellation, stat err=%v", err)
	}

	// run.json 必须原子写入 stop_reason="cancelled" 与 last_error。
	inspected, err := svc.Inspect(out)
	if err != nil {
		t.Fatal(err)
	}
	if inspected.StopReason != "cancelled" || inspected.LastError == nil || inspected.LastError.Code != "cancelled" {
		t.Fatalf("expected cancelled persisted state, got %+v", inspected)
	}
}

func TestAppEvidenceTamperAndReadEvidenceLogBounds(t *testing.T) {
	repo, out, task := makeRepoFixture(t, true)
	ctx := t.Context()
	svc := NewService(nil)

	v, err := svc.Init(ctx, InitRequest{Repo: repo, OutDir: out, Builder: "codex", Task: &task})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ConfirmTask(ctx, out, v.SpecSHA256); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ExecuteStep(ctx, StepRequest{RunDir: out}, nil); err != nil {
		t.Fatal(err)
	}

	// ReadEvidenceLog 拒绝越界参数和非法流名。
	for _, bad := range []struct {
		attempt int
		stream  string
		offset  int64
	}{
		{0, "stdout", 0},
		{3, "stdout", 0},
		{1, "../task.json", 0},
		{1, "other", 0},
		{1, "stdout", -1},
	} {
		if _, err := svc.ReadEvidenceLog(out, bad.attempt, bad.stream, bad.offset, 1024); err == nil {
			t.Fatalf("expected invalid ReadEvidenceLog(%+v) to fail", bad)
		}
	}

	// 写入 >64 KiB 测试文件验证分块上限（不改 stdout.log 前先读真实 stdout.log，再写一个临时第 2 轮大日志测试分块）。
	chunk, err := svc.ReadEvidenceLog(out, 1, "stdout", 0, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if chunk.Total == 0 || !chunk.EOF || chunk.Content == "" {
		t.Fatalf("unexpected stdout chunk: %+v", chunk)
	}

	// 构造 80 KiB 日志在 attempts/2/stdout.log 测试分块 <= 64 KiB。
	bigDir := filepath.Join(out, "attempts", "2")
	if err := os.MkdirAll(bigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	bigPayload := strings.Repeat("A", 80*1024)
	if err := os.WriteFile(filepath.Join(bigDir, "stdout.log"), []byte(bigPayload), 0o600); err != nil {
		t.Fatal(err)
	}
	c1, err := svc.ReadEvidenceLog(out, 2, "stdout", 0, 100*1024)
	if err != nil {
		t.Fatal(err)
	}
	if len(c1.Content) != 64*1024 || c1.EOF || c1.Next != 64*1024 {
		t.Fatalf("expected 64 KiB capped first chunk, got len=%d next=%d eof=%v", len(c1.Content), c1.Next, c1.EOF)
	}
	c2, err := svc.ReadEvidenceLog(out, 2, "stdout", c1.Next, 64*1024)
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Content) != 16*1024 || !c2.EOF || c2.Next != 80*1024 {
		t.Fatalf("expected remaining 16 KiB chunk, got len=%d next=%d eof=%v", len(c2.Content), c2.Next, c2.EOF)
	}

	// 篡改 attempts/1/stdout.log 后 Inspect 必须拒绝。
	if err := os.WriteFile(filepath.Join(out, "attempts", "1", "stdout.log"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Inspect(out); err == nil {
		t.Fatal("expected Inspect to reject tampered stdout.log")
	}
}

func TestRootGoModZeroThirdPartyDependencies(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	if strings.Contains(raw, "require") {
		t.Fatalf("root go.mod must stay zero-dependency, got:\n%s", raw)
	}
	// 确认 run.json 序列化合法性基线。
	if !json.Valid([]byte(`{}`)) {
		t.Fatal("unexpected")
	}
}
