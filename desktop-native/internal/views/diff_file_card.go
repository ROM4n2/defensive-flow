package views

import (
	"fmt"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (sh *WorkbenchShell) renderDiffBody() {
	insp := sh.state.Inspector
	isWorking := insp.DiffSourceMode.Get() == "working"
	layout := editor.DiffUnified
	if insp.DiffLayout.Get() == 1 {
		layout = editor.DiffSplit
	}

	var entries []diffEntry
	patch := ""
	truncated := false
	loading := false
	errMsg := ""
	candidateSHA := ""

	if isWorking {
		wt := insp.WTDiff.Get()
		loading = insp.WTLoading.Get()
		errMsg = insp.WTError.Get()
		if wt != nil {
			patch = wt.Patch
			truncated = wt.Truncated
			candidateSHA = wt.HeadSHA
			for _, f := range wt.Files {
				entries = append(entries, diffEntry{
					Path: f.Path, Status: f.Status, Staged: f.Staged, Untracked: f.Untracked,
					Additions: f.Additions, Deletions: f.Deletions, Binary: f.Binary,
				})
			}
		}
	} else {
		dv := insp.Diff.Get()
		loading = insp.DiffLoading.Get()
		errMsg = insp.DiffError.Get()
		if dv != nil {
			patch = dv.Patch
			truncated = dv.Truncated
			candidateSHA = dv.ToSHA
			for _, f := range dv.Files {
				entries = append(entries, diffEntry{
					Path: f.Path, Status: f.Status,
					Additions: f.Additions, Deletions: f.Deletions, Binary: f.Binary,
				})
			}
		}
	}

	closed := insp.DiffClosedFiles.Get()
	discarding := insp.DiscardingPath.Get()
	patchMap := splitPatchByFile(patch)

	ui.Column().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(8)).Children(func() {
		if isWorking {
			if scope := insp.WTScopeLabel.Get(); scope != "" {
				ui.Text("工作区："+scope).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			}
		}
		if loading && len(entries) == 0 {
			ui.Text("正在读取差异…").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		if errMsg != "" {
			ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			return
		}
		if len(entries) == 0 {
			msg := "暂未选中提交或支流差异；可在 Git Graph、汇流卡中打开对比。"
			if isWorking {
				msg = "当前工作区干净，暂无未提交改动。"
			}
			ui.Text(msg).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		if truncated {
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Align(s.Center), s.Radius(6),
				s.Background(Semantic.WarningSoft), s.BorderWidth(1), s.BorderColor(Semantic.WarningBorder),
			).Children(func() {
				ui.Icon(iconAlert).Style(s.Width(13), s.Height(13), s.TextColor(Semantic.WarningText))
				ui.Text("补丁超过单次上限，已按安全边界截断显示。").Style(s.FontSize(11), s.TextColor(Semantic.WarningText))
			})
		}
		sh.renderDiffFilteredList(entries, isWorking, layout, candidateSHA, patchMap, closed, discarding)
	})
}

func (sh *WorkbenchShell) renderDiffFileCard(
	ent diffEntry,
	idx int,
	isWorking bool,
	layout editor.DiffLayout,
	candidateSHA string,
	fp editor.FilePatch,
	closed map[string]bool,
	discarding string,
) {
	insp := sh.state.Inspector
	isClosed, has := closed[ent.Path]
	if !has {
		isClosed = idx > 1
	}
	modeTag := "compare"
	if isWorking {
		modeTag = "working"
	}
	cacheKey := fmt.Sprintf("%s:%d:%s", modeTag, layout, ent.Path)
	hasPatch := len(fp.Hunks) > 0 && !ent.Binary && !fp.Binary
	pHash := diffPatchHash(fp)
	isViewed := false
	if pHash != "" && sh.state.GitOps != nil {
		isViewed = sh.state.GitOps.ViewedDiffHashes.Get()[ent.Path] == pHash
	}

	chevron := iconChevronDown
	if isClosed {
		chevron = iconChevronRight
	}
	headerAttrs := []s.Attr{
		s.Width(s.Fill), s.Padding(7, 10), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6),
		s.Background(Semantic.SubtleBg),
	}
	if !isClosed {
		headerAttrs = append(headerAttrs, s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	}

	ui.Column().Style(
		s.Width(s.Fill),
		styleCard,
		s.Radius(8),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Column().Style(headerAttrs...).Children(func() {
			ui.Row().Style(
				s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer), s.MinWidth(0),
			).OnClick(func() {
				next := cloneBoolMap(insp.DiffClosedFiles.Peek())
				next[ent.Path] = !isClosed
				insp.DiffClosedFiles.Set(next)
			}).Children(func() {
				ui.Icon(chevron).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				ui.Badge(diffStatusBadge(ent.Status, ent.Untracked)).Style(diffStatusBadgeStyle(ent.Status, ent.Untracked))
				if isWorking && ent.Staged {
					ui.Text("已暂存").Style(
						s.FontSize(10), s.TextColor(Semantic.Success), s.NoShrink(true),
					)
				}
				ui.Text(ent.Path).Tooltip(ent.Path).Style(s.FontSize(12), s.FontWeight(s.Medium), s.MaxLines(1), s.TextColor(s.Palette.Text), s.Grow(1), s.Shrink(1), s.MinWidth(0))
				if ent.Binary || fp.Binary {
					ui.Text("二进制").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
				}
				ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(fmt.Sprintf("+%d", ent.Additions)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(Semantic.Success))
					ui.Text(fmt.Sprintf("-%d", ent.Deletions)).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(Semantic.Danger))
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if pHash != "" && sh.state.GitOps != nil {
					vLbl := "标为已审阅"
					vStyle := []s.Attr{styleGhostBtn, s.Padding(2, 6), s.FontSize(10), s.TextColor(s.Palette.TextMuted)}
					if isViewed {
						vLbl = "已审阅"
						vStyle = append(vStyle, s.Background(Semantic.SuccessSoft), s.TextColor(Semantic.Success))
					}
					ui.Button(vLbl).
						Label("已审阅:"+ent.Path).
						Tooltip("标记为已审阅并自动折叠；补丁变化后自动失效").
						OnClick(func() { sh.toggleDiffFileViewed(ent.Path, pHash, isViewed) }).
						Style(vStyle...)
				}
				if hasPatch {
					ui.Button("加批注").
						Label("批注:"+ent.Path).
						OnClick(func() {
							var sel editor.DiffLineRange
							var hasSel bool
							if ds := insp.CurrentDiffState(cacheKey); ds != nil {
								sel, hasSel = ds.SelectedLines()
							}
							q := buildDiffQuote(ent.Path, candidateSHA, fp, sel, hasSel)
							sh.state.ReviewQueue.OpenComposer(ent.Path, q.StartLine, q.EndLine, candidateSHA, q.Snippet)
						}).Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
					ui.Button("引用到对话").
						Label("引用:"+ent.Path).
						OnClick(func() {
							if sh.actions.OnQuoteEvidence == nil {
								return
							}
							var sel editor.DiffLineRange
							var hasSel bool
							if ds := insp.CurrentDiffState(cacheKey); ds != nil {
								sel, hasSel = ds.SelectedLines()
							}
							sh.actions.OnQuoteEvidence(buildDiffQuote(ent.Path, candidateSHA, fp, sel, hasSel))
						}).Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(10), s.TextColor(Semantic.Accent))
				}
				if ent.Status != "D" && sh.actions.OnOpenRepoFile != nil {
					ui.Button("打开").
						Label("打开文件:"+ent.Path).
						Tooltip("在「项目文件」标签打开完整文件").
						OnClick(func() { sh.actions.OnOpenRepoFile(ent.Path) }).
						Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				}
				if isWorking && sh.actions.OnStageFile != nil && !ent.Staged {
					ui.Button("暂存").
						Label("暂存:"+ent.Path).
						Disabled(sh.state.GitOps.GitOpBusy.Get()).
						OnClick(func() { sh.actions.OnStageFile(ent.Path) }).
						Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(10), s.TextColor(s.Palette.TextMuted))
				} else if isWorking && sh.actions.OnUnstageFile != nil && ent.Staged {
					ui.Button("取消暂存").
						Label("取消暂存:"+ent.Path).
						Disabled(sh.state.GitOps.GitOpBusy.Get()).
						OnClick(func() { sh.actions.OnUnstageFile(ent.Path) }).
						Style(s.Padding(2, 7), s.FontSize(11), s.Radius(6))
				}
				if isWorking && sh.actions.OnDiscardWorkingTreeFile != nil {
					lbl := "回滚"
					if discarding == ent.Path {
						lbl = "回滚中"
					}
					ui.Button(lbl).
						Label("回滚:"+ent.Path).
						Disabled(discarding != "").
						OnClick(func() {
							insp.PendingDiscardPath.Set(ent.Path)
							insp.DiscardDialogOpen.Set(true)
						}).Style(styleSoftDangerBtn, s.Padding(2, 7), s.FontSize(11))
				}
			})
		})
		ui.Dynamic(func() {
			rq := sh.state.ReviewQueue
			if rq.ComposerPath.Get() != ent.Path {
				return
			}
			submit := func() {
				text := rq.ComposerText.Peek()
				if text == "" {
					return
				}
				rq.AddComment(controller.DiffReviewComment{
					Path:         ent.Path,
					StartLine:    rq.ComposerStart.Peek(),
					EndLine:      rq.ComposerEnd.Peek(),
					CandidateSHA: rq.ComposerSHA.Peek(),
					Snippet:      rq.ComposerSnippet.Peek(),
					Comment:      text,
				})
				rq.CloseComposer()
			}
			ui.Row().Style(
				s.Width(s.Fill), s.Padding(6, 10), s.Gap(6), s.Align(s.Center),
				s.Background(Semantic.AccentSoft), s.BorderWidth(0, 0, 1, 0), s.BorderColor(Semantic.AccentBorder),
			).Children(func() {
				ui.TextInput(rq.ComposerText).
					Placeholder("输入本处审阅批注…").
					OnSubmit(submit).
					OnKey(func(k ui.KeyEvent) bool {
						if k.Key == ui.KeyEscape {
							rq.CloseComposer()
							return true
						}
						return false
					}).
					Label("批注内容:"+ent.Path).
					AutoFocus().
					Style(s.Grow(1))
				ui.Button("加入队列").Label("提交批注:"+ent.Path).OnClick(submit).Style(stylePrimaryBtn, s.Padding(3, 9), s.FontSize(11))
				ui.Button("取消").Label("取消批注:"+ent.Path).OnClick(func() { rq.CloseComposer() }).Style(s.Padding(3, 8), s.FontSize(11), s.Radius(6))
			})
		})
		if isClosed {
			return
		}
		if ent.Binary || fp.Binary {
			ui.Text("二进制文件，不支持文本差异预览。").Style(s.Padding(8, 10), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		if !hasPatch {
			ui.Text("无文本补丁内容（可能超过截断上限）。").Style(s.Padding(8, 10), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			return
		}
		ui.DynamicOn(func() string {
			return cacheKey
		}, func(k string) {
			ds := insp.DiffStateFor(k, fp, layout, func(r editor.DiffLineRange) {
				if sh.actions.OnQuoteEvidence != nil {
					sh.actions.OnQuoteEvidence(buildDiffQuote(ent.Path, candidateSHA, fp, r, true))
				}
			})
			var onApply func(path, patch, mode string)
			busy := false
			if sh.state.GitOps != nil {
				onApply = sh.actions.OnApplyDiffHunk
				busy = sh.state.GitOps.GitOpBusy.Peek()
			}
			configureDiffHunkActions(ds, ent, isWorking, fp, busy, onApply)
			editor.DiffView(ds).Style(s.Width(s.Fill), s.Height(patchEstimatedHeight(fp)))
		})
	})
}
