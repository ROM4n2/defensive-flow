package app

import (
	"context"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	codexQuotaCacheTTL = 60 * time.Second
	agyQuotaCacheTTL   = 5 * time.Minute
	codexQuotaTimeout  = 500 * time.Millisecond
	maxQuotaHintRunes  = 120
)

// 测试可替换接缝，避免单测接触真实用户目录或宿主机 PATH。
var (
	quotaHomeDir  = os.UserHomeDir
	quotaLookPath = proc.CachedLookPath

	quotaEmailRe          = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	quotaConversationIDRe = regexp.MustCompile(`(?i)(conversation[_-]?id["'\s:=]+)[A-Za-z0-9_\-]+`)
)

// ReadLocalQuotasRequest 定义读取本地订阅额度概览的请求参数。
type ReadLocalQuotasRequest struct {
	ForceRefresh    bool `json:"force_refresh,omitempty"`
	IncludeCLIProbe bool `json:"include_cli_probe,omitempty"`
}

type codexFingerprint struct {
	path        string
	modTimeNano int64
	size        int64
}

type quotaCacheEntry struct {
	snap     workflow.ProviderQuotaSnapshot
	hasValue bool
	fetched  time.Time
	fp       codexFingerprint
	inflight chan struct{}
}

type localQuotaCache struct {
	mu    sync.Mutex
	codex quotaCacheEntry
	agy   quotaCacheEntry
}

func newLocalQuotaCache() *localQuotaCache {
	return &localQuotaCache{}
}

func cloneProviderSnapshot(p workflow.ProviderQuotaSnapshot) workflow.ProviderQuotaSnapshot {
	cp := p
	if len(p.Windows) > 0 {
		cp.Windows = make([]workflow.QuotaWindow, len(p.Windows))
		copy(cp.Windows, p.Windows)
	}
	return cp
}

func hasAvailableWindow(snap workflow.ProviderQuotaSnapshot) bool {
	for _, w := range snap.Windows {
		if w.Available && !w.Disabled {
			return true
		}
	}
	return false
}

func sanitizeQuotaHint(raw string) string {
	s := RedactSensitiveText(raw)
	s = quotaEmailRe.ReplaceAllString(s, "[email]")
	s = quotaConversationIDRe.ReplaceAllString(s, "${1}[REDACTED]")
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) > maxQuotaHintRunes {
		return string(runes[:maxQuotaHintRunes]) + "…"
	}
	return s
}

func mergeStaleSnapshot(prev, cur workflow.ProviderQuotaSnapshot) workflow.ProviderQuotaSnapshot {
	if cur.Status == workflow.QuotaStatusUnavailable && (prev.Status == workflow.QuotaStatusOK || prev.Status == workflow.QuotaStatusStale) && hasAvailableWindow(prev) {
		merged := cloneProviderSnapshot(prev)
		merged.Status = workflow.QuotaStatusStale
		merged.ErrorHint = cur.ErrorHint
		return merged
	}
	return cur
}

// ReadLocalQuotas 聚合纯本地订阅额度快照；默认仅只读扫描 Codex 会话 JSONL，
// 仅在 req.IncludeCLIProbe 为真时才经 internal/proc 调用 agy usage --json。
func (s *Service) ReadLocalQuotas(ctx context.Context, req ReadLocalQuotasRequest) (workflow.QuotaOverview, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.quotaCache == nil {
		s.quotaCache = newLocalQuotaCache()
	}
	now := s.now()
	codexSnap := s.getOrFetchCodexQuota(ctx, now, req.ForceRefresh)
	providers := []workflow.ProviderQuotaSnapshot{codexSnap}

	if req.IncludeCLIProbe {
		agySnap := s.getOrFetchAgyQuota(ctx, now, req.ForceRefresh)
		providers = append(providers, agySnap)
	} else {
		providers = append(providers, disabledAgyQuotaSnapshot())
	}

	return workflow.CloneQuotaOverview(workflow.QuotaOverview{
		Providers: providers,
		UpdatedAt: now,
	}), nil
}

func (s *Service) getOrFetchCodexQuota(ctx context.Context, now time.Time, force bool) workflow.ProviderQuotaSnapshot {
	home, homeErr := quotaHomeDir()
	var fp codexFingerprint
	if homeErr == nil && strings.TrimSpace(home) != "" {
		fp = latestCodexFingerprint(home)
	}

	cache := s.quotaCache
	for {
		cache.mu.Lock()
		entry := &cache.codex
		if !force && entry.hasValue && now.Sub(entry.fetched) < codexQuotaCacheTTL && entry.fp == fp {
			snap := cloneProviderSnapshot(entry.snap)
			cache.mu.Unlock()
			return snap
		}
		if entry.inflight != nil {
			ch := entry.inflight
			prev := cloneProviderSnapshot(entry.snap)
			hasPrev := entry.hasValue
			cache.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				if hasPrev && hasAvailableWindow(prev) {
					prev.Status = workflow.QuotaStatusStale
					prev.ErrorHint = "读取已取消，展示缓存快照"
					return prev
				}
				return unavailableCodexSnapshot(now, "读取已取消")
			}
		}
		ch := make(chan struct{})
		entry.inflight = ch
		prev := cloneProviderSnapshot(entry.snap)
		hasPrev := entry.hasValue
		cache.mu.Unlock()

		fetchCtx, cancel := context.WithTimeout(ctx, codexQuotaTimeout)
		cur := readCodexQuotaSnapshot(fetchCtx, home, homeErr, now)
		cancel()
		if hasPrev {
			cur = mergeStaleSnapshot(prev, cur)
		}

		cache.mu.Lock()
		entry.snap = cloneProviderSnapshot(cur)
		entry.hasValue = true
		entry.fetched = s.now()
		entry.fp = fp
		entry.inflight = nil
		close(ch)
		cache.mu.Unlock()
		return cur
	}
}

func (s *Service) getOrFetchAgyQuota(ctx context.Context, now time.Time, force bool) workflow.ProviderQuotaSnapshot {
	cache := s.quotaCache
	for {
		cache.mu.Lock()
		entry := &cache.agy
		if !force && entry.hasValue && now.Sub(entry.fetched) < agyQuotaCacheTTL {
			snap := cloneProviderSnapshot(entry.snap)
			cache.mu.Unlock()
			return snap
		}
		if entry.inflight != nil {
			ch := entry.inflight
			prev := cloneProviderSnapshot(entry.snap)
			hasPrev := entry.hasValue
			cache.mu.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				if hasPrev && hasAvailableWindow(prev) {
					prev.Status = workflow.QuotaStatusStale
					prev.ErrorHint = "探测已取消，展示缓存快照"
					return prev
				}
				return unavailableAgySnapshot(now, "探测已取消")
			}
		}
		ch := make(chan struct{})
		entry.inflight = ch
		prev := cloneProviderSnapshot(entry.snap)
		hasPrev := entry.hasValue
		cache.mu.Unlock()

		cur := s.probeAgyQuota(ctx, now)
		if hasPrev {
			cur = mergeStaleSnapshot(prev, cur)
		}

		cache.mu.Lock()
		entry.snap = cloneProviderSnapshot(cur)
		entry.hasValue = true
		entry.fetched = s.now()
		entry.inflight = nil
		close(ch)
		cache.mu.Unlock()
		return cur
	}
}
