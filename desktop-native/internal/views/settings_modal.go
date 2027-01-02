package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func formatDiagBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.2f MB", float64(bytes)/(1024*1024))
}

func themeModeFromIndex(idx int) string {
	switch idx {
	case 1:
		return app.ThemeLight
	case 2:
		return app.ThemeDark
	default:
		return app.ThemeSystem
	}
}

func syncSettingsDraftFromPersisted(admin *AdminState) {
	if admin == nil {
		return
	}
	ws := admin.Settings.Peek()
	if ws == nil {
		admin.SettingsDispatchMode.Set(0)
		admin.SettingsThemeMode.Set(0)
		admin.SettingsMainReadOnly.Set(false)
		admin.SettingsCoordinatorMCP.Set(false)
		admin.SettingsSidebarExternal.Set(false)
		admin.SettingsExternalMCPs.Set(nil)
		admin.MCPFormError.Set("")
		admin.Speech.SyncFromConfig(admin.Speech.BuildConfig())
		return
	}
	dispatchIdx := 0
	if ws.BranchDispatchMode == app.BranchDispatchConfirm {
		dispatchIdx = 1
	}
	themeIdx := 0
	if ws.ThemeMode == app.ThemeLight {
		themeIdx = 1
	} else if ws.ThemeMode == app.ThemeDark {
		themeIdx = 2
	}
	admin.SettingsDispatchMode.Set(dispatchIdx)
	admin.SettingsThemeMode.Set(themeIdx)
	admin.SettingsMainReadOnly.Set(ws.ExperimentalMainReadOnly)
	admin.SettingsCoordinatorMCP.Set(ws.CoordinatorMCPEnabled)
	admin.SettingsSidebarExternal.Set(ws.SidebarExternalSessions)
	admin.SettingsExternalMCPs.Set(workflow.CloneExternalMCPServers(ws.ExternalMCPServers))
	admin.MCPFormError.Set("")
	admin.Speech.SyncFromConfig(ws.Speech)
}

func (sh *WorkbenchShell) renderSettingsModal() {
	admin := sh.state.Admin
	closeSettings := func() {
		if admin.SettingsSaving.Peek() {
			return
		}
		admin.SettingsOpen.Set(false)
		syncSettingsDraftFromPersisted(admin)
		sh.state.Quota.ResetDraftFromPersisted(admin.Settings.Peek())
	}

	ui.Dialog(admin.SettingsOpen, func(panel ui.Element) {
		panel.Style(styleModalPanel, s.Width(680), s.MaxWidth(820), s.MaxHeight(720), s.Padding(14), s.Gap(10))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(iconSettings).Style(s.Width(16), s.Height(16), s.TextColor(Semantic.Accent))
				ui.Text("工作台设置").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭设置", closeSettings).Disabled(admin.SettingsSaving)
		})

		ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
					ui.Text("外观主题").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Segmented(admin.SettingsThemeMode, "跟随系统", "浅色", "深色").Label("外观主题")
					ui.Dynamic(func() {
						desc := "自动跟随操作系统浅色 / 深色外观偏好。"
						switch admin.SettingsThemeMode.Get() {
						case 1:
							desc = "始终使用 Crisp Studio Light 浅色工作台主题。"
						case 2:
							desc = "始终使用 Slate Studio Dark 深色工作台主题。"
						}
						ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
				})

				ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(6)).Children(func() {
					ui.Text("协调者派发并行支流模式（branch_dispatch_mode）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Segmented(admin.SettingsDispatchMode, "全自动派发 (auto)", "半自动确认 (confirm)").Label("支流派发模式")
					ui.Dynamic(func() {
						desc := "协调者输出并行派工方案后，后台立即自动拉起隔离支流。"
						if admin.SettingsDispatchMode.Get() == 1 {
							desc = "在协调者回复下方展示拟派支流确认卡片，用户点击后再启动。"
						}
						ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
				})

				ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(10), s.Gap(4)).Children(func() {
					ui.Text("试验开关（默认关闭）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Checkbox(admin.SettingsMainReadOnly, "主河道只读 / 计划模式（依赖 Agent 支持）").Label("主河道只读试验开关")
					ui.Checkbox(admin.SettingsCoordinatorMCP, "本地协调者 MCP（127.0.0.1，可能触发防火墙）").Label("本地协调者 MCP 开关")
					ui.Checkbox(admin.SettingsSidebarExternal, "侧栏常驻显示外部会话（Codex / Claude / CodeBuddy）").Label("侧栏常驻显示外部会话开关")
					ui.Text("默认零端口监听、不弹防火墙；并行支流可用「+ 新支流」或 /branch 启动。").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				})

				ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
					ui.Text("本地目录选择（只读辅助）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Dynamic(func() {
							dir := admin.SettingsCustomDir.Get()
							if dir == "" {
								if ws := admin.Settings.Get(); ws != nil && ws.IndexPath != "" {
									dir = ws.IndexPath
								} else {
									dir = "未选择"
								}
							}
							ui.Text(dir).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.MaxLines(1))
						})
						ui.Button("选择目录").OnClick(func() {
							if sh.actions.OnPickSettingsDir != nil {
								sh.actions.OnPickSettingsDir()
							}
						}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6))
					})
				})

				ui.Dynamic(func() {
					cat := admin.Extensions.Get()
					ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
						ui.Text(fmt.Sprintf("已注册扩展插槽（只读 · %d 清单 / %d 面板 / %d 命令）",
							len(cat.Manifests), len(cat.Panels), len(cat.Commands))).
							Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						for _, m := range cat.Manifests {
							ui.Text(fmt.Sprintf("• %s (%s v%s)", m.Name, m.ID, m.Version)).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
						}
						if len(cat.Panels) > 0 {
							ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
								for _, p := range cat.Panels {
									ui.Badge(p.Title)
								}
							})
						}
						if len(cat.Commands) > 0 {
							ui.Column().Style(s.Gap(2)).Children(func() {
								for _, c := range cat.Commands {
									ui.Text(fmt.Sprintf("  %s · %s (%s)", c.ID, c.Title, c.Category)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
								}
							})
						}
					})
				})

				sh.renderDiagLogSection()
				sh.renderExternalMCPSettingsSection()
				sh.renderSpeechSettingsSection()
				sh.renderQuotaSettingsSection(sh.state.Quota)
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Button("取消").Disabled(admin.SettingsSaving).OnClick(closeSettings).Style(s.Padding(5, 14), s.FontSize(12), s.Radius(6))
			ui.Button(func() string {
				if admin.SettingsSaving.Get() {
					return "保存中…"
				}
				return "保存设置"
			}).Disabled(admin.SettingsSaving).OnClick(func() {
				dispatchMode := app.BranchDispatchAuto
				if admin.SettingsDispatchMode.Peek() == 1 {
					dispatchMode = app.BranchDispatchConfirm
				}
				themeMode := themeModeFromIndex(admin.SettingsThemeMode.Peek())
				mainRO := admin.SettingsMainReadOnly.Peek()
				coordMCP := admin.SettingsCoordinatorMCP.Peek()
				sidebarExternal := admin.SettingsSidebarExternal.Peek()
				extMCPs := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
				if extMCPs == nil {
					extMCPs = []workflow.ExternalMCPServer{}
				}
				speechCfg := admin.Speech.BuildConfig()
				if sh.actions.OnSaveSettings != nil {
					req := app.UpdateSettingsRequest{
						BranchDispatchMode:       &dispatchMode,
						ThemeMode:                &themeMode,
						ExperimentalMainReadOnly: &mainRO,
						CoordinatorMCPEnabled:    &coordMCP,
						SidebarExternalSessions:  &sidebarExternal,
						ExternalMCPServers:       &extMCPs,
						Speech:                   &speechCfg,
					}
					sh.state.Quota.ApplySettingsPatch(&req)
					sh.actions.OnSaveSettings(req)
				}
			}).Style(stylePrimaryBtn, s.Padding(6, 16), s.FontSize(12))
		})
	})

	// 保存进行中阻止 Escape / 遮罩被动关闭；打开或取消关闭时重置草稿至持久化配置。
	ui.Watch(admin.SettingsOpen.Get, func(open, prev bool) {
		if !open && prev && admin.SettingsSaving.Peek() {
			admin.SettingsOpen.Set(true)
			return
		}
		if (open && !prev) || (!open && prev) {
			syncSettingsDraftFromPersisted(admin)
			sh.state.Quota.ResetDraftFromPersisted(admin.Settings.Peek())
		}
	})
}

func (sh *WorkbenchShell) renderDiagLogSection() {
	admin := sh.state.Admin
	btn := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("诊断日志（Debug）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button("刷新").Label("刷新诊断日志").Disabled(admin.DiagLoading).OnClick(func() {
					if sh.actions.OnRefreshDiagLog != nil {
						sh.actions.OnRefreshDiagLog()
					}
				}).Style(btn)
				ui.Button("复制最近日志").OnClick(func() {
					if sh.actions.OnCopyDiagLog != nil {
						raw := ""
						if log := admin.DiagLog.Peek(); log != nil {
							raw = log.RawTail
						}
						sh.actions.OnCopyDiagLog(raw)
					}
				}).Style(btn)
				ui.Button("导出快照").OnClick(func() {
					if sh.actions.OnExportDiagLog != nil {
						sh.actions.OnExportDiagLog()
					}
				}).Style(btn)
			})
		})

		ui.Dynamic(func() {
			if errMsg := admin.DiagError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
			if note := admin.DiagNotice.Get(); note != "" {
				ui.Text(note).Style(s.FontSize(11), s.TextColor(Semantic.Success))
			}
			log := admin.DiagLog.Get()
			if log == nil {
				ui.Text("暂无诊断记录。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				path := log.LogPath
				if path == "" {
					path = "—"
				}
				ui.Text("文件："+path+" · "+formatDiagBytes(log.TotalBytes)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				errBg, errFg := Semantic.SuccessSoft, Semantic.Success
				if log.ErrorCount > 0 {
					errBg, errFg = Semantic.DangerSoft, Semantic.Danger
				}
				ui.Badge(fmt.Sprintf("错误 %d 条", log.ErrorCount)).Style(s.Background(errBg), s.TextColor(errFg))
			})
			if len(log.Entries) == 0 {
				ui.Text("暂无诊断记录。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			for i := len(log.Entries) - 1; i >= 0; i-- {
				e := log.Entries[i]
				bg, border := Semantic.SubtleBg, s.Palette.Border
				if !e.OK || e.Level == "error" {
					bg, border = Semantic.DangerSoft, Semantic.DangerBorder
				}
				ts := "--:--:--"
				if !e.Timestamp.IsZero() {
					ts = e.Timestamp.Format("15:04:05")
				}
				head := fmt.Sprintf("%s %s %s", ts, e.Source, e.Op)
				if e.Code != "" {
					head += " [" + e.Code + "]"
				}
				if e.DurationMs > 0 {
					head += fmt.Sprintf(" %dms", e.DurationMs)
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(2), s.Radius(6), s.Background(bg), s.BorderWidth(1), s.BorderColor(border)).Children(func() {
					ui.Text(head).Style(s.FontSize(10), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					if e.Message != "" || e.Detail != "" {
						msg := e.Message
						if e.Detail != "" {
							msg += " — " + e.Detail
						}
						ui.Text(msg).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(2))
					}
				})
			}
		})

		ui.Dynamic(func() {
			st := sh.state.DFS.Status.Get()
			if st == nil || !st.Installed {
				return
			}
			ver := st.Version
			if ver == "" {
				ver = "dfs-cli"
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(8, 0, 0, 0), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text(fmt.Sprintf("%s · 异常事件 %d 条", ver, st.EventCount)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Button("打开 DFS 诊断与回执").Label("打开 DFS 诊断与回执").OnClick(func() {
					admin.SettingsOpen.Set(false)
					sh.state.DFS.ModalOpen.Set(true)
				}).Style(btn)
			})
		})
	})
}
