package views

import (
	"fmt"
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
		return "已就绪", jadeBgSoft, jadeColor
	case app.ReadinessFoundUnverified:
		return "已发现未验证", amberBgSoft, s.RGB(180, 83, 9)
	case app.ReadinessNotInstalled:
		return "未安装", s.Palette.Background, s.Palette.TextMuted
	case app.ReadinessIncompatible:
		return "不兼容", dangerSoft, s.Palette.Danger
	case app.ReadinessProbeError:
		return "探测错误", dangerSoft, s.Palette.Danger
	default:
		return "未知", s.Palette.Background, s.Palette.TextMuted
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
	var opts []string
	if includeSkip {
		opts = append(opts, skipReviewerOption)
	}
	for _, e := range entries {
		if slices.Contains(e.Profile.Roles, role) {
			opts = append(opts, e.Profile.ID)
		}
	}
	return opts
}

func (sh *WorkbenchShell) renderAgentsView() {
	admin := sh.state.Admin

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(10, 14), s.Justify(s.SpaceBetween), s.Align(s.Center),
			s.Background(s.Palette.Surface), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					if sh.state.LeftCollapsed.Get() {
						ui.Button("⟩").Label("展开左侧栏").OnClick(func() {
							sh.state.LeftCollapsed.Set(false)
						}).Style(s.Padding(2, 8))
					}
				})
				ui.Text("Agents 管理与就绪诊断").Style(s.FontSize(15), s.FontWeight(s.Bold))
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Button(func() string {
					if admin.AgentsBusy.Get() {
						return "探测中…"
					}
					return "重新探测"
				}).Disabled(admin.AgentsBusy).OnClick(func() {
					if sh.actions.OnRefreshAgents != nil {
						sh.actions.OnRefreshAgents()
					}
				}).Style(s.Padding(4, 10), s.FontSize(12))
				ui.Button("返回运行").OnClick(func() {
					admin.ActiveView.Set("workbench")
					if sh.actions.OnBackToWorkbench != nil {
						sh.actions.OnBackToWorkbench()
					}
				}).Style(s.Padding(4, 10), s.FontSize(12))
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
					sh.renderDefaultRolesCard(entries)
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

func (sh *WorkbenchShell) renderDefaultRolesCard(entries []app.AgentEntry) {
	admin := sh.state.Admin
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(8),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text("默认角色绑定").Style(s.FontSize(13), s.FontWeight(s.Semibold))
		ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
				ui.Text("架构规划（Planner）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(admin.RolePlanner, roleOptions(entries, workflow.RolePlanner, false)).Label("默认 Planner")
			})
			ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
				ui.Text("代码实现（Builder）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(admin.RoleBuilder, roleOptions(entries, workflow.RoleBuilder, false)).Label("默认 Builder")
			})
			ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
				ui.Text("代码审查（Reviewer）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Select(admin.RoleReviewer, roleOptions(entries, workflow.RoleReviewer, true)).Label("默认 Reviewer")
			})
		})
		ui.Row().Style(s.Justify(s.End)).Children(func() {
			ui.Button("保存默认绑定").Disabled(admin.AgentsBusy).OnClick(func() {
				reviewer := admin.RoleReviewer.Peek()
				if reviewer == skipReviewerOption {
					reviewer = ""
				}
				if sh.actions.OnSaveDefaultRoles != nil {
					sh.actions.OnSaveDefaultRoles(workflow.RoleBindings{
						Planner:  admin.RolePlanner.Peek(),
						Builder:  admin.RoleBuilder.Peek(),
						Reviewer: reviewer,
					})
				}
			}).Style(s.Padding(4, 12), s.FontSize(12), s.Background(jadeBgSoft), s.TextColor(jadeColor))
		})
	})
}

func (sh *WorkbenchShell) renderRegisteredAgentsCard(entries []app.AgentEntry) {
	admin := sh.state.Admin
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(8),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Text(fmt.Sprintf("已注册 Agent（%d）", len(entries))).Style(s.FontSize(13), s.FontWeight(s.Semibold))
		for _, item := range entries {
			entry := item
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(10), s.Gap(4), s.Radius(6),
				s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(entry.Profile.Label).Style(s.FontSize(13), s.FontWeight(s.Semibold))
						ui.Badge(strings.ToUpper(string(entry.Profile.Protocol)))
						if entry.Diagnostic != nil {
							ui.Badge(configSourceLabel(entry.Diagnostic.ConfigSource, entry.Builtin))
							lbl, bg, fg := readinessBadgeMeta(entry.Diagnostic.State)
							ui.Badge(lbl).Style(s.Background(bg), s.TextColor(fg))
						} else if entry.Available {
							ui.Badge("已发现未验证").Style(s.Background(amberBgSoft))
						} else {
							ui.Badge("未安装")
						}
					})
					if entry.Builtin {
						ui.Text("只读").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					} else {
						ui.Button("删除").
							Label("删除Agent:"+entry.Profile.ID).
							Disabled(admin.AgentsBusy).
							OnClick(func() {
								admin.PendingDeleteAgentID.Set(entry.Profile.ID)
								admin.DeleteConfirmOpen.Set(true)
							}).Style(s.Padding(2, 8), s.FontSize(11), s.TextColor(s.Palette.Danger))
					}
				})

				cmdLine := entry.Profile.ID + " · " + entry.Profile.Command
				if args := redactArgsForDisplay(entry.Profile.Args); args != "" {
					cmdLine += " " + args
				}
				if entry.ResolvedPath != "" {
					cmdLine += " · " + entry.ResolvedPath
				}
				if len(entry.Profile.Env) > 0 {
					cmdLine += fmt.Sprintf(" · 环境变量 %d 项（已脱敏）", len(entry.Profile.Env))
				}
				ui.Text(cmdLine).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))

				if d := entry.Diagnostic; d != nil {
					if d.Version != "" {
						ui.Text("版本："+d.Version).Style(s.FontSize(11), s.TextColor(jadeColor))
					}
					caps := d.Capabilities
					capLine := fmt.Sprintf("能力：版本 %s · 恢复 %s · 临时 MCP %s · 严格守卫 %s · 认证 %s",
						capLabel(caps.Version), capLabel(caps.Resume), capLabel(caps.EphemeralMCP),
						capLabel(caps.StrictGuard), capLabel(caps.Auth))
					ui.Text(capLine).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					if d.ConfigPath != "" {
						ui.Text("配置路径："+d.ConfigPath).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					if d.ActionableReason != "" {
						ui.Text("原因："+d.ActionableReason).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
					}
					if d.NextStep != "" {
						ui.Text("建议："+d.NextStep).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					}
					hitText := "实时探测"
					if d.Metrics.CacheHit {
						hitText = "缓存命中"
					}
					ui.Text(fmt.Sprintf("探测：%dms · 子进程 %d · %s", d.Metrics.DurationMs, d.Metrics.ProcessCount, hitText)).
						Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				}
			})
		}
	})
}
