package views

import (
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// renderArchivedProjects 在侧栏项目树下方渲染归档项目分组，支持展开查看历史会话与一键恢复。
func (sh *WorkbenchShell) renderArchivedProjects() {
	ui.Dynamic(func() {
		archived := sh.state.ArchivedProjects.Get()
		if len(archived) == 0 {
			return
		}
		sessions := sh.state.Sessions.Get()
		closed := sh.state.ClosedGroups.Get()
		activeSess := sh.state.ActiveSession.Get()
		snap := sh.state.Snapshot.Get()
		pendingPerms := sh.state.Controls.PendingPermissions.Get()
		mainSending := sh.state.MainSending.Get()
		tribSending := sh.state.TribSending.Get()
		streams := sh.state.Streams.Get()
		query := sh.state.ChatFlow.SidebarQuery.Get()
		filterIdx := sh.state.ChatFlow.SidebarFilter.Get()

		activeID := ""
		if activeSess != nil {
			activeID = activeSess.Session.ID
		}
		attentionOf := func(sid string) controller.SessionAttention {
			return controller.ComputeSessionAttention(sid, activeSess, snap, pendingPerms, mainSending, tribSending, streams)
		}
		filtered := controller.FilterProjectSessions(archived, sessions, query, filterIdx, attentionOf)
		if len(filtered) == 0 {
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(fmt.Sprintf("已归档项目（%d）", len(filtered))).Style(
				s.FontSize(11),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(6, 2, 2, 2),
			)
			for _, fg := range filtered {
				g := fg.Group
				isOpen := closed[archivedGroupKey(g.Repo)]
				name := g.RepoName
				if name == "" {
					name = baseRepoName(g.Repo)
				}
				sh.renderArchivedProjectGroup(g, name, isOpen, fg.Sessions, activeID, attentionOf)
			}
		})
	})
}

func archivedGroupKey(repo string) string {
	return "archive:" + repo
}

func (sh *WorkbenchShell) renderArchivedProjectGroup(
	g app.ProjectGroup,
	name string,
	isOpen bool,
	projSessions []app.SessionSummary,
	activeID string,
	attentionOf func(sessionID string) controller.SessionAttention,
) {
	groupKey := archivedGroupKey(g.Repo)
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Row().Group().Style(
			s.Width(s.Fill),
			s.Align(s.Center),
			s.Gap(2),
			s.Padding(3, 4),
			styleRowHover,
		).Children(func() {
			caretIcon := iconChevronRight
			folderIcon := iconFolder
			if isOpen {
				caretIcon = iconChevronDown
				folderIcon = iconFolderOpen
			}
			iconButton(caretIcon, "展开归档项目:"+name, func() {
				sh.state.ToggleGroup(groupKey)
			}, s.Padding(3), s.TextColor(s.Palette.TextMuted))

			ui.ButtonBase().
				Label("归档项目:"+name).
				Tooltip("归档项目："+g.Repo).
				OnClick(func() {
					sh.state.ToggleGroup(groupKey)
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
					ui.Icon(folderIcon).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.TextMuted))
					ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
				})

			iconButton(iconRestore, "恢复项目:"+name, func() {
				if sh.actions.OnRestoreProject != nil {
					sh.actions.OnRestoreProject(g.Repo)
				}
			}, s.Padding(3), s.TextColor(s.Palette.TextMuted), s.Hover(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent))).Tooltip("恢复项目（重新添加并恢复历史会话）")
		})

		if !isOpen {
			return
		}
		if len(projSessions) == 0 {
			ui.Text("暂无历史会话").Style(
				s.FontSize(11),
				s.TextColor(s.Palette.TextMuted),
				s.Padding(2, 0, 2, 24),
			)
			return
		}
		for _, sess := range projSessions {
			item := sess
			sh.renderSessionRow(item, activeID == item.ID, attentionOf(item.ID))
		}
	})
}

// renderSidebarExternalSessions 在开启“侧栏常驻显示外部会话”时渲染本仓库已扫描到的外部 CLI 会话行。
func (sh *WorkbenchShell) renderSidebarExternalSessions(repo string) {
	admin := sh.state.Admin
	if admin == nil || admin.SettingsSidebarExternal == nil || sh.state.SidebarExternalSessions == nil {
		return
	}
	ui.Dynamic(func() {
		if !admin.SettingsSidebarExternal.Get() {
			return
		}
		items := sidebarExternalItemsFor(sh.state.SidebarExternalSessions.Get(), repo)
		if len(items) == 0 {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Padding(2, 0, 2, 8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Padding(2, 4, 2, 8)).Children(func() {
				ui.Text(fmt.Sprintf("外部会话（%d）", len(items))).Style(
					s.FontSize(10),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.TextMuted),
				)
				iconButton(iconRefresh, "刷新侧栏外部会话:"+baseRepoName(repo), func() {
					if sh.actions.OnRefreshExternalSessions != nil {
						sh.actions.OnRefreshExternalSessions(repo)
					}
				}, s.Padding(2), s.TextColor(s.Palette.TextMuted)).Tooltip("重新扫描本仓库外部 CLI 会话")
			})
			for _, ext := range items {
				item := ext
				title := item.Title
				if title == "" {
					title = item.RemoteSessionID
				}
				meta := item.SourceLabel
				if parsed, err := time.Parse(time.RFC3339, item.UpdatedAt); err == nil {
					if rel := shortRelativeTime(parsed); rel != "" {
						if meta != "" {
							meta += " · "
						}
						meta += rel
					}
				}
				ui.Column().
					Label("侧栏外部会话:"+item.RemoteSessionID).
					Tooltip(title).
					OnClick(func() {
						if sh.actions.OnAttachExternalSession != nil {
							sh.actions.OnAttachExternalSession(repo, item.ProfileID, item.RemoteSessionID, item.Title)
						}
					}).
					Style(
						styleRowHover,
						s.Width(s.Fill),
						s.Gap(1),
						s.Padding(3, 8, 3, 14),
						s.Radius(5),
						s.Cursor(s.CursorPointer),
					).
					Children(func() {
						ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
							ui.Icon(iconCommand).Style(s.Width(11), s.Height(11), s.TextColor(Semantic.Accent), s.NoShrink(true))
							ui.Text(title).Style(s.FontSize(11), s.MaxLines(1), s.TextColor(s.Palette.Text), s.Grow(1))
						})
						if meta != "" {
							ui.Text(meta).Style(s.FontSize(10), s.MaxLines(1), s.TextColor(s.Palette.TextMuted))
						}
					})
			}
		})
	})
}

func sidebarExternalItemsFor(cache map[string][]app.ExternalSessionItem, repo string) []app.ExternalSessionItem {
	if len(cache) == 0 {
		return nil
	}
	if items, ok := cache[repo]; ok {
		return items
	}
	for k, items := range cache {
		if strings.EqualFold(k, repo) {
			return items
		}
	}
	return nil
}
