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

func criterionStatusLabel(st workflow.CriterionStatus) (string, s.Color) {
	switch st {
	case workflow.CriterionStatusPassed:
		return "通过", jadeBgSoft
	case workflow.CriterionStatusFailed:
		return "失败", dangerSoft
	case workflow.CriterionStatusPendingManual:
		return "待人工确认", amberBgSoft
	case workflow.CriterionStatusBlocked:
		return "阻断", dangerSoft
	default:
		return "未验证", s.Palette.Background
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
		ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(4), s.Radius(6), s.Background(s.Palette.Background)).Children(func() {
			ui.Text("尚未确认验收规约").Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Text(view.Summary).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	canManualGlobal := sh.actions.OnConfirmManualCriterion != nil &&
		view.IsCurrent && view.HasEvidence && view.CandidateSHA != "" && view.SpecVersion > 0
	busy := deliv.AcceptanceBusy.Get()
	logLoading := deliv.AcceptanceLogLoading.Get()

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(10), s.Gap(8), s.Radius(8),
		s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
			ui.Text(fmt.Sprintf("验收规约 v%d", view.SpecVersion)).Style(s.FontSize(13), s.FontWeight(s.Semibold))
			badgeText, badgeBg := "未验证", s.Palette.Surface
			if view.AllRequiredPassed {
				badgeText, badgeBg = "必过项通过", jadeBgSoft
			} else if view.HasEvidence {
				badgeText, badgeBg = "存在未满足项", amberBgSoft
			}
			ui.Badge(badgeText).Style(s.Background(badgeBg))
			if !view.IsCurrent {
				ui.Badge("历史版本").Style(s.Background(s.Palette.Surface))
			}
		})

		ui.Text(fmt.Sprintf("候选 %s · 规约 SHA %s", shortAcceptSHA(view.CandidateSHA), shortAcceptSHA(view.SpecSHA256))).Style(
			s.FontSize(11), s.TextColor(s.Palette.TextMuted),
		)
		ui.Text(fmt.Sprintf("通过 %d · 待人工 %d · 失败 %d · 未验证 %d · 阻断 %d",
			view.Counts.Passed, view.Counts.PendingManual, view.Counts.Failed, view.Counts.Unverified, view.Counts.Blocked,
		)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

		if view.GateReason != "" {
			ui.Text(view.GateReason).Style(s.FontSize(11), s.Padding(4, 6), s.Radius(4), s.Background(amberBgSoft))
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
			stLabel, stBg := criterionStatusLabel(st)
			reqLabel := "可选"
			if c.Required {
				reqLabel = "必过"
			}
			canLog := sh.actions.OnReadCriterionLog != nil && ev != nil && ev.EvidenceRef != ""
			canManual := canManualGlobal && c.Kind == workflow.CriterionKindManual && ev != nil && ev.Status == workflow.CriterionStatusPendingManual

			ui.Row().Style(
				s.Width(s.Fill), s.Padding(8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8),
				s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						title := c.Title
						if title == "" {
							title = c.ID
						}
						ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold))
						ui.Badge(stLabel).Style(s.Background(stBg))
						ui.Badge(string(c.Kind))
						ui.Badge(reqLabel)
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
						ui.Text(ev.Summary).Style(s.FontSize(11))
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
							}).Style(s.Padding(2, 8), s.FontSize(11))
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
							}).Style(s.Padding(2, 8), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))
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
						}).Style(s.Padding(1, 6), s.FontSize(10))
				}
			})
		}
	})
}
