package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderWorktreeModal() {
	gitOps := sh.state.GitOps
	ui.Dialog(gitOps.WorktreeModalOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(720), s.MaxWidth(840), s.MaxHeight(580), s.Padding(16), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.Width(15), s.Height(15), s.TextColor(Semantic.Accent))
				ui.Text("Git Worktree 管理与安全清理").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭 Worktree 管理", func() {
				gitOps.WorktreeModalOpen.Set(false)
			})
		})

		ui.Dynamic(func() {
			busy := gitOps.WorktreeBusy.Get()
			delBranch := gitOps.PendingRemoveDeleteBranch.Get()
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				delStyle := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				if delBranch {
					delStyle = s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
				}
				ui.Button("清理时同时删除分支").
					Label("切换同时删除分支").
					Tooltip("仅对 dfs/wb-* 托管支流分支允许强制删除，普通分支始终走安全 -d").
					OnClick(func() {
						gitOps.PendingRemoveDeleteBranch.Set(!gitOps.PendingRemoveDeleteBranch.Peek())
					}).
					Style(delStyle)
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Button("清理过期元数据").
						Label("清理过期元数据").
						Disabled(busy).
						OnClick(func() {
							if sh.actions.OnPruneWorktrees != nil {
								sh.actions.OnPruneWorktrees()
							}
						}).
						Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
					ui.Button("刷新").
						Label("刷新 Worktree 列表").
						Disabled(busy).
						OnClick(func() {
							if sh.actions.OnRefreshWT != nil {
								sh.actions.OnRefreshWT()
							}
						}).
						Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
				})
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				busy := gitOps.WorktreeBusy.Get()
				list := gitOps.Worktrees.Get()
				ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
					if len(list) == 0 {
						ui.Text("暂无 Worktree 记录或尚未加载").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(12, 4))
						return
					}
					for _, item := range list {
						sh.renderWorktreeRow(item, busy)
					}
				})
			})
		})
	})

	ui.AlertDialog(
		gitOps.WorktreeRemoveDialogOpen,
		"确认清理 Worktree",
		func() string {
			pending := gitOps.PendingRemoveWorktree.Get()
			if pending == nil {
				return "确认清理所选 Worktree？"
			}
			msg := fmt.Sprintf("即将移除 Worktree：「%s」", pending.Path)
			if pending.Branch != "" {
				msg += fmt.Sprintf("（分支 %s）", pending.Branch)
			}
			if pending.Dirty {
				msg += fmt.Sprintf("\n警告：存在 %d 个未提交改动，确认后将强制移除（--force）！", pending.DirtyFiles)
			}
			if gitOps.PendingRemoveDeleteBranch.Get() && pending.Branch != "" {
				msg += "\n同时将尝试删除对应分支。"
			}
			return msg
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认清理",
			Destructive: true,
			OnClick: func() {
				pending := gitOps.PendingRemoveWorktree.Peek()
				gitOps.PendingRemoveWorktree.Set(nil)
				if pending != nil && sh.actions.OnRemoveWorktree != nil {
					sh.actions.OnRemoveWorktree(pending.Path, pending.Dirty, gitOps.PendingRemoveDeleteBranch.Peek())
				}
			},
		},
	)
}

func (sh *WorkbenchShell) renderWorktreeRow(wt app.ManagedWorktree, busy bool) {
	gitOps := sh.state.GitOps
	title := wt.Branch
	if title == "" {
		if wt.Detached {
			title = "DETACHED @ " + wt.ShortSHA
		} else {
			title = wt.ShortSHA
		}
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(6),
		s.Radius(8),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				if wt.IsMain {
					ui.Badge("主工作区").Style(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder))
				}
				if wt.ActiveTurn {
					ui.Badge("支流·运行中").Style(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder))
				} else if wt.Absorbed {
					ui.Badge("支流·已汇入").Style(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				} else if wt.ManagedByFlow {
					ui.Badge("支流").Style(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
				}
				if wt.Dirty {
					ui.Badge(fmt.Sprintf("未提交改动 (%d)", wt.DirtyFiles)).Style(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder))
				}
				if wt.Missing {
					ui.Badge("目录丢失").Style(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder))
				}
				if wt.Locked {
					ui.Badge("已锁定").Style(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder))
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if !wt.Missing && sh.actions.OnOpenTerminal != nil {
					ui.Button("打开").
						Label("终端打开Worktree:" + wt.Path).
						OnClick(func() { sh.actions.OnOpenTerminal(wt.Path) }).
						Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
				}
				cleanBtn := ui.Button("清理").
					Label("清理Worktree:" + wt.Path).
					Disabled(busy || !wt.Removable).
					OnClick(func() {
						cp := wt
						gitOps.PendingRemoveWorktree.Set(&cp)
						gitOps.WorktreeRemoveDialogOpen.Set(true)
					}).
					Style(styleSoftDangerBtn, s.Padding(3, 9), s.FontSize(11))
				if strings.TrimSpace(wt.RefusalReason) != "" {
					cleanBtn.Tooltip(wt.RefusalReason)
				}
			})
		})
		ui.Text(wt.Path).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
		if wt.TributaryTitle != "" || wt.SessionTitle != "" {
			meta := strings.TrimSpace(wt.SessionTitle + " / " + wt.TributaryTitle)
			ui.Text("关联：" + meta).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}
	})
}
