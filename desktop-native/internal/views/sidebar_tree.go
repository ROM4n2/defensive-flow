package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
		rowBg := s.Color{}
		if isProjSelected {
			rowBg = Semantic.AccentSoft
		}
		ui.Row().Group().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(2),
			s.Padding(3, 4),
			styleRowHover,
			s.Background(rowBg),
		).Children(func() {
			caretIcon := iconChevronRight
			folderIcon := iconFolder
			if isOpen {
				caretIcon = iconChevronDown
				folderIcon = iconFolderOpen
			}
			iconButton(caretIcon, "折叠分组:"+name, func() {
				sh.state.ToggleGroup(g.Repo)
			}, s.Padding(3), s.TextColor(s.Palette.TextMuted))

			ui.ButtonBase().
				Label(name).
				Tooltip(g.Repo).
				OnClick(func() {
					if !isOpen {
						sh.state.ToggleGroup(g.Repo)
					}
					if sh.actions.OnSelectProject != nil {
						sh.actions.OnSelectProject(g.Repo)
					}
				}).
				Style(
					s.Grow(1),
					s.Align(s.Center),
					s.Justify(s.Start),
					s.Gap(6),
					s.Padding(3, 4),
					s.Radius(5),
					s.Cursor(s.CursorPointer),
				).
				Children(func() {
					folderColor := s.Palette.TextMuted
					nameColor := s.Palette.Text
					if isProjSelected {
						folderColor = Semantic.Accent
						nameColor = Semantic.Accent
					}
					ui.Icon(folderIcon).Style(s.Width(14), s.Height(14), s.TextColor(folderColor))
					ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.TextColor(nameColor))
				})

			ui.Row().Style(s.Align(s.Center), s.Gap(2), styleGroupActions).Children(func() {
				iconButton(iconPlus, "新建对话:"+name, func() {
					if sh.actions.OnNewSession != nil {
						sh.actions.OnNewSession(g.Repo, "")
					}
				}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Tooltip("新建协调者对话")

				if g.Registered {
					iconButton(iconClose, "移出项目:"+name, func() {
						if sh.actions.OnRemoveProject != nil {
							sh.actions.OnRemoveProject(g.Repo)
						}
					}, s.Padding(3), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger))).Tooltip("移出项目（不删除磁盘文件）")
				}
			})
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
	bg := s.Color{}
	barColor := s.Color{}
	titleColor := s.Palette.Text
	titleWeight := s.Regular
	if isActive {
		bg = Semantic.AccentSoft
		barColor = Semantic.ActiveBar
		titleColor = Semantic.Accent
		titleWeight = s.Semibold
	}
	ui.Row().Group().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(4, 4, 4, 14),
		styleRowHover,
		s.Background(bg),
	).Children(func() {
		ui.Box().Style(s.Width(3), s.Height(22), s.Radius(2), s.Background(barColor))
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
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(titleWeight), s.MaxLines(1), s.TextColor(titleColor))
				ui.Text(meta).Style(s.FontSize(10), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
			})
		ui.Row().Style(s.Align(s.Center), styleGroupActions).Children(func() {
			iconButton(iconTrash, "删除对话:"+title, func() {
				if sh.actions.OnDeleteSession != nil {
					sh.actions.OnDeleteSession(sess.ID)
				}
			}, s.Padding(3), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger))).Tooltip("删除对话")
		})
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
