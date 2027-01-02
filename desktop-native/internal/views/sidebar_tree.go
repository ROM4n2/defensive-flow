package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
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
		snap := sh.state.Snapshot.Get()
		permsBy := sh.state.Controls.PendingPermsBySession.Get()
		bgReasons := sh.state.ChatFlow.BackgroundAttention.Get()
		mainSending := sh.state.MainSending.Get()
		tribSending := sh.state.TribSending.Get()
		streams := sh.state.Streams.Get()
		query := sh.state.ChatFlow.SidebarQuery.Get()
		filterIdx := sh.state.ChatFlow.SidebarFilter.Get()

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

		attentionOf := func(sid string) controller.SessionAttention {
			return controller.ComputeSessionAttentionGlobal(sid, activeSess, snap, permsBy, bgReasons, mainSending, tribSending, streams)
		}
		filtered := controller.FilterProjectSessions(projects, sessions, query, filterIdx, attentionOf)
		if len(filtered) == 0 {
			ui.Text("没有匹配的项目或对话").Style(
				s.FontSize(12),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(8, 4),
			)
			return
		}

		for _, fg := range filtered {
			g := fg.Group
			isOpen := !closed[g.Repo] || strings.TrimSpace(query) != "" || filterIdx != 0
			isProjSelected := activeID == "" && strings.EqualFold(selectedRepo, g.Repo)
			name := g.RepoName
			if name == "" {
				name = baseRepoName(g.Repo)
			}

			sh.renderProjectGroup(g, name, isOpen, isProjSelected, fg.Sessions, activeID, attentionOf)
		}
	})
	sh.renderArchivedProjects()
	sh.renderArchivedSessionsSection()
}

func (sh *WorkbenchShell) renderProjectGroup(
	g app.ProjectGroup,
	name string,
	isOpen bool,
	isProjSelected bool,
	projSessions []app.SessionSummary,
	activeID string,
	attentionOf func(sessionID string) controller.SessionAttention,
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

				iconButton(iconClose, "移出项目:"+name, func() {
					if sh.actions.OnRemoveProject != nil {
						sh.actions.OnRemoveProject(g.Repo)
					}
				}, s.Padding(3), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger))).Tooltip("移出项目（历史会话移入归档区，不删除磁盘文件）")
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
		} else {
			for _, sess := range projSessions {
				item := sess
				sh.renderSessionRow(item, activeID == item.ID, attentionOf(item.ID))
			}
		}
		sh.renderSidebarExternalSessions(g.Repo)
	})
}

func (sh *WorkbenchShell) renderSessionRow(sess app.SessionSummary, isActive bool, att controller.SessionAttention) {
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
	row := ui.Row()
	row.Group().Style(
		s.Width(s.Fill),
		s.Align(s.Center),
		s.Gap(6),
		s.Padding(4, 4, 4, 14),
		styleRowHover,
		s.Background(bg),
	).ContextMenu(func(m *ui.Menu) {
		if sh.actions.OnTogglePinSession != nil {
			pinTitle := "置顶对话"
			if sess.Pinned {
				pinTitle = "取消置顶"
			}
			m.Item(pinTitle).Checked(sess.Pinned).OnClick(func() {
				sh.actions.OnTogglePinSession(sess.ID, !sess.Pinned)
			})
		}
		if sh.actions.OnRenameSession != nil && sh.state.Nav != nil {
			m.Item("重命名").Shortcut(0, ui.KeyF2).OnClick(func() {
				sh.state.Nav.RenameSessionID.Set(sess.ID)
				sh.state.Nav.RenameTitle.Set(title)
				sh.state.Nav.RenameDialogOpen.Set(true)
			})
		}
		if sh.actions.OnForkSession != nil {
			m.Item("分叉对话").OnClick(func() {
				sh.actions.OnForkSession(sess.ID, "")
			})
		}
		if sh.actions.OnToggleArchiveSession != nil {
			m.Item("归档对话").OnClick(func() {
				sh.actions.OnToggleArchiveSession(sess.ID, true)
			})
		}
		if sh.actions.OnCopyText != nil {
			m.Item("复制会话 ID").OnClick(func() {
				sh.actions.OnCopyText(sess.ID, "已复制会话 ID")
			})
		}
		if sh.actions.OnExportSessionMarkdown != nil {
			m.Submenu("导出对话", func(sub *ui.Menu) {
				sub.Item("Markdown（精简）…").OnClick(func() {
					sh.actions.OnExportSessionMarkdown(sess.ID, "main", app.SessionExportClean, true)
				})
				sub.Item("Markdown（含思考与工具）…").OnClick(func() {
					sh.actions.OnExportSessionMarkdown(sess.ID, "main", app.SessionExportFull, true)
				})
				sub.Separator()
				sub.Item("复制脱敏 Markdown").OnClick(func() {
					sh.actions.OnExportSessionMarkdown(sess.ID, "main", app.SessionExportClean, false)
				})
			})
		}
		m.Separator()
		m.Item("删除对话…").Danger().OnClick(func() {
			if sh.state.Nav != nil {
				sh.state.Nav.OpenDeleteSessionConfirm(sess.ID, title)
			}
		})
	}).Children(func() {
		ui.Box().Style(s.Width(2), s.Height(16), s.Radius(1), s.Background(barColor))
		ui.Column().
			Label(title).
			Tooltip(title).
			OnClick(func() {
				if sh.actions.OnSelectSession != nil {
					sh.actions.OnSelectSession(sess.ID)
				}
			}).
			Style(s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.Gap(1)).
			Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Width(s.Fill), s.MinWidth(0)).Children(func() {
					if sess.Pinned {
						ui.Text("置顶").Style(
							s.FontSize(9), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent),
							s.Padding(1, 4), s.Radius(4), s.Background(Semantic.AccentSoft), s.NoShrink(true),
						)
					}
					ui.Text(title).Style(s.FontSize(12), s.FontWeight(titleWeight), s.MaxLines(1), s.TextColor(titleColor), s.Grow(1), s.Shrink(1), s.MinWidth(0))
					switch att {
					case controller.AttentionNeedsInput:
						ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(Semantic.Warning))
							ui.Text("待处理").Style(s.FontSize(10), s.TextColor(Semantic.WarningText))
						})
					case controller.AttentionWorking:
						ui.Row().Style(s.Gap(3), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(Semantic.Accent))
							ui.Text("运行中").Style(s.FontSize(10), s.TextColor(Semantic.Accent))
						})
					}
				})
				ui.Text(meta).Style(s.FontSize(10), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
			})
		ui.Row().Style(s.Align(s.Center), s.Gap(1), styleGroupActions).Children(func() {
			if sh.actions.OnTogglePinSession != nil {
				pinLabel := "置顶对话:" + title
				pinTip := "置顶对话"
				if sess.Pinned {
					pinLabel = "取消置顶:" + title
					pinTip = "取消置顶"
				}
				iconButton(iconGitBranch, pinLabel, func() {
					sh.actions.OnTogglePinSession(sess.ID, !sess.Pinned)
				}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Tooltip(pinTip)
			}
			if sh.actions.OnRenameSession != nil {
				iconButton(iconEdit, "重命名对话:"+title, func() {
					sh.state.Nav.RenameSessionID.Set(sess.ID)
					sh.state.Nav.RenameTitle.Set(title)
					sh.state.Nav.RenameDialogOpen.Set(true)
				}, s.Padding(3), s.TextColor(s.Palette.TextMuted)).Tooltip("重命名对话")
			}
			iconButton(iconTrash, "删除对话:"+title, func() {
				if sh.state.Nav != nil {
					sh.state.Nav.OpenDeleteSessionConfirm(sess.ID, title)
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
