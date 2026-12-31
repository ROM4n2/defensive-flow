package views

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderStashPopover() {
	gitOps := sh.state.GitOps
	stashes := gitOps.Stashes.Get()
	btnLabel := "暂存栈"
	if len(stashes) > 0 {
		btnLabel = fmt.Sprintf("暂存栈 (%d)", len(stashes))
	}

	anchor := ui.Button(btnLabel).
		Label("打开暂存栈").
		Tooltip("查看、暂存、应用或删除 Git Stash").
		OnClick(func() {
			next := !gitOps.StashPopoverOpen.Peek()
			gitOps.StashPopoverOpen.Set(next)
			if next && sh.actions.OnLoadStashes != nil {
				sh.actions.OnLoadStashes()
			}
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

	ui.Popover(anchor, gitOps.StashPopoverOpen, func(panel ui.Element) {
		panel.Style(styleCardRaised, s.Width(320), s.Padding(10), s.Gap(8))

		pushNow := func() {
			if gitOps.GitOpBusy.Peek() || sh.actions.OnPushStash == nil {
				return
			}
			msg := strings.TrimSpace(gitOps.StashMessage.Peek())
			inc := gitOps.StashIncludeUntracked.Peek()
			gitOps.StashMessage.Set("")
			sh.actions.OnPushStash(msg, inc)
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.TextInput(gitOps.StashMessage).
					Placeholder("暂存说明（可选）…").
					OnSubmit(pushNow).
					Label("暂存说明").
					Style(s.Grow(1))
				ui.Button("暂存").
					Label("压入暂存栈").
					Disabled(func() bool { return gitOps.GitOpBusy.Get() }).
					OnClick(pushNow).
					Style(stylePrimaryBtn, s.Padding(4, 10), s.FontSize(11))
			})
			ui.Dynamic(func() {
				incUntracked := gitOps.StashIncludeUntracked.Get()
				curStashes := gitOps.Stashes.Get()
				utStyle := s.Of(s.Padding(2, 8), s.FontSize(10), s.Radius(5), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				if incUntracked {
					utStyle = s.Of(s.Padding(2, 8), s.FontSize(10), s.Radius(5), s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
					ui.Button("含未跟踪文件").
						Label("切换含未跟踪文件").
						OnClick(func() {
							gitOps.StashIncludeUntracked.Set(!gitOps.StashIncludeUntracked.Peek())
						}).
						Style(utStyle)
					ui.Text(fmt.Sprintf("共 %d 条", len(curStashes))).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})
			})
		})

		ui.Divider()

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(240)).Children(func() {
			ui.Dynamic(func() {
				busy := gitOps.GitOpBusy.Get()
				curStashes := gitOps.Stashes.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					if len(curStashes) == 0 {
						ui.Text("当前无暂存记录").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(6, 2))
						return
					}
					for _, entry := range curStashes {
						st := entry
						ui.Column().Style(
							s.Width(s.Fill),
							s.Padding(7, 8),
							s.Gap(5),
							s.Radius(6),
							s.Background(Semantic.SubtleBg),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						).Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6)).Children(func() {
								ui.Badge(st.Ref).Style(
									s.Background(Semantic.CardBg),
									s.TextColor(Semantic.Accent),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
								)
								if st.ShortSHA != "" {
									ui.Text(st.ShortSHA).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
								}
							})
							if st.Message != "" {
								ui.Text(st.Message).Style(s.FontSize(11), s.TextColor(s.Palette.Text), s.MaxLines(2))
							}
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								ui.Button("应用").
									Label("应用暂存:" + st.Ref).
									Disabled(busy).
									OnClick(func() {
										if sh.actions.OnApplyStash != nil {
											sh.actions.OnApplyStash(st.Ref)
										}
									}).
									Style(s.Padding(2, 8), s.FontSize(10), s.Radius(5))
								ui.Button("弹出").
									Label("弹出暂存:" + st.Ref).
									Disabled(busy).
									OnClick(func() {
										if sh.actions.OnPopStash != nil {
											sh.actions.OnPopStash(st.Ref)
										}
									}).
									Style(styleSoftAccentBtn, s.Padding(2, 8), s.FontSize(10))
								ui.Button("删除").
									Label("删除暂存:" + st.Ref).
									Disabled(busy).
									OnClick(func() {
										gitOps.StashPopoverOpen.Set(false)
										gitOps.PendingDropStashRef.Set(st.Ref)
										gitOps.StashDropDialogOpen.Set(true)
									}).
									Style(styleSoftDangerBtn, s.Padding(2, 8), s.FontSize(10))
							})
						})
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Offset: 4})

	ui.AlertDialog(
		gitOps.StashDropDialogOpen,
		"确认删除暂存记录",
		func() string {
			return fmt.Sprintf("确认永久删除「%s」？该操作不可撤销。", gitOps.PendingDropStashRef.Get())
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认删除",
			Destructive: true,
			OnClick: func() {
				ref := gitOps.PendingDropStashRef.Peek()
				gitOps.PendingDropStashRef.Set("")
				if ref != "" && sh.actions.OnDropStash != nil {
					sh.actions.OnDropStash(ref)
				}
			},
		},
	)
}
