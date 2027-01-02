package main

import (
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type terminalPaneConfig struct {
	Dir               string
	OnExit            func(code int)
	OnSelectionChange func(hasSel bool)
	OnOpenLink        func(link string) bool
	OnToggleDrawer    func()
}

type mygoTerminalPane struct {
	term         *terminal.Terminal
	pendingFocus atomic.Bool
}

type focusableTerminalPane interface {
	RequestFocus()
}

func (p *mygoTerminalPane) RequestFocus() {
	if p != nil {
		p.pendingFocus.Store(true)
	}
}

func requestTerminalFocus(pane views.TerminalPane) {
	if fp, ok := pane.(focusableTerminalPane); ok {
		fp.RequestFocus()
	}
}

func (p *mygoTerminalPane) Render() {
	if p == nil || p.term == nil {
		return
	}
	el := terminal.View(p.term).Style(s.Width(s.Fill), s.Height(s.Fill))
	if p.pendingFocus.Swap(false) {
		el.Focus()
	}
}

func (p *mygoTerminalPane) SelectedText() string {
	if p == nil || p.term == nil {
		return ""
	}
	return p.term.Selection().Text
}

func (p *mygoTerminalPane) ClearScreen() {
	if p == nil || p.term == nil {
		return
	}
	p.term.ClearScreen()
}

func (p *mygoTerminalPane) Close() error {
	if p == nil || p.term == nil {
		return nil
	}
	return p.term.Close()
}

func defaultNewTerminalPane(cfg terminalPaneConfig) (views.TerminalPane, error) {
	term, err := terminal.New(terminal.Options{
		Dir:    cfg.Dir,
		OnExit: cfg.OnExit,
		OnSelectionChange: func(sel terminal.SelectionState) {
			if cfg.OnSelectionChange != nil {
				cfg.OnSelectionChange(sel.Selected)
			}
		},
		OpenLink: cfg.OnOpenLink,
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			if mods == ui.Cmd && key == ui.KeyBackquote && cfg.OnToggleDrawer != nil {
				cfg.OnToggleDrawer()
				return true
			}
			return false
		},
	})
	if err != nil {
		return nil, err
	}
	return &mygoTerminalPane{term: term}, nil
}

func defaultNewConnTerminalPane(conn app.InteractiveViewerConn, onToggleDrawer func()) (views.TerminalPane, error) {
	term, err := terminal.New(terminal.Options{
		Conn: conn,
		OnKey: func(mods ui.Modifiers, key ui.Key) bool {
			if mods == ui.Cmd && key == ui.KeyBackquote && onToggleDrawer != nil {
				onToggleDrawer()
				return true
			}
			return false
		},
	})
	if err != nil {
		return nil, err
	}
	return &mygoTerminalPane{term: term}, nil
}

func sameDirPath(a, b string) bool {
	ca := filepath.Clean(strings.TrimSpace(a))
	cb := filepath.Clean(strings.TrimSpace(b))
	if ca == "" || cb == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// resolveTerminalLinkRepoPath 复用 L3 controller.ResolveRepoFileLink 解析终端点击的仓库内文件路径。
func resolveTerminalLinkRepoPath(link, termDir, repoRoot string) (string, bool) {
	rel, _, ok := controller.ResolveRepoFileLink(link, termDir, repoRoot)
	return rel, ok
}

// resolveTerminalLinkRepoPathWithLine 解析终端点击的仓库内文件路径与行号（1-based，无行号时为 0）。
func resolveTerminalLinkRepoPathWithLine(link, termDir, repoRoot string) (string, int, bool) {
	return controller.ResolveRepoFileLink(link, termDir, repoRoot)
}

func (w *runtimeWiring) revealTerminalPane(focus bool) {
	term := w.st.Terminal
	term.Collapsed.Set(false)
	if workflow.NormalizeTerminalDock(term.DockMode.Peek()) == workflow.TerminalDockRight {
		insp := w.st.Inspector
		insp.TabsState().SetTerminalVisible(insp, true)
		insp.SetTabID(views.InspectorTabTerminal)
		insp.Collapsed.Set(false)
	}
	if focus {
		w.focusActiveTerminalPane()
	}
}

func (w *runtimeWiring) focusActiveTerminalPane() {
	if tab, ok := w.st.Terminal.ActiveTab(); ok {
		requestTerminalFocus(tab.Pane)
	}
}

func (w *runtimeWiring) setTerminalDock(dock string) {
	next := workflow.NormalizeTerminalDock(dock)
	term, insp := w.st.Terminal, w.st.Inspector
	if next == workflow.NormalizeTerminalDock(term.DockMode.Peek()) {
		return
	}
	wasOpen := !term.Collapsed.Peek()
	term.DockMode.Set(next)
	ts := insp.TabsState()
	if next == workflow.TerminalDockRight {
		if wasOpen || len(term.Tabs.Peek()) > 0 {
			ts.SetTerminalVisible(insp, true)
		}
		if wasOpen {
			insp.SetTabID(views.InspectorTabTerminal)
			insp.Collapsed.Set(false)
		}
	} else {
		ts.SetTerminalVisible(insp, false)
		if insp.TabID() == views.InspectorTabTerminal {
			insp.SetTabID(ts.FallbackTab())
		}
	}
	w.persistLayoutAsync()
}
