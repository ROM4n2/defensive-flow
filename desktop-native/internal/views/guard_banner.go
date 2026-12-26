package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func filterGuardApprovals(snap workflow.SessionSnapshot, trib workflow.TributarySnapshot) []workflow.PendingAction {
	var out []workflow.PendingAction
	for _, act := range snap.PendingActions {
		if act.Kind != workflow.PendingGuardApproval || act.TributaryID != trib.TributaryID {
			continue
		}
		if act.AttemptID != "" && trib.AttemptID != "" && act.AttemptID != trib.AttemptID {
			continue
		}
		if act.CandidateSHA != "" && trib.CandidateSHA != "" && act.CandidateSHA != trib.CandidateSHA {
			continue
		}
		out = append(out, act)
	}
	return out
}

func (sh *WorkbenchShell) renderGuardApprovalBanner(trib workflow.TributarySnapshot, approvals []workflow.PendingAction) {
	isPaused := trib.Phase == workflow.PhasePausedGuard || trib.GuardState == string(workflow.PhasePausedGuard)
	if !isPaused && len(approvals) == 0 {
		return
	}
	busyMap := sh.state.Delivery.BusyKeys.Get()

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(8, 12),
		s.Gap(6),
		s.Background(amberBgSoft),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Warning),
	).Children(func() {
		if isPaused {
			pol := trib.PolicyVersion
			if pol == "" {
				pol = "default"
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Badge("paused_guard_failure").Style(s.Background(dangerSoft))
				ui.Text(fmt.Sprintf("严格守卫已暂停 · 策略 %s，已阻断后续受保护操作", pol)).Style(
					s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Danger),
				)
			})
		}

		for _, act := range approvals {
			a := act
			busy := busyMap["guard:"+a.ActionID]
			pol := a.PolicyVersion
			if pol == "" {
				pol = "-"
			}
			att := a.AttemptID
			if att == "" {
				att = "-"
			}
			meta := fmt.Sprintf("策略 %s · 尝试 %s", pol, att)
			if a.Reason != "" {
				meta += " · " + a.Reason
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6, 8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8),
				s.Radius(6), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
					ui.Text(a.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Row().Style(s.Gap(6), s.NoShrink(true)).Children(func() {
					ui.Button("允许一次").
						Label("允许一次").
						Disabled(busy).
						OnClick(func() {
							if sh.actions.OnResolveGuardApproval != nil {
								sh.actions.OnResolveGuardApproval(trib.TributaryID, a, true)
							}
						}).Style(s.Padding(3, 8), s.FontSize(11), s.Background(jadeBgSoft), s.TextColor(jadeColor))
					ui.Button("拒绝").
						Label("拒绝").
						Disabled(busy).
						OnClick(func() {
							if sh.actions.OnResolveGuardApproval != nil {
								sh.actions.OnResolveGuardApproval(trib.TributaryID, a, false)
							}
						}).Style(s.Padding(3, 8), s.FontSize(11))
				})
			})
		}
	})
}
