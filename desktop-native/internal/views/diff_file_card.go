package views

import (
	"fmt"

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
					Path: f.Path, Status: f.Status, Untracked: f.Untracked,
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
			ui.Text("补丁超过单次上限，已按安全边界截断显示。").Style(
				s.Padding(5, 8), s.Radius(4), s.Background(amberBgSoft), s.FontSize(11),
			)
		}
		for idx, ent := range entries {
			sh.renderDiffFileCard(ent, idx, isWorking, layout, candidateSHA, patchMap[ent.Path], closed, discarding)
		}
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

	ui.Column().Style(
		s.Width(s.Fill),
		s.Radius(6),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.Border),
		s.Background(s.Palette.Background),
	).Children(func() {
		ui.Row().Style(
			s.Width(s.Fill), s.Padding(6, 8), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Cursor(s.CursorPointer)).
				OnClick(func() {
					next := cloneBoolMap(insp.DiffClosedFiles.Peek())
					next[ent.Path] = !isClosed
					insp.DiffClosedFiles.Set(next)
				}).Children(func() {
				ui.Badge(diffStatusBadge(ent.Status, ent.Untracked))
				ui.Text(ent.Path).Style(s.FontSize(12), s.MaxLines(1), s.TextColor(s.Palette.Text))
				if ent.Binary || fp.Binary {
					ui.Badge("二进制")
				}
				ui.Text(fmt.Sprintf("+%d -%d", ent.Additions, ent.Deletions)).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				if hasPatch {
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
						}).Style(s.Padding(2, 6), s.FontSize(11))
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
						}).Style(s.Padding(2, 6), s.FontSize(11))
				}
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
			editor.DiffView(ds).Style(s.Width(s.Fill), s.Height(patchEstimatedHeight(fp)))
		})
	})
}
