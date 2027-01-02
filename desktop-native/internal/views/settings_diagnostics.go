package views

import (
	"fmt"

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

func settingsCard(title string, body func()) {
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		body()
	})
}

func renderDisclosureToggle(open *ui.Signal[bool], closedText, openText string) {
	ui.Button(func() string {
		if open.Get() {
			return "▾ " + openText
		}
		return "▸ " + closedText
	}).OnClick(func() {
		open.Set(!open.Peek())
	}).Style(
		s.Padding(2, 6), s.FontSize(11), s.Radius(5),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
}

func (sh *WorkbenchShell) renderSettingsDiagnosticsTab(rawLogExpanded, devInfoExpanded *ui.Signal[bool]) {
	admin := sh.state.Admin
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		settingsCard("实验功能（默认关闭）", func() {
			ui.Text("以下选项可能改变工作方式或触发本地网络 / 外部命令，请按需开启。").
				Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			ui.Checkbox(admin.SettingsMainReadOnly, "主河道只读 / 计划模式（仅在当前 Agent 支持时生效，用于先规划不直接改文件）").
				Label("主河道只读试验开关")
			ui.Checkbox(admin.SettingsCoordinatorMCP, "本地协作服务（仅监听 127.0.0.1，开启时可能触发系统防火墙提示）").
				Label("本地协调者 MCP 开关")
			renderQuotaLabToggle(sh.state.Quota)
		})

		sh.renderDiagLogSection(rawLogExpanded)
		sh.renderDFSDiagCard()
		sh.renderDevInfoCard(devInfoExpanded)
	})
}

func (sh *WorkbenchShell) renderDiagLogSection(rawLogExpanded *ui.Signal[bool]) {
	admin := sh.state.Admin
	btn := s.Of(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text("诊断与日志").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Gap(6)).Children(func() {
				ui.Button("刷新").Label("刷新诊断日志").Disabled(admin.DiagLoading).OnClick(func() {
					if sh.actions.OnRefreshDiagLog != nil {
						sh.actions.OnRefreshDiagLog()
					}
				}).Style(btn)
				ui.Button("复制").Label("复制最近日志").OnClick(func() {
					if sh.actions.OnCopyDiagLog != nil {
						raw := ""
						if log := admin.DiagLog.Peek(); log != nil {
							raw = log.RawTail
						}
						sh.actions.OnCopyDiagLog(raw)
					}
				}).Style(btn)
				ui.Button("导出").Label("导出快照").OnClick(func() {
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
				ui.Text("暂无诊断记录，点击「刷新」可读取最近日志。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text("大小："+formatDiagBytes(log.TotalBytes)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Text(fmt.Sprintf("共 %d 条", len(log.Entries))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					errBg, errFg := Semantic.SuccessSoft, Semantic.Success
					if log.ErrorCount > 0 {
						errBg, errFg = Semantic.DangerSoft, Semantic.Danger
					}
					ui.Badge(fmt.Sprintf("错误 %d 条", log.ErrorCount)).Style(s.Background(errBg), s.TextColor(errFg))
				})
				if len(log.Entries) > 0 {
					renderDisclosureToggle(rawLogExpanded, "查看原始日志", "收起原始日志")
				}
			})
			if len(log.Entries) == 0 {
				ui.Text("暂无诊断记录。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			if !rawLogExpanded.Get() {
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
	})
}

func (sh *WorkbenchShell) renderDFSDiagCard() {
	admin := sh.state.Admin
	btn := s.Of(s.Padding(3, 10), s.FontSize(11), s.Radius(6))
	settingsCard("DFS 诊断与回执", func() {
		ui.Dynamic(func() {
			st := sh.state.DFS.Status.Get()
			if st == nil || !st.Installed {
				ui.Text("未检测到本机 dfs-cli。安装后可在此查看仓库验收回执与异常诊断。").
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			ver := st.Version
			if ver == "" {
				ver = "dfs-cli"
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text(fmt.Sprintf("%s · 异常事件 %d 条", ver, st.EventCount)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Button("打开 DFS 诊断与回执").Label("打开 DFS 诊断与回执").OnClick(func() {
					admin.SettingsOpen.Set(false)
					sh.state.DFS.ModalOpen.Set(true)
				}).Style(styleSoftAccentBtn, btn)
			})
		})
	})
}

func (sh *WorkbenchShell) renderDevInfoCard(devInfoExpanded *ui.Signal[bool]) {
	admin := sh.state.Admin
	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			renderDisclosureToggle(devInfoExpanded, "开发者信息", "收起开发者信息")
			ui.Dynamic(func() {
				cat := admin.Extensions.Get()
				ui.Text(fmt.Sprintf("%d 清单 / %d 面板 / %d 命令", len(cat.Manifests), len(cat.Panels), len(cat.Commands))).
					Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
			})
		})
		ui.Dynamic(func() {
			if !devInfoExpanded.Get() {
				return
			}
			cat := admin.Extensions.Get()
			ui.Column().Style(s.Width(s.Fill), s.Gap(6), s.Padding(4, 0, 0, 0)).Children(func() {
				ui.Text("已注册扩展插槽（只读）").Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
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
	})
}
