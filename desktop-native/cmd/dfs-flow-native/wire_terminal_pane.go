package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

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

func stripLineColSuffix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	for range 2 {
		idx := strings.LastIndexByte(trimmed, ':')
		if idx <= 0 {
			break
		}
		// 保留 Windows 盘符冒号（如 D:\a.go）。
		if idx == 1 && ((trimmed[0] >= 'A' && trimmed[0] <= 'Z') || (trimmed[0] >= 'a' && trimmed[0] <= 'z')) {
			break
		}
		tail := trimmed[idx+1:]
		if tail == "" {
			break
		}
		if _, err := strconv.Atoi(tail); err != nil {
			break
		}
		trimmed = trimmed[:idx]
	}
	return trimmed
}

// resolveTerminalLinkRepoPath 将终端点击的文件路径解析为当前仓库内的相对路径（POSIX 斜杠）。
// URL（http/https/mailto）及仓库外路径返回 ok=false，由终端/系统按默认行为处理。
func resolveTerminalLinkRepoPath(link, termDir, repoRoot string) (string, bool) {
	raw := strings.TrimSpace(link)
	if raw == "" || strings.TrimSpace(repoRoot) == "" {
		return "", false
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "mailto:") {
		return "", false
	}
	pathPart := stripLineColSuffix(raw)
	if pathPart == "" {
		return "", false
	}
	candidate := pathPart
	if !filepath.IsAbs(candidate) {
		base := strings.TrimSpace(termDir)
		if base == "" {
			base = repoRoot
		}
		candidate = filepath.Join(base, candidate)
	}
	candidate = filepath.Clean(candidate)
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() {
		return "", false
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", false
	}
	absCand, err := filepath.Abs(candidate)
	if err != nil {
		return "", false
	}
	rel, err := filepath.Rel(absRepo, absCand)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
