package views

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderDiffGitBar() {
	insp := sh.state.Inspector
	gitOps := sh.state.GitOps
	ui.Dynamic(func() {
		if insp.DiffSourceMode.Get() != "working" {
			return
		}
		wt := insp.WTDiff.Get()
		if wt == nil || len(wt.Files) == 0 {
			return
		}
		total := len(wt.Files)
		staged := 0
		for _, f := range wt.Files {
			if f.Staged {
				staged++
			}
		}
		busy := gitOps.GitOpBusy.Get()
		submitCommit := func() {
			msg := strings.TrimSpace(gitOps.CommitMessage.Peek())
			if busy || staged == 0 || msg == "" || sh.actions.OnCommitStaged == nil {
				return
			}
			sh.actions.OnCommitStaged(msg)
		}

		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(6, 10),
			s.Gap(6),
			s.Background(Semantic.SubtleBg),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					if wt.Branch != "" {
						ui.Badge(wt.Branch).Style(
							s.Background(Semantic.CardBg),
							s.TextColor(s.Palette.TextMuted),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						)
					}
					ui.Text(fmt.Sprintf("已暂存 %d / %d", staged, total)).Style(
						s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(s.Palette.TextMuted), s.MaxLines(1),
					)
				})
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					if staged < total && sh.actions.OnStageAll != nil {
						ui.Button("全部暂存").
							Label("全部暂存").
							Disabled(busy).
							OnClick(sh.actions.OnStageAll).
							Style(s.Padding(2, 8), s.FontSize(11), s.Radius(6))
					}
					if staged > 0 && sh.actions.OnUnstageAll != nil {
						ui.Button("取消全暂存").
							Label("全部取消暂存").
							Disabled(busy).
							OnClick(sh.actions.OnUnstageAll).
							Style(s.Padding(2, 8), s.FontSize(11), s.Radius(6))
					}
				})
			})

			if sh.actions.OnCommitStaged != nil {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(gitOps.CommitMessage).
						Placeholder("输入提交说明（仅提交已暂存改动，绝不自动推送）…").
						OnSubmit(submitCommit).
						Label("提交说明").
						Style(s.Grow(1))
					ui.Button("提交").
						Label("提交暂存改动").
						Disabled(func() bool {
							return busy || staged == 0 || strings.TrimSpace(gitOps.CommitMessage.Get()) == ""
						}).
						OnClick(submitCommit).
						Style(stylePrimaryBtn, s.Padding(4, 10), s.FontSize(11))
				})
			}
		})
	})
}
