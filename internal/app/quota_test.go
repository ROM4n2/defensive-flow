package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type quotaStubProcRunner struct {
	mu      sync.Mutex
	calls   int
	inFlight atomic.Int32
	maxConc  atomic.Int32
	runFn   func(ctx context.Context, spec proc.Spec) (proc.Result, error)
}

func (r *quotaStubProcRunner) Run(ctx context.Context, spec proc.Spec) (proc.Result, error) {
	cur := r.inFlight.Add(1)
	defer r.inFlight.Add(-1)
	for {
		prev := r.maxConc.Load()
		if cur <= prev || r.maxConc.CompareAndSwap(prev, cur) {
			break
		}
	}
	r.mu.Lock()
	r.calls++
	r.mu.Unlock()
	return r.runFn(ctx, spec)
}

func (r *quotaStubProcRunner) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func withQuotaSeams(t *testing.T, home string, lookPath func(string) (string, error)) {
	t.Helper()
	prevHome := quotaHomeDir
	prevLook := quotaLookPath
	quotaHomeDir = func() (string, error) { return home, nil }
	if lookPath != nil {
		quotaLookPath = lookPath
	}
	t.Cleanup(func() {
		quotaHomeDir = prevHome
		quotaLookPath = prevLook
	})
}

func writeQuotaFile(t *testing.T, path string, data []byte, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if !modTime.IsZero() {
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
}

func codexTokenCountLine(limitID, planType string, primaryUsed float64, primaryReset int64, includeWindows bool) string {
	if !includeWindows {
		return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":%q,"plan_type":%q,"primary":null,"secondary":null}}}`, limitID, planType)
	}
	return fmt.Sprintf(`{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"limit_id":%q,"plan_type":%q,"primary":{"used_percent":%v,"window_minutes":300,"resets_at":%d},"secondary":{"used_percent":12.5,"window_minutes":10080,"resets_at":%d}}}}`,
		limitID, planType, primaryUsed, primaryReset, primaryReset+86400)
}

func TestReadCodexQuotaLongLinesAndPremiumFallback(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	withQuotaSeams(t, home, func(string) (string, error) {
		return "", errors.New("must not look up agy when IncludeCLIProbe is false")
	})

	// 最新文件仅含 premium 空窗口记录与 >64KB 无关超长行，必须回溯到次新文件。
	newest := filepath.Join(home, ".codex", "sessions", "2027", "01", "rollout-new.jsonl")
	var newestBuf bytes.Buffer
	newestBuf.WriteString(`{"type":"event_msg","payload":{"type":"output","blob":"` + strings.Repeat("x", 96*1024) + `"}}` + "\n")
	newestBuf.WriteString(codexTokenCountLine("premium", "pro", 0, 0, false) + "\n")
	writeQuotaFile(t, newest, newestBuf.Bytes(), now)

	// 次新文件开头有一个有效 codex 窗口，后接一条 >64KB 超长无关行。
	older := filepath.Join(home, ".codex", "sessions", "2027", "01", "rollout-old.jsonl")
	resetSec := now.Add(2 * time.Hour).Unix()
	var olderBuf bytes.Buffer
	olderBuf.WriteString(codexTokenCountLine("codex", "plus", 25.0, resetSec, true) + "\n")
	olderBuf.WriteString(`{"type":"event_msg","payload":{"type":"tool","blob":"` + strings.Repeat("y", 128*1024) + `"}}` + "\n")
	writeQuotaFile(t, older, olderBuf.Bytes(), now.Add(-1*time.Minute))

	// 同时写入伪 auth.json，确保绝不影响扫描结果。
	writeQuotaFile(t, filepath.Join(home, ".codex", "auth.json"), []byte(`{invalid-should-never-read`), now)

	runner := &quotaStubProcRunner{runFn: func(ctx context.Context, spec proc.Spec) (proc.Result, error) {
		t.Fatal("must not execute any CLI when IncludeCLIProbe=false")
		return proc.Result{}, nil
	}}
	svc := NewServiceWithDeps(Dependencies{Proc: runner, IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "idx.json"))})
	svc.now = func() time.Time { return now }

	ov, err := svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{IncludeCLIProbe: false})
	if err != nil {
		t.Fatalf("ReadLocalQuotas failed: %v", err)
	}
	if len(ov.Providers) != 2 {
		t.Fatalf("expected 2 providers, got %d", len(ov.Providers))
	}
	codex := ov.Providers[0]
	if codex.Provider != workflow.QuotaProviderCodex || codex.Status != workflow.QuotaStatusOK {
		t.Fatalf("unexpected codex snapshot: %+v", codex)
	}
	if codex.PlanType != "plus" || len(codex.Windows) != 2 {
		t.Fatalf("unexpected codex plan/windows: %+v", codex)
	}
	if codex.Windows[0].RemainingPct != 75 || codex.Windows[0].ResetsAt.Unix() != resetSec {
		t.Fatalf("unexpected primary window: %+v", codex.Windows[0])
	}
	if codex.Windows[1].RemainingPct != 87.5 || codex.Windows[1].WindowKind != workflow.QuotaWindowWeekly {
		t.Fatalf("unexpected secondary window: %+v", codex.Windows[1])
	}
	if ov.Providers[1].Status != workflow.QuotaStatusDisabled {
		t.Fatalf("expected agy disabled when IncludeCLIProbe=false, got %+v", ov.Providers[1])
	}
	if runner.callCount() != 0 {
		t.Fatalf("expected 0 proc calls, got %d", runner.callCount())
	}
}

func TestReadCodexQuotaTail16MiBLimitAndCacheInvalidation(t *testing.T) {
	home := t.TempDir()
	baseNow := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	withQuotaSeams(t, home, nil)

	// 构造 >16MiB 文件：旧记录在文件开头（超出尾 16MiB 窗口），新记录在文件末尾。
	p := filepath.Join(home, ".codex", "sessions", "big.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	resetSec := baseNow.Add(3 * time.Hour).Unix()
	if _, err := f.WriteString(codexTokenCountLine("codex", "pro", 90.0, resetSec, true) + "\n"); err != nil {
		t.Fatal(err)
	}
	padLine := []byte(`{"type":"event_msg","payload":{"type":"pad","d":"` + strings.Repeat("a", 4000) + `"}}` + "\n")
	for written := int64(0); written < 17*1024*1024; written += int64(len(padLine)) {
		if _, err := f.Write(padLine); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, baseNow, baseNow); err != nil {
		t.Fatal(err)
	}

	curNow := baseNow
	svc := NewServiceWithDeps(Dependencies{IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "idx.json"))})
	svc.now = func() time.Time { return curNow }

	// 超过 16MiB 的旧快照必须被忽略，返回 unavailable。
	ov, err := svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if ov.Providers[0].Status != workflow.QuotaStatusUnavailable {
		t.Fatalf("expected old record beyond 16MiB ignored, got %+v", ov.Providers[0])
	}

	// 追加新记录使 mtime/size 变化，即使仍在 60s TTL 内也必须失效刷新。
	curNow = baseNow.Add(10 * time.Second)
	f, err = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(codexTokenCountLine("codex", "pro", 40.0, resetSec, true) + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, curNow, curNow); err != nil {
		t.Fatal(err)
	}

	ov2, err := svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if ov2.Providers[0].Status != workflow.QuotaStatusOK || ov2.Providers[0].Windows[0].RemainingPct != 60 {
		t.Fatalf("expected cache invalidated on mtime+size change, got %+v", ov2.Providers[0])
	}
}

func TestReadAgyQuotaDisabledBucketRedactionAndSingleflight(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	withQuotaSeams(t, home, func(name string) (string, error) {
		if name == "agy" {
			return filepath.Join(home, "bin", "agy.exe"), nil
		}
		return "", errors.New("not found")
	})

	gate := make(chan struct{})
	var mode atomic.Int32
	runner := &quotaStubProcRunner{runFn: func(ctx context.Context, spec proc.Spec) (proc.Result, error) {
		if spec.Stdin != nil {
			t.Error("expected Stdin == nil for agy usage --json")
		}
		if spec.CeilingTimeout != 10*time.Second || spec.GracePeriod != 3*time.Second {
			t.Errorf("unexpected timeouts: ceiling=%v grace=%v", spec.CeilingTimeout, spec.GracePeriod)
		}
		switch mode.Load() {
		case 0:
			<-gate
			payload := `{
				"status": "SUCCESS",
				"usage": {"conversation_id": "secret-conv-123", "email": "alice@example.com"},
				"command": {"data": {"groups": [
					{"description": "Gemini", "buckets": [
						{"id": "gemini-5h", "window": "5h", "remaining_fraction": 0.62, "reset_time": "2027-01-02T15:00:00Z", "disabled": false},
						{"id": "gemini-weekly", "window": "weekly", "remaining_fraction": 1.0, "reset_time": "1970-01-01T00:00:00Z", "disabled": true}
					]},
					{"description": "3P", "buckets": [
						{"id": "3p-weekly", "window": "weekly", "remaining_fraction": 0.3, "reset_time": "1970-01-01T00:00:00Z", "disabled": false}
					]}
				]}}
			}`
			_, _ = spec.Stdout.Write([]byte(payload))
			return proc.Result{ExitCode: 0, Exited: true}, nil
		case 1:
			_, _ = spec.Stderr.Write([]byte("failed for alice@example.com conversation_id=conv-999 Bearer sk-1234567890abcdef"))
			return proc.Result{ExitCode: 1, Exited: true}, errors.New("exit 1")
		case 2:
			return proc.Result{Fault: proc.FaultCeilingTimeout}, proc.ErrCeiling
		default:
			_, _ = spec.Stdout.Write([]byte("not-json"))
			return proc.Result{ExitCode: 0, Exited: true}, nil
		}
	}}

	curNow := now
	svc := NewServiceWithDeps(Dependencies{Proc: runner, IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "idx.json"))})
	svc.now = func() time.Time { return curNow }

	// 并发调用应合并为 1 次 singleflight 执行。
	var wg sync.WaitGroup
	results := make([]workflow.QuotaOverview, 3)
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx], _ = svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{IncludeCLIProbe: true})
		}(i)
	}
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if runner.callCount() != 1 || runner.maxConc.Load() != 1 {
		t.Fatalf("expected singleflight calls=1 maxConc=1, got calls=%d maxConc=%d", runner.callCount(), runner.maxConc.Load())
	}
	agy := results[0].Providers[1]
	if agy.Status != workflow.QuotaStatusOK || len(agy.Windows) != 3 {
		t.Fatalf("unexpected agy snapshot: %+v", agy)
	}
	if agy.Windows[0].RemainingPct != 62 || !agy.Windows[0].Available {
		t.Fatalf("unexpected gemini-5h window: %+v", agy.Windows[0])
	}
	// disabled: true 必须忽略假 100%。
	if !agy.Windows[1].Disabled || agy.Windows[1].Available || agy.Windows[1].RemainingPct != 0 {
		t.Fatalf("expected disabled bucket ignored (no fake 100%%), got %+v", agy.Windows[1])
	}
	// 1970 reset_time 必须归零。
	if !agy.Windows[2].ResetsAt.IsZero() {
		t.Fatalf("expected 1970 reset_time cleared, got %v", agy.Windows[2].ResetsAt)
	}

	// TTL 5min 内应命中缓存。
	curNow = now.Add(2 * time.Minute)
	if _, err := svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{IncludeCLIProbe: true}); err != nil {
		t.Fatal(err)
	}
	if runner.callCount() != 1 {
		t.Fatalf("expected agy cache hit inside 5min TTL, got %d calls", runner.callCount())
	}

	// 强制刷新失败：保留旧窗口转为 stale，且错误文案已脱敏邮箱/conversation_id/token。
	mode.Store(1)
	ovErr, _ := svc.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{ForceRefresh: true, IncludeCLIProbe: true})
	agyStale := ovErr.Providers[1]
	if agyStale.Status != workflow.QuotaStatusStale || len(agyStale.Windows) != 3 {
		t.Fatalf("expected stale snapshot preserved on failure, got %+v", agyStale)
	}
	for _, leak := range []string{"alice@example.com", "conv-999", "sk-1234567890abcdef"} {
		if strings.Contains(agyStale.ErrorHint, leak) {
			t.Fatalf("error hint leaked sensitive text %q: %q", leak, agyStale.ErrorHint)
		}
	}

	// 全新服务测试超时与非 JSON 降级为 unavailable。
	for _, tc := range []struct {
		name string
		mode int32
		want string
	}{
		{name: "timeout", mode: 2, want: "超时"},
		{name: "bad_json", mode: 3, want: "解析失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mode.Store(tc.mode)
			s2 := NewServiceWithDeps(Dependencies{Proc: runner, IndexStore: NewFileRunIndexStore(filepath.Join(t.TempDir(), "idx.json"))})
			s2.now = func() time.Time { return now }
			ov, err := s2.ReadLocalQuotas(context.Background(), ReadLocalQuotasRequest{IncludeCLIProbe: true})
			if err != nil {
				t.Fatal(err)
			}
			got := ov.Providers[1]
			if got.Status != workflow.QuotaStatusUnavailable || !strings.Contains(got.ErrorHint, tc.want) {
				t.Fatalf("expected unavailable containing %q, got %+v", tc.want, got)
			}
		})
	}
}
