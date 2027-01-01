package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderDefaultRolesCard(entries []app.AgentEntry, autoDetected bool) {
	admin := sh.state.Admin
	ui.Column().Style(styleCardRaised, s.Width(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("默认角色绑定").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			if autoDetected {
				ui.Badge("已按本机可用 ACP 自动匹配").Style(
					s.Background(Semantic.AccentSoft),
					s.TextColor(Semantic.Accent),
				)
			}
		})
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
			}).Style(stylePrimaryBtn, s.Padding(5, 14), s.FontSize(12))
		})
	})
}

func splitAgentsByAvailability(entries []app.AgentEntry) (available, uninstalled []app.AgentEntry) {
	for _, e := range entries {
		if e.Available {
			available = append(available, e)
		} else {
			uninstalled = append(uninstalled, e)
		}
	}
	return available, uninstalled
}

func (sh *WorkbenchShell) renderRegisteredAgentsCard(entries []app.AgentEntry) {
	admin := sh.state.Admin
	available, uninstalled := splitAgentsByAvailability(entries)

	ui.Column().Style(styleCardRaised, s.Width(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Text(fmt.Sprintf("本机已发现 Agent（%d）", len(available))).
			Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))

		if len(available) == 0 {
			ui.Text("未在本机 PATH 检测到内置 Agent，可展开下方列表查看安装项或添加自定义 Agent。").
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		for _, item := range available {
			sh.renderAgentEntryCard(item)
		}

		if len(uninstalled) > 0 {
			expanded := len(available) == 0 || admin.ShowUninstalledAgents.Get()
			toggleLabel := fmt.Sprintf("未安装（%d） · 展开查看", len(uninstalled))
			if expanded {
				toggleLabel = fmt.Sprintf("未安装（%d） · 收起", len(uninstalled))
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				ui.Button(toggleLabel).OnClick(func() {
					admin.ShowUninstalledAgents.Set(!admin.ShowUninstalledAgents.Peek())
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			})
			if expanded {
				for _, item := range uninstalled {
					sh.renderAgentEntryCard(item)
				}
			}
		}
	})
}

func (sh *WorkbenchShell) renderAgentEntryCard(entry app.AgentEntry) {
	admin := sh.state.Admin
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(5),
		s.Radius(8),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(entry.Profile.Label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Badge(strings.ToUpper(string(entry.Profile.Protocol)))
				if entry.Diagnostic != nil {
					ui.Badge(configSourceLabel(entry.Diagnostic.ConfigSource, entry.Builtin))
					lbl, bg, fg := readinessBadgeMeta(entry.Diagnostic.State)
					ui.Badge(lbl).Style(s.Background(bg), s.TextColor(fg))
				} else if entry.Available {
					ui.Badge("已发现未验证").Style(s.Background(Semantic.WarningSoft), s.TextColor(Semantic.WarningText))
				} else {
					ui.Badge("未安装").Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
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
					}).Style(styleSoftDangerBtn, s.Padding(3, 10), s.FontSize(11))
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
				ui.Text("版本："+d.Version).Style(s.FontSize(11), s.TextColor(Semantic.Success))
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
