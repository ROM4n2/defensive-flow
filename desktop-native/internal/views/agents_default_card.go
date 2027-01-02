package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) saveAllRolesTo(id string) {
	id = strings.TrimSpace(id)
	if id == "" || sh.actions.OnSaveDefaultRoles == nil {
		return
	}
	sh.actions.OnSaveDefaultRoles(workflow.RoleBindings{
		Planner:  id,
		Builder:  id,
		Reviewer: id,
	})
}

func defaultAgentOptions(entries []app.AgentEntry) (labels []string, labelToID map[string]string, idToLabel map[string]string) {
	labelToID = make(map[string]string, len(entries))
	idToLabel = make(map[string]string, len(entries))
	for _, e := range entries {
		if !e.Available {
			continue
		}
		lbl := controller.DefaultAgentDisplayLabel(e)
		if _, dup := labelToID[lbl]; dup {
			lbl = lbl + " (" + e.Profile.ID + ")"
		}
		labels = append(labels, lbl)
		labelToID[lbl] = e.Profile.ID
		idToLabel[e.Profile.ID] = lbl
	}
	return labels, labelToID, idToLabel
}

func resolveDefaultAgentSelection(cat *app.AgentsCatalogResult) (chosenID, label string) {
	if cat == nil {
		return "", ""
	}
	_, _, idToLabel := defaultAgentOptions(cat.Agents)
	chosenID = cat.DefaultRoles.Planner
	if _, ok := idToLabel[chosenID]; !ok {
		chosenID = cat.DefaultRoles.Builder
	}
	if lbl, ok := idToLabel[chosenID]; ok {
		return chosenID, lbl
	}
	return "", ""
}

func syncDefaultChoiceFromCatalog(cat *app.AgentsCatalogResult, panel *agentsPanelState) {
	chosenID, lbl := resolveDefaultAgentSelection(cat)
	if panel.syncedDefaultID.Peek() != chosenID {
		panel.syncedDefaultID.Set(chosenID)
	}
	if panel.defaultChoice.Peek() != lbl {
		panel.defaultChoice.Set(lbl)
	}
}

func defaultCatalogSyncKey(cat *app.AgentsCatalogResult) string {
	if cat == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(cat.DefaultRoles.Planner)
	b.WriteByte(0)
	b.WriteString(cat.DefaultRoles.Builder)
	for _, e := range cat.Agents {
		if !e.Available {
			continue
		}
		b.WriteByte(1)
		b.WriteString(e.Profile.ID)
		b.WriteByte(2)
		b.WriteString(e.Profile.Label)
	}
	return b.String()
}

func (sh *WorkbenchShell) bindAgentsPanelEffects(panel *agentsPanelState) {
	admin := sh.state.Admin
	// 目录或默认角色变更时同步简化下拉框（首帧初值已由 newAgentsPanelState 直接构造，避免 render 内写信号）。
	ui.Watch(func() string {
		return defaultCatalogSyncKey(admin.AgentsCatalog.Get())
	}, func(_, _ string) {
		syncDefaultChoiceFromCatalog(admin.AgentsCatalog.Peek(), panel)
	})

	// 用户在「默认 Agent」下拉框切换时立即保存为全部默认角色。
	ui.Watch(func() string {
		return panel.defaultChoice.Get()
	}, func(lbl, prev string) {
		if lbl == "" || lbl == prev {
			return
		}
		cat := admin.AgentsCatalog.Peek()
		if cat == nil {
			return
		}
		_, labelToID, _ := defaultAgentOptions(cat.Agents)
		id := labelToID[lbl]
		if id == "" || id == panel.syncedDefaultID.Peek() {
			return
		}
		panel.syncedDefaultID.Set(id)
		sh.saveAllRolesTo(id)
	})
}

func (sh *WorkbenchShell) renderDefaultRolesCard(entries []app.AgentEntry, cat *app.AgentsCatalogResult, panel *agentsPanelState) {
	admin := sh.state.Admin
	labels, _, _ := defaultAgentOptions(entries)

	ui.Column().Style(styleCardRaised, s.Width(s.Fill), s.Padding(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("默认助手").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				if cat != nil && cat.AutoDetectedRoles && len(labels) > 0 {
					if cat.AutoDetectedACP {
						ui.Badge("已自动选择推荐 ACP").Style(s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
					} else {
						ui.Badge("已自动选用本机 CLI（未检测到 ACP）").Style(s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
					}
				}
			})
			toggle := "▸ 高级：按角色分别指定"
			if panel.showRoleSplit.Get() {
				toggle = "▾ 高级：按角色分别指定"
			}
			ui.Button(toggle).OnClick(func() {
				panel.showRoleSplit.Set(!panel.showRoleSplit.Peek())
			}).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted))
		})

		if len(labels) == 0 {
			ui.Text("暂未检测到已安装的 Agent，请展开下方未安装列表查看提示，或添加自定义 Agent。").
				Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("默认 Agent").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Select(panel.defaultChoice, labels).Label("默认 Agent")
				ui.Text("切换后自动保存，用于规划、实现与审查。").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		}

		if panel.showRoleSplit.Get() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
					ui.Text("规划").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Select(admin.RolePlanner, roleOptions(entries, workflow.RolePlanner, false)).Label("默认规划")
				})
				ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
					ui.Text("实现").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Select(admin.RoleBuilder, roleOptions(entries, workflow.RoleBuilder, false)).Label("默认实现")
				})
				ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
					ui.Text("审查").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					ui.Select(admin.RoleReviewer, roleOptions(entries, workflow.RoleReviewer, true)).Label("默认审查")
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
		}
	})
}
