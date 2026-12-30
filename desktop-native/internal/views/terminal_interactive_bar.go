package views

import (
	"fmt"
	"path/filepath"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func interactivePhaseBadge(snap workflow.InteractiveTerminalSnapshot) (label string, bg, fg, border s.Color) {
	switch snap.Phase {
	case workflow.InteractivePhaseAwaitingHuman:
		return "等待人工接管", Semantic.WarningSoft, Semantic.WarningText, Semantic.WarningBorder
	case workflow.InteractivePhaseHumanActive:
		return "人工接管中 · Agent 已阻断", Semantic.AccentSoft, Semantic.Accent, Semantic.AccentBorder
	case workflow.InteractivePhaseResumedAgent:
		return "已交回 Agent · 只读", Semantic.SuccessSoft, Semantic.Success, Semantic.AccentBorder
	case workflow.InteractivePhaseRunningAgent:
		return "Agent 控制中 · 只读", Semantic.SubtleBg, s.Palette.TextMuted, s.Palette.Border
	case workflow.InteractivePhaseCancelled:
		return "已中止", Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
	case workflow.InteractivePhaseTimedOut:
		return "等待超时", Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
	case workflow.InteractivePhaseFailed:
		return "执行失败", Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
	case workflow.InteractivePhaseExited:
		if snap.Succeeded {
			return "已完成 (0)", Semantic.SuccessSoft, Semantic.Success, Semantic.AccentBorder
		}
		return fmt.Sprintf("已退出 (%d)", snap.ExitCode), Semantic.DangerSoft, Semantic.Danger, Semantic.DangerBorder
	default:
		return string(snap.Phase), Semantic.SubtleBg, s.Palette.TextMuted, s.Palette.Border
	}
}

func (sh *WorkbenchShell) renderInteractiveTerminalBar(snap workflow.InteractiveTerminalSnapshot) {
	badge, bg, fg, border := interactivePhaseBadge(snap)
	isFinal := workflow.IsInteractiveTerminalFinal(snap.Phase)
	wtLabel := filepath.Base(snap.WorktreeDir)
	if wtLabel == "" || wtLabel == "." {
		wtLabel = snap.WorktreeDir
	}
	task := snap.TaskTitle
	if task == "" {
		task = snap.ID
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(6, 10),
		s.Gap(4),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Badge(badge).Style(
					s.Background(bg), s.TextColor(fg),
					s.BorderWidth(1), s.BorderColor(border),
				)
				ui.Text(task).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
				if wtLabel != "" {
					ui.Text("· "+wtLabel).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
				}
				if snap.PID > 0 {
					ui.Text(fmt.Sprintf("PID %d", snap.PID)).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				btn := s.Of(s.Padding(3, 9), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				if !isFinal && snap.Owner == workflow.TerminalOwnerAgent {
					takeStyle := btn
					if snap.Phase == workflow.InteractivePhaseAwaitingHuman {
						takeStyle = s.Of(stylePrimaryBtn, s.Padding(3, 10), s.FontSize(11))
					}
					ui.Button("接管键盘").Label("接管键盘").OnClick(func() {
						if sh.actions.OnTakeOverInteractive != nil {
							sh.actions.OnTakeOverInteractive(snap.ID)
						}
					}).Style(takeStyle)
				}
				if !isFinal && snap.Owner == workflow.TerminalOwnerHuman {
					ui.Button("交回给 Agent").Label("交回给 Agent").OnClick(func() {
						if sh.actions.OnHandBackInteractive != nil {
							sh.actions.OnHandBackInteractive(snap.ID)
						}
					}).Style(styleSoftAccentBtn, s.Padding(3, 10), s.FontSize(11))
				}
				if !isFinal {
					ui.Button("中止进程").Label("中止交互进程").OnClick(func() {
						if sh.actions.OnCancelInteractive != nil {
							sh.actions.OnCancelInteractive(snap.ID)
						}
					}).Style(styleSoftDangerBtn, s.Padding(3, 9), s.FontSize(11))
				}
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			if snap.WaitReason != "" {
				ui.Text("等待原因："+snap.WaitReason).Style(s.FontSize(10), s.TextColor(Semantic.WarningText))
			}
			if snap.Error != "" && isFinal {
				ui.Text(snap.Error).Style(s.FontSize(10), s.TextColor(Semantic.Danger))
			}
			ui.Text("安全边界：不用于密码/验证码/Token，凭据请走外部登录；原始键盘输入不会进入 Agent 上下文。").
				Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		})
	})
}
