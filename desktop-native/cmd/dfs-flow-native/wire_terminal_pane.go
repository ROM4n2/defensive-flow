package main

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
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
	term *terminal.Terminal
}

func (p *mygoTerminalPane) Render() {
	if p == nil || p.term == nil {
		return
	}
	terminal.View(p.term).Style(s.Width(s.Fill), s.Height(s.Fill)).Focus()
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
