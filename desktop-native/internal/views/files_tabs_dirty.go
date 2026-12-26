package views

import (
	"hash/fnv"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

type fileViewerKey struct {
	errMsg    string
	activeKey string
	loaded    bool
	kind      string
	binary    bool
	readOnly  bool
	mdMode    int
	nonMdSize uint64
}

func nonMarkdownSig(f app.FileContentView) uint64 {
	if f.Kind == "markdown" {
		return 0
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(f.Content))
	_, _ = h.Write([]byte(f.DataBase64))
	return h.Sum64() ^ uint64(f.TotalBytes)
}

func (sh *WorkbenchShell) renderDirtyFileDialog() {
	insp := sh.state.Inspector
	var dirtyBtnHandled bool
	ui.AlertDialog(
		insp.DirtyDialogOpen,
		"存在未保存的 Markdown 改动",
		"当前文件尚有未保存改动，切换或关闭标签将丢弃修改。确认放弃？",
		ui.AlertButton{
			Label: "继续编辑",
			OnClick: func() {
				dirtyBtnHandled = true
				insp.PendingFileSwitch.Set("")
				insp.PendingCloseTab.Set("")
			},
		},
		ui.AlertButton{
			Label:       "放弃修改并切换",
			Destructive: true,
			OnClick: func() {
				dirtyBtnHandled = true
				insp.MdDirty.Set(false)
				sw := insp.PendingFileSwitch.Peek()
				cl := insp.PendingCloseTab.Peek()
				insp.PendingFileSwitch.Set("")
				insp.PendingCloseTab.Set("")
				if sw != "" {
					if rel, ok := strings.CutPrefix(sw, "repo:"); ok && !sh.hasOpenTab(sw) {
						sh.openFileByPath(rel, baseRepoName(rel))
					} else {
						sh.activateFileKey(sw)
					}
				} else if cl != "" {
					sh.closeFileKeyNow(cl)
				}
			},
		},
	)

	// Escape 被动关闭脏提示弹窗时清除挂起的切换/关闭目标，防止劫持下次确认。
	ui.Watch(insp.DirtyDialogOpen.Get, func(open, prev bool) {
		if open {
			dirtyBtnHandled = false
			return
		}
		if prev && !dirtyBtnHandled {
			insp.PendingFileSwitch.Set("")
			insp.PendingCloseTab.Set("")
		}
	})
}

func (sh *WorkbenchShell) hasOpenTab(key string) bool {
	for _, t := range sh.state.Inspector.OpenTabs.Peek() {
		if t.Scope+":"+t.Path == key {
			return true
		}
	}
	return false
}

func (sh *WorkbenchShell) openFileByPath(path, name string) {
	insp := sh.state.Inspector
	key := "repo:" + path
	tabs := insp.OpenTabs.Peek()
	exists := false
	for _, t := range tabs {
		if t.Scope+":"+t.Path == key {
			exists = true
			break
		}
	}
	if !exists {
		next := append(append([]OpenFileTab(nil), tabs...), OpenFileTab{Scope: "repo", Path: path, Name: name})
		insp.OpenTabs.Set(next)
	}
	sh.activateFileKey(key)
	if _, cached := insp.FileCache.Peek()[key]; !cached && sh.actions.OnOpenFile != nil {
		sh.actions.OnOpenFile(activeInspectorRepo(sh.state), path)
	}
}

func (sh *WorkbenchShell) requestSwitchFileTab(targetKey string) {
	insp := sh.state.Inspector
	if targetKey == insp.ActiveFileKey.Peek() {
		return
	}
	if insp.MdDirty.Peek() {
		insp.PendingCloseTab.Set("")
		insp.PendingFileSwitch.Set(targetKey)
		insp.DirtyDialogOpen.Set(true)
		return
	}
	sh.activateFileKey(targetKey)
}

func (sh *WorkbenchShell) activateFileKey(key string) {
	insp := sh.state.Inspector
	insp.FileError.Set("")
	insp.ActiveFileKey.Set(key)
	insp.SyncMarkdownForKey(key)
}

func (sh *WorkbenchShell) requestCloseFileTab(key string) {
	insp := sh.state.Inspector
	if key == insp.ActiveFileKey.Peek() && insp.MdDirty.Peek() {
		insp.PendingFileSwitch.Set("")
		insp.PendingCloseTab.Set(key)
		insp.DirtyDialogOpen.Set(true)
		return
	}
	sh.closeFileKeyNow(key)
}

func (sh *WorkbenchShell) closeFileKeyNow(key string) {
	insp := sh.state.Inspector
	tabs := insp.OpenTabs.Peek()
	var next []OpenFileTab
	for _, t := range tabs {
		if t.Scope+":"+t.Path != key {
			next = append(next, t)
		}
	}
	insp.OpenTabs.Set(next)
	if insp.ActiveFileKey.Peek() == key {
		if len(next) > 0 {
			last := next[len(next)-1]
			sh.activateFileKey(last.Scope + ":" + last.Path)
		} else {
			insp.FileError.Set("")
			insp.ActiveFileKey.Set("")
		}
	}
}
