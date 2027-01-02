package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func prCapsuleLabel(st *app.RepoPRStatus, loading bool) string {
	if loading {
		return "PR 查询中…"
	}
	if st == nil {
		return "PR 状态"
	}
	if !st.Available {
		return "PR 不可用"
	}
	if !st.HasPR {
		return "无 PR"
	}
	ci := "CI ✓"
	switch {
	case st.FailCount > 0:
		ci = fmt.Sprintf("CI ✗(%d)", st.FailCount)
	case st.PendingCount > 0:
		ci = fmt.Sprintf("CI …(%d)", st.PendingCount)
	case st.PassCount == 0:
		ci = "CI 无"
	}
	return fmt.Sprintf("PR #%d · %s", st.Number, ci)
}

func (sh *WorkbenchShell) renderPRStatusPopover() {
	gitOps := sh.state.GitOps
	if gitOps == nil {
		return
	}
	ui.Dynamic(func() {
		st := gitOps.PRStatus.Get()
		loading := gitOps.PRLoading.Get()
		label := prCapsuleLabel(st, loading)
		btnStyle := []s.Attr{
			s.Padding(3, 8),
			s.FontSize(11),
			s.Radius(6),
			s.Background(Semantic.CardBg),
			s.TextColor(s.Palette.Text),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			styleRowHover,
		}
		if st != nil && st.HasPR {
			if st.FailCount > 0 {
				btnStyle = append(btnStyle, s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger), s.BorderColor(Semantic.DangerBorder))
			} else if st.PendingCount > 0 {
				btnStyle = append(btnStyle, s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText), s.BorderColor(Semantic.WarningBorder))
			} else if st.PassCount > 0 {
				btnStyle = append(btnStyle, s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success), s.BorderColor(Semantic.AccentBorder))
			}
		}

		btn := ui.Button(label).
			Label("PR与CI状态").
			Tooltip("查看当前分支 PR 与 CI 检查（只读）").
			OnClick(func() {
				next := !gitOps.PRPopoverOpen.Peek()
				gitOps.PRPopoverOpen.Set(next)
				if next && gitOps.PRStatus.Peek() == nil && sh.actions.OnRefreshPR != nil {
					sh.actions.OnRefreshPR()
				}
			}).
			Style(btnStyle...)

		ui.Popover(btn, gitOps.PRPopoverOpen, func(panel ui.Element) {
			panel.Style(s.Width(320), s.Padding(12), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("PR 与 CI 状态（只读）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					if sh.actions.OnRefreshPR != nil {
						ui.Button("刷新").
							Label("刷新PR状态").
							Disabled(loading).
							OnClick(sh.actions.OnRefreshPR).
							Style(s.Padding(2, 8), s.FontSize(11), s.Radius(5))
					}
				})
				switch {
				case loading:
					ui.Text("正在查询 GitHub PR 与 CI 检查…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				case st == nil:
					ui.Text("点击「刷新」查询当前分支 PR 状态。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				case !st.Available || !st.HasPR:
					note := st.Note
					if note == "" {
						note = "当前分支暂无关联 PR。"
					}
					ui.Text(note).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				default:
					stateTag := st.State
					if st.IsDraft {
						stateTag = "DRAFT"
					}
					ui.Text(fmt.Sprintf("#%d %s", st.Number, st.Title)).Style(
						s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.MaxLines(2),
					)
					ui.Text(fmt.Sprintf("%s → %s · %s", st.HeadBranch, st.BaseBranch, stateTag)).Style(
						s.FontSize(10), s.TextColor(s.Palette.TextMuted),
					)
					if st.ReviewDecision != "" {
						ui.Text("评审状态："+st.ReviewDecision).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					}
					ui.Text(fmt.Sprintf("检查汇总：通过 %d · 失败 %d · 进行中 %d", st.PassCount, st.FailCount, st.PendingCount)).Style(
						s.FontSize(11), s.TextColor(s.Palette.Text),
					)
					if len(st.Checks) > 0 {
						ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
							limit := min(len(st.Checks), 6)
							for _, ck := range st.Checks[:limit] {
								status := ck.Conclusion
								if status == "" {
									status = ck.Status
								}
								ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
									ui.Text(ck.Name).Style(s.FontSize(10), s.TextColor(s.Palette.Text), s.MaxLines(1), s.Grow(1))
									ui.Text(status).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
								})
							}
						})
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					if st != nil && st.HasPR && st.URL != "" && sh.actions.OnOpenPRURL != nil {
						ui.Button("在浏览器打开").
							Label("打开PR链接").
							OnClick(func() { sh.actions.OnOpenPRURL(st.URL) }).
							Style(s.Padding(3, 9), s.FontSize(11), s.Radius(6))
					}
					if sh.actions.OnCopyPRDraft != nil {
						ui.Button("复制 PR 草稿").
							Label("复制PR草稿").
							OnClick(sh.actions.OnCopyPRDraft).
							Style(styleSoftAccentBtn, s.Padding(3, 9), s.FontSize(11))
					}
				})
			})
		})
	})
}
