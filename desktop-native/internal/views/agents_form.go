package views

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) loadAgentIntoForm(prof app.AgentProfile, panel *agentsPanelState) {
	admin := sh.state.Admin
	panel.editingID.Set(prof.ID)
	panel.formManualEdit.Set(true)
	admin.FormID.Set(prof.ID)
	admin.FormLabel.Set(prof.Label)
	admin.FormProtocol.Set(string(prof.Protocol))
	admin.FormDriver.Set(prof.Driver)
	admin.FormCommand.Set(prof.Command)
	admin.FormArgs.Set(strings.Join(prof.Args, " "))
	admin.FormRolePlanner.Set(slices.Contains(prof.Roles, workflow.RolePlanner))
	admin.FormRoleBuilder.Set(slices.Contains(prof.Roles, workflow.RoleBuilder))
	admin.FormRoleReviewer.Set(slices.Contains(prof.Roles, workflow.RoleReviewer))
	if prof.Protocol == "acp" {
		panel.formModeLabel.Set("标准 ACP")
	} else {
		panel.formModeLabel.Set("通用命令行")
	}
	full := prof.Command
	if len(prof.Args) > 0 {
		full += " " + strings.Join(prof.Args, " ")
	}
	panel.formPasteCmd.Set(full)
	panel.formParseErr.Set("")
	panel.formOpen.Set(true)
	panel.formAdvanced.Set(true)
}

func (sh *WorkbenchShell) resetAgentsFormPanel(panel *agentsPanelState) {
	admin := sh.state.Admin
	admin.ResetAgentForm()
	admin.FormProtocol.Set("acp")
	admin.FormDriver.Set("acp")
	admin.FormRolePlanner.Set(true)
	admin.FormRoleBuilder.Set(true)
	admin.FormRoleReviewer.Set(true)
	panel.editingID.Set("")
	panel.formPasteCmd.Set("")
	panel.formParseErr.Set("")
	panel.formModeLabel.Set("标准 ACP")
	panel.formManualEdit.Set(false)
	panel.formAdvanced.Set(false)
	panel.formOpen.Set(false)
}

func (sh *WorkbenchShell) renderAgentsForm(panel *agentsPanelState) {
	admin := sh.state.Admin
	// 实时解析粘贴的启动命令并自动填充推断字段。
	ui.Watch(func() string {
		return panel.formPasteCmd.Get()
	}, func(raw, prev string) {
		if raw == prev || panel.formManualEdit.Peek() {
			return
		}
		if strings.TrimSpace(raw) == "" {
			panel.formParseErr.Set("")
			admin.ResetAgentForm()
			return
		}
		parsed, errMsg := controller.ParseAgentCommandLine(raw)
		if errMsg != "" {
			panel.formParseErr.Set(errMsg)
			return
		}
		panel.formParseErr.Set("")
		admin.FormID.Set(parsed.ID)
		admin.FormLabel.Set(parsed.Label)
		admin.FormProtocol.Set(string(parsed.Protocol))
		admin.FormDriver.Set(parsed.Driver)
		admin.FormCommand.Set(parsed.Command)
		admin.FormArgs.Set(strings.Join(parsed.Args, " "))
		panel.formModeLabel.Set(controller.AgentModeLabel(parsed.Protocol))
	})

	// 同步二选一模式选项到 Protocol / Driver。
	ui.Watch(func() string {
		return panel.formModeLabel.Get()
	}, func(mode, prev string) {
		if mode == prev || prev == "" {
			return
		}
		if mode == "标准 ACP" {
			admin.FormProtocol.Set("acp")
			admin.FormDriver.Set("acp")
			return
		}
		admin.FormProtocol.Set("cli")
		if cur := admin.FormDriver.Peek(); cur == "acp" || cur == "" {
			admin.FormDriver.Set("cli-template")
		}
	})

	ui.Dynamic(func() {
		if !panel.formOpen.Get() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				ui.Button("＋ 添加自定义 Agent").OnClick(func() {
					panel.editingID.Set("")
					panel.formManualEdit.Set(false)
					panel.formOpen.Set(true)
				}).Style(styleSoftAccentBtn, s.Padding(6, 14), s.FontSize(12))
			})
			return
		}

		isEditing := panel.editingID.Get() != ""
		title := "添加自定义 Agent"
		submitLabel := "保存 Agent"
		if isEditing {
			title = "编辑自定义 Agent"
			submitLabel = "保存修改"
		}

		ui.Column().Style(styleCardRaised, s.Width(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
				ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Button("收起").OnClick(func() {
					sh.resetAgentsFormPanel(panel)
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			})

			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text("启动命令").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(panel.formPasteCmd).
					Placeholder("粘贴启动命令，例如 npx @scope/agent --acp 或 opencode acp").
					Label("粘贴启动命令").
					Style(s.Width(s.Fill))
			})

			ui.Dynamic(func() {
				if errMsg := panel.formParseErr.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
					return
				}
				cmd := strings.TrimSpace(admin.FormCommand.Get())
				if cmd == "" {
					return
				}
				preview := "已识别：" + admin.FormLabel.Get() + " · " + panel.formModeLabel.Get() + " · 命令：" + cmd
				ui.Text(preview).Style(s.FontSize(11), s.TextColor(Semantic.Success))
			})

			advLabel := "▸ 高级选项"
			if panel.formAdvanced.Get() {
				advLabel = "▾ 高级选项"
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				ui.Button(advLabel).OnClick(func() {
					next := !panel.formAdvanced.Peek()
					panel.formAdvanced.Set(next)
					if next {
						panel.formManualEdit.Set(true)
					}
				}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			})

			if panel.formAdvanced.Get() {
				sh.renderAgentsFormAdvanced(panel)
			}

			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(func() {
					sh.resetAgentsFormPanel(panel)
				}).Style(s.Padding(6, 12), s.FontSize(12), s.Radius(6))
				ui.Button(submitLabel).
					Disabled(func() bool {
						hasRole := admin.FormRolePlanner.Get() || admin.FormRoleBuilder.Get() || admin.FormRoleReviewer.Get()
						return admin.AgentsBusy.Get() || !hasRole || strings.TrimSpace(admin.FormID.Get()) == "" || strings.TrimSpace(admin.FormCommand.Get()) == ""
					}).
					OnClick(func() {
						sh.submitCustomAgentForm(panel)
					}).Style(stylePrimaryBtn, s.Padding(6, 14), s.FontSize(12))
			})
		})
	})
}

func (sh *WorkbenchShell) renderAgentsFormAdvanced(panel *agentsPanelState) {
	admin := sh.state.Admin
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(10), s.Gap(8), s.Radius(8),
		s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("ID（小写字母/数字/-/_）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormID).Placeholder("例如 my-agent-acp").Label("Agent ID").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("显示名称").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormLabel).Placeholder("例如 My Local Agent").Label("Agent 名称").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Width(130)).Children(func() {
				ui.Text("运行模式").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(panel.formModeLabel, []string{"标准 ACP", "通用命令行"}).Label("运行模式")
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("命令").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormCommand).Placeholder("例如 opencode").Label("Agent 命令").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("启动参数").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormArgs).Placeholder("例如 acp").Label("Agent 参数").Style(s.Width(s.Fill))
			})
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Checkbox(admin.FormRolePlanner, "规划")
			ui.Checkbox(admin.FormRoleBuilder, "实现")
			ui.Checkbox(admin.FormRoleReviewer, "审查")
		})
	})
}

func (sh *WorkbenchShell) submitCustomAgentForm(panel *agentsPanelState) {
	admin := sh.state.Admin
	id := strings.TrimSpace(admin.FormID.Peek())
	cmd := strings.TrimSpace(admin.FormCommand.Peek())
	if id == "" || cmd == "" {
		return
	}
	label := strings.TrimSpace(admin.FormLabel.Peek())
	if label == "" {
		label = id
	}
	var roles []workflow.Role
	if admin.FormRolePlanner.Peek() {
		roles = append(roles, workflow.RolePlanner)
	}
	if admin.FormRoleBuilder.Peek() {
		roles = append(roles, workflow.RoleBuilder)
	}
	if admin.FormRoleReviewer.Peek() {
		roles = append(roles, workflow.RoleReviewer)
	}
	if len(roles) == 0 {
		return
	}
	proto := app.Protocol("acp")
	driver := "acp"
	if panel.formModeLabel.Peek() != "标准 ACP" {
		proto = app.Protocol("cli")
		driver = admin.FormDriver.Peek()
		if driver == "acp" || driver == "" {
			driver = "cli-template"
		}
	}
	prof := app.AgentProfile{
		ID:       id,
		Label:    label,
		Protocol: proto,
		Driver:   driver,
		Command:  cmd,
		Args:     controller.TokenizeArgs(admin.FormArgs.Peek()),
		Roles:    roles,
	}
	if sh.actions.OnSaveCustomAgent != nil {
		sh.actions.OnSaveCustomAgent(prof)
	}
	sh.resetAgentsFormPanel(panel)
}
