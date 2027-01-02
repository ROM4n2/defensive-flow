package workflow

import "strings"

const (
	// DefaultWindowWidth / DefaultWindowHeight 定义工作台默认初始窗口尺寸。
	DefaultWindowWidth  = 1320
	DefaultWindowHeight = 860
	// MinWindowWidth / MinWindowHeight 定义工作台最小安全尺寸。
	MinWindowWidth  = 980
	MinWindowHeight = 680
	// MaxWindowWidth / MaxWindowHeight 限制异常配置导致的超大窗口。
	MaxWindowWidth  = 3840
	MaxWindowHeight = 2160
	// DefaultSidebarWidth / MinSidebarWidth / MaxSidebarWidth 定义左栏宽度安全边界。
	DefaultSidebarWidth float32 = 264
	MinSidebarWidth     float32 = 210
	MaxSidebarWidth     float32 = 360
	// DefaultFontScale / MinFontScale / MaxFontScale 定义全局字号缩放安全边界。
	DefaultFontScale float32 = 1.0
	MinFontScale     float32 = 0.85
	MaxFontScale     float32 = 1.40
	// TerminalDockBottom / TerminalDockRight 定义内置终端默认停靠位置。
	TerminalDockBottom = "bottom"
	TerminalDockRight  = "right"
)

// WindowLayoutConfig 记录可安全持久化的工作台窗口几何、分栏状态与上次打开的上下文。
type WindowLayoutConfig struct {
	Width              int     `json:"width,omitempty"`
	Height             int     `json:"height,omitempty"`
	X                  int     `json:"x,omitempty"`
	Y                  int     `json:"y,omitempty"`
	HasPos             bool    `json:"has_pos,omitempty"`
	Maximized          bool    `json:"maximized,omitempty"`
	LeftCollapsed      bool    `json:"left_collapsed,omitempty"`
	SidebarWidth       float32 `json:"sidebar_width,omitempty"`
	InspectorCollapsed bool    `json:"inspector_collapsed,omitempty"`
	TerminalDock       string  `json:"terminal_dock,omitempty"`
	FontScale          float32 `json:"font_scale,omitempty"`
	LastRepo           string  `json:"last_repo,omitempty"`
	LastSessionID      string  `json:"last_session_id,omitempty"`
}

// NormalizeTerminalDock 将终端停靠位置归一化为 "bottom" 或 "right"（空值或非法值回退为 "bottom"）。
func NormalizeTerminalDock(dock string) string {
	if strings.TrimSpace(dock) == TerminalDockRight {
		return TerminalDockRight
	}
	return TerminalDockBottom
}

// ClampFontScale 将字号缩放系数夹紧到安全范围 [0.85, 1.40]；未设置或非正值回退为 1.0。
func ClampFontScale(scale float32) float32 {
	if scale <= 0 || scale != scale {
		return DefaultFontScale
	}
	return max(MinFontScale, min(MaxFontScale, scale))
}

// NormalizeWindowLayout 对窗口布局配置施加默认填充与安全夹紧，防止离屏或损坏配置。
func NormalizeWindowLayout(in WindowLayoutConfig) WindowLayoutConfig {
	out := in
	if out.Width <= 0 {
		out.Width = DefaultWindowWidth
	} else {
		out.Width = max(MinWindowWidth, min(MaxWindowWidth, out.Width))
	}
	if out.Height <= 0 {
		out.Height = DefaultWindowHeight
	} else {
		out.Height = max(MinWindowHeight, min(MaxWindowHeight, out.Height))
	}
	if out.HasPos {
		if out.X < -4000 || out.X > 16000 || out.Y < -4000 || out.Y > 16000 {
			out.HasPos = false
			out.X = 0
			out.Y = 0
		}
	} else {
		out.X = 0
		out.Y = 0
	}
	if out.SidebarWidth <= 0 {
		out.SidebarWidth = DefaultSidebarWidth
	} else {
		out.SidebarWidth = max(MinSidebarWidth, min(MaxSidebarWidth, out.SidebarWidth))
	}
	out.TerminalDock = NormalizeTerminalDock(out.TerminalDock)
	out.FontScale = ClampFontScale(out.FontScale)
	out.LastRepo = strings.TrimSpace(out.LastRepo)
	out.LastSessionID = strings.TrimSpace(out.LastSessionID)
	return out
}
