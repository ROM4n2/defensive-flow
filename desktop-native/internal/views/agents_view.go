package views

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func readinessBadgeMeta(state app.ReadinessState) (label string, bg s.Color, fg s.Color) {
	switch state {
	case app.ReadinessProbedReady:
		return "已就绪", Semantic.SuccessSoft, Semantic.Success
	case app.ReadinessFoundUnverified:
		return "已发现未验证", Semantic.WarningSoft, Semantic.WarningText
	case app.ReadinessNotInstalled:
		return "未安装", Semantic.SubtleBg, s.Palette.TextMuted
	case app.ReadinessIncompatible:
		return "不兼容", Semantic.DangerSoft, Semantic.Danger
	case app.ReadinessProbeError:
		return "探测错误", Semantic.DangerSoft, Semantic.Danger
	default:
		return "未知", Semantic.SubtleBg, s.Palette.TextMuted
	}
}

func configSourceLabel(src app.AgentConfigSource, builtin bool) string {
	switch src {
	case app.AgentConfigSourceBuiltin:
		return "内置"
	case app.AgentConfigSourceFlowManaged:
		return "自定义"
	case app.AgentConfigSourceNativeReadonly:
		return "原生只读"
	default:
		if builtin {
			return "内置"
		}
		return "自定义"
	}
}

func capLabel(c app.CapabilityState) string {
	switch c {
	case app.CapabilitySupported:
		return "支持"
	case app.CapabilityUnsupported:
		return "不支持"
	default:
		return "未知"
	}
}

func redactArgsForDisplay(args []string) string {
	if len(args) == 0 {
		return ""
	}
	out := make([]string, 0, len(args))
	maskNext := false
	for _, arg := range args {
		if maskNext {
			out = append(out, "[REDACTED]")
			maskNext = false
			continue
		}
		if k, _, ok := strings.Cut(arg, "="); ok && isSensitiveDisplayFlag(k) {
			out = append(out, k+"=[REDACTED]")
			continue
		}
		if isSensitiveDisplayFlag(arg) {
			out = append(out, arg)
			maskNext = true
			continue
		}
		out = append(out, arg)
	}
	return RedactSensitiveText(strings.Join(out, " "))
}

func isSensitiveDisplayFlag(arg string) bool {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "--token", "--api-key", "--api_key", "--secret", "--password":
		return true
	default:
		return false
	}
}

func roleOptions(entries []app.AgentEntry, role workflow.Role, includeSkip bool) []string {
	var availACP, availOther, missing []string
	for _, e := range entries {
		if !slices.Contains(e.Profile.Roles, role) {
			continue
		}
		switch {
		case e.Available && e.Profile.Protocol == "acp":
			availACP = append(availACP, e.Profile.ID)
		case e.Available:
			availOther = append(availOther, e.Profile.ID)
		default:
			missing = append(missing, e.Profile.ID)
		}
	}
	opts := make([]string, 0, len(availACP)+len(availOther)+len(missing)+1)
	if includeSkip {
		opts = append(opts, skipReviewerOption)
	}
	opts = append(opts, availACP...)
	opts = append(opts, availOther...)
	opts = append(opts, missing...)
	return opts
}

func (sh *WorkbenchShell) renderAgentsView() {
	admin := sh.state.Admin

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(stylePanelHeader, s.Width(s.Fill), s.Padding(10, 14), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					if sh.state.LeftCollapsed.Get() {
						iconButton(iconSidebarExpand, "展开左侧栏", func() {
							sh.state.LeftCollapsed.Set(false)
						})
					}
				})
				ui.Icon(iconAgents).Style(s.Width(16), s.Height(16), s.TextColor(Semantic.Accent))
				ui.Text("Agents 管理与就绪诊断").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button(func() string {
					if admin.AgentsBusy.Get() {
						return "探测中…"
					}
					return "重新探测"
				}).Disabled(admin.AgentsBusy).OnClick(func() {
					if sh.actions.OnRefreshAgents != nil {
						sh.actions.OnRefreshAgents()
					}
				}).Style(styleSoftAccentBtn, s.Padding(5, 12), s.FontSize(12))
				ui.Button("返回运行").OnClick(func() {
					admin.ActiveView.Set("workbench")
					if sh.actions.OnBackToWorkbench != nil {
						sh.actions.OnBackToWorkbench()
					}
				}).Style(s.Padding(5, 12), s.FontSize(12), s.Radius(6))
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(14)).Children(func() {
				ui.Dynamic(func() {
					cat := admin.AgentsCatalog.Get()
					cfgPath := "agents.json"
					var entries []app.AgentEntry
					if cat != nil {
						entries = cat.Agents
						if cat.ConfigPath != "" {
							cfgPath = cat.ConfigPath
						}
					}
					ui.Text("内置条目受保护且外部原生配置严格只读；自定义 Agent 持久化至 "+cfgPath+"。").Style(
						s.FontSize(12), s.TextColor(s.Palette.TextMuted),
					)
					autoDetected := cat != nil && cat.AutoDetectedRoles
					sh.renderDefaultRolesCard(entries, autoDetected)
					sh.renderRegisteredAgentsCard(entries)
				})
				sh.renderAgentsForm()
			})
		})
	})

	ui.AlertDialog(
		admin.DeleteConfirmOpen,
		"确认删除自定义 Agent",
		func() string {
			return "确定删除自定义 Agent「" + admin.PendingDeleteAgentID.Get() + "」？此操作不会删除本机可执行文件。"
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认删除",
			Destructive: true,
			OnClick: func() {
				target := admin.PendingDeleteAgentID.Peek()
				admin.PendingDeleteAgentID.Set("")
				if target != "" && sh.actions.OnDeleteCustomAgent != nil {
					sh.actions.OnDeleteCustomAgent(target)
				}
			},
		},
	)
}
