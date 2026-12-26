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
						s.Width(s.Fill),
						s.MaxWidth(760),
						s.Padding(20, 24),
						s.Gap(14),
						s.Radius(10),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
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

						ui.TextArea(sh.state.ProjectPrompt).
							Lines(4, 8).
							Placeholder("开始和协调者对话：梳理现状、拆分并行支流或直接探讨方案…（只读护栏保护主仓库，修改通过隔离支流 Worktree 执行）").
							OnSubmit(startFn).
							Disabled(sh.state.CreatingSession).
							Style(s.Width(s.Fill))

						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
							ui.Text("Ctrl+Enter 新建会话并发送 · 留空点击也可先开启空白对话").Style(
								s.FontSize(11),
								s.TextColor(s.Palette.TextMuted),
							)
							ui.Button(func() string {
								if sh.state.CreatingSession.Get() {
									return "创建中…"
								}
								if strings.TrimSpace(sh.state.ProjectPrompt.Get()) != "" {
									return "开始对话"
								}
								return "新建空白对话"
							}).Disabled(sh.state.CreatingSession).OnClick(startFn).Style(
								s.Background(jadeBgSoft),
								s.TextColor(jadeColor),
								s.Padding(6, 14),
							)
						})

						sh.renderProjectRecentSessions(repo)
					})
				})
			})
		})
	})
}

func (sh *WorkbenchShell) renderProjectHomeHeader(repo string) {
	ui.Dynamic(func() {
		info := sh.state.ProjectInfo.Get()
		projects := sh.state.Projects.Get()
		collapsed := sh.state.LeftCollapsed.Get()
		name := projectDisplayName(repo, info, projects)

		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 14),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
			s.Background(s.Palette.Surface),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				if collapsed {
					ui.Button("⟩").Label("展开左侧栏").Tooltip("展开左侧栏").OnClick(func() {
						sh.state.LeftCollapsed.Set(false)
					}).Style(s.Padding(2, 6))
				}
				ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				if info != nil && info.Branch != "" {
					ui.Badge(info.Branch).Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
				}
				if info != nil {
					if info.Clean {
						ui.Badge("工作树干净").Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
					} else {
						ui.Badge("有未提交改动").Style(s.Background(amberBgSoft))
					}
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Button("终端").Tooltip("在外部终端打开仓库").OnClick(func() {
					if sh.actions.OnOpenTerminal != nil {
						sh.actions.OnOpenTerminal(repo)
					}
				}).Style(s.Padding(4, 10))
				sh.inspectorToggleButton()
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

		ui.Column().Style(s.Gap(4)).Children(func() {
			ui.Text(name).Style(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			ui.Text(repo).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				if stack != "" && stack != "unknown" {
					ui.Badge("技术栈 · "+strings.ToUpper(stack)).Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
				}
				if suggestedVerify != "" {
					ui.Badge("默认验证 · " + suggestedVerify)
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
				ui.Row().
					OnClick(func() {
						if sh.actions.OnSelectSession != nil {
							sh.actions.OnSelectSession(item.ID)
						}
					}).
					Style(
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Padding(6, 10),
						s.Radius(6),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Text(title).Style(s.FontSize(13), s.MaxLines(1), s.TextColor(s.Palette.Text))
						ui.Badge(item.ProfileID)
					})
			}
		})
	})
}

func (sh *WorkbenchShell) renderEmptyWelcome() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Dynamic(func() {
			if sh.state.LeftCollapsed.Get() {
				ui.Row().Style(s.Width(s.Fill), s.Padding(8, 14)).Children(func() {
					ui.Button("⟩").Label("展开左侧栏").OnClick(func() {
						sh.state.LeftCollapsed.Set(false)
					})
				})
			}
		})
		ui.Column().Style(
			s.Grow(1),
			s.Width(s.Fill),
			s.Justify(s.Center),
			s.Align(s.Center),
			s.Gap(10),
			s.Padding(24),
		).Children(func() {
			ui.Text("dfs-flow 工作台").Style(s.FontSize(22), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			ui.Text("从左侧选择或添加一个本地 Git 项目，开启只读护栏保护下的协调者对话与并行隔离支流。").Style(
				s.FontSize(13),
				s.TextColor(s.Palette.TextMuted),
			)
			ui.Button("添加项目").OnClick(func() {
				if sh.actions.OnAddProject != nil {
					sh.actions.OnAddProject()
				}
			}).Style(s.Background(jadeBgSoft), s.TextColor(jadeColor), s.Padding(6, 16))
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
