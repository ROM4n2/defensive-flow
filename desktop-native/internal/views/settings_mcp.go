package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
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

// formatMCPValidationError 将底层英文校验错误映射为简洁中文提示。
func formatMCPValidationError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "name must not be empty"):
		return "请填写工具连接名称。"
	case strings.Contains(msg, "is reserved"):
		return "该名称为系统保留名称（不能使用 dfs-flow），请换一个名称。"
	case strings.Contains(msg, "stdio command must not be empty"):
		return "使用 stdio 连接时，请填写启动命令。"
	case strings.Contains(msg, "http url must not be empty"):
		return "使用 HTTP 连接时，请填写服务 URL。"
	case strings.Contains(msg, "sse url must not be empty"):
		return "使用 SSE 连接时，请填写服务 URL。"
	case strings.Contains(msg, "url must be a valid http(s) URL"):
		return "服务 URL 格式不正确，请以 http:// 或 https:// 开头。"
	case strings.Contains(msg, "invalid transport"):
		return "连接类型不受支持，请选择 stdio、http 或 sse。"
	default:
		return "配置有误，请检查名称、连接类型和必填项。"
	}
}

func (sh *WorkbenchShell) renderExternalMCPSettingsSection() {
	sh.renderExternalMCPSettingsSectionWithState(ui.NewSignal(false))
}

func (sh *WorkbenchShell) renderExternalMCPSettingsSectionWithState(advancedOpen *ui.Signal[bool]) {
	admin := sh.state.Admin
	addMCP := func() {
		transport := mcpTransportFromIndex(admin.MCPFormTransport.Peek())
		enabled := true
		srv := workflow.ExternalMCPServer{
			Name:      strings.TrimSpace(admin.MCPFormName.Peek()),
			Transport: transport,
			RepoScope: strings.TrimSpace(admin.MCPFormRepoScope.Peek()),
			Enabled:   &enabled,
		}
		if transport == workflow.MCPTransportStdio {
			srv.Command = strings.TrimSpace(admin.MCPFormCommand.Peek())
			srv.Args = controller.TokenizeArgs(strings.TrimSpace(admin.MCPFormArgs.Peek()))
		} else {
			srv.URL = strings.TrimSpace(admin.MCPFormURL.Peek())
		}
		if err := workflow.ValidateExternalMCPServer(srv); err != nil {
			admin.MCPFormError.Set(formatMCPValidationError(err))
			return
		}
		cur := workflow.CloneExternalMCPServers(admin.SettingsExternalMCPs.Peek())
		for _, ex := range cur {
			if strings.EqualFold(ex.Name, srv.Name) {
				admin.MCPFormError.Set("已存在同名工具连接：" + srv.Name)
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
		ui.Text("外部工具连接（MCP）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Text("按对话临时连接，不改其他工具的全局配置。").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))

		ui.Dynamic(func() {
			list := admin.SettingsExternalMCPs.Get()
			if len(list) == 0 {
				ui.Text("尚未添加外部工具连接。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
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
			ui.TextInput(admin.MCPFormName).Placeholder("名称（如 context7）").Label("外部 MCP 名称").Style(s.Width(160))
			ui.Segmented(admin.MCPFormTransport, "stdio", "http", "sse").Label("外部 MCP 传输")
			renderDisclosureToggle(advancedOpen, "高级", "收起高级")
		})

		ui.Dynamic(func() {
			transport := mcpTransportFromIndex(admin.MCPFormTransport.Get())
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if transport == workflow.MCPTransportStdio {
					ui.TextInput(admin.MCPFormCommand).Placeholder("命令（如 npx）").Label("外部 MCP 命令").Style(s.Width(150))
					ui.TextInput(admin.MCPFormArgs).Placeholder("参数（含空格路径请加引号）").Label("外部 MCP 参数").Style(s.Grow(1))
				} else {
					ui.TextInput(admin.MCPFormURL).Placeholder("服务 URL（如 https://...）").Label("外部 MCP URL").Style(s.Grow(1))
				}
				ui.Button("添加").Label("添加外部 MCP").OnClick(addMCP).Style(styleSoftAccentBtn, s.Padding(4, 12), s.FontSize(11))
			})
		})

		ui.Dynamic(func() {
			if !advancedOpen.Get() {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("仓库范围").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.TextInput(admin.MCPFormRepoScope).Placeholder("留空则对全部项目生效").Label("外部 MCP 仓库范围").Style(s.Grow(1))
			})
		})

		ui.Dynamic(func() {
			if errMsg := admin.MCPFormError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(Semantic.Danger))
			}
		})
	})
}
