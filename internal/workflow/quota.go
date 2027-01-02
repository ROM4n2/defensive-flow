package workflow

import (
	"fmt"
	"slices"
	"time"
)

const (
	// QuotaProviderCodex 标识 Codex / ChatGPT 本地会话额度来源。
	QuotaProviderCodex = "codex"
	// QuotaProviderAntigravity 标识 Antigravity CLI 额度来源。
	QuotaProviderAntigravity = "antigravity"

	// QuotaStatusOK 表示成功获取到有效额度快照。
	QuotaStatusOK = "ok"
	// QuotaStatusUnavailable 表示当前无法获取额度（未安装/未登录/超时/无快照）。
	QuotaStatusUnavailable = "unavailable"
	// QuotaStatusStale 表示刷新失败，当前展示的是上次缓存快照。
	QuotaStatusStale = "stale"
	// QuotaStatusDisabled 表示该额度源被开关关闭或返回禁用态。
	QuotaStatusDisabled = "disabled"

	// QuotaSourceLocalJSONL 表示纯本地只读 JSONL 会话日志快照。
	QuotaSourceLocalJSONL = "local_jsonl"
	// QuotaSourceCLIProbe 表示外部 CLI 探针输出。
	QuotaSourceCLIProbe = "cli_probe"

	// QuotaWindow5h 表示 5 小时滚动额度窗口。
	QuotaWindow5h = "5h"
	// QuotaWindowWeekly 表示周额度窗口。
	QuotaWindowWeekly = "weekly"
)

// QuotaWindow 描述单个订阅额度窗口的剩余百分比与重置时间。
type QuotaWindow struct {
	ID           string    `json:"id"`
	Label        string    `json:"label"`
	WindowKind   string    `json:"window_kind"`
	RemainingPct float64   `json:"remaining_pct"`
	ResetsAt     time.Time `json:"resets_at,omitzero"`
	Disabled     bool      `json:"disabled,omitempty"`
	Available    bool      `json:"available"`
}

// ProviderQuotaSnapshot 描述单个订阅 Provider 的只读额度快照。
type ProviderQuotaSnapshot struct {
	Provider    string        `json:"provider"`
	DisplayName string        `json:"display_name"`
	Status      string        `json:"status"`
	PlanType    string        `json:"plan_type,omitempty"`
	Windows     []QuotaWindow `json:"windows,omitempty"`
	Source      string        `json:"source"`
	FetchedAt   time.Time     `json:"fetched_at,omitzero"`
	ErrorHint   string        `json:"error_hint,omitempty"`
}

// QuotaOverview 汇总全部受支持 Provider 的本地订阅额度快照。
type QuotaOverview struct {
	Providers []ProviderQuotaSnapshot `json:"providers"`
	UpdatedAt time.Time               `json:"updated_at,omitzero"`
}

// ClampRemainingPct 将剩余百分比安全裁剪至 [0, 100]，防 NaN 与越界值。
func ClampRemainingPct(pct float64) float64 {
	if pct != pct { // NaN 防护，避免引入 math 依赖。
		return 0
	}
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

// CloneQuotaOverview 返回 QuotaOverview 的深拷贝，防止调用方并发修改缓存切片。
func CloneQuotaOverview(in QuotaOverview) QuotaOverview {
	out := QuotaOverview{
		UpdatedAt: in.UpdatedAt,
	}
	if len(in.Providers) > 0 {
		out.Providers = make([]ProviderQuotaSnapshot, len(in.Providers))
		for i, p := range in.Providers {
			cp := p
			cp.Windows = slices.Clone(p.Windows)
			out.Providers[i] = cp
		}
	}
	return out
}

// FormatResetCountdown 将重置时间格式化为紧凑倒计时字符串；零值/1970 返回空串，已过重置点不输出负数。
func FormatResetCountdown(resetsAt, now time.Time) string {
	if resetsAt.IsZero() || resetsAt.Year() <= 1970 {
		return ""
	}
	diff := resetsAt.Sub(now)
	if diff <= 0 {
		return "即将重置"
	}
	if diff < time.Minute {
		return "<1m"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm", int(diff/time.Minute))
	}
	if diff < 24*time.Hour {
		h := int(diff / time.Hour)
		m := int((diff % time.Hour) / time.Minute)
		if m == 0 {
			return fmt.Sprintf("%dh", h)
		}
		return fmt.Sprintf("%dh%dm", h, m)
	}
	days := int(diff / (24 * time.Hour))
	h := int((diff % (24 * time.Hour)) / time.Hour)
	if h == 0 {
		return fmt.Sprintf("%dd", days)
	}
	return fmt.Sprintf("%dd%dh", days, h)
}
