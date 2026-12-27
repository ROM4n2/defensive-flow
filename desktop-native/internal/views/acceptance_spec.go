package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func shortAcceptSHA(sha string) string {
	if sha == "" {
		return "-"
	}
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

func criterionStatusLabel(st workflow.CriterionStatus) (label string, bg, fg s.Color) {
	switch st {
	case workflow.CriterionStatusPassed:
		return "通过", Semantic.SuccessSoft, Semantic.Success
	case workflow.CriterionStatusFailed:
		return "失败", Semantic.DangerSoft, Semantic.Danger
	case workflow.CriterionStatusPendingManual:
		return "待人工确认", Semantic.WarningSoft, Semantic.WarningText
	case workflow.CriterionStatusBlocked:
		return "阻断", Semantic.DangerSoft, Semantic.Danger
	default:
		return "未验证", Semantic.SubtleBg, s.Palette.TextMuted
	}
}

func findCriterionEvidence(view app.AcceptanceView, criterionID string) *workflow.CriterionEvidence {
	if view.Table == nil {
		return nil
	}
	for i := range view.Table.Items {
		if view.Table.Items[i].CriterionID == criterionID {
			item := view.Table.Items[i]
			return &item
		}
	}
	return nil
}

func (sh *WorkbenchShell) renderAcceptanceSpecCard(sessionID, tribID string, view app.AcceptanceView) {
	deliv := sh.state.Delivery
	if !view.HasSpec || view.Spec == nil {
		ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(4)).Children(func() {
			ui.Text("尚未确认验收规约").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Text(view.Summary).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	canManualGlobal := sh.actions.OnConfirmManualCriterion != nil &&
		view.IsCurrent && view.HasEvidence && view.CandidateSHA != "" && view.SpecVersion > 0
	busy := deliv.AcceptanceBusy.Get()
	logLoading := deliv.AcceptanceLogLoading.Get()

	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			ui.Text(fmt.Sprintf("验收规约 v%d", view.SpecVersion)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			badgeText, badgeBg, badgeFg := "未验证", Semantic.SubtleBg, s.Palette.TextMuted
			if view.AllRequiredPassed {
				badgeText, badgeBg, badgeFg = "必过项通过", Semantic.SuccessSoft, Semantic.Success
			} else if view.HasEvidence {
				badgeText, badgeBg, badgeFg = "存在未满足项", Semantic.WarningSoft, Semantic.WarningText
			}
			ui.Badge(badgeText).Style(s.Background(badgeBg), s.TextColor(badgeFg))
			if !view.IsCurrent {
				ui.Badge("历史版本").Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			}
		})

		ui.Text(fmt.Sprintf("候选 %s · 规约 SHA %s", shortAcceptSHA(view.CandidateSHA), shortAcceptSHA(view.SpecSHA256))).Style(
			s.FontSize(11), s.TextColor(s.Palette.TextMuted),
		)
		ui.Text(fmt.Sprintf("通过 %d · 待人工 %d · 失败 %d · 未验证 %d · 阻断 %d",
			view.Counts.Passed, view.Counts.PendingManual, view.Counts.Failed, view.Counts.Unverified, view.Counts.Blocked,
		)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

		if view.GateReason != "" {
			ui.Text(view.GateReason).Style(
				s.FontSize(11), s.Padding(6, 8), s.Radius(6),
				s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText),
				s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder),
			)
		}

		for _, crit := range view.Spec.Criteria {
			c := crit
			ev := findCriterionEvidence(view, c.ID)
			st := workflow.CriterionStatusUnverified
			if ev != nil && ev.Status != "" {
				st = ev.Status
			} else if c.Kind == workflow.CriterionKindManual {
				st = workflow.CriterionStatusPendingManual
			}
			stLabel, stBg, stFg := criterionStatusLabel(st)
			reqLabel := "可选"
			if c.Required {
				reqLabel = "必过"
			}
			canLog := sh.actions.OnReadCriterionLog != nil && ev != nil && ev.EvidenceRef != ""
			canManual := canManualGlobal && c.Kind == workflow.CriterionKindManual && ev != nil && ev.Status == workflow.CriterionStatusPendingManual

			ui.Row().Style(
				styleCard, s.Width(s.Fill), s.Padding(8, 10), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8),
				s.Radius(8), s.Background(Semantic.SubtleBg),
			).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						title := c.Title
						if title == "" {
							title = c.ID
						}
						ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						ui.Badge(stLabel).Style(s.Background(stBg), s.TextColor(stFg))
						ui.Badge(string(c.Kind)).Style(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted))
						ui.Badge(reqLabel).Style(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted))
					})
					meta := fmt.Sprintf("id %s · 证据 %s", c.ID, "-")
					if ev != nil && ev.EvidenceRef != "" {
						meta = fmt.Sprintf("id %s · 证据 %s", c.ID, ev.EvidenceRef)
					}
					if ev != nil && ev.ReusedFrom != "" {
						meta += " · 复用 " + ev.ReusedFrom
					}
					ui.Text(meta).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					if ev != nil && ev.Summary != "" {
						ui.Text(ev.Summary).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
					} else if c.Description != "" {
						ui.Text(c.Description).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if canLog {
						lbl := "查看日志"
						if logLoading == c.ID {
							lbl = "读取中…"
						}
						ui.Button(lbl).
							Label("日志:"+c.ID).
							Disabled(logLoading == c.ID).
							OnClick(func() {
								sh.actions.OnReadCriterionLog(sessionID, tribID, c.ID, view.SpecVersion)
							}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
					}
					if canManual {
						lbl := "人工确认"
						if busy == "manual:"+c.ID {
							lbl = "确认中…"
						}
						ui.Button(lbl).
							Label("确认:"+c.ID).
							Disabled(busy != "").
							OnClick(func() {
								sh.actions.OnConfirmManualCriterion(sessionID, tribID, c.ID, view.CandidateSHA, view.SpecVersion)
							}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
					}
				})
			})
		}

		if len(view.History) > 0 {
			ui.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text("历史版本：").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				for _, h := range view.History {
					hv := h
					ui.Button(fmt.Sprintf("v%d", hv.SpecVersion)).
						Label(fmt.Sprintf("验收版本:%d", hv.SpecVersion)).
						Disabled(busy != "").
						OnClick(func() {
							deliv.AcceptanceSpecVersion.Set(hv.SpecVersion)
							if sh.actions.OnRefreshAcceptance != nil {
								sh.actions.OnRefreshAcceptance(sessionID, tribID, hv.SpecVersion)
							}
						}).Style(s.Padding(2, 7), s.FontSize(10), s.Radius(6))
				}
			})
		}
	})
}
