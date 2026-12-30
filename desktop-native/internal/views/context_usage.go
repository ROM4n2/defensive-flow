package views

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const contextGaugeTrackWidth = 48.0

// humanTokens 将 token 数量格式化为紧凑字符串（<1000 原样，<1e6 显示 K，其余显示 M，并去除末尾 ".0"）。
func humanTokens(n int64) string {
	if n < 0 {
		n = 0
	}
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1_000), ".0") + "K"
	default:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1_000_000), ".0") + "M"
	}
}

// formatDurationShort 将毫秒耗时格式化为紧凑文本（<1s 显示 ms，<60s 显示 s，其余显示 m+s）。
func formatDurationShort(ms int64) string {
	if ms <= 0 {
		return ""
	}
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	if ms < 60_000 {
		sec := float64(ms) / 1000.0
		return strings.TrimSuffix(fmt.Sprintf("%.1f", sec), ".0") + "s"
	}
	totalSec := ms / 1000
	return fmt.Sprintf("%dm%ds", totalSec/60, totalSec%60)
}

// contextUsageInfo 依据最新 usage_update 快照计算上下文用量文本、截断比例 [0,1] 与告警档位。
// 档位：-1 = 未知；0 = <50%；1 = [50%,75%)；2 = [75%,90%)；3 = >=90%。
// 严禁在此累加整轮 PromptResponse.usage，避免 antigravity 多请求叠加超出窗口大小。
func contextUsageInfo(u *workflow.ContextWindowUsage) (text string, ratio float64, tier int) {
	if u == nil || u.Size <= 0 {
		return "上下文 未知", 0, -1
	}
	used := u.Used
	if used < 0 {
		used = 0
	}
	rawRatio := float64(used) / float64(u.Size)
	pct := int(math.Round(rawRatio * 100))
	ratio = rawRatio
	if ratio > 1 {
		ratio = 1
	}
	switch {
	case rawRatio >= 0.9:
		tier = 3
	case rawRatio >= 0.75:
		tier = 2
	case rawRatio >= 0.5:
		tier = 1
	default:
		tier = 0
	}
	text = fmt.Sprintf("上下文 %s / %s · %d%%", humanTokens(used), humanTokens(u.Size), pct)
	return text, ratio, tier
}

// renderContextUsageAnchor 在输入框工具栏渲染可点击的 L0 上下文用量与最近耗时胶囊，并挂载 L1 遥测 Popover。
// 该函数不直接读取任何 signal，仅消费调用方已读取的 snap 快照。
func (sh *WorkbenchShell) renderContextUsageAnchor(snap workflow.SessionControlsSnapshot, activeLane string) {
	text, ratio, tier := contextUsageInfo(snap.Usage)
	latency := ""
	if snap.Telemetry != nil && snap.Telemetry.LastDurationMs > 0 {
		latency = formatDurationShort(snap.Telemetry.LastDurationMs)
	}

	var (
		textColor = s.Palette.TextMuted
		barColor  = Semantic.Success
		btnStyle  = s.Of(s.Gap(6), s.Align(s.Center), s.NoShrink(true), s.Padding(1, 5), s.Radius(4), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
		txtStyle  = s.Of(s.FontSize(11))
	)
	switch tier {
	case 1:
		textColor = Semantic.WarningText
		barColor = Semantic.Warning
	case 2:
		textColor = Semantic.WarningText
		barColor = Semantic.Warning
		btnStyle = s.Of(btnStyle, s.Background(Semantic.WarningSoft))
		txtStyle = s.Of(txtStyle, s.FontWeight(s.Semibold))
	case 3:
		textColor = Semantic.Danger
		barColor = Semantic.Danger
		btnStyle = s.Of(btnStyle, s.Background(Semantic.DangerSoft))
		txtStyle = s.Of(txtStyle, s.FontWeight(s.Semibold))
	}
	txtStyle = s.Of(txtStyle, s.TextColor(textColor))

	fillW := float32(math.Round(ratio * contextGaugeTrackWidth))
	if fillW < 0 {
		fillW = 0
	}
	if fillW > contextGaugeTrackWidth {
		fillW = contextGaugeTrackWidth
	}

	anchor := ui.ButtonBase().
		Label("会话上下文与遥测").
		Tooltip("点击查看上下文占用、轮次遥测与快捷操作").
		OnClick(func() {
			pop := sh.state.Controls.ContextPopoverOpen
			pop.Set(!pop.Peek())
		}).
		Style(btnStyle).
		Children(func() {
			ui.Text(text).Style(txtStyle)
			if tier >= 0 {
				ui.Row().Style(
					s.Width(contextGaugeTrackWidth),
					s.Height(4),
					s.Radius(2),
					s.Background(Semantic.SubtleBg),
					s.Align(s.Center),
					s.NoShrink(true),
				).Children(func() {
					if fillW > 0 {
						ui.Row().Style(
							s.Width(fillW),
							s.Height(4),
							s.Radius(2),
							s.Background(barColor),
							s.NoShrink(true),
						)
					}
				})
			}
			if latency != "" {
				ui.Text("· "+latency).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})

	sh.renderContextTelemetryPopover(anchor, snap, activeLane)
}
