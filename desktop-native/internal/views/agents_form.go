package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderAgentsForm() {
	admin := sh.state.Admin

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(8),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text("添加自定义 Agent").Style(s.FontSize(13), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("ID（小写字母/数字/-/_）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormID).Placeholder("例如 my-acp").Label("Agent ID").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("显示名称").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormLabel).Placeholder("例如 My Local Agent").Label("Agent 名称").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Width(110)).Children(func() {
				ui.Text("协议").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(admin.FormProtocol, []string{"acp", "cli"}).Label("Agent 协议")
			})
			ui.Column().Style(s.Gap(3), s.Width(140)).Children(func() {
				ui.Text("驱动").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(admin.FormDriver, []string{"acp", "cli-template", "codex", "claude"}).Label("Agent 驱动")
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("命令名或可执行路径").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormCommand).Placeholder("例如 codebuddy").Label("Agent 命令").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text("启动参数（可选）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.TextInput(admin.FormArgs).Placeholder("例如 acp --pure").Label("Agent 参数").Style(s.Width(s.Fill))
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Checkbox(admin.FormRolePlanner, "架构规划")
				ui.Checkbox(admin.FormRoleBuilder, "代码实现")
				ui.Checkbox(admin.FormRoleReviewer, "代码审查")
			})
			ui.Button("添加并保存").
				Disabled(func() bool {
					hasRole := admin.FormRolePlanner.Get() || admin.FormRoleBuilder.Get() || admin.FormRoleReviewer.Get()
					return admin.AgentsBusy.Get() ||
						!hasRole ||
						strings.TrimSpace(admin.FormID.Get()) == "" ||
						strings.TrimSpace(admin.FormCommand.Get()) == ""
				}).
				OnClick(func() {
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
					prof := app.AgentProfile{
						ID:       id,
						Label:    label,
						Protocol: app.Protocol(admin.FormProtocol.Peek()),
						Driver:   admin.FormDriver.Peek(),
						Command:  cmd,
						Args:     controller.TokenizeArgs(admin.FormArgs.Peek()),
						Roles:    roles,
					}
					if sh.actions.OnSaveCustomAgent != nil {
						sh.actions.OnSaveCustomAgent(prof)
					}
				}).Style(s.Padding(5, 14), s.FontSize(12), s.Background(jadeBgSoft), s.TextColor(jadeColor))
		})
	})
}
