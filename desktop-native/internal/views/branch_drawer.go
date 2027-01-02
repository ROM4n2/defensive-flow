package views

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderBranchDrawerSlot(sessionID string) {
	ui.DynamicOn(sh.state.ShowBranchDrawer.Get, func(open bool) {
		if !open {
			return
		}
		sh.renderBranchDrawer(sessionID)
	})
}

func (sh *WorkbenchShell) renderBranchDrawer(sessionID string) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(12),
		s.Gap(8),
		s.Radius(10),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.Accent))
				ui.Text("开启并行支流（独立 Worktree · 不阻塞主河道）").Style(
					s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text),
				)
			})
			iconButton(iconClose, "关闭新支流抽屉", func() {
				sh.state.BranchBaseSHA.Set("")
				sh.state.ShowBranchDrawer.Set(false)
			})
		})
		ui.Dynamic(func() {
			baseSHA := strings.TrimSpace(sh.state.BranchBaseSHA.Get())
			if baseSHA == "" {
				return
			}
			short := baseSHA
			if len(short) > 8 {
				short = short[:8]
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(4, 8), s.Gap(6), s.Align(s.Center), s.Justify(s.SpaceBetween),
				s.Radius(6), s.Background(Semantic.AccentSoft), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
			).Children(func() {
				ui.Text("基于提交 "+short+" 分叉（零破坏性回退）").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(Semantic.Accent))
				ui.Button("改回当前 HEAD").
					Label("清除分叉基点").
					OnClick(func() { sh.state.BranchBaseSHA.Set("") }).
					Style(s.Padding(1, 6), s.FontSize(10), s.Radius(4))
			})
		})
		ui.TextInput(sh.state.BranchTitle).
			Placeholder("支流标题（可选，默认截取任务首句）").
			Label("支流标题").
			Style(s.Width(s.Fill))
		ui.TextArea(sh.state.BranchBrief).
			Lines(3, 5).
			Placeholder("描述这条支流要独立完成的任务…").
			Label("支流任务").
			Style(s.Width(s.Fill))
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				_, builderIDs := splitAgentRoleIDs(sh.state.Agents.Get())
				lastReply := ""
				if sv := sh.state.ActiveSession.Get(); sv != nil && sv.Session.ID == sessionID {
					lastReply = findLastCoordinatorReply(sv.Messages)
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					if len(builderIDs) > 0 {
						ui.Text("Worker").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						ui.Select(sh.state.WorkerProfile, builderIDs).Label("新支流 Worker")
					}
					ui.Button("引用协调者最近回复").
						Disabled(lastReply == "").
						OnClick(func() { sh.state.BranchBrief.Set(lastReply) }).
						Style(
							s.Padding(4, 10),
							s.FontSize(11),
							s.Radius(6),
							s.Background(Semantic.CardBg),
							s.TextColor(s.Palette.Text),
							s.BorderWidth(1),
							s.BorderColor(s.Palette.Border),
						)
				})
			})
			ui.Button("启动并行支流").
				Disabled(func() bool {
					return strings.TrimSpace(sh.state.BranchBrief.Get()) == "" || sh.state.BranchLaunching.Get()
				}).
				OnClick(func() {
					brief := strings.TrimSpace(sh.state.BranchBrief.Peek())
					if brief == "" || sh.state.BranchLaunching.Peek() {
						return
					}
					title := strings.TrimSpace(sh.state.BranchTitle.Peek())
					worker := sh.state.WorkerProfile.Peek()
					baseSHA := strings.TrimSpace(sh.state.BranchBaseSHA.Peek())
					sh.state.BranchTitle.Set("")
					sh.state.BranchBrief.Set("")
					sh.state.BranchBaseSHA.Set("")
					sh.state.ShowBranchDrawer.Set(false)
					if baseSHA != "" && sh.actions.OnStartTributaryFromSHA != nil {
						sh.actions.OnStartTributaryFromSHA(baseSHA, title, brief, worker)
						return
					}
					if sh.actions.OnStartTributary != nil {
						sh.actions.OnStartTributary(title, brief, worker)
					}
				}).
				Style(stylePrimaryBtn, s.Padding(5, 14), s.FontSize(12))
		})
	})
}
