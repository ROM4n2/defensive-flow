package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/internal/app"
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

func (sh *WorkbenchShell) renderSettingsModal() {
	admin := sh.state.Admin

	ui.Dialog(admin.SettingsOpen, func(panel ui.Element) {
		panel.Style(s.Width(680), s.MaxWidth(820), s.MaxHeight(700), s.Padding(14), s.Gap(10), s.Radius(10), s.Background(s.Palette.Surface))

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("工作台设置").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Button("×").Label("关闭设置").Disabled(admin.SettingsSaving).OnClick(func() {
				admin.SettingsOpen.Set(false)
			}).Style(s.Padding(2, 8))
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
				// 支流派发模式设置。
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.Text("协调者派发并行支流模式（branch_dispatch_mode）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
					ui.Segmented(admin.SettingsDispatchMode, "全自动派发 (auto)", "半自动确认 (confirm)").Label("支流派发模式")
					ui.Dynamic(func() {
						desc := "协调者输出并行派工方案后，后台立即自动拉起隔离支流。"
						if admin.SettingsDispatchMode.Get() == 1 {
							desc = "在协调者回复下方展示拟派支流确认卡片，用户点击后再启动。"
						}
						ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					})
				})

				// 原生目录选择辅助。
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("本地目录选择（只读辅助）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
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
						}).Style(s.Padding(3, 10), s.FontSize(11))
					})
				})

				ui.Divider()

				// 只读扩展插槽清单。
				ui.Dynamic(func() {
					cat := admin.Extensions.Get()
					ui.Column().Style(s.Gap(6)).Children(func() {
						ui.Text(fmt.Sprintf("已注册扩展插槽（只读 · %d 清单 / %d 面板 / %d 命令）",
							len(cat.Manifests), len(cat.Panels), len(cat.Commands))).
							Style(s.FontSize(12), s.FontWeight(s.Semibold))
						for _, m := range cat.Manifests {
							ui.Text(fmt.Sprintf("• %s (%s v%s)", m.Name, m.ID, m.Version)).
								Style(s.FontSize(11), s.TextColor(s.Palette.Text))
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
									ui.Text(fmt.Sprintf("  %s · %s (%s)", c.ID, c.Title, c.Category)).
										Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
								}
							})
						}
					})
				})

				ui.Divider()

				// 诊断日志视图。
				sh.renderDiagLogSection()
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			ui.Button("取消").Disabled(admin.SettingsSaving).OnClick(func() {
				admin.SettingsOpen.Set(false)
			}).Style(s.Padding(5, 14), s.FontSize(12))
			ui.Button(func() string {
				if admin.SettingsSaving.Get() {
					return "保存中…"
				}
				return "保存设置"
			}).Disabled(admin.SettingsSaving).OnClick(func() {
				mode := app.BranchDispatchAuto
				if admin.SettingsDispatchMode.Peek() == 1 {
					mode = app.BranchDispatchConfirm
				}
				if sh.actions.OnSaveSettings != nil {
					sh.actions.OnSaveSettings(app.UpdateSettingsRequest{BranchDispatchMode: &mode})
				}
			}).Style(s.Padding(5, 14), s.FontSize(12), s.Background(jadeBgSoft), s.TextColor(jadeColor))
		})
	})

	// 保存进行中阻止 Escape / 遮罩被动关闭设置弹窗。
	ui.Watch(admin.SettingsOpen.Get, func(open, prev bool) {
		if !open && prev && admin.SettingsSaving.Peek() {
			admin.SettingsOpen.Set(true)
		}
	})
}

func (sh *WorkbenchShell) renderDiagLogSection() {
	admin := sh.state.Admin
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("诊断日志（Debug）").Style(s.FontSize(12), s.FontWeight(s.Semibold))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button("刷新").Label("刷新诊断日志").Disabled(admin.DiagLoading).OnClick(func() {
					if sh.actions.OnRefreshDiagLog != nil {
						sh.actions.OnRefreshDiagLog()
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
				ui.Button("复制最近日志").OnClick(func() {
					raw := ""
					if log := admin.DiagLog.Peek(); log != nil {
						raw = log.RawTail
					}
					if sh.actions.OnCopyDiagLog != nil {
						sh.actions.OnCopyDiagLog(raw)
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
				ui.Button("导出快照").OnClick(func() {
					if sh.actions.OnExportDiagLog != nil {
						sh.actions.OnExportDiagLog()
					}
				}).Style(s.Padding(2, 8), s.FontSize(11))
			})
		})

		ui.Dynamic(func() {
			if errMsg := admin.DiagError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
			}
			if note := admin.DiagNotice.Get(); note != "" {
				ui.Text(note).Style(s.FontSize(11), s.TextColor(jadeColor))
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
				errBg := jadeBgSoft
				if log.ErrorCount > 0 {
					errBg = dangerSoft
				}
				ui.Badge(fmt.Sprintf("错误 %d 条", log.ErrorCount)).Style(s.Background(errBg))
			})
			if len(log.Entries) == 0 {
				ui.Text("暂无诊断记录。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			for i := len(log.Entries) - 1; i >= 0; i-- {
				e := log.Entries[i]
				bg := s.Palette.Background
				if !e.OK || e.Level == "error" {
					bg = dangerSoft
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
				ui.Column().Style(s.Width(s.Fill), s.Padding(6, 8), s.Gap(2), s.Radius(4), s.Background(bg)).Children(func() {
					ui.Text(head).Style(s.FontSize(10), s.FontWeight(s.Semibold))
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
	})
}
