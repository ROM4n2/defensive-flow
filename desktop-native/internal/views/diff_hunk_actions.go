package views

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

func diffPatchHash(fp editor.FilePatch) string {
	raw := fp.Format()
	if raw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:8])
}

func buildSingleHunkPatch(fp editor.FilePatch, hunkIdx int) string {
	if hunkIdx < 0 || hunkIdx >= len(fp.Hunks) {
		return ""
	}
	single := editor.FilePatch{
		OldName: fp.OldName,
		NewName: fp.NewName,
		OldMode: fp.OldMode,
		NewMode: fp.NewMode,
		Hunks:   []editor.PatchHunk{fp.Hunks[hunkIdx]},
	}
	oldName := single.OldName
	if oldName == "" {
		oldName = single.NewName
	}
	newName := single.NewName
	if newName == "" {
		newName = single.OldName
	}
	header := ""
	if oldName != "" && newName != "" {
		header = fmt.Sprintf("diff --git a/%s b/%s\n", oldName, newName)
	}
	return header + single.Format()
}

func (sh *WorkbenchShell) toggleDiffFileViewed(path, patchHash string, currentlyViewed bool) {
	if path == "" || patchHash == "" {
		return
	}
	nextViewed := maps.Clone(sh.state.GitOps.ViewedDiffHashes.Peek())
	if nextViewed == nil {
		nextViewed = make(map[string]string)
	}
	nextClosed := cloneBoolMap(sh.state.Inspector.DiffClosedFiles.Peek())
	if currentlyViewed {
		delete(nextViewed, path)
		nextClosed[path] = false
	} else {
		nextViewed[path] = patchHash
		nextClosed[path] = true
	}
	sh.state.GitOps.ViewedDiffHashes.Set(nextViewed)
	sh.state.Inspector.DiffClosedFiles.Set(nextClosed)
}

func configureDiffHunkActions(
	ds *editor.DiffState,
	ent diffEntry,
	isWorking bool,
	fp editor.FilePatch,
	busy bool,
	onApply func(path, patch, mode string),
) {
	if ds == nil {
		return
	}
	if !isWorking || ent.Untracked || ent.Binary || fp.Binary || len(fp.Hunks) == 0 || onApply == nil {
		ds.RenderHunkActions = nil
		return
	}
	ds.RenderHunkActions = func(bar ui.Element, a *editor.DiffHunkActions) {
		idx := a.Index
		bar.Style(s.Gap(4), s.Align(s.Center), s.Padding(2, 4)).Children(func() {
			if ent.Staged {
				ui.Button("取消暂存此块").
					Label(fmt.Sprintf("取消暂存块:%s:%d", ent.Path, idx)).
					Disabled(busy).
					OnClick(func() {
						if p := buildSingleHunkPatch(fp, idx); p != "" {
							onApply(ent.Path, p, "unstage")
						}
					}).
					Style(s.Padding(1, 6), s.FontSize(10), s.Radius(4))
				return
			}
			ui.Button("暂存此块").
				Label(fmt.Sprintf("暂存块:%s:%d", ent.Path, idx)).
				Disabled(busy).
				OnClick(func() {
					if p := buildSingleHunkPatch(fp, idx); p != "" {
						onApply(ent.Path, p, "stage")
					}
				}).
				Style(s.Padding(1, 6), s.FontSize(10), s.Radius(4))
			ui.Button("回滚此块").
				Label(fmt.Sprintf("回滚块:%s:%d", ent.Path, idx)).
				Disabled(busy).
				OnClick(func() {
					if p := buildSingleHunkPatch(fp, idx); p != "" {
						onApply(ent.Path, p, "discard")
					}
				}).
				Style(styleSoftDangerBtn, s.Padding(1, 6), s.FontSize(10))
		})
	}
}
