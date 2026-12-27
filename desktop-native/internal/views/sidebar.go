package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderSidebar() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Surface),
		s.BorderWidth(0, 1, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		// 品牌栏与收起按钮。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(10, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Badge("flow").Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
				ui.Text("dfs-flow").Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			ui.Button("⟨").Label("收起左侧栏").Tooltip("收起左侧栏").OnClick(func() {
				sh.state.LeftCollapsed.Set(true)
			}).Style(s.Padding(2, 6))
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(10), s.Gap(8)).Children(func() {
				// 顶部快捷导航与 Wave M3 入口占位。
				ui.Button("添加项目").OnClick(func() {
					if sh.actions.OnAddProject != nil {
						sh.actions.OnAddProject()
					}
				}).Style(s.Width(s.Fill), s.Background(jadeBgSoft), s.TextColor(jadeColor))

				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Button("命令面板 · Ctrl+K").OnClick(func() {
						sh.state.Admin.PaletteQuery.Set("")
						sh.state.Admin.PaletteSelectedIdx.Set(0)
						if sh.actions.OnOpenPalette != nil {
							sh.actions.OnOpenPalette()
						}
						sh.state.Admin.PaletteOpen.Set(true)
					}).Style(s.Grow(1))
				})

				ui.Button(func() string {
					agents := sh.state.Agents.Get()
					avail := 0
					for _, a := range agents {
						if a.Available {
							avail++
						}
					}
					return fmt.Sprintf("Agents 管理 (%d/%d)", avail, len(agents))
				}).OnClick(func() {
					if sh.actions.OnOpenAgents != nil {
						sh.actions.OnOpenAgents()
						return
					}
					sh.state.Admin.ActiveView.Set("agents")
				}).Style(s.Width(s.Fill))

				ui.Button("插件 · 预留").Disabled(true).Tooltip("插件扩展槽位已按 ADR-0009/0011 预留").Style(s.Width(s.Fill))

				ui.Divider()

				// 项目分组标题与刷新按钮。
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Text("项目").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
					ui.Button(func() string {
						if sh.state.LoadingProjects.Get() {
							return "刷新中…"
						}
						return "刷新"
					}).Label("刷新项目").Disabled(sh.state.LoadingProjects).OnClick(func() {
						if sh.actions.OnRefreshProjects != nil {
							sh.actions.OnRefreshProjects()
						}
					}).Style(s.Padding(2, 6), s.FontSize(11))
				})

				sh.renderProjectTree()
			})
		})

		// 底部设置入口。
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 10),
			s.BorderWidth(1, 0, 0, 0),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Button("设置与诊断").OnClick(func() {
				if sh.actions.OnOpenSettings != nil {
					sh.actions.OnOpenSettings()
					return
				}
				sh.state.Admin.SettingsOpen.Set(true)
			}).Style(s.Width(s.Fill))
		})
	})
}

func (sh *WorkbenchShell) renderProjectTree() {
	ui.Dynamic(func() {
		projects := sh.state.Projects.Get()
		sessions := sh.state.Sessions.Get()
		closed := sh.state.ClosedGroups.Get()
		activeSess := sh.state.ActiveSession.Get()
		selectedRepo := sh.state.SelectedRepo.Get()
		activeID := ""
		if activeSess != nil {
			activeID = activeSess.Session.ID
		}

		if len(projects) == 0 {
			ui.Text("点击上方「添加项目」选择本地 Git 文件夹，直接开启协调者对话与并行支流。").Style(
				s.FontSize(12),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(6, 4),
			)
			return
		}

		for _, group := range projects {
			g := group
			isOpen := !closed[g.Repo]
			isProjSelected := activeID == "" && strings.EqualFold(selectedRepo, g.Repo)
			projSessions := filterSessionsByRepo(sessions, g.Repo)
			name := g.RepoName
			if name == "" {
				name = baseRepoName(g.Repo)
			}

			sh.renderProjectGroup(g, name, isOpen, isProjSelected, projSessions, activeID)
		}
	})
}

func (sh *WorkbenchShell) renderProjectGroup(
	g app.ProjectGroup,
	name string,
	isOpen bool,
	isProjSelected bool,
	projSessions []app.SessionSummary,
	activeID string,
) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		rowBg := s.Palette.Surface
		if isProjSelected {
			rowBg = jadeBgSoft
		}
		ui.Row().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(2),
			s.Padding(3, 4),
			s.Radius(6),
			s.Background(rowBg),
		).Children(func() {
			caret := "▸"
			if isOpen {
				caret = "▾"
			}
			ui.Button(caret).
				Label("折叠分组:"+name).
				OnClick(func() { sh.state.ToggleGroup(g.Repo) }).
				Style(s.Padding(1, 4), s.FontSize(11))

			ui.Button(name).
				Tooltip(g.Repo).
				OnClick(func() {
					if !isOpen {
						sh.state.ToggleGroup(g.Repo)
					}
					if sh.actions.OnSelectProject != nil {
						sh.actions.OnSelectProject(g.Repo)
					}
				}).
				Style(s.Grow(1), s.Padding(2, 4), s.FontSize(12), s.FontWeight(s.Semibold))

			ui.Button("+").
				Label("新建对话:"+name).
				Tooltip("新建协调者对话").
				OnClick(func() {
					if sh.actions.OnNewSession != nil {
						sh.actions.OnNewSession(g.Repo, "")
					}
				}).
				Style(s.Padding(1, 5), s.FontSize(11))

			if g.Registered {
				ui.Button("×").
					Label("移出项目:"+name).
					Tooltip("移出项目（不删除磁盘文件）").
					OnClick(func() {
						if sh.actions.OnRemoveProject != nil {
							sh.actions.OnRemoveProject(g.Repo)
						}
					}).
					Style(s.Padding(1, 5), s.FontSize(11))
			}
		})

		if !isOpen {
			return
		}
		if len(projSessions) == 0 {
			ui.Text("点击 + 开始新对话").Style(
				s.FontSize(11),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(2, 0, 2, 24),
			)
			return
		}
		for _, sess := range projSessions {
			item := sess
			sh.renderSessionRow(item, activeID == item.ID)
		}
	})
}

func (sh *WorkbenchShell) renderSessionRow(sess app.SessionSummary, isActive bool) {
	title := sess.Title
	if title == "" {
		title = "新对话"
	}
	meta := sess.ProfileID
	if ts := shortRelativeTime(sess.UpdatedAt); ts != "" {
		meta = meta + " · " + ts
	}
	bg := s.Palette.Surface
	if isActive {
		bg = jadeBgSoft
	}
	ui.Row().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(4),
		s.Padding(3, 4, 3, 20),
		s.Radius(6),
		s.Background(bg),
	).Children(func() {
		ui.Column().
			Label(title).
			Tooltip(title).
			OnClick(func() {
				if sh.actions.OnSelectSession != nil {
					sh.actions.OnSelectSession(sess.ID)
				}
			}).
			Style(s.Grow(1), s.Cursor(s.CursorPointer), s.Gap(1)).
			Children(func() {
				ui.Text(title).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
				ui.Text(meta).Style(s.FontSize(10), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
			})
		ui.Button("删").
			Label("删除对话:"+title).
			Tooltip("删除对话").
			OnClick(func() {
				if sh.actions.OnDeleteSession != nil {
					sh.actions.OnDeleteSession(sess.ID)
				}
			}).
			Style(s.Padding(1, 5), s.FontSize(10))
	})
}

func filterSessionsByRepo(sessions []app.SessionSummary, repo string) []app.SessionSummary {
	var out []app.SessionSummary
	for _, sess := range sessions {
		if strings.EqualFold(sess.Repo, repo) {
			out = append(out, sess)
		}
	}
	return out
}

func (sh *WorkbenchShell) notifyPlaceholder(msg string) {
	if sh.actions.OnPlaceholder != nil {
		sh.actions.OnPlaceholder(msg)
		return
	}
	sh.state.StatusNotice.Set(msg)
}
