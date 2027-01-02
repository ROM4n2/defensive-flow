package app

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/executor"
)

type recordingHook struct {
	mu     sync.Mutex
	events []HookPayload
}

func (h *recordingHook) ID() string              { return "recording-hook" }
func (h *recordingHook) Events() []HookEventName { return nil }
func (h *recordingHook) OnEvent(_ context.Context, p HookPayload) error {
	h.mu.Lock()
	h.events = append(h.events, p)
	h.mu.Unlock()
	return nil
}

func (h *recordingHook) find(name HookEventName) (HookPayload, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ev := range h.events {
		if ev.Event == name {
			return ev, true
		}
	}
	return HookPayload{}, false
}

func TestLifecycleHooksWiredAcrossCoreEvents(t *testing.T) {
	runParallel(t)
	repo, _ := makeGitRepoFixture(t)
	rt := newFakeSessionRuntime(func(_ context.Context, req executor.SessionTurnRequest) (executor.InvokeResult, error) {
		if err := os.WriteFile(filepath.Join(req.WorkDir, "hook_note.txt"), []byte("ok\n"), 0o600); err != nil {
			return executor.InvokeResult{}, err
		}
		return executor.InvokeResult{Text: "已完成支流任务"}, nil
	})
	rec := &recordingHook{}
	sessDir := filepath.Join(t.TempDir(), "sessions")
	svc := newIsolatedTestService(t, Dependencies{
		Sessions:    rt,
		SessionsDir: sessDir,
		Hooks:       []LifecycleHook{rec},
	})

	created, err := svc.CreateSession(t.Context(), CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	sessEv, ok := rec.find(HookSessionCreated)
	if !ok || sessEv.SessionID != created.Session.ID || sessEv.Repo != created.Session.Repo || sessEv.Meta["profile_id"] != "opencode-acp" {
		t.Fatalf("missing or invalid HookSessionCreated payload: ok=%v ev=%+v", ok, sessEv)
	}

	// 启动支流并执行一次真实无害验证命令，依次触发 started / verify.finished / completed。
	started, err := svc.StartTributary(t.Context(), StartTributaryRequest{
		SessionID:     created.Session.ID,
		Title:         "钩子接线验证",
		Brief:         "创建 hook_note.txt",
		WorkerProfile: "codex-cli",
		VerifyCommand: []string{"git", "status", "--short"},
	})
	if err != nil {
		t.Fatalf("StartTributary failed: %v", err)
	}
	trib := started.View.Tributary

	startEv, ok := rec.find(HookTributaryStarted)
	if !ok || startEv.SessionID != created.Session.ID || startEv.TributaryID != trib.ID || startEv.CommitSHA != trib.BaseSHA || startEv.Meta["worker_profile"] != "codex-cli" {
		t.Fatalf("missing or invalid HookTributaryStarted payload: ok=%v ev=%+v", ok, startEv)
	}

	verifyEv, ok := rec.find(HookVerifyFinished)
	if !ok || verifyEv.Repo != created.Session.Repo || verifyEv.CommitSHA != trib.LatestCommitSHA || verifyEv.Meta["passed"] != "true" || verifyEv.Meta["exit_code"] != "0" {
		t.Fatalf("missing or invalid HookVerifyFinished payload: ok=%v ev=%+v", ok, verifyEv)
	}

	compEv, ok := rec.find(HookTributaryCompleted)
	if !ok || compEv.SessionID != created.Session.ID || compEv.TributaryID != trib.ID || compEv.CommitSHA != trib.LatestCommitSHA || compEv.Meta["status"] != "completed" {
		t.Fatalf("missing or invalid HookTributaryCompleted payload: ok=%v ev=%+v", ok, compEv)
	}

	// 显式汇流触发 tributary.merged。
	if _, err := svc.AbsorbTributaryToMain(created.Session.ID, trib.ID); err != nil {
		t.Fatalf("AbsorbTributaryToMain failed: %v", err)
	}
	mergedEv, ok := rec.find(HookTributaryMerged)
	if !ok || mergedEv.SessionID != created.Session.ID || mergedEv.TributaryID != trib.ID || mergedEv.CommitSHA != trib.LatestCommitSHA || mergedEv.Repo != created.Session.Repo {
		t.Fatalf("missing or invalid HookTributaryMerged payload: ok=%v ev=%+v", ok, mergedEv)
	}
}
