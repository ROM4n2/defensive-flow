package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type namedIcon struct {
	name string
	svg  *ui.SVG
}

func parseStrokeIcon(inner string) *ui.SVG {
	return ui.MustParseSVG([]byte(
		`<svg viewBox="0 0 16 16" width="16" height="16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">` +
			inner +
			`</svg>`,
	))
}

var (
	iconSidebarCollapse = parseStrokeIcon(`<rect x="2" y="2.5" width="12" height="11" rx="2"/><line x1="6" y1="2.5" x2="6" y2="13.5"/><polyline points="10.5 6 8.5 8 10.5 10"/>`)
	iconSidebarExpand   = parseStrokeIcon(`<rect x="2" y="2.5" width="12" height="11" rx="2"/><line x1="6" y1="2.5" x2="6" y2="13.5"/><polyline points="9.5 6 11.5 8 9.5 10"/>`)
	iconPlus            = parseStrokeIcon(`<line x1="8" y1="3" x2="8" y2="13"/><line x1="3" y1="8" x2="13" y2="8"/>`)
	iconClose           = parseStrokeIcon(`<line x1="4" y1="4" x2="12" y2="12"/><line x1="12" y1="4" x2="4" y2="12"/>`)
	iconRefresh         = parseStrokeIcon(`<path d="M13 4.5A5.5 5.5 0 0 0 3.4 6"/><polyline points="13 2 13 5 10 5"/><path d="M3 11.5A5.5 5.5 0 0 0 12.6 10"/><polyline points="3 14 3 11 6 11"/>`)
	iconSearch          = parseStrokeIcon(`<circle cx="7" cy="7" r="4.5"/><line x1="10.5" y1="10.5" x2="13.5" y2="13.5"/>`)
	iconFolder          = parseStrokeIcon(`<path d="M2 4.5a1.5 1.5 0 0 1 1.5-1.5h3l1.5 1.5h4.5A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z"/>`)
	iconFolderOpen      = parseStrokeIcon(`<path d="M2 4.5a1.5 1.5 0 0 1 1.5-1.5h3l1.5 1.5h4A1.5 1.5 0 0 1 13.5 6v1"/><path d="M2 12l1.2-4.5a1 1 0 0 1 1-.75h9.3a1 1 0 0 1 .97 1.24L13.5 12a1 1 0 0 1-.97.75H2.8a.8.8 0 0 1-.8-.75z"/>`)
	iconFile            = parseStrokeIcon(`<path d="M4 2h5.5L13 5.5V13a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1z"/><polyline points="9.5 2 9.5 5.5 13 5.5"/>`)
	iconTerminal        = parseStrokeIcon(`<rect x="2" y="3" width="12" height="10" rx="1.5"/><polyline points="4.5 6.5 7 8.5 4.5 10.5"/><line x1="8.5" y1="10.5" x2="11.5" y2="10.5"/>`)
	iconAgents          = parseStrokeIcon(`<rect x="3" y="4.5" width="10" height="8" rx="2"/><line x1="8" y1="2" x2="8" y2="4.5"/><circle cx="6" cy="8.5" r="0.8"/><circle cx="10" cy="8.5" r="0.8"/>`)
	iconSettings        = parseStrokeIcon(`<circle cx="8" cy="8" r="2.2"/><path d="M8 2v1.5M8 12.5V14M2 8h1.5M12.5 8H14M3.8 3.8l1.1 1.1M11.1 11.1l1.1 1.1M12.2 3.8l-1.1 1.1M4.9 11.1l-1.1 1.1"/>`)
	iconCommand         = parseStrokeIcon(`<path d="M5.5 5.5V4a1.5 1.5 0 1 0-1.5 1.5h8A1.5 1.5 0 1 0 10.5 4v8a1.5 1.5 0 1 0 1.5-1.5h-8A1.5 1.5 0 1 0 5.5 12z"/>`)
	iconChevronRight    = parseStrokeIcon(`<polyline points="6 3.5 10.5 8 6 12.5"/>`)
	iconChevronDown     = parseStrokeIcon(`<polyline points="3.5 6 8 10.5 12.5 6"/>`)
	iconTrash           = parseStrokeIcon(`<polyline points="3 4.5 13 4.5"/><path d="M6 4.5V3h4v1.5"/><path d="M4.5 4.5l.6 8.5a1 1 0 0 0 1 .9h3.8a1 1 0 0 0 1-.9l.6-8.5"/>`)
	iconCheck           = parseStrokeIcon(`<polyline points="3.5 8.5 6.5 11.5 12.5 4.5"/>`)
	iconAlert           = parseStrokeIcon(`<path d="M8 2.5L14 13H2z"/><line x1="8" y1="6.5" x2="8" y2="9.5"/><circle cx="8" cy="11.3" r="0.6"/>`)
	iconSun             = parseStrokeIcon(`<circle cx="8" cy="8" r="2.8"/><line x1="8" y1="1.8" x2="8" y2="3.2"/><line x1="8" y1="12.8" x2="8" y2="14.2"/><line x1="1.8" y1="8" x2="3.2" y2="8"/><line x1="12.8" y1="8" x2="14.2" y2="8"/><line x1="3.6" y1="3.6" x2="4.6" y2="4.6"/><line x1="11.4" y1="11.4" x2="12.4" y2="12.4"/><line x1="12.4" y1="3.6" x2="11.4" y2="4.6"/><line x1="4.6" y1="11.4" x2="3.6" y2="12.4"/>`)
	iconMoon            = parseStrokeIcon(`<path d="M12.8 9.8A5.2 5.2 0 0 1 6.2 3.2a5.5 5.5 0 1 0 6.6 6.6z"/>`)
	iconMonitor         = parseStrokeIcon(`<rect x="2" y="2.5" width="12" height="8.5" rx="1.5"/><line x1="5.5" y1="13.5" x2="10.5" y2="13.5"/><line x1="8" y1="11" x2="8" y2="13.5"/>`)
	iconMaximize        = parseStrokeIcon(`<polyline points="9.5 2.5 13.5 2.5 13.5 6.5"/><polyline points="6.5 13.5 2.5 13.5 2.5 9.5"/><line x1="13.5" y1="2.5" x2="9" y2="7"/><line x1="2.5" y1="13.5" x2="7" y2="9"/>`)
	iconRestore         = parseStrokeIcon(`<polyline points="6.5 2.5 6.5 6.5 2.5 6.5"/><polyline points="9.5 13.5 9.5 9.5 13.5 9.5"/><line x1="2.5" y1="2.5" x2="6.5" y2="6.5"/><line x1="13.5" y1="13.5" x2="9.5" y2="9.5"/>`)
	iconCopy            = parseStrokeIcon(`<rect x="5.5" y="5.5" width="8" height="8" rx="1.5"/><path d="M3.5 10.5H3a1 1 0 0 1-1-1V3a1 1 0 0 1 1-1h6.5a1 1 0 0 1 1 1v.5"/>`)
	iconGitBranch       = parseStrokeIcon(`<circle cx="5" cy="4" r="1.5"/><circle cx="5" cy="12" r="1.5"/><circle cx="11.5" cy="6" r="1.5"/><line x1="5" y1="5.5" x2="5" y2="10.5"/><path d="M11.5 7.5c0 2.5-3 2.5-6.5 2.5"/>`)
	iconDiff            = parseStrokeIcon(`<rect x="2.5" y="2.5" width="11" height="11" rx="1.5"/><line x1="8" y1="4.8" x2="8" y2="8.8"/><line x1="6" y1="6.8" x2="10" y2="6.8"/><line x1="6" y1="11.2" x2="10" y2="11.2"/>`)
	iconSend            = parseStrokeIcon(`<line x1="2.5" y1="8" x2="13.5" y2="8"/><polyline points="9 3.5 13.5 8 9 12.5"/>`)
	iconStop            = parseStrokeIcon(`<rect x="4" y="4" width="8" height="8" rx="1"/>`)
	iconMic             = parseStrokeIcon(`<rect x="5.5" y="2" width="5" height="7.5" rx="2.5"/><path d="M3.5 7.5a4.5 4.5 0 0 0 9 0"/><line x1="8" y1="12" x2="8" y2="14.5"/><line x1="5.5" y1="14.5" x2="10.5" y2="14.5"/>`)
	iconArrowDown       = parseStrokeIcon(`<line x1="8" y1="3" x2="8" y2="13"/><polyline points="4 9 8 13 12 9"/>`)
	iconArrowUp         = parseStrokeIcon(`<line x1="8" y1="13" x2="8" y2="3"/><polyline points="4 7 8 3 12 7"/>`)
	iconArrowLeft       = parseStrokeIcon(`<line x1="13" y1="8" x2="3" y2="8"/><polyline points="7 4 3 8 7 12"/>`)
	iconArrowRight      = parseStrokeIcon(`<line x1="3" y1="8" x2="13" y2="8"/><polyline points="9 4 13 8 9 12"/>`)
	iconDownload        = parseStrokeIcon(`<line x1="8" y1="2.5" x2="8" y2="10.5"/><polyline points="4.5 7 8 10.5 11.5 7"/><path d="M2.5 11.5v1.5a1 1 0 0 0 1 1h9a1 1 0 0 0 1-1v-1.5"/>`)
	iconKeyboard        = parseStrokeIcon(`<rect x="1.5" y="4" width="13" height="8" rx="1.5"/><line x1="4" y1="7" x2="4.5" y2="7"/><line x1="7" y1="7" x2="7.5" y2="7"/><line x1="10" y1="7" x2="10.5" y2="7"/><line x1="12" y1="7" x2="12.2" y2="7"/><line x1="5" y1="9.5" x2="11" y2="9.5"/>`)
	iconEdit            = parseStrokeIcon(`<path d="M11.5 2.5l2 2-7.5 7.5-2.5.5.5-2.5z"/>`)
	iconPaperclip       = parseStrokeIcon(`<path d="M13 7.5l-5.2 5.2a3.2 3.2 0 0 1-4.5-4.5l5.6-5.6a2.1 2.1 0 0 1 3 3L6.3 11.2a1 1 0 0 1-1.4-1.4l4.8-4.8"/>`)
)

func allIcons() []namedIcon {
	return []namedIcon{
		{"sidebarCollapse", iconSidebarCollapse},
		{"sidebarExpand", iconSidebarExpand},
		{"plus", iconPlus},
		{"close", iconClose},
		{"refresh", iconRefresh},
		{"search", iconSearch},
		{"folder", iconFolder},
		{"folderOpen", iconFolderOpen},
		{"file", iconFile},
		{"terminal", iconTerminal},
		{"agents", iconAgents},
		{"settings", iconSettings},
		{"command", iconCommand},
		{"chevronRight", iconChevronRight},
		{"chevronDown", iconChevronDown},
		{"trash", iconTrash},
		{"check", iconCheck},
		{"alert", iconAlert},
		{"sun", iconSun},
		{"moon", iconMoon},
		{"monitor", iconMonitor},
		{"maximize", iconMaximize},
		{"restore", iconRestore},
		{"copy", iconCopy},
		{"gitBranch", iconGitBranch},
		{"diff", iconDiff},
		{"send", iconSend},
		{"stop", iconStop},
		{"mic", iconMic},
		{"arrowDown", iconArrowDown},
		{"arrowUp", iconArrowUp},
		{"arrowLeft", iconArrowLeft},
		{"arrowRight", iconArrowRight},
		{"download", iconDownload},
		{"keyboard", iconKeyboard},
		{"edit", iconEdit},
		{"paperclip", iconPaperclip},
	}
}

func iconButton(svg *ui.SVG, label string, onClick func(), extra ...s.Attr) ui.Element {
	attrs := make([]s.Attr, 0, 5+len(extra))
	attrs = append(attrs,
		s.Padding(5),
		s.Radius(6),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)),
		s.Cursor(s.CursorPointer),
	)
	attrs = append(attrs, extra...)
	return ui.ButtonBase().
		Label(label).
		Tooltip(label).
		OnClick(onClick).
		Style(attrs...).
		Children(func() {
			ui.Icon(svg).Style(s.Width(14), s.Height(14))
		})
}

func themeIconForMode(mode string, systemDark bool) *ui.SVG {
	_ = systemDark
	switch mode {
	case app.ThemeLight:
		return iconSun
	case app.ThemeDark:
		return iconMoon
	default:
		return iconMonitor
	}
}
