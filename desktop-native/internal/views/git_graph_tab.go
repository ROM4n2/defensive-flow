package views

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var graphLaneColors = []s.Color{
	s.RGB(37, 99, 235),
	s.RGB(22, 163, 74),
	s.RGB(217, 119, 6),
	s.RGB(147, 51, 234),
	s.RGB(220, 38, 38),
	s.RGB(8, 145, 178),
}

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
				s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
			).Children(func() {
				ui.Badge(branch).Style(s.Background(jadeBgSoft), s.TextColor(jadeColor))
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
				color := graphLaneColors[item.Lane%len(graphLaneColors)]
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
						s.Width(s.Fill), s.Padding(4, 10), s.Gap(6), s.Align(s.Center),
						s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
					).Children(func() {
					if indent > 0 {
						ui.Row().Style(s.Width(indent), s.NoShrink(true))
					}
					dot := "○"
					if isHead {
						dot = "●"
					}
					ui.Text(dot).Style(s.FontSize(12), s.TextColor(color), s.NoShrink(true))
					ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							for i, ref := range n.Refs {
								if i >= 2 {
									break
								}
								bg := s.Palette.Background
								if strings.HasPrefix(ref, "HEAD") {
									bg = jadeBgSoft
								}
								ui.Badge(ref).Style(s.Background(bg))
							}
							ui.Text(n.Subject).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
						})
						ui.Text(fmt.Sprintf("%s · %s", n.ShortSHA, n.Author)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					})
				})
			},
		).RowHeight(44).Style(s.Grow(1), s.Width(s.Fill))

		ui.Dynamic(func() {
			if !insp.CommitDetailOpen.Get() {
				return
			}
			sh.renderCommitDetailDrawer()
		})
	})
}

func (sh *WorkbenchShell) renderCommitDetailDrawer() {
	insp := sh.state.Inspector
	sha := insp.SelectedCommitSHA.Get()
	detail, hasDetail := insp.CommitDetailCache.Get()[sha]
	filterFile := insp.CommitFilterFile.Get()

	ui.Column().Style(
		s.Width(s.Fill),
		s.MaxHeight(300),
		s.Background(s.Palette.Background),
		s.BorderWidth(1, 0, 0, 0),
		s.BorderColor(s.Palette.Border),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(6, 10), s.Justify(s.SpaceBetween), s.Align(s.Center),
			s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border),
		).Children(func() {
			title := sha
			if len(title) > 8 {
				title = title[:8]
			}
			if hasDetail && detail.Subject != "" {
				title += " · " + detail.Subject
			}
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.MaxLines(1))
			ui.Row().Style(s.Gap(4)).Children(func() {
				if hasDetail && sh.actions.OnOpenCommitInDiff != nil {
					ui.Button("在改动 Diff 中查看").OnClick(func() {
						sh.actions.OnOpenCommitInDiff(detail)
					}).Style(s.Padding(2, 6), s.FontSize(11))
				}
				ui.Button("复制 SHA").OnClick(func() {
					if sh.actions.OnCopyText != nil {
						sh.actions.OnCopyText(sha, "Commit SHA")
					}
				}).Style(s.Padding(2, 6), s.FontSize(11))
				ui.Button("×").Label("关闭提交详情").OnClick(func() {
					insp.CommitDetailOpen.Set(false)
				}).Style(s.Padding(1, 6), s.FontSize(11))
			})
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6)).Children(func() {
				if insp.CommitDetailLoading.Get() && !hasDetail {
					ui.Text("正在加载改动文件与 Diff…").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
					return
				}
				if errMsg := insp.CommitDetailError.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
					return
				}
				if !hasDetail {
					return
				}
				if detail.Body != "" {
					ui.Text(detail.Body).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
				}
				ui.Text(fmt.Sprintf("变更文件（%d）", len(detail.Files))).Style(s.FontSize(11), s.FontWeight(s.Semibold))
				for _, f := range detail.Files {
					file := f
					bg := s.Palette.Surface
					if filterFile == file.Path {
						bg = jadeBgSoft
					}
					ui.Row().Style(s.Width(s.Fill), s.Padding(3, 6), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Background(bg), s.Radius(4)).Children(func() {
						ui.Button(file.Path).
							Label("筛选:"+file.Path).
							OnClick(func() {
								if insp.CommitFilterFile.Peek() == file.Path {
									insp.CommitFilterFile.Set("")
								} else {
									insp.CommitFilterFile.Set(file.Path)
								}
							}).Style(s.Padding(1, 4), s.FontSize(11))
						ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
							ui.Text(fmt.Sprintf("+%d -%d", file.Additions, file.Deletions)).Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
							if sh.actions.OnOpenRepoFile != nil {
								ui.Button("打开").Label("打开文件:"+file.Path).OnClick(func() {
									sh.actions.OnOpenRepoFile(file.Path)
								}).Style(s.Padding(1, 5), s.FontSize(10))
							}
						})
					})
				}
				if detail.Patch != "" {
					shown := filterPatchByExactFile(detail.Patch, filterFile)
					ui.Text(shown).Style(s.FontSize(11), s.Padding(6), s.Radius(4), s.Background(s.Palette.Surface))
				}
			})
		})
	})
}
