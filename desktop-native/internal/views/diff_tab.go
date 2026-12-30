package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type diffEntry struct {
	Path      string
	Status    string
	Staged    bool
	Untracked bool
	Additions int
	Deletions int
	Binary    bool
}

func (sh *WorkbenchShell) renderDiffTab() {
	insp := sh.state.Inspector

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		// 工具栏：来源切换、布局切换（统一/分栏）、汇总统计。
		ui.Dynamic(func() {
			mode := insp.DiffSourceMode.Get()
			isWorking := mode == "working"
			wtCount := 0
			if wt := insp.WTDiff.Get(); wt != nil {
				wtCount = len(wt.Files)
			}
			wtText := "未提交改动"
			if wtCount > 0 {
				wtText = fmt.Sprintf("未提交改动 (%d)", wtCount)
			}
			activeBtnStyle := s.Of(
				s.Padding(3, 9), s.FontSize(11), s.Radius(6),
				s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent),
				s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder),
			)
			idleBtnStyle := s.Of(
				s.Padding(3, 9), s.FontSize(11), s.Radius(6),
				s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted),
				s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				styleRowHover,
			)
			workStyle, cmpStyle := idleBtnStyle, activeBtnStyle
			if isWorking {
				workStyle, cmpStyle = activeBtnStyle, idleBtnStyle
			}
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(6, 10),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Gap(6),
				s.Wrap(true),
				stylePanelHeader,
			).Children(func() {
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					ui.Button(wtText).OnClick(func() { insp.DiffSourceMode.Set("working") }).
						Style(workStyle)
					ui.Button("支流 / 提交").OnClick(func() { insp.DiffSourceMode.Set("compare") }).
						Style(cmpStyle)
				})
				ui.Segmented(insp.DiffLayout, "统一", "分栏").Label("Diff 布局")
			})
		})

		// compare 模式基准/目标 SHA 选择与对调。
		ui.Dynamic(func() {
			if insp.DiffSourceMode.Get() == "working" {
				return
			}
			sh.renderDiffCompareBar()
		})

		sh.renderDiffGitBar()
		sh.renderDiffReviewQueue()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Dynamic(func() {
				sh.renderDiffBody()
			})
		})
	})

	ui.AlertDialog(
		insp.DiscardDialogOpen,
		"确认回滚未提交改动",
		func() string {
			return fmt.Sprintf("将放弃文件「%s」的未提交改动（此操作不可撤销）。确认回滚？", insp.PendingDiscardPath.Get())
		},
		ui.AlertButton{Label: "取消"},
		ui.AlertButton{
			Label:       "确认回滚",
			Destructive: true,
			OnClick: func() {
				target := insp.PendingDiscardPath.Peek()
				insp.PendingDiscardPath.Set("")
				if target != "" && sh.actions.OnDiscardWorkingTreeFile != nil {
					sh.actions.OnDiscardWorkingTreeFile(target)
				}
			},
		},
	)
}

func (sh *WorkbenchShell) renderDiffCompareBar() {
	insp := sh.state.Inspector
	diff := insp.Diff.Get()
	graph := insp.Graph.Get()
	var opts []string
	seen := make(map[string]bool)
	addOpt := func(sha string) {
		sha = strings.TrimSpace(sha)
		if sha != "" && !seen[sha] {
			seen[sha] = true
			opts = append(opts, sha)
		}
	}
	nodeMap := make(map[string]app.GitGraphNode)
	tribMap := make(map[string]string)
	if sv := sh.state.ActiveSession.Get(); sv != nil {
		for _, t := range sv.Tributaries {
			if sha := strings.TrimSpace(t.LatestCommitSHA); sha != "" {
				if title := strings.TrimSpace(t.Title); title != "" {
					tribMap[sha] = title
				} else if tribMap[sha] == "" {
					tribMap[sha] = t.ID
				}
			}
			addOpt(t.LatestCommitSHA)
		}
	}
	if graph != nil {
		for _, n := range graph.Nodes {
			if sha := strings.TrimSpace(n.SHA); sha != "" {
				nodeMap[sha] = n
			}
			addOpt(n.SHA)
		}
	}
	if diff != nil {
		addOpt(diff.FromSHA)
		addOpt(diff.ToSHA)
	}
	if len(opts) == 0 {
		return
	}
	labelFor := func(sha string) string {
		return formatDiffCommitLabel(sha, nodeMap, tribMap)
	}
	ui.Column().Style(
		s.Width(s.Fill),
		s.Padding(6, 10),
		s.Gap(6),
		s.Background(Semantic.SubtleBg),
		s.BorderWidth(0, 0, 1, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("基准").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			ui.SelectNamed(insp.SelectedFromSHA, opts, labelFor).Label("基准提交").Style(s.Grow(1))
			ui.Button("⇄").
				Label("对调基准与目标").
				Tooltip("对调基准与目标").
				OnClick(func() {
					from := insp.SelectedFromSHA.Peek()
					to := insp.SelectedToSHA.Peek()
					if from != "" && to != "" {
						insp.SelectedFromSHA.Set(to)
						insp.SelectedToSHA.Set(from)
						if sh.actions.OnCompareCommits != nil {
							sh.actions.OnCompareCommits(to, from)
						}
					}
				}).Style(
				s.Padding(2, 7), s.FontSize(11), s.Radius(6),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				styleRowHover, s.NoShrink(true),
			)
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("目标").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.MaxLines(1), s.NoShrink(true))
			ui.SelectNamed(insp.SelectedToSHA, opts, labelFor).Label("目标提交").Style(s.Grow(1))
			ui.Button("对比").OnClick(func() {
				from := insp.SelectedFromSHA.Peek()
				to := insp.SelectedToSHA.Peek()
				if from != "" && to != "" && sh.actions.OnCompareCommits != nil {
					sh.actions.OnCompareCommits(from, to)
				}
			}).Style(styleSoftAccentBtn, s.Padding(3, 10), s.FontSize(11), s.NoShrink(true))
		})
	})
}

func activeInspectorRepo(st *UIState) string {
	if sv := st.ActiveSession.Peek(); sv != nil && sv.Session.Repo != "" {
		return sv.Session.Repo
	}
	return st.SelectedRepo.Peek()
}
