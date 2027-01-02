package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderProjectHome() {
	// 仅在 SelectedRepo 变更时重建页面骨架，避免后台刷新 Projects/Sessions 摧毁开场输入框。
	ui.DynamicOn(sh.state.SelectedRepo.Get, func(repo string) {
		if repo == "" {
			sh.renderEmptyWelcome()
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
			sh.renderProjectHomeHeader(repo)

			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(28, 32), s.Align(s.Center)).Children(func() {
					ui.Column().Style(
						styleCardRaised,
						s.Width(s.Fill),
						s.MaxWidth(760),
						s.Padding(24, 28),
						s.Gap(16),
					).Children(func() {
						sh.renderProjectMeta(repo)

						startFn := func() {
							if sh.state.CreatingSession.Peek() {
								return
							}
							msg := strings.TrimSpace(sh.state.ProjectPrompt.Peek())
							sh.state.ProjectPrompt.Set("")
							if sh.actions.OnNewSession != nil {
								sh.actions.OnNewSession(repo, msg)
							}
						}

						ta := ui.TextArea(sh.state.ProjectPrompt)
						ta.Lines(4, 8).
							Placeholder("开始和协调者对话：直接探讨方案、审查代码，或随时分出隔离支流 Worktree 并行实施…").
							OnTextKey(func(k ui.TextKey) bool {
								if ta.Composing() {
									return false
								}
								if k.Key == ui.KeyEnter && k.Mods&ui.Shift == 0 {
									startFn()
									return true
								}
								return false
							}).
							OnSubmit(startFn).
							Disabled(sh.state.CreatingSession).
							Style(s.Width(s.Fill))

						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Text("Enter 新建会话并发送 · Shift+Enter 换行 · 留空点击也可先开启空白对话").Style(
								s.FontSize(11),
								s.TextColor(s.Palette.TextMuted),
							)
							ui.ButtonBase().
								Disabled(sh.state.CreatingSession).
								OnClick(startFn).
								Style(stylePrimaryBtn, s.Padding(7, 16), s.Gap(6), s.Align(s.Center)).
								Children(func() {
									ui.Icon(iconSend).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.AccentText))
									ui.Text(func() string {
										if sh.state.CreatingSession.Get() {
											return "创建中…"
										}
										if strings.TrimSpace(sh.state.ProjectPrompt.Get()) != "" {
											return "开始对话"
										}
										return "新建空白对话"
									}).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.AccentText))
								})
						})

						sh.renderProjectRecentSessions(repo)
						sh.renderProjectExternalSessions(repo)
					})
				})
			})
		})
	})
}

func (sh *WorkbenchShell) renderProjectMeta(repo string) {
	ui.Dynamic(func() {
		info := sh.state.ProjectInfo.Get()
		projects := sh.state.Projects.Get()
		name := projectDisplayName(repo, info, projects)
		stack := ""
		suggestedVerify := ""
		if info != nil {
			stack = info.Profile.Stack
			suggestedVerify = strings.Join(info.Profile.SuggestedVerify, " ")
		} else if g := findProjectGroup(projects, repo); g != nil && g.Profile != nil {
			stack = g.Profile.Stack
			suggestedVerify = strings.Join(g.Profile.SuggestedVerify, " ")
		}

		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Box().Style(
					s.Padding(8),
					s.Radius(8),
					s.Background(Semantic.AccentSoft),
					s.BorderWidth(1),
					s.BorderColor(Semantic.AccentBorder),
				).Children(func() {
					ui.Icon(iconFolderOpen).Style(s.Width(18), s.Height(18), s.TextColor(Semantic.Accent))
				})
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(name).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
					ui.Text(repo).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				if stack != "" && stack != "unknown" {
					ui.Badge("技术栈 · "+strings.ToUpper(stack)).Style(
						s.Background(Semantic.AccentSoft),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
				}
				if suggestedVerify != "" {
					ui.Badge("默认验证 · "+suggestedVerify).Style(
						s.Background(Semantic.SubtleBg),
						s.TextColor(s.Palette.TextMuted),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					)
				}
			})
		})
	})
}

func (sh *WorkbenchShell) renderProjectRecentSessions(repo string) {
	ui.Dynamic(func() {
		projSessions := filterSessionsByRepo(sh.state.Sessions.Get(), repo)
		if len(projSessions) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Divider()
			ui.Text(fmt.Sprintf("本项目最近对话（%d）", len(projSessions))).Style(
				s.FontSize(12),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.TextMuted),
			)
			limit := min(len(projSessions), 6)
			for _, sess := range projSessions[:limit] {
				item := sess
				title := item.Title
				if title == "" {
					title = "新对话"
				}
				ts := shortRelativeTime(item.UpdatedAt)
				ui.Row().
					Label(title).
					OnClick(func() {
						if sh.actions.OnSelectSession != nil {
							sh.actions.OnSelectSession(item.ID)
						}
					}).
					Style(
						styleRowHover,
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Padding(8, 12),
						s.Background(Semantic.SubtleBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1)).Children(func() {
							ui.Icon(iconFile).Style(s.Width(13), s.Height(13), s.TextColor(s.Palette.TextMuted))
							ui.Text(title).Style(s.FontSize(13), s.MaxLines(1), s.TextColor(s.Palette.Text))
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							if ts != "" {
								ui.Text(ts).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
							}
							ui.Badge(item.ProfileID).Style(
								s.Background(Semantic.CardBg),
								s.TextColor(s.Palette.TextMuted),
								s.BorderWidth(1),
								s.BorderColor(s.Palette.Border),
							)
						})
					})
			}
		})
	})
}

func findProjectGroup(projects []app.ProjectGroup, repo string) *app.ProjectGroup {
	for i := range projects {
		if strings.EqualFold(projects[i].Repo, repo) {
			g := projects[i]
			return &g
		}
	}
	return nil
}

func projectDisplayName(repo string, info *app.ProjectInfo, projects []app.ProjectGroup) string {
	if info != nil && info.Name != "" {
		return info.Name
	}
	if g := findProjectGroup(projects, repo); g != nil && g.RepoName != "" {
		return g.RepoName
	}
	return baseRepoName(repo)
}
