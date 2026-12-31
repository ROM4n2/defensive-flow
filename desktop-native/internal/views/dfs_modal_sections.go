package views

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func dfsReceiptBadgeStyle(status string) (label string, bg, fg s.Color) {
	switch status {
	case "current":
		return "current", Semantic.SuccessSoft, Semantic.Success
	case "expired", "stale":
		return status, Semantic.WarningSoft, Semantic.WarningText
	case "unknown":
		return "unknown", Semantic.WarningSoft, Semantic.WarningText
	case "no_evidence", "missing":
		return status, Semantic.SubtleBg, s.Palette.TextMuted
	default:
		return "未验证", Semantic.SubtleBg, s.Palette.TextMuted
	}
}

func (sh *WorkbenchShell) renderDFSReceiptDetails(st *app.DFSRepoStatus) {
	if st == nil {
		return
	}
	notice := strings.TrimSpace(st.SchemaNotice)
	if notice == "" {
		notice = strings.TrimSpace(st.Receipt.SchemaNotice)
	}
	if notice != "" {
		ui.Text(notice).Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
	}
	if st.Receipt.Impact != nil {
		imp := st.Receipt.Impact
		ui.Text(fmt.Sprintf("影响选择：运行 %d · 复用 %d · 共 %d · 单元 %d · 触发 %d",
			imp.Ran, imp.Reused, imp.Total, imp.UnitsCount, imp.TriggersCount)).
			Style(s.FontSize(11), s.TextColor(s.Palette.Text))
	}
	if note := strings.TrimSpace(st.Receipt.StopEvidenceNote); note != "" {
		ui.Text(note).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
	}
}

func dfsImpactDecisionBadgeStyle(decision string) (label string, bg, fg s.Color) {
	switch decision {
	case "reuse_full":
		return "全量缓存可复用", Semantic.SuccessSoft, Semantic.Success
	case "impact":
		return "影响选择", Semantic.AccentSoft, Semantic.Accent
	case "fallback":
		return "回退全量", Semantic.WarningSoft, Semantic.WarningText
	default:
		return "未知", Semantic.SubtleBg, s.Palette.TextMuted
	}
}

func (sh *WorkbenchShell) renderDFSImpactInspectCard(st *app.DFSRepoStatus) {
	if st == nil || st.ImpactInspect == nil {
		return
	}
	imp := st.ImpactInspect
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Text("影响选择与缓存诊断").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			label, bg, fg := dfsImpactDecisionBadgeStyle(imp.Decision)
			ui.Badge(label).Style(s.Background(bg), s.TextColor(fg))
		})
		mode := imp.Mode
		if mode == "" {
			mode = "unknown"
		}
		mods := strings.Join(imp.Modules, ", ")
		if mods == "" {
			mods = "-"
		}
		summary := fmt.Sprintf("模式 %s · 模块 %s · 改动 %d 文件 · 选中 %d/%d（执行 %d / 复用 %d）",
			mode, mods, imp.ChangedFilesCount, imp.SelectedCount, imp.TotalTestable, imp.RunCount, imp.ReuseCount)
		ui.Text(summary).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
		if imp.FallbackReason != "" {
			ui.Text("回退原因：" + imp.FallbackReason).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(3))
		}
		if len(imp.ChangedEnvKeys) > 0 || imp.RemovedEnvKeysCount > 0 {
			var parts []string
			if len(imp.ChangedEnvKeys) > 0 {
				parts = append(parts, "变化环境键（仅键名）："+strings.Join(imp.ChangedEnvKeys, ", "))
			}
			if imp.RemovedEnvKeysCount > 0 {
				parts = append(parts, fmt.Sprintf("移除 %d 个", imp.RemovedEnvKeysCount))
			}
			ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(10), s.TextColor(Semantic.WarningText), s.MaxLines(3))
			ui.Text("建议在 .dfs.toml 中启用 [tests.cache] strict_env = true 以稳定跨会话缓存。").
				Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}
	})
}

func (sh *WorkbenchShell) renderDFSDiagnosticsCard(st *app.DFSRepoStatus) {
	if st == nil || (st.Stats == nil && st.StatsRaw == "" && len(st.Events) == 0 && st.EventsRaw == "") {
		return
	}
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("只读诊断（统计与摩擦事件 · %d 条）", st.EventCount)).
				Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			if st.IssueDraft != "" {
				draft := st.IssueDraft
				ui.Button("复制脱敏上游 Issue 草稿").Label("复制脱敏上游 Issue 草稿").OnClick(func() {
					if sh.actions.OnCopyDFSIssueDraft != nil {
						sh.actions.OnCopyDFSIssueDraft(draft)
					}
				}).Style(styleSoftAccentBtn, s.Padding(3, 9), s.FontSize(11))
			}
		})

		if st.Stats != nil {
			renderDFSStatsRow(st.Stats)
		} else if st.StatsRaw != "" {
			ui.Text(st.StatsRaw).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(10))
		}

		if len(st.Events) > 0 {
			renderDFSEventRows(st.Events)
		} else if st.EventsRaw != "" {
			ui.Text(st.EventsRaw).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(12))
		}
	})
}

func renderDFSStatsRow(stats *app.DFSStatsSummary) {
	parts := []string{
		fmt.Sprintf("状态 %s", stats.Status),
		fmt.Sprintf("运行 %d / 通过 %d / 阻断 %d", stats.Runs, stats.Passed, stats.Blocked),
	}
	if stats.ReuseRate != nil {
		parts = append(parts, fmt.Sprintf("复用率 %.0f%%", *stats.ReuseRate*100))
	}
	if stats.ImpactRate != nil {
		parts = append(parts, fmt.Sprintf("影响率 %.0f%%", *stats.ImpactRate*100))
	}
	ui.Text(strings.Join(parts, " · ")).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
	if len(stats.Fallbacks) > 0 {
		keys := slices.Sorted(maps.Keys(stats.Fallbacks))
		var fb []string
		for _, k := range keys {
			fb = append(fb, fmt.Sprintf("%s=%d", k, stats.Fallbacks[k]))
		}
		ui.Text("回退分布：" + strings.Join(fb, ", ")).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
	}
}

func renderDFSEventRows(events []app.DFSEventSummary) {
	const maxRows = 8
	start := 0
	if len(events) > maxRows {
		start = len(events) - maxRows
	}
	for i := len(events) - 1; i >= start; i-- {
		ev := events[i]
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(5, 8), s.Gap(6), s.Align(s.Center), s.Radius(4),
			s.Background(Semantic.SubtleBg),
		).Children(func() {
			label := ev.Kind
			if label == "" {
				label = "event"
			}
			bg, fg := Semantic.SubtleBg, s.Palette.TextMuted
			if strings.EqualFold(ev.Severity, "warn") || strings.EqualFold(ev.Severity, "error") {
				bg, fg = Semantic.WarningSoft, Semantic.WarningText
			}
			ui.Badge(label).Style(s.Background(bg), s.TextColor(fg))
			meta := ev.Detail
			if ev.Timestamp != "" {
				ts := ev.Timestamp
				if len(ts) > 19 {
					ts = ts[:19]
				}
				if meta != "" {
					meta = ts + " · " + meta
				} else {
					meta = ts
				}
			}
			ui.Text(meta).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(2), s.Grow(1))
		})
	}
}
