package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderRegisteredAgentsCard(entries []app.AgentEntry, panel *agentsPanelState) {
	admin := sh.state.Admin
	groups := controller.GroupAgentEntries(entries)
	var readyGroups []controller.AgentDisplayGroup
	var missing []app.AgentEntry
	for _, g := range groups {
		if g.Primary.Available {
			readyGroups = append(readyGroups, g)
			for _, fb := range g.Fallbacks {
				if !fb.Available {
					missing = append(missing, fb)
				}
			}
			continue
		}
		missing = append(missing, g.Primary)
		missing = append(missing, g.Fallbacks...)
	}

	ui.Column().Style(styleCardRaised, s.Width(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Text(fmt.Sprintf("已就绪（%d）", len(readyGroups))).
			Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		if len(readyGroups) == 0 {
			ui.Text("未在本机检测到可用 Agent，可查看下方安装提示或添加自定义 Agent。").
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		}
		for _, g := range readyGroups {
			sh.renderAgentEntryCard(g.Primary, false, panel)
			for _, fb := range g.Fallbacks {
				if fb.Available {
					sh.renderAgentEntryCard(fb, true, panel)
				}
			}
		}

		if len(missing) > 0 {
			expanded := len(readyGroups) == 0 || admin.ShowUninstalledAgents.Get()
			toggleLabel := fmt.Sprintf("未安装（%d） · 展开查看", len(missing))
			if expanded {
				toggleLabel = fmt.Sprintf("未安装（%d） · 收起", len(missing))
			}
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Start)).Children(func() {
				ui.Button(toggleLabel).OnClick(func() {
					admin.ShowUninstalledAgents.Set(!admin.ShowUninstalledAgents.Peek())
				}).Style(s.Padding(4, 10), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
			})
			if expanded {
				for _, item := range missing {
					sh.renderUninstalledAgentCard(item)
				}
			}
		}
	})
}

func (sh *WorkbenchShell) renderAgentEntryCard(entry app.AgentEntry, isFallback bool, panel *agentsPanelState) {
	admin := sh.state.Admin
	isDefault := panel.syncedDefaultID.Get() == entry.Profile.ID
	expanded := panel.expandedDetails.Get()[entry.Profile.ID]

	ui.Column().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(6), s.Radius(8),
		s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text(controller.FriendlyAgentName(entry)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				if entry.Diagnostic != nil {
					lbl, bg, fg := readinessBadgeMeta(entry.Diagnostic.State)
					ui.Badge(lbl).Style(s.Background(bg), s.TextColor(fg))
				} else {
					ui.Badge("已安装 · 首次使用验证").Style(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
				}
				ui.Badge(controller.AgentChannelLabel(entry, isFallback))
				if isDefault {
					ui.Badge("当前默认").Style(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent))
				}
			})
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				if !isDefault {
					ui.Button("设为默认").Label("设为默认:"+entry.Profile.ID).Disabled(admin.AgentsBusy).OnClick(func() {
						panel.syncedDefaultID.Set(entry.Profile.ID)
						panel.defaultChoice.Set(controller.DefaultAgentDisplayLabel(entry))
						sh.saveAllRolesTo(entry.Profile.ID)
					}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
				}
				if sh.actions.OnTestAgent != nil {
					ui.Button("测试连接").Label("测试连接:"+entry.Profile.ID).Disabled(admin.AgentsBusy).OnClick(func() {
						sh.actions.OnTestAgent(entry.Profile.ID)
					}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text))
				}
				if !entry.Builtin {
					ui.Button("编辑").Label("编辑Agent:"+entry.Profile.ID).Disabled(admin.AgentsBusy).OnClick(func() {
						sh.loadAgentIntoForm(entry.Profile, panel)
					}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.CardBg), s.TextColor(s.Palette.Text))
					ui.Button("删除").Label("删除Agent:"+entry.Profile.ID).Disabled(admin.AgentsBusy).OnClick(func() {
						cat := admin.AgentsCatalog.Peek()
						bound := boundRolesForAgent(cat, entry.Profile.ID)
						_, fbIDs := fallbackAgentCandidates(cat, entry.Profile.ID, bound)
						if len(fbIDs) > 0 {
							panel.deleteFallbackID.Set(fbIDs[0])
						} else {
							panel.deleteFallbackID.Set("")
						}
						admin.PendingDeleteAgentID.Set(entry.Profile.ID)
						admin.DeleteConfirmOpen.Set(true)
					}).Style(styleSoftDangerBtn, s.Padding(3, 8), s.FontSize(11))
				}
			})
		})

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			sub := "首次使用时自动验证协议能力"
			if entry.Diagnostic != nil && entry.Diagnostic.Version != "" {
				sub = "版本 " + entry.Diagnostic.Version
			} else if entry.Diagnostic != nil && (entry.Diagnostic.State == app.ReadinessIncompatible || entry.Diagnostic.State == app.ReadinessProbeError) && entry.Diagnostic.ActionableReason != "" {
				sub = entry.Diagnostic.ActionableReason
			}
			ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			detailLabel := "▸ 技术详情"
			if expanded {
				detailLabel = "▾ 技术详情"
			}
			ui.Button(detailLabel).Label("技术详情:"+entry.Profile.ID).OnClick(func() {
				panel.toggleDetail(entry.Profile.ID)
			}).Style(s.Padding(2, 6), s.FontSize(10), s.Radius(5), s.TextColor(s.Palette.TextMuted))
		})

		if expanded {
			renderAgentTechDetails(entry)
		}
	})
}

func renderAgentTechDetails(entry app.AgentEntry) {
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(8, 10), s.Gap(3), s.Radius(6),
		s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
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
			ui.Text("来源："+configSourceLabel(d.ConfigSource, entry.Builtin)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			caps := d.Capabilities
			ui.Text(fmt.Sprintf("能力：版本 %s · 恢复 %s · 临时 MCP %s · 严格守卫 %s · 认证 %s",
				capLabel(caps.Version), capLabel(caps.Resume), capLabel(caps.EphemeralMCP),
				capLabel(caps.StrictGuard), capLabel(caps.Auth))).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			if d.ActionableReason != "" {
				ui.Text("说明："+d.ActionableReason).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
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

func (sh *WorkbenchShell) renderUninstalledAgentCard(entry app.AgentEntry) {
	cmdHint, docsURL := app.BuiltinInstallHint(entry.Profile.ID)
	ui.Column().Style(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(4), s.Radius(8),
		s.Background(Semantic.SubtleBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(controller.FriendlyAgentName(entry)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Badge("未安装").Style(s.Background(Semantic.CardBg), s.TextColor(s.Palette.TextMuted))
			})
			if cmdHint != "" && sh.actions.OnCopyText != nil {
				hint := cmdHint
				ui.Button("复制命令").Label("复制安装命令:"+entry.Profile.ID).OnClick(func() {
					sh.actions.OnCopyText(hint, "已复制安装命令")
				}).Style(styleSoftAccentBtn, s.Padding(3, 8), s.FontSize(11))
			}
		})
		if cmdHint != "" {
			ui.Text("手动安装（只读提示）："+cmdHint).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		} else if docsURL != "" {
			ui.Text("参考文档："+docsURL).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text("未在本机 PATH 检测到可执行文件，安装后点击「重新探测」。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
	})
}
