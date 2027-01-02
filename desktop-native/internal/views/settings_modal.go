package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func themeModeFromIndex(idx int) string {
	return [...]string{app.ThemeSystem, app.ThemeLight, app.ThemeDark}[min(max(idx, 0), 2)]
}

func syncSettingsDraftFromPersisted(admin *AdminState) {
	if admin == nil {
		return
	}
	var ws app.WorkbenchSettings
	speechCfg := admin.Speech.BuildConfig()
	if cur := admin.Settings.Peek(); cur != nil {
		ws = *cur
		speechCfg = cur.Speech
	}
	dispatchIdx := 0
	if ws.BranchDispatchMode == app.BranchDispatchConfirm {
		dispatchIdx = 1
	}
	themeIdx := 0
	switch ws.ThemeMode {
	case app.ThemeLight:
		themeIdx = 1
	case app.ThemeDark:
		themeIdx = 2
	}
	admin.SettingsDispatchMode.Set(dispatchIdx)
	admin.SettingsThemeMode.Set(themeIdx)
	admin.SettingsMainReadOnly.Set(ws.ExperimentalMainReadOnly)
	admin.SettingsCoordinatorMCP.Set(ws.CoordinatorMCPEnabled)
	admin.SettingsSidebarExternal.Set(ws.SidebarExternalSessions)
	admin.SettingsExternalMCPs.Set(workflow.CloneExternalMCPServers(ws.ExternalMCPServers))
	admin.MCPFormError.Set("")
	admin.Speech.SyncFromConfig(speechCfg)
}

func (sh *WorkbenchShell) renderSettingsModal() {
	admin := sh.state.Admin
	activeTab, diagRequested, rawLogExpanded := ui.NewSignal(0), ui.NewSignal(false), ui.NewSignal(false)
	devInfoExpanded, mcpAdvancedOpen, speechAdvancedOpen := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	speechModelsRequested := ui.NewSignal(false)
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
				ui.Text("设置").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			iconButton(iconClose, "关闭设置", closeSettings).Disabled(admin.SettingsSaving)
		})
		ui.Segmented(activeTab, "常规", "Agent 与扩展", "实验室与诊断").FillEqually().Label("设置分类").Style(s.Width(s.Fill), s.NoShrink(true))
		ui.ScrollView().Style(s.Grow(1), s.Shrink(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				switch activeTab.Get() {
				case 1:
					sh.renderSettingsAgentsExtTab(mcpAdvancedOpen, speechAdvancedOpen)
				case 2:
					sh.renderSettingsDiagnosticsTab(rawLogExpanded, devInfoExpanded)
				default:
					sh.renderSettingsGeneralTab()
				}
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Button("取消").Disabled(admin.SettingsSaving).OnClick(closeSettings).Style(s.Padding(5, 14), s.FontSize(12), s.Radius(6))
			ui.Button(func() string {
				if admin.SettingsSaving.Get() {
					return "保存中…"
				}
				return "保存设置"
			}).Disabled(admin.SettingsSaving).OnClick(sh.submitSettings).Style(stylePrimaryBtn, s.Padding(6, 16), s.FontSize(12))
		})
	})

	// 保存进行中阻止 Escape / 遮罩被动关闭；开关弹窗时同步草稿并重置临时展开与按需加载标志。
	ui.Watch(admin.SettingsOpen.Get, func(open, prev bool) {
		if !open && prev && admin.SettingsSaving.Peek() {
			admin.SettingsOpen.Set(true)
			return
		}
		if open != prev {
			syncSettingsDraftFromPersisted(admin)
			sh.state.Quota.ResetDraftFromPersisted(admin.Settings.Peek())
		}
		if !open && prev {
			activeTab.Set(0)
			for _, b := range []*ui.Signal[bool]{diagRequested, speechModelsRequested, rawLogExpanded, devInfoExpanded, mcpAdvancedOpen, speechAdvancedOpen} {
				b.Set(false)
			}
		}
	})
	sh.watchSettingsLazyLoads(activeTab, diagRequested, speechModelsRequested)
}

func (sh *WorkbenchShell) watchSettingsLazyLoads(activeTab *ui.Signal[int], diagRequested, speechModelsRequested *ui.Signal[bool]) {
	admin := sh.state.Admin
	// 仅在切入「实验室与诊断」且尚无诊断记录时按需拉取一次日志。
	ui.Watch(func() bool {
		return admin.SettingsOpen.Get() && activeTab.Get() == 2
	}, func(inDiag, _ bool) {
		if inDiag && !diagRequested.Peek() && admin.DiagLog.Peek() == nil && sh.actions.OnRefreshDiagLog != nil {
			diagRequested.Set(true)
			sh.actions.OnRefreshDiagLog()
		}
	})
	// 仅在切入「Agent 与扩展」并选中「本地离线识别」且列表为空时触发一次模型刷新。
	ui.Watch(func() bool {
		return admin.Speech != nil && admin.SettingsOpen.Get() && activeTab.Get() == 1 &&
			workflow.SpeechProviderMode(admin.Speech.Mode.Get()) == workflow.SpeechModeLocalWhisper
	}, func(needModels, _ bool) {
		if needModels && !speechModelsRequested.Peek() && len(admin.Speech.Models.Peek()) == 0 && sh.actions.OnRefreshSpeechModels != nil {
			speechModelsRequested.Set(true)
			sh.actions.OnRefreshSpeechModels()
		}
	})
}

func (sh *WorkbenchShell) renderSettingsGeneralTab() {
	admin := sh.state.Admin
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		settingsCard("外观主题", func() {
			ui.Segmented(admin.SettingsThemeMode, "跟随系统", "浅色", "深色").Label("外观主题")
			ui.Dynamic(func() {
				desc := "自动跟随系统的浅色或深色外观。"
				if admin.SettingsThemeMode.Get() == 1 {
					desc = "始终使用明亮的浅色界面。"
				} else if admin.SettingsThemeMode.Get() == 2 {
					desc = "始终使用柔和的深色界面。"
				}
				ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
		settingsCard("侧栏显示", func() {
			ui.Checkbox(admin.SettingsSidebarExternal, "显示其他工具的历史对话（Codex / Claude / CodeBuddy）").Label("侧栏常驻显示外部会话开关")
			renderQuotaGeneralToggle(sh.state.Quota)
		})
		settingsCard("并行任务启动方式", func() {
			ui.Segmented(admin.SettingsDispatchMode, "直接开始", "先让我确认").Label("并行任务启动方式")
			ui.Dynamic(func() {
				desc := "整理好并行方案后，自动在独立副本中开始执行，不会直接改动当前代码。"
				if admin.SettingsDispatchMode.Get() == 1 {
					desc = "先显示任务确认卡片，等你点击确认后再创建独立副本执行。"
				}
				ui.Text(desc).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})
	})
}

func (sh *WorkbenchShell) renderSettingsAgentsExtTab(mcpAdvancedOpen, speechAdvancedOpen *ui.Signal[bool]) {
	admin := sh.state.Admin
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1)).Children(func() {
				ui.Icon(iconAgents).Style(s.Width(16), s.Height(16), s.TextColor(Semantic.Accent), s.NoShrink(true))
				ui.Column().Style(s.Gap(2), s.Grow(1)).Children(func() {
					ui.Text("管理本机 AI Agent").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					ui.Text("查看已安装工具、切换默认助手或添加自定义命令。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
			ui.Button("打开 Agents").Label("管理本机 AI Agent").OnClick(func() {
				admin.SettingsOpen.Set(false)
				if sh.actions.OnOpenAgents != nil {
					sh.actions.OnOpenAgents()
				}
			}).Style(styleSoftAccentBtn, s.Padding(5, 12), s.FontSize(11), s.NoShrink(true))
		})
		sh.renderExternalMCPSettingsSectionWithState(mcpAdvancedOpen)
		sh.renderSpeechSettingsSectionWithState(speechAdvancedOpen)
	})
}

func (sh *WorkbenchShell) submitSettings() {
	if sh.actions.OnSaveSettings == nil {
		return
	}
	admin := sh.state.Admin
	dispatchMode := app.BranchDispatchAuto
	if admin.SettingsDispatchMode.Peek() == 1 {
		dispatchMode = app.BranchDispatchConfirm
	}
	themeMode := themeModeFromIndex(admin.SettingsThemeMode.Peek())
	mainRO, coordMCP := admin.SettingsMainReadOnly.Peek(), admin.SettingsCoordinatorMCP.Peek()
	sidebarExternal := admin.SettingsSidebarExternal.Peek()
	extMCPs := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
	if extMCPs == nil {
		extMCPs = []workflow.ExternalMCPServer{}
	}
	speechCfg := admin.Speech.BuildConfig()
	req := app.UpdateSettingsRequest{
		BranchDispatchMode: &dispatchMode, ThemeMode: &themeMode,
		ExperimentalMainReadOnly: &mainRO, CoordinatorMCPEnabled: &coordMCP,
		SidebarExternalSessions: &sidebarExternal, ExternalMCPServers: &extMCPs, Speech: &speechCfg,
	}
	sh.state.Quota.ApplySettingsPatch(&req)
	sh.actions.OnSaveSettings(req)
}
