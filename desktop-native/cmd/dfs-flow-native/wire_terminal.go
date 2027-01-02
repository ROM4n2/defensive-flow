package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (w *runtimeWiring) preferredTerminalDir() (dir, label string) {
	if sv := w.st.ActiveSession.Peek(); sv != nil {
		lane := w.st.ActiveLane.Peek()
		if lane != "" && lane != "main" {
			if tv, ok := w.st.TributaryViews.Peek()[lane]; ok && tv.Tributary.WorktreePath != "" {
				return tv.Tributary.WorktreePath, tv.Tributary.Title
			}
			for _, sum := range sv.Tributaries {
				if sum.ID == lane && sum.WorktreePath != "" {
					return sum.WorktreePath, sum.Title
				}
			}
		}
		if sv.Session.Repo != "" {
			return sv.Session.Repo, sv.Session.RepoName
		}
	}
	repo := w.activeRepo()
	if repo == "" {
		return "", ""
	}
	return repo, filepath.Base(repo)
}

func (w *runtimeWiring) terminalActions() views.TerminalActions {
	return views.TerminalActions{
		OnToggleTerminalDrawer: func() {
			w.toggleTerminalDrawer()
		},
		OnSetTerminalDock: func(dock string) {
			w.setTerminalDock(dock)
		},
		OnOpenEmbeddedTerminal: func(dir, label string) {
			w.openEmbeddedTerminal(dir, label)
		},
		OnSelectTerminalTab: func(tabID string) {
			w.st.Terminal.ActiveTabID.Set(tabID)
			w.focusActiveTerminalPane()
		},
		OnCloseTerminalTab: func(tabID string) {
			w.closeTerminalTab(tabID)
		},
		OnClearTerminal: func(tabID string) {
			for _, t := range w.st.Terminal.Tabs.Peek() {
				if t.ID == tabID && t.Pane != nil {
					t.Pane.ClearScreen()
					return
				}
			}
		},
		OnQuoteTerminalSelection: func(tabID string) {
			w.quoteTerminalSelection(tabID)
		},
		OnTakeOverInteractive: func(termID string) {
			w.takeOverInteractiveTerminal(termID)
		},
		OnHandBackInteractive: func(termID string) {
			w.handBackInteractiveTerminal(termID)
		},
		OnCancelInteractive: func(termID string) {
			w.cancelInteractiveTerminal(termID)
		},
		OnStartInteractiveCommand: func(dir, rawCmd string) {
			w.startInteractiveCommandAsync(dir, rawCmd)
		},
	}
}

func (w *runtimeWiring) toggleTerminalDrawer() {
	term, insp := w.st.Terminal, w.st.Inspector
	if workflow.NormalizeTerminalDock(term.DockMode.Peek()) == workflow.TerminalDockRight {
		visible := !term.Collapsed.Peek() && !insp.Collapsed.Peek() && insp.TabID() == views.InspectorTabTerminal
		if visible {
			term.Collapsed.Set(true)
			insp.SetTabID(insp.TabsState().FallbackTab())
			return
		}
	} else if !term.Collapsed.Peek() {
		term.Collapsed.Set(true)
		return
	}
	if len(term.Tabs.Peek()) == 0 {
		dir, label := w.preferredTerminalDir()
		if dir != "" {
			w.openEmbeddedTerminal(dir, label)
			return
		}
	}
	w.revealTerminalPane(true)
}

func (w *runtimeWiring) openEmbeddedTerminal(dir, label string) {
	targetDir := strings.TrimSpace(dir)
	if targetDir == "" {
		targetDir, label = w.preferredTerminalDir()
	}
	if targetDir == "" {
		w.st.Terminal.Error.Set("请先选择项目仓库或工作树目录")
		w.revealTerminalPane(false)
		return
	}
	info, err := os.Stat(targetDir)
	if err != nil || !info.IsDir() {
		w.st.Terminal.Error.Set("终端目录不可访问：" + filepath.Base(targetDir))
		w.revealTerminalPane(false)
		return
	}
	// 若同目录已有存活未退出的终端标签，直接切到该标签。
	for _, t := range w.st.Terminal.Tabs.Peek() {
		if !t.Exited && sameDirPath(t.Dir, targetDir) {
			w.st.Terminal.Error.Set("")
			w.st.Terminal.ActiveTabID.Set(t.ID)
			w.revealTerminalPane(true)
			return
		}
	}

	tabID := fmt.Sprintf("term-%d", w.termSeq.Add(1))
	tabLabel := strings.TrimSpace(label)
	if tabLabel == "" {
		tabLabel = filepath.Base(targetDir)
	}
	factory := w.newTermPaneFn
	if factory == nil {
		factory = defaultNewTerminalPane
	}
	pane, err := factory(terminalPaneConfig{
		Dir: targetDir,
		OnExit: func(code int) {
			w.post(func() {
				w.updateTerminalTab(tabID, func(t *views.TerminalTab) {
					t.Exited = true
					t.ExitCode = code
				})
			})
		},
		OnSelectionChange: func(hasSel bool) {
			w.post(func() {
				w.updateTerminalTab(tabID, func(t *views.TerminalTab) {
					t.HasSelection = hasSel
				})
			})
		},
		OnOpenLink: func(link string) bool {
			rel, line, ok := resolveTerminalLinkRepoPathWithLine(link, targetDir, w.activeRepo())
			if !ok {
				return false
			}
			w.post(func() { w.openRepoFileAtLine(rel, line) })
			return true
		},
		OnToggleDrawer: func() {
			w.post(func() { w.toggleTerminalDrawer() })
		},
	})
	if err != nil {
		w.st.Terminal.Error.Set("启动内置终端失败：" + err.Error())
		w.revealTerminalPane(false)
		return
	}

	requestTerminalFocus(pane)
	w.termMu.Lock()
	tabs := slices.Clone(w.st.Terminal.Tabs.Peek())
	tabs = append(tabs, views.TerminalTab{
		ID:    tabID,
		Label: tabLabel,
		Dir:   targetDir,
		Pane:  pane,
	})
	w.st.Terminal.Tabs.Set(tabs)
	w.st.Terminal.ActiveTabID.Set(tabID)
	w.st.Terminal.Error.Set("")
	w.termMu.Unlock()
	w.revealTerminalPane(false)
}

func (w *runtimeWiring) updateTerminalTab(tabID string, fn func(t *views.TerminalTab)) {
	w.termMu.Lock()
	defer w.termMu.Unlock()
	tabs := slices.Clone(w.st.Terminal.Tabs.Peek())
	changed := false
	for i := range tabs {
		if tabs[i].ID == tabID {
			fn(&tabs[i])
			changed = true
			break
		}
	}
	if changed {
		w.st.Terminal.Tabs.Set(tabs)
	}
}

func (w *runtimeWiring) closeTerminalTab(tabID string) {
	w.termMu.Lock()
	tabs := slices.Clone(w.st.Terminal.Tabs.Peek())
	idx := -1
	var pane views.TerminalPane
	for i, t := range tabs {
		if t.ID == tabID {
			idx = i
			pane = t.Pane
			break
		}
	}
	if idx < 0 {
		w.termMu.Unlock()
		return
	}
	tabs = slices.Delete(tabs, idx, idx+1)
	w.st.Terminal.Tabs.Set(tabs)
	becameEmpty := len(tabs) == 0
	if becameEmpty {
		w.st.Terminal.ActiveTabID.Set("")
		w.st.Terminal.Collapsed.Set(true)
	} else if w.st.Terminal.ActiveTabID.Peek() == tabID {
		nextIdx := min(idx, len(tabs)-1)
		w.st.Terminal.ActiveTabID.Set(tabs[nextIdx].ID)
	}
	var unsub func()
	if w.termUnsubs != nil {
		unsub = w.termUnsubs[tabID]
		delete(w.termUnsubs, tabID)
	}
	w.termMu.Unlock()
	if becameEmpty {
		w.st.Inspector.TabsState().SetTerminalVisible(w.st.Inspector, false)
	}
	if unsub != nil {
		unsub()
	}
	if pane != nil {
		_ = pane.Close()
	}
}

func (w *runtimeWiring) quoteTerminalSelection(tabID string) {
	var target views.TerminalTab
	found := false
	for _, t := range w.st.Terminal.Tabs.Peek() {
		if t.ID == tabID {
			target = t
			found = true
			break
		}
	}
	if !found || target.Pane == nil {
		return
	}
	raw := strings.TrimSpace(target.Pane.SelectedText())
	if raw == "" {
		w.st.StatusNotice.Set("请先在终端中拖拽选中要引用的文本")
		return
	}
	snippet, truncated := controller.TruncateQuoteSnippet(raw)
	seq := w.termQuoteSeq.Add(1)
	w.appendQuoteToCurrentLane(controller.EvidenceQuote{
		ID:        fmt.Sprintf("term:%s:%d", target.ID, seq),
		Source:    controller.QuoteSourceTerminal,
		Label:     target.Label,
		Snippet:   snippet,
		Truncated: truncated,
	})
}

func (w *runtimeWiring) closeAllTerminals() {
	w.termMu.Lock()
	tabs := w.st.Terminal.Tabs.Peek()
	panes := make([]views.TerminalPane, 0, len(tabs))
	for _, t := range tabs {
		if t.Pane != nil {
			panes = append(panes, t.Pane)
		}
	}
	var unsubs []func()
	for _, fn := range w.termUnsubs {
		if fn != nil {
			unsubs = append(unsubs, fn)
		}
	}
	w.termUnsubs = nil
	w.st.Terminal.Tabs.Set([]views.TerminalTab{})
	w.st.Terminal.ActiveTabID.Set("")
	w.termMu.Unlock()
	for _, fn := range unsubs {
		fn()
	}
	for _, p := range panes {
		_ = p.Close()
	}
}
