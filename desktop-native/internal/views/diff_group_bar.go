package views

import (
	"fmt"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func (sh *WorkbenchShell) renderDiffFilterBar(entries []diffEntry, viewedCount int) {
	insp := sh.state.Inspector
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	setAllClosed := func(closed bool) {
		next := cloneBoolMap(insp.DiffClosedFiles.Peek())
		for _, p := range paths {
			next[p] = closed
		}
		insp.DiffClosedFiles.Set(next)
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.Row().Style(
			s.Grow(1), s.Padding(2, 8), s.Gap(5), s.Align(s.Center),
			s.Radius(8), s.Background(Semantic.SubtleBg),
		).Children(func() {
			ui.Icon(iconSearch).Style(s.Width(12), s.Height(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			ui.TextInput(insp.DiffFilterQuery).
				Placeholder("筛选文件…").
				Label("筛选差异文件").
				Style(s.Grow(1))
			if insp.DiffFilterQuery.Get() != "" {
				iconButton(iconClose, "清空差异筛选", func() {
					insp.DiffFilterQuery.Set("")
				}, s.Padding(2), s.TextColor(s.Palette.TextMuted))
			}
		})
		if len(entries) > 0 {
			badgeBg, badgeFg := Semantic.SubtleBg, s.Palette.TextMuted
			if viewedCount == len(entries) {
				badgeBg, badgeFg = Semantic.SuccessSoft, Semantic.Success
			}
			ui.Text(fmt.Sprintf("已审阅 %d / %d", viewedCount, len(entries))).Style(
				s.FontSize(10), s.Padding(2, 6), s.Radius(4),
				s.Background(badgeBg), s.TextColor(badgeFg), s.NoShrink(true),
			)
		}
		if viewedCount > 0 && sh.state.GitOps != nil {
			ui.Button("清除已审阅").
				Label("清除已审阅标记").
				OnClick(func() { sh.state.GitOps.ViewedDiffHashes.Set(map[string]string{}) }).
				Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		ui.Button("全部展开").
			Label("全部展开差异").
			OnClick(func() { setAllClosed(false) }).
			Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		ui.Button("全部折叠").
			Label("全部折叠差异").
			OnClick(func() { setAllClosed(true) }).
			Style(styleGhostBtn, s.Padding(2, 6), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	})
}

func (sh *WorkbenchShell) renderDiffFilteredList(
	entries []diffEntry,
	isWorking bool,
	layout editor.DiffLayout,
	candidateSHA string,
	patchMap map[string]editor.FilePatch,
	closed map[string]bool,
	discarding string,
) {
	query := strings.TrimSpace(sh.state.Inspector.DiffFilterQuery.Get())
	viewedHashes := map[string]string{}
	if sh.state.GitOps != nil {
		viewedHashes = sh.state.GitOps.ViewedDiffHashes.Get()
	}
	viewedCount := 0
	for _, ent := range entries {
		if h := diffPatchHash(patchMap[ent.Path]); h != "" && viewedHashes[ent.Path] == h {
			viewedCount++
		}
	}
	sh.renderDiffFilterBar(entries, viewedCount)

	var filtered []diffEntry
	for _, ent := range entries {
		if controller.MatchDiffPath(ent.Path, query) {
			filtered = append(filtered, ent)
		}
	}
	if len(filtered) == 0 {
		ui.Text("无匹配差异文件").Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.Padding(6, 2))
		return
	}

	if !isWorking {
		for idx, ent := range filtered {
			sh.renderDiffFileCard(ent, idx, false, layout, candidateSHA, patchMap[ent.Path], closed, discarding)
		}
		return
	}

	stagedFlags := make([]bool, len(filtered))
	for i, ent := range filtered {
		stagedFlags[i] = ent.Staged
	}
	stagedIdx, unstagedIdx := controller.PartitionStagedIndices(stagedFlags)
	if len(stagedIdx) > 0 {
		ui.Text(fmt.Sprintf("已暂存 (%d)", len(stagedIdx))).Style(
			s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(Semantic.Success), s.Padding(2, 2, 0, 2),
		)
		for pos, i := range stagedIdx {
			ent := filtered[i]
			sh.renderDiffFileCard(ent, pos, true, layout, candidateSHA, patchMap[ent.Path], closed, discarding)
		}
	}
	if len(unstagedIdx) > 0 {
		ui.Text(fmt.Sprintf("未暂存 (%d)", len(unstagedIdx))).Style(
			s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.Padding(2, 2, 0, 2),
		)
		for pos, i := range unstagedIdx {
			ent := filtered[i]
			sh.renderDiffFileCard(ent, pos, true, layout, candidateSHA, patchMap[ent.Path], closed, discarding)
		}
	}
}
