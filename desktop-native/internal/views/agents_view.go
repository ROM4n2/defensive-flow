package views

import (
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type agentsPanelState struct {
	defaultChoice    *ui.Signal[string]
	syncedDefaultID  *ui.Signal[string]
	showRoleSplit    *ui.Signal[bool]
	expandedDetails  *ui.Signal[map[string]bool]
	formOpen         *ui.Signal[bool]
	formAdvanced     *ui.Signal[bool]
	editingID        *ui.Signal[string]
	formPasteCmd     *ui.Signal[string]
	formModeLabel    *ui.Signal[string]
	formParseErr     *ui.Signal[string]
	formManualEdit   *ui.Signal[bool]
	deleteFallbackID *ui.Signal[string]
}

func newAgentsPanelState(cat *app.AgentsCatalogResult) *agentsPanelState {
	chosenID, lbl := resolveDefaultAgentSelection(cat)
	return &agentsPanelState{
		defaultChoice:    ui.NewSignal(lbl),
		syncedDefaultID:  ui.NewSignal(chosenID),
		showRoleSplit:    ui.NewSignal(false),
		expandedDetails:  ui.NewSignalFunc(map[string]bool{}, nil),
		formOpen:         ui.NewSignal(false),
		formAdvanced:     ui.NewSignal(false),
		editingID:        ui.NewSignal(""),
		formPasteCmd:     ui.NewSignal(""),
		formModeLabel:    ui.NewSignal("标准 ACP"),
		formParseErr:     ui.NewSignal(""),
		formManualEdit:   ui.NewSignal(false),
		deleteFallbackID: ui.NewSignal(""),
	}
}

func (p *agentsPanelState) toggleDetail(id string) {
	cur := p.expandedDetails.Peek()
	next := make(map[string]bool, len(cur)+1)
	for k, v := range cur {
		next[k] = v
	}
	next[id] = !cur[id]
	p.expandedDetails.Set(next)
}

func readinessBadgeMeta(state app.ReadinessState) (label string, bg s.Color, fg s.Color) {
	switch state {
	case app.ReadinessProbedReady:
		return "已就绪", Semantic.SuccessSoft, Semantic.Success
	case app.ReadinessFoundUnverified:
		return "已安装 · 首次使用验证", Semantic.SuccessSoft, Semantic.Success
	case app.ReadinessNotInstalled:
		return "未安装", Semantic.SubtleBg, s.Palette.TextMuted
	case app.ReadinessIncompatible:
		return "不兼容", Semantic.DangerSoft, Semantic.Danger
	case app.ReadinessProbeError:
		return "探测错误", Semantic.WarningSoft, Semantic.WarningText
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
	panel := newAgentsPanelState(admin.AgentsCatalog.Peek())
	sh.bindAgentsPanelEffects(panel)

	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().DragWindow().Style(
			stylePanelHeader, s.Width(s.Fill),
			headerTitleBarStyle(6, 14, 14, sh.state.LeftCollapsed.Get, sh.state.Inspector.Collapsed.Get),
			s.Justify(s.SpaceBetween), s.Align(s.Center),
		).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					if sh.state.LeftCollapsed.Get() {
						iconButton(iconSidebarExpand, "展开左侧栏", func() {
							sh.state.LeftCollapsed.Set(false)
						})
					}
				})
				ui.Icon(iconAgents).Style(s.Width(16), s.Height(16), s.TextColor(Semantic.Accent))
				ui.Text("Agents").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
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
				ui.Button("返回工作台").OnClick(func() {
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
					var entries []app.AgentEntry
					if cat != nil {
						entries = cat.Agents
					}
					sh.renderDefaultRolesCard(entries, cat, panel)
					sh.renderRegisteredAgentsCard(entries, panel)
				})
				sh.renderAgentsForm(panel)
			})
		})
	})

	sh.renderDeleteAgentDialog(panel)
}

func boundRolesForAgent(cat *app.AgentsCatalogResult, targetID string) []workflow.Role {
	if cat == nil || targetID == "" {
		return nil
	}
	var roles []workflow.Role
	if cat.DefaultRoles.Planner == targetID {
		roles = append(roles, workflow.RolePlanner)
	}
	if cat.DefaultRoles.Builder == targetID {
		roles = append(roles, workflow.RoleBuilder)
	}
	if cat.DefaultRoles.Reviewer == targetID {
		roles = append(roles, workflow.RoleReviewer)
	}
	return roles
}

func fallbackAgentCandidates(cat *app.AgentsCatalogResult, targetID string, boundRoles []workflow.Role) ([]app.AgentEntry, []string) {
	if cat == nil || len(boundRoles) == 0 {
		return nil, nil
	}
	var availACP, availOther, missing []app.AgentEntry
	for _, e := range cat.Agents {
		if e.Profile.ID == targetID {
			continue
		}
		ok := true
		for _, r := range boundRoles {
			if !e.Profile.SupportsRole(r) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		switch {
		case e.Available && e.Profile.Protocol == "acp":
			availACP = append(availACP, e)
		case e.Available:
			availOther = append(availOther, e)
		default:
			missing = append(missing, e)
		}
	}
	entries := append(append(availACP, availOther...), missing...)
	ids := make([]string, 0, len(entries))
	for _, e := range entries {
		ids = append(ids, e.Profile.ID)
	}
	return entries, ids
}

func (sh *WorkbenchShell) renderDeleteAgentDialog(panel *agentsPanelState) {
	admin := sh.state.Admin
	closeDlg := func() {
		admin.DeleteConfirmOpen.Set(false)
		admin.PendingDeleteAgentID.Set("")
		panel.deleteFallbackID.Set("")
	}
	ui.Dialog(admin.DeleteConfirmOpen, func(dlg ui.Element) {
		dlg.Style(styleModalPanel, s.Width(420), s.Padding(16), s.Gap(12))
		ui.Dynamic(func() {
			target := admin.PendingDeleteAgentID.Get()
			cat := admin.AgentsCatalog.Get()
			bound := boundRolesForAgent(cat, target)
			entries, ids := fallbackAgentCandidates(cat, target, bound)
			labelByID := make(map[string]string, len(entries))
			for _, e := range entries {
				labelByID[e.Profile.ID] = e.Profile.Label
			}
			ui.Text("确认删除自定义 Agent").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			if len(bound) == 0 {
				ui.Text("确定删除自定义 Agent「"+target+"」？此操作不会删除本机可执行文件。").
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			} else {
				ui.Text("「"+target+"」正被默认角色引用。删除前请选择替代 Agent，系统会先改绑再删除：").
					Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				if len(ids) == 0 {
					ui.Text("没有兼容全部受影响角色的替代 Agent，请先调整默认角色或添加新 Agent。").
						Style(s.FontSize(12), s.TextColor(Semantic.Danger))
				} else {
					ui.SelectNamed(panel.deleteFallbackID, ids, func(id string) string {
						if lbl := labelByID[id]; lbl != "" {
							return lbl + " (" + id + ")"
						}
						return id
					}).Label("删除回退 Agent").Style(s.Width(s.Fill))
				}
			}
			canConfirm := target != "" && (len(bound) == 0 || (len(ids) > 0 && panel.deleteFallbackID.Get() != ""))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				ui.Button("取消").OnClick(closeDlg).Style(s.Padding(5, 14), s.FontSize(12), s.Radius(6))
				ui.Button("确认删除").Disabled(!canConfirm).OnClick(func() {
					curTarget := admin.PendingDeleteAgentID.Peek()
					fb := panel.deleteFallbackID.Peek()
					curBound := boundRolesForAgent(admin.AgentsCatalog.Peek(), curTarget)
					closeDlg()
					if curTarget == "" {
						return
					}
					if len(curBound) > 0 {
						if sh.actions.OnDeleteCustomAgentWithFallback != nil {
							sh.actions.OnDeleteCustomAgentWithFallback(curTarget, fb)
						}
						return
					}
					if sh.actions.OnDeleteCustomAgent != nil {
						sh.actions.OnDeleteCustomAgent(curTarget)
					} else if sh.actions.OnDeleteCustomAgentWithFallback != nil {
						sh.actions.OnDeleteCustomAgentWithFallback(curTarget, "")
					}
				}).Style(styleSoftDangerBtn, s.Padding(5, 14), s.FontSize(12))
			})
		})
	})
}
