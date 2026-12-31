package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderBranchPicker(fallbackBranch string) {
	gitOps := sh.state.GitOps
	branches := gitOps.Branches.Get()
	curLabel := strings.TrimSpace(fallbackBranch)
	var ahead, behind int
	for _, b := range branches {
		if b.Current {
			curLabel = b.Name
			ahead, behind = b.Ahead, b.Behind
			break
		}
	}
	if curLabel == "" {
		curLabel = "分支"
	}
	if ahead > 0 {
		curLabel += fmt.Sprintf(" ↑%d", ahead)
	}
	if behind > 0 {
		curLabel += fmt.Sprintf(" ↓%d", behind)
	}

	anchor := ui.ButtonBase().
		Label("切换或新建分支").
		Tooltip("切换或新建 Git 分支").
		OnClick(func() {
			next := !gitOps.BranchPopoverOpen.Peek()
			gitOps.BranchPopoverOpen.Set(next)
			if next && sh.actions.OnLoadBranches != nil {
				sh.actions.OnLoadBranches()
			}
		}).
		Style(
			styleRowHover,
			s.Padding(3, 8),
			s.Gap(5),
			s.Align(s.Center),
			s.Background(Semantic.CardBg),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
			s.Cursor(s.CursorPointer),
		).
		Children(func() {
			ui.Icon(iconGitBranch).Style(s.Width(12), s.Height(12), s.TextColor(Semantic.Accent))
			ui.Text(curLabel).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
			ui.Icon(iconChevronDown).Style(s.Width(10), s.Height(10), s.TextColor(s.Palette.TextMuted))
		})

	ui.Popover(anchor, gitOps.BranchPopoverOpen, func(panel ui.Element) {
		panel.Style(styleCardRaised, s.Width(280), s.Padding(10), s.Gap(8))

		submitFindOrCreate := func() {
			name := strings.TrimSpace(gitOps.BranchQuery.Peek())
			if name == "" || gitOps.BranchBusy.Peek() {
				return
			}
			for _, br := range gitOps.Branches.Peek() {
				if !br.Remote && br.Name == name {
					if !br.Current && sh.actions.OnSwitchBranch != nil {
						gitOps.BranchPopoverOpen.Set(false)
						gitOps.BranchQuery.Set("")
						sh.actions.OnSwitchBranch(br.Name)
					}
					return
				}
			}
			if sh.actions.OnCreateBranch != nil {
				gitOps.BranchPopoverOpen.Set(false)
				gitOps.BranchQuery.Set("")
				sh.actions.OnCreateBranch(name)
			}
		}

		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.TextInput(gitOps.BranchQuery).
				Placeholder("查找或创建分支…").
				OnSubmit(submitFindOrCreate).
				Label("查找或创建分支").
				Style(s.Grow(1))
			ui.Button("+").
				Label("创建分支").
				Tooltip("创建并切换到输入名称的新分支").
				Disabled(func() bool {
					return gitOps.BranchBusy.Get() || strings.TrimSpace(gitOps.BranchQuery.Get()) == ""
				}).
				OnClick(submitFindOrCreate).
				Style(styleSoftAccentBtn, s.Padding(4, 9), s.FontSize(12))
		})

		ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(260)).Children(func() {
			ui.Dynamic(func() {
				busy := gitOps.BranchBusy.Get()
				all := gitOps.Branches.Get()
				query := strings.TrimSpace(gitOps.BranchQuery.Get())
				filtered := controller.FilterBranches(all, query)
				var local, remote []app.BranchEntry
				for _, br := range filtered {
					if br.Remote {
						remote = append(remote, br)
					} else {
						local = append(local, br)
					}
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					if len(local) == 0 && len(remote) == 0 {
						msg := "暂无匹配的分支"
						if len(all) == 0 {
							msg = "正在加载或无分支记录"
						}
						ui.Text(msg).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(4, 4))
						return
					}
					if len(local) > 0 {
						ui.Text("本地分支").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(2, 4))
						for _, br := range local {
							sh.renderBranchRow(br, busy)
						}
					}
					if len(remote) > 0 {
						ui.Divider()
						ui.Text("远端分支").Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(2, 4))
						for _, br := range remote {
							sh.renderBranchRow(br, busy)
						}
					}
				})
			})
		})
	}, ui.Placement{Side: ui.SideBottom, Offset: 4})
}

func (sh *WorkbenchShell) renderBranchRow(br app.BranchEntry, busy bool) {
	gitOps := sh.state.GitOps
	bg := s.Color{}
	fg := s.Palette.Text
	if br.Current {
		bg = Semantic.AccentSoft
		fg = Semantic.Accent
	} else if br.Remote {
		fg = s.Palette.TextMuted
	}
	meta := ""
	if br.Ahead > 0 {
		meta += fmt.Sprintf("↑%d ", br.Ahead)
	}
	if br.Behind > 0 {
		meta += fmt.Sprintf("↓%d ", br.Behind)
	}
	meta = strings.TrimSpace(meta)

	ui.ButtonBase().
		Label("分支:" + br.Name).
		Disabled(busy || br.Current).
		OnClick(func() {
			gitOps.BranchPopoverOpen.Set(false)
			gitOps.BranchQuery.Set("")
			if sh.actions.OnSwitchBranch != nil {
				sh.actions.OnSwitchBranch(br.Name)
			}
		}).
		Style(
			styleRowHover,
			s.Width(s.Fill),
			s.Padding(5, 8),
			s.Gap(6),
			s.Align(s.Center),
			s.Justify(s.SpaceBetween),
			s.Background(bg),
			s.Cursor(s.CursorPointer),
		).
		Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1)).Children(func() {
				if br.Current {
					ui.Icon(iconCheck).Style(s.Width(11), s.Height(11), s.TextColor(Semantic.Accent), s.NoShrink(true))
				}
				ui.Text(br.Name).Style(s.FontSize(12), s.TextColor(fg), s.MaxLines(1))
			})
			if meta != "" {
				ui.Text(meta).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			}
		})
}
