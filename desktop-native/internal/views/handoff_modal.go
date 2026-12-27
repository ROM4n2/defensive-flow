package views

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func handoffRiskMeta(flag workflow.HandoffRiskFlag) (label string, high bool) {
	switch flag {
	case workflow.HandoffRiskStaleCandidate:
		return "候选已过期", false
	case workflow.HandoffRiskStaleSpec:
		return "规约已漂移", false
	case workflow.HandoffRiskStalePolicy:
		return "策略版本已变更", false
	case workflow.HandoffRiskCrossProject:
		return "跨项目交接", false
	case workflow.HandoffRiskScopeExpanded:
		return "范围/角色扩大", false
	case workflow.HandoffRiskDuplicate:
		return "重复信封", false
	case workflow.HandoffRiskGuardPaused:
		return "守卫已暂停", true
	case workflow.HandoffRiskCapabilityRevoked:
		return "能力已撤权", true
	case workflow.HandoffRiskUntrustedOrigin:
		return "来源不可信", true
	case workflow.HandoffRiskIncompatibleSchema:
		return "版本不兼容", true
	default:
		return string(flag), false
	}
}

func isHandoffProfileOverridden(ps *HandoffPreviewState, target string) bool {
	if ps == nil || ps.Envelope == nil || target == "" || ps.Envelope.Target.ExecutorProfile == "" {
		return false
	}
	return target != ps.Envelope.Target.ExecutorProfile
}

func (sh *WorkbenchShell) renderHandoffPreviewModal() {
	deliv := sh.state.Delivery

	ui.Dialog(deliv.HandoffPreviewOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(620), s.MaxWidth(760), s.MaxHeight(680), s.Padding(16), s.Gap(10))

		ui.Dynamic(func() {
			ps := deliv.HandoffPreview.Get()
			if ps == nil {
				return
			}
			busy := deliv.HandoffBusy.Get()
			targetProfile := deliv.HandoffTargetProfile.Get()
			confirmed := deliv.HandoffConfirmed.Get()
			preview := ps.Preview
			env := ps.Envelope
			blocked := !preview.CanAccept
			overridden := isHandoffProfileOverridden(ps, targetProfile)
			reqApproval := preview.RequiresExplicitApproval || overridden
			canSubmit := !blocked && !busy && (!reqApproval || confirmed)
			digest := preview.ContentSHA256
			if digest == "" && env != nil {
				digest = env.ContentSHA256
			}
			_, builderIDs := splitAgentRoleIDs(sh.state.Agents.Get())
			profileOpts := slices.Clone(builderIDs)
			if env != nil && env.Target.ExecutorProfile != "" && !slices.Contains(profileOpts, env.Target.ExecutorProfile) {
				profileOpts = append(profileOpts, env.Target.ExecutorProfile)
			}

			verdictBg, verdictFg, verdictBorder := Semantic.SuccessSoft, Semantic.Success, Semantic.AccentBorder
			if blocked {
				verdictBg, verdictFg, verdictBorder = Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
			} else if reqApproval {
				verdictBg, verdictFg, verdictBorder = Semantic.WarningSoft, Semantic.WarningText, Semantic.WarningBorder
			}

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("交接信封只读预览").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
					ui.Badge(string(preview.Verdict)).Style(
						s.Background(verdictBg), s.TextColor(verdictFg),
						s.BorderWidth(1), s.BorderColor(verdictBorder),
					)
				})
				iconButton(iconClose, "关闭交接预览", func() {
					deliv.HandoffPreviewOpen.Set(false)
				}).Disabled(busy)
			})

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					ui.Text(fmt.Sprintf("信任边界：%s · 将以新尝试启动（不恢复外部 CLI 会话，不继承旧审批或旧验收）。", preview.TrustBoundary)).Style(
						s.FontSize(11), s.TextColor(s.Palette.TextMuted),
					)

					if len(preview.RiskFlags) > 0 {
						ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
							for _, rf := range preview.RiskFlags {
								lbl, high := handoffRiskMeta(rf)
								bg, fg, border := Semantic.WarningSoft, Semantic.WarningText, Semantic.WarningBorder
								if high {
									bg, fg, border = Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
								}
								ui.Badge(lbl).Style(
									s.Background(bg), s.TextColor(fg),
									s.BorderWidth(1), s.BorderColor(border),
								)
							}
						})
					}

					if len(preview.Reasons) > 0 {
						ui.Column().Style(s.Gap(2)).Children(func() {
							for _, reason := range preview.Reasons {
								ui.Text("• "+reason).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
							}
						})
					}

					if env != nil {
						ui.Column().Style(
							styleCard, s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
							s.Radius(8), s.Background(Semantic.SubtleBg),
						).Children(func() {
							ui.Text(fmt.Sprintf("ID：%s（%s）", env.HandoffID, env.Kind)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
							ui.Text("目标："+env.Goal).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
							ui.Text(fmt.Sprintf("来源 → 目标：%s (%s) → %s (%s)",
								env.Source.Role, fallbackDash(env.Source.ExecutorProfile),
								env.Target.Role, fallbackDash(targetProfile),
							)).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
							if len(env.Target.AllowedScope) > 0 {
								ui.Text("允许范围："+strings.Join(env.Target.AllowedScope, ", ")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							if env.CandidateSHA != "" {
								ui.Text("候选 SHA："+shortAcceptSHA(env.CandidateSHA)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							if env.SpecVersion > 0 {
								ui.Text(fmt.Sprintf("验收规约：v%d", env.SpecVersion)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							if env.BlockingReason != "" {
								ui.Text("阻塞原因："+env.BlockingReason).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
							}
							if len(env.UnfinishedItems) > 0 {
								ui.Text("未完成项："+strings.Join(env.UnfinishedItems, "；")).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							if digest != "" {
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
									ui.Text("摘要绑定："+shortAcceptSHA(digest)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
									iconButton(iconCopy, "复制交接摘要", func() {
										if sh.actions.OnCopyText != nil {
											sh.actions.OnCopyText(digest, "已复制交接摘要")
										}
									})
								})
							}
						})
					}

					if !blocked && len(profileOpts) > 0 {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text("接收执行器").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
							ui.Select(deliv.HandoffTargetProfile, profileOpts).Disabled(busy).Label("接收执行器")
						})
					}

					if !blocked && reqApproval {
						ui.Checkbox(deliv.HandoffConfirmed, "我已核对最小脱敏摘要与范围，签署针对本次交接与摘要的可撤销绑定（撤权后立即失效）。").Disabled(busy)
					}
				})
			})

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").Disabled(busy).OnClick(func() {
					deliv.HandoffPreviewOpen.Set(false)
				}).Style(s.Padding(5, 12), s.Radius(6))
				lbl := "确认接续"
				if busy {
					lbl = "启动中…"
				}
				ui.ButtonBase().Label(lbl).Disabled(!canSubmit).OnClick(func() {
					if sh.actions.OnAcceptHandoff == nil {
						return
					}
					sh.actions.OnAcceptHandoff(ps.SessionID, ps.TribID, preview.HandoffID, ps.EnvelopePath, deliv.HandoffTargetProfile.Peek(), reqApproval && deliv.HandoffConfirmed.Peek(), digest)
				}).Style(stylePrimaryBtn, s.Padding(5, 14), s.Gap(6), s.Align(s.Center)).
					Children(func() {
						ui.Icon(iconSend).Style(s.Width(13), s.Height(13))
						ui.Text(lbl).Style(s.FontSize(12), s.FontWeight(s.Semibold))
					})
			})
		})
	})

	// 忙碌时锁定 Dialog 防 Escape/外点关闭；覆盖 target_profile 时强制重置 confirmed=false。
	ui.Watch(deliv.HandoffPreviewOpen.Get, func(on, _ bool) {
		if !on && deliv.HandoffBusy.Peek() {
			deliv.HandoffPreviewOpen.Set(true)
		}
	})
	ui.Watch(deliv.HandoffTargetProfile.Get, func(next, prev string) {
		if next == prev || !deliv.HandoffPreviewOpen.Peek() {
			return
		}
		ps := deliv.HandoffPreview.Peek()
		if ps != nil && (ps.Preview.RequiresExplicitApproval || isHandoffProfileOverridden(ps, next)) {
			deliv.HandoffConfirmed.Set(false)
		}
	})
}
