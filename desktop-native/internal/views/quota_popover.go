package views

import (
	"fmt"
	"math"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const quotaPopoverTrackWidth = 236.0

func quotaStatusBadge(status string) (label string, bg, fg s.Color) {
	switch status {
	case workflow.QuotaStatusOK:
		return "正常", Semantic.SuccessSoft, Semantic.Success
	case workflow.QuotaStatusStale:
		return "缓存已过期", Semantic.WarningSoft, Semantic.WarningText
	case workflow.QuotaStatusDisabled:
		return "已关闭", Semantic.SubtleBg, s.Palette.TextMuted
	default:
		return "不可用", Semantic.DangerSoft, Semantic.Danger
	}
}

func quotaSourceLabel(source string) string {
	switch source {
	case workflow.QuotaSourceLocalJSONL:
		return "本地 JSONL"
	case workflow.QuotaSourceCLIProbe:
		return "CLI 探针"
	default:
		return ""
	}
}

func renderQuotaPopover(anchor ui.Element, qs *QuotaState, actions QuotaActions) {
	ui.Popover(anchor, qs.PopoverOpen, func(panel ui.Element) {
		panel.Style(
			styleCardRaised,
			s.Width(292),
			s.Padding(12),
			s.Gap(10),
		)

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text("本地订阅额度").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Button(func() string {
				if qs.Loading.Get() {
					return "刷新中…"
				}
				return "刷新"
			}).
				Label("刷新订阅额度").
				Disabled(qs.Loading).
				OnClick(func() {
					if actions.OnRefreshQuotas != nil {
						actions.OnRefreshQuotas(true)
					}
				}).
				Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
		})

		ui.Dynamic(func() {
			if errMsg := qs.Error.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(10), s.TextColor(Semantic.Danger), s.MaxLines(2))
			}
			ov := qs.Overview.Get()
			if len(ov.Providers) == 0 {
				ui.Text("暂无额度快照，点击刷新读取本地状态。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			now := time.Now().UTC()
			for _, p := range ov.Providers {
				renderQuotaProviderCard(p, now)
			}
		})

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(8, 10),
			s.Gap(6),
			s.Radius(6),
			s.Background(Semantic.SubtleBg),
		).Children(func() {
			ui.Text("不读取凭据；Claude Code 可在 CLI 执行 /usage；Agy 探针默认关闭（开启后会写其自身缓存/日志）。").
				Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			if actions.OnOpenQuotaSettings != nil {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
					ui.Button("打开设置").Label("打开订阅额度设置").OnClick(func() {
						qs.PopoverOpen.Set(false)
						actions.OnOpenQuotaSettings()
					}).Style(s.Padding(3, 8), s.FontSize(10), s.Radius(6))
				})
			}
		})
	}, ui.Placement{Side: ui.SideTop, Offset: 6})
}

func renderQuotaProviderCard(p workflow.ProviderQuotaSnapshot, now time.Time) {
	statusLabel, badgeBg, badgeFg := quotaStatusBadge(p.Status)
	name := p.DisplayName
	if name == "" {
		name = p.Provider
	}
	if p.PlanType != "" {
		name += " · " + p.PlanType
	}
	src := quotaSourceLabel(p.Source)

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 10),
		s.Gap(6),
		s.Radius(6),
		s.Background(Semantic.SubtleBg),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(name).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Grow(1))
			ui.Badge(statusLabel).Style(s.Background(badgeBg), s.TextColor(badgeFg))
		})
		if src != "" {
			ui.Text("来源："+src).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}
		for _, w := range p.Windows {
			renderQuotaWindowRow(w, now)
		}
		if p.ErrorHint != "" {
			hintColor := s.Palette.TextMuted
			if p.Status == workflow.QuotaStatusStale {
				hintColor = Semantic.WarningText
			} else if p.Status == workflow.QuotaStatusUnavailable {
				hintColor = Semantic.Danger
			}
			ui.Text(p.ErrorHint).Style(s.FontSize(10), s.TextColor(hintColor), s.MaxLines(2))
		}
	})
}

func renderQuotaWindowRow(w workflow.QuotaWindow, now time.Time) {
	label := w.Label
	if label == "" {
		label = w.WindowKind
	}
	if w.Disabled || !w.Available {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(label).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			ui.Text("未启用").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
		return
	}
	pct := workflow.ClampRemainingPct(w.RemainingPct)
	rightText := fmt.Sprintf("剩余 %.0f%%", math.Round(pct))
	if cd := workflow.FormatResetCountdown(w.ResetsAt, now); cd != "" {
		rightText += " · " + cd
	}
	fillW := float32(math.Round((pct / 100.0) * quotaPopoverTrackWidth))
	if fillW < 0 {
		fillW = 0
	}
	if fillW > quotaPopoverTrackWidth {
		fillW = quotaPopoverTrackWidth
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Text(label).Style(s.FontSize(10), s.TextColor(s.Palette.Text))
			ui.Text(rightText).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		})
		ui.Row().Style(
			s.Width(s.Fill),
			s.Height(5),
			s.Radius(3),
			s.Background(s.Palette.Surface),
			s.Align(s.Center),
		).Children(func() {
			if fillW > 0 {
				ui.Row().Style(
					s.Width(fillW),
					s.Height(5),
					s.Radius(3),
					s.Background(quotaBarColor(pct)),
				)
			}
		})
	})
}
