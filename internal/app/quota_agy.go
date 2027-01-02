package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	agyProbeTimeout    = 10 * time.Second
	agyProbeGrace      = 3 * time.Second
	agyMaxStdoutBytes  = 2 * 1024 * 1024
	agyMaxStderrBytes  = 64 * 1024
)

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return len(p), nil
	}
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
		}
	}
	return len(p), nil
}

type agyUsageResponse struct {
	Status  string          `json:"status"`
	Command *agyCommandBody `json:"command"`
}

type agyCommandBody struct {
	Data *agyUsageData `json:"data"`
}

type agyUsageData struct {
	Groups []agyUsageGroup `json:"groups"`
}

type agyUsageGroup struct {
	Description string           `json:"description"`
	Buckets     []agyUsageBucket `json:"buckets"`
}

type agyUsageBucket struct {
	ID                string   `json:"id"`
	Window            string   `json:"window"`
	RemainingFraction *float64 `json:"remaining_fraction"`
	ResetTime         string   `json:"reset_time"`
	Disabled          bool     `json:"disabled"`
}

func disabledAgyQuotaSnapshot() workflow.ProviderQuotaSnapshot {
	return workflow.ProviderQuotaSnapshot{
		Provider:    workflow.QuotaProviderAntigravity,
		DisplayName: "Antigravity",
		Status:      workflow.QuotaStatusDisabled,
		Source:      workflow.QuotaSourceCLIProbe,
		ErrorHint:   "默认关闭（开启后会写 CLI 缓存/日志）",
	}
}

func unavailableAgySnapshot(now time.Time, hint string) workflow.ProviderQuotaSnapshot {
	return workflow.ProviderQuotaSnapshot{
		Provider:    workflow.QuotaProviderAntigravity,
		DisplayName: "Antigravity",
		Status:      workflow.QuotaStatusUnavailable,
		Source:      workflow.QuotaSourceCLIProbe,
		FetchedAt:   now,
		ErrorHint:   sanitizeQuotaHint(hint),
	}
}

func (s *Service) probeAgyQuota(ctx context.Context, now time.Time) workflow.ProviderQuotaSnapshot {
	exe, err := quotaLookPath("agy")
	if err != nil || strings.TrimSpace(exe) == "" {
		return unavailableAgySnapshot(now, "未检测到 agy 命令")
	}

	stdout := &limitedBuffer{limit: agyMaxStdoutBytes}
	stderr := &limitedBuffer{limit: agyMaxStderrBytes}
	res, runErr := s.proc.Run(ctx, proc.Spec{
		Path:           exe,
		Args:           []string{"usage", "--json"},
		Stdin:          nil, // 显式 NUL，避免 Windows 控制台挂起
		Stdout:         stdout,
		Stderr:         stderr,
		CeilingTimeout: agyProbeTimeout,
		GracePeriod:    agyProbeGrace,
	})
	if runErr != nil || res.ExitCode != 0 || res.Fault != proc.FaultNone {
		switch res.Fault {
		case proc.FaultCeilingTimeout, proc.FaultIdleTimeout:
			return unavailableAgySnapshot(now, "agy usage 超时")
		case proc.FaultCancelled:
			return unavailableAgySnapshot(now, "agy usage 已取消")
		}
		if errors.Is(runErr, proc.ErrCeiling) || errors.Is(runErr, context.DeadlineExceeded) {
			return unavailableAgySnapshot(now, "agy usage 超时")
		}
		if msg := strings.TrimSpace(stderr.buf.String()); msg != "" {
			return unavailableAgySnapshot(now, "agy usage 执行失败: "+msg)
		}
		return unavailableAgySnapshot(now, "agy usage 未登录或不可用")
	}

	return parseAgyUsageJSON(stdout.buf.Bytes(), now)
}

func parseAgyUsageJSON(raw []byte, now time.Time) workflow.ProviderQuotaSnapshot {
	var resp agyUsageResponse
	if err := json.Unmarshal(raw, &resp); err != nil {
		return unavailableAgySnapshot(now, "agy usage 输出解析失败")
	}
	if !strings.EqualFold(strings.TrimSpace(resp.Status), "SUCCESS") || resp.Command == nil || resp.Command.Data == nil {
		return unavailableAgySnapshot(now, "agy usage 未登录或不可用")
	}

	var windows []workflow.QuotaWindow
	availableCount := 0
	for _, group := range resp.Command.Data.Groups {
		for _, b := range group.Buckets {
			w := convertAgyBucket(group.Description, b)
			if w.Available {
				availableCount++
			}
			windows = append(windows, w)
		}
	}
	if availableCount == 0 {
		return workflow.ProviderQuotaSnapshot{
			Provider:    workflow.QuotaProviderAntigravity,
			DisplayName: "Antigravity",
			Status:      workflow.QuotaStatusDisabled,
			Windows:     windows,
			Source:      workflow.QuotaSourceCLIProbe,
			FetchedAt:   now,
			ErrorHint:   "当前账号无可用额度窗口",
		}
	}
	return workflow.ProviderQuotaSnapshot{
		Provider:    workflow.QuotaProviderAntigravity,
		DisplayName: "Antigravity",
		Status:      workflow.QuotaStatusOK,
		Windows:     windows,
		Source:      workflow.QuotaSourceCLIProbe,
		FetchedAt:   now,
	}
}

func convertAgyBucket(groupDesc string, b agyUsageBucket) workflow.QuotaWindow {
	kind := normalizeAgyWindowKind(b.Window, b.ID)
	label := formatAgyBucketLabel(b.ID, groupDesc, kind)
	if b.Disabled {
		// 优先检查 disabled，严禁透出假 100%。
		return workflow.QuotaWindow{
			ID:           strings.TrimSpace(b.ID),
			Label:        label,
			WindowKind:   kind,
			RemainingPct: 0,
			Disabled:     true,
			Available:    false,
		}
	}
	if b.RemainingFraction == nil {
		return workflow.QuotaWindow{
			ID:           strings.TrimSpace(b.ID),
			Label:        label,
			WindowKind:   kind,
			RemainingPct: 0,
			Available:    false,
		}
	}
	return workflow.QuotaWindow{
		ID:           strings.TrimSpace(b.ID),
		Label:        label,
		WindowKind:   kind,
		RemainingPct: workflow.ClampRemainingPct(*b.RemainingFraction * 100),
		ResetsAt:     parseAgyResetTime(b.ResetTime),
		Available:    true,
	}
}

func normalizeAgyWindowKind(win, id string) string {
	w := strings.ToLower(strings.TrimSpace(win))
	lid := strings.ToLower(strings.TrimSpace(id))
	switch {
	case w == "weekly" || strings.Contains(lid, "weekly"):
		return workflow.QuotaWindowWeekly
	case w == "5h" || strings.Contains(lid, "5h"):
		return workflow.QuotaWindow5h
	default:
		return w
	}
}

func formatAgyBucketLabel(id, groupDesc, kind string) string {
	lid := strings.ToLower(strings.TrimSpace(id))
	kindLabel := kind
	if kind == workflow.QuotaWindowWeekly {
		kindLabel = "周"
	} else if kind == "" {
		kindLabel = "额度"
	}
	switch {
	case strings.Contains(lid, "gemini"):
		return "Gemini " + kindLabel
	case strings.Contains(lid, "3p"):
		return "3P " + kindLabel
	}
	desc := strings.TrimSpace(groupDesc)
	if desc != "" && !strings.Contains(desc, "@") {
		return sanitizeQuotaHint(desc + " " + kindLabel)
	}
	if id = strings.TrimSpace(id); id != "" && !strings.Contains(id, "@") {
		return sanitizeQuotaHint(id)
	}
	return kindLabel
}

func parseAgyResetTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, err = time.Parse(time.RFC3339, s)
		if err != nil {
			return time.Time{}
		}
	}
	if t.Year() <= 1970 {
		return time.Time{}
	}
	return t.UTC()
}
