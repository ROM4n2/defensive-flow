package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func mcpTransportFromIndex(idx int) string {
	switch idx {
	case 1:
		return workflow.MCPTransportHTTP
	case 2:
		return workflow.MCPTransportSSE
	default:
		return workflow.MCPTransportStdio
	}
}

func (sh *WorkbenchShell) renderExternalMCPSettingsSection() {
	admin := sh.state.Admin
	addMCP := func() {
		transport := mcpTransportFromIndex(admin.MCPFormTransport.Peek())
		enabled := true
		srv := workflow.ExternalMCPServer{
			Name:      strings.TrimSpace(admin.MCPFormName.Peek()),
			Transport: transport,
			Command:   strings.TrimSpace(admin.MCPFormCommand.Peek()),
			Args:      strings.Fields(strings.TrimSpace(admin.MCPFormArgs.Peek())),
			URL:       strings.TrimSpace(admin.MCPFormURL.Peek()),
			RepoScope: strings.TrimSpace(admin.MCPFormRepoScope.Peek()),
			Enabled:   &enabled,
		}
		if err := workflow.ValidateExternalMCPServer(srv); err != nil {
			admin.MCPFormError.Set(err.Error())
			return
		}
		cur := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
		for _, ex := range cur {
			if strings.EqualFold(ex.Name, srv.Name) {
				admin.MCPFormError.Set("已存在同名外部 MCP：" + srv.Name)
				return
			}
		}
		cur = append(cur, srv)
		admin.SettingsExternalMCPs.Set(cur)
		admin.MCPFormName.Set("")
		admin.MCPFormCommand.Set("")
		admin.MCPFormArgs.Set("")
		admin.MCPFormURL.Set("")
		admin.MCPFormRepoScope.Set("")
		admin.MCPFormError.Set("")
	}

	ui.Column().Style(styleCard, s.Width(s.Fill), s.Padding(12), s.Gap(8)).Children(func() {
		ui.Text("外部 MCP 透传（按会话注入，零全局配置污染）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Text("仅通过 ACP session/new 临时透传给支持该传输的 Agent；不会修改任何外部 Agent 全局配置。").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))

		ui.Dynamic(func() {
			list := admin.SettingsExternalMCPs.Get()
			if len(list) == 0 {
				ui.Text("尚未配置外部 MCP 服务器。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				return
			}
			for i, item := range list {
				idx := i
				srv := item
				detail := srv.URL
				if srv.Transport == workflow.MCPTransportStdio {
					detail = strings.TrimSpace(srv.Command + " " + strings.Join(srv.Args, " "))
				}
				if srv.RepoScope != "" {
					detail = detail + " · 仅 " + srv.RepoScope
				}
				ui.Row().Style(
					s.Width(s.Fill), s.Padding(6, 8), s.Gap(6), s.Align(s.Center),
					s.Radius(6), s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				).Children(func() {
					ui.Badge(srv.Transport).Style(s.Background(Semantic.CardBg), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Text(srv.Name).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.MaxLines(1))
						ui.Text(detail).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
					})
					toggleLabel := "启用"
					if srv.IsEnabled() {
						toggleLabel = "已启用"
					}
					ui.Button(toggleLabel).Label(fmt.Sprintf("切换外部 MCP:%s", srv.Name)).OnClick(func() {
						next := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
						if idx >= 0 && idx < len(next) {
							b := !next[idx].IsEnabled()
							next[idx].Enabled = &b
							admin.SettingsExternalMCPs.Set(next)
						}
					}).Style(s.Padding(2, 7), s.FontSize(10), s.Radius(5))
					iconButton(iconTrash, "删除外部 MCP:"+srv.Name, func() {
						next := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
						if idx >= 0 && idx < len(next) {
							next = append(next[:idx], next[idx+1:]...)
							admin.SettingsExternalMCPs.Set(next)
						}
					}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
				})
			}
		})

		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(admin.MCPFormName).Placeholder("名称（如 context7）").Label("外部 MCP 名称").Style(s.Width(140))
			ui.Segmented(admin.MCPFormTransport, "stdio", "http", "sse").Label("外部 MCP 传输")
			ui.TextInput(admin.MCPFormRepoScope).Placeholder("仓库范围（空=全部项目）").Label("外部 MCP 仓库范围").Style(s.Grow(1))
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(admin.MCPFormCommand).Placeholder("stdio 命令（如 npx）").Label("外部 MCP 命令").Style(s.Width(150))
			ui.TextInput(admin.MCPFormArgs).Placeholder("参数（空格分隔）").Label("外部 MCP 参数").Style(s.Grow(1))
			ui.TextInput(admin.MCPFormURL).Placeholder("http/sse URL").Label("外部 MCP URL").Style(s.Grow(1))
			ui.Button("添加 MCP").Label("添加外部 MCP").OnClick(addMCP).Style(styleSoftAccentBtn, s.Padding(4, 10), s.FontSize(11))
		})
		ui.Dynamic(func() {
			if errMsg := admin.MCPFormError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
		})
	})
}
