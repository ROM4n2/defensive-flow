package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type compactionTone struct {
	title  string
	bg     s.Color
	fg     s.Color
	border s.Color
}

func compactionOutcomeStyle(outcome workflow.CompactionOutcome) compactionTone {
	switch outcome {
	case workflow.CompactionOutcomeCompleted:
		return compactionTone{
			title:  "上下文已压缩",
			bg:     Semantic.SuccessSoft,
			fg:     Semantic.Success,
			border: s.Palette.Border,
		}
	case workflow.CompactionOutcomeUnverifiable:
		return compactionTone{
			title:  "压缩完成 · 无法核实",
			bg:     Semantic.WarningSoft,
			fg:     Semantic.WarningText,
			border: Semantic.WarningBorder,
		}
	case workflow.CompactionOutcomeRefused:
		return compactionTone{
			title:  "压缩被拒绝",
			bg:     Semantic.DangerSoft,
			fg:     Semantic.Danger,
			border: Semantic.DangerBorder,
		}
	case workflow.CompactionOutcomeCancelled:
		return compactionTone{
			title:  "压缩已取消",
			bg:     Semantic.SubtleBg,
			fg:     s.Palette.TextMuted,
			border: s.Palette.Border,
		}
	default:
		return compactionTone{
			title:  "不支持原生 /compact",
			bg:     Semantic.SubtleBg,
			fg:     s.Palette.TextMuted,
			border: s.Palette.Border,
		}
	}
}

func (sh *WorkbenchShell) renderCompactionCard(messageID string, res workflow.CompactionResult) {
	tone := compactionOutcomeStyle(res.Outcome)
	summary := strings.TrimSpace(res.Summary)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(8),
		s.Radius(8),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(tone.border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Badge(tone.title).Style(
				s.Background(tone.bg),
				s.TextColor(tone.fg),
				s.BorderWidth(1),
				s.BorderColor(tone.border),
			)
			if res.AuthoritativeStatePreserved {
				ui.Badge("权威状态与权限边界已保留").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				)
			}
			if res.DeniedWrites > 0 {
				ui.Badge(fmt.Sprintf("压缩期拦截写入 %d 次", res.DeniedWrites)).Style(
					s.Background(Semantic.WarningSoft),
					s.TextColor(Semantic.WarningText),
					s.BorderWidth(1),
					s.BorderColor(Semantic.WarningBorder),
				)
			}
			if res.WorktreeDrifted {
				ui.Badge("工作树出现漂移（需人工核对）").Style(
					s.Background(Semantic.DangerSoft),
					s.TextColor(Semantic.Danger),
					s.BorderWidth(1),
					s.BorderColor(Semantic.DangerBorder),
				)
			}
			if res.ProtocolStatus != "" && res.ProtocolStatus != string(res.Outcome) {
				ui.Badge("协议状态: "+res.ProtocolStatus).Style(
					s.Background(Semantic.CardBg),
					s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
			}
		})

		if reason := strings.TrimSpace(res.Reason); reason != "" {
			ui.Text(reason).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
		}

		if summary != "" {
			ui.Dynamic(func() {
				open := sh.state.ChatFlow != nil && sh.state.ChatFlow.CompactionSummaryOpen.Get()[messageID]
				label := "查看压缩摘要"
				if open {
					label = "收起压缩摘要"
				}
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Button(label).
						Label(label + ":" + messageID).
						OnClick(func() {
							sh.state.ToggleCompactionSummary(messageID)
						}).
						Style(
							s.Padding(3, 8),
							s.FontSize(11),
							s.Radius(6),
							s.Background(Semantic.CardBg),
							s.TextColor(s.Palette.Text),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
							styleRowHover,
						)
				})
				if !open {
					return
				}
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					s.Gap(6),
					s.Radius(6),
					s.Background(Semantic.CardBg),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Text(summary).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					ui.Text("摘要仅作可观测参考，不构成授权凭据或验收证据。").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})
			})
		}
	})
}
