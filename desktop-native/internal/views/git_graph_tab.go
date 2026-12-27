package views

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type graphRowItem struct {
	Node app.GitGraphNode
	Lane int
}

func computeGraphLanes(nodes []app.GitGraphNode) []graphRowItem {
	var active []string
	out := make([]graphRowItem, 0, len(nodes))
	for _, n := range nodes {
		lane := -1
		for i, sha := range active {
			if sha == n.SHA {
				lane = i
				break
			}
		}
		if lane == -1 {
			lane = len(active)
			active = append(active, n.SHA)
		}
		if len(n.Parents) == 0 {
			active = slices.Delete(active, lane, lane+1)
		} else {
			active[lane] = n.Parents[0]
			// 替换首父后移除其他泳道上重复出现的同一父 SHA，避免泳道分裂。
			for i := len(active) - 1; i >= 0; i-- {
				if i != lane && active[i] == n.Parents[0] {
					active = slices.Delete(active, i, i+1)
					if i < lane {
						lane--
					}
				}
			}
			for p := 1; p < len(n.Parents); p++ {
				if slices.Contains(active, n.Parents[p]) {
					continue
				}
				pos := min(lane+p, len(active))
				active = slices.Insert(active, pos, n.Parents[p])
			}
		}
		out = append(out, graphRowItem{Node: n, Lane: lane})
	}
	return out
}

func (sh *WorkbenchShell) renderGitGraphTab() {
	insp := sh.state.Inspector

	ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Dynamic(func() {
			g := insp.Graph.Get()
			if insp.GraphLoading.Get() && g == nil {
				ui.Text("正在读取仓库 Git 提交图…").Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}
			if errMsg := insp.GraphError.Get(); errMsg != "" {
				ui.Text(errMsg).Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.Danger))
				return
			}
			if g == nil || len(g.Nodes) == 0 {
				ui.Text("当前仓库暂无可展示的提交记录。").Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				return
			}
			branch := g.Branch
			if branch == "" {
				branch = "DETACHED"
			}
			note := fmt.Sprintf("%d 条提交", len(g.Nodes))
			if g.Truncated {
				note += "（已截断）"
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6, 10), s.Justify(s.SpaceBetween), s.Align(s.Center),
				stylePanelHeader,
			).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Icon(iconGitBranch).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.Accent))
					ui.Badge(branch).Style(
						s.Background(Semantic.AccentSoft),
						s.TextColor(Semantic.Accent),
						s.BorderWidth(1),
						s.BorderColor(Semantic.AccentBorder),
					)
				})
				ui.Text(note).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
		})

		ui.List(
			func() []graphRowItem {
				if g := insp.Graph.Get(); g != nil {
					return computeGraphLanes(g.Nodes)
				}
				return nil
			},
			func(item graphRowItem) string { return item.Node.SHA },
			func(item graphRowItem, _ ui.ListRow) {
				n := item.Node
				color := GraphLaneColor(item.Lane)
				isHead := false
				for _, r := range n.Refs {
					if strings.HasPrefix(r, "HEAD") {
						isHead = true
						break
					}
				}
				indent := float32(min(item.Lane, 6) * 10)
				ui.Row().
					Label("提交:"+n.ShortSHA).
					OnClick(func() {
						insp.SelectedCommitSHA.Set(n.SHA)
						insp.CommitFilterFile.Set("")
						insp.CommitDetailOpen.Set(true)
						insp.CommitDetailError.Set("")
						if _, ok := insp.CommitDetailCache.Peek()[n.SHA]; !ok && sh.actions.OnLoadCommitDetail != nil {
							sh.actions.OnLoadCommitDetail(activeInspectorRepo(sh.state), n.SHA)
						}
					}).
					Style(
						s.Width(s.Fill), s.Padding(5, 10), s.Gap(6), s.Align(s.Center),
						s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
						s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)),
					).Children(func() {
					if indent > 0 {
						ui.Row().Style(s.Width(indent), s.NoShrink(true))
					}
					dot := "○"
					if isHead {
						dot = "●"
					}
					ui.Text(dot).Style(s.FontSize(12), s.TextColor(color), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							for i, ref := range n.Refs {
								if i >= 2 {
									break
								}
								badgeStyle := s.Of(
									s.Background(Semantic.SubtleBg),
									s.TextColor(s.Palette.TextMuted),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
								)
								if strings.HasPrefix(ref, "HEAD") {
									badgeStyle = s.Of(
										s.Background(Semantic.AccentSoft),
										s.TextColor(Semantic.Accent),
										s.BorderWidth(1),
										s.BorderColor(Semantic.AccentBorder),
									)
								}
								ui.Badge(ref).Style(badgeStyle)
							}
							ui.Text(n.Subject).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
						})
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(n.ShortSHA).Style(
								s.Font("monospace"), s.FontSize(10),
								s.Padding(0, 5), s.Radius(4),
								s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted),
								s.BorderWidth(1), s.BorderColor(s.Palette.Border),
							)
							if n.Author != "" {
								ui.Text(n.Author).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.MaxLines(1))
							}
						})
					})
				})
			},
		).RowHeight(48).Style(s.Grow(1), s.Width(s.Fill))

		ui.Dynamic(func() {
			if !insp.CommitDetailOpen.Get() {
				return
			}
			sh.renderCommitDetailDrawer()
		})
	})
}
