package views

import (
	"fmt"
	"slices"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (sh *WorkbenchShell) renderBranchProposalCards(
	messageID string,
	proposals []app.BranchProposal,
	builderIDs []string,
	defaultWorker string,
) {
	if len(proposals) == 0 {
		return
	}
	var pending []app.BranchProposal
	for _, p := range proposals {
		if p.Status == "" || p.Status == app.ProposalStatusProposed {
			pending = append(pending, p)
		}
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(8),
		s.Radius(10),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Icon(iconGitBranch).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.Accent))
				ui.Text(fmt.Sprintf("协调者拟派并行支流（%d）", len(proposals))).Style(
					s.FontSize(12),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
				)
			})
			if len(pending) >= 2 {
				ui.Button(fmt.Sprintf("全部启动 (%d)", len(pending))).
					Disabled(func() bool {
						busy := sh.state.ProposalBusy.Get()
						for _, p := range pending {
							if busy[p.ID] {
								return true
							}
						}
						return false
					}).
					OnClick(func() {
						busy := sh.state.ProposalBusy.Peek()
						for _, p := range pending {
							if busy[p.ID] {
								continue
							}
							fb := p.WorkerProfile
							if fb == "" {
								fb = defaultWorker
							}
							picked := sh.state.ProposalWorkerSignal(p.ID, fb).Peek()
							if sh.actions.OnLaunchProposal != nil {
								sh.actions.OnLaunchProposal(messageID, p.ID, picked)
							}
						}
					}).
					Style(stylePrimaryBtn, s.Padding(4, 12), s.FontSize(11))
			}
		})

		for _, prop := range proposals {
			p := prop
			sh.renderSingleProposal(messageID, p, builderIDs, defaultWorker)
		}
	})
}

func (sh *WorkbenchShell) renderSingleProposal(
	messageID string,
	p app.BranchProposal,
	builderIDs []string,
	defaultWorker string,
) {
	if p.Status == app.ProposalStatusLaunched {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 12),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Radius(8),
			s.Background(Semantic.AccentSoft),
			s.BorderWidth(1),
			s.BorderColor(Semantic.AccentBorder),
		).Children(func() {
			ui.Text("已派发支流："+p.Title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(Semantic.Accent))
			if p.TributaryID != "" {
				ui.Button("潜入支流").
					OnClick(func() { sh.selectLane(p.TributaryID) }).
					Style(styleSoftAccentBtn, s.Padding(3, 10), s.FontSize(11))
			}
		})
		return
	}
	if p.Status == app.ProposalStatusDismissed {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Padding(8, 12),
			s.Radius(8),
			s.Background(Semantic.CardBg),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Text("已忽略拟派支流："+p.Title).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		return
	}

	fallback := p.WorkerProfile
	if fallback == "" {
		fallback = defaultWorker
	}
	workerSig := sh.state.ProposalWorkerSignal(p.ID, fallback)
	options := slices.Clone(builderIDs)
	if fallback != "" && !slices.Contains(options, fallback) {
		options = append(options, fallback)
	}

	ui.Column().Style(
		styleCard,
		s.Width(s.Fill),
		s.Padding(10, 12),
		s.Gap(8),
	).Children(func() {
		ui.Text(p.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
		ui.Text(p.Brief).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("Worker").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			if len(options) > 0 {
				ui.Select(workerSig, options).Label("提案 Worker:" + p.ID)
			}
			ui.Button("启动支流").
				Disabled(func() bool { return sh.state.ProposalBusy.Get()[p.ID] }).
				OnClick(func() {
					if sh.state.ProposalBusy.Peek()[p.ID] {
						return
					}
					if sh.actions.OnLaunchProposal != nil {
						sh.actions.OnLaunchProposal(messageID, p.ID, workerSig.Peek())
					}
				}).
				Style(stylePrimaryBtn, s.Padding(4, 12), s.FontSize(11))
			ui.Button("忽略").
				Disabled(func() bool { return sh.state.ProposalBusy.Get()[p.ID] }).
				OnClick(func() {
					if sh.state.ProposalBusy.Peek()[p.ID] {
						return
					}
					if sh.actions.OnDismissProposal != nil {
						sh.actions.OnDismissProposal(messageID, p.ID)
					}
				}).
				Style(
					s.Padding(4, 10),
					s.FontSize(11),
					s.Radius(6),
					s.Background(Semantic.SubtleBg),
					s.TextColor(s.Palette.TextMuted),
					s.BorderWidth(1),
					s.BorderColor(s.Palette.Border),
				)
		})
	})
}
