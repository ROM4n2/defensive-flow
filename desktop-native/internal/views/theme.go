package views

import (
	"math"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// SemanticPalette 定义跨浅色/深色主题自适应的语义色令牌。
type SemanticPalette struct {
	Accent, AccentSoft, AccentBorder                 s.Color
	Success, SuccessSoft                             s.Color
	Warning, WarningText, WarningSoft, WarningBorder s.Color
	Danger, DangerSoft, DangerBorder                 s.Color
	SidebarBg, CardBg, SubtleBg, HeaderBg            s.Color
	UserBubbleBg, ActiveBar                          s.Color
}

type themeCacheKey struct {
	dark, highContrast bool
	textScale          float32
}

var (
	themeCacheMu sync.Mutex
	themeCache   = make(map[themeCacheKey]*ui.Theme)

	// Semantic 为全部视图提供自动随主题切换的 18 组 LightDark 语义色。
	Semantic = buildSemanticLightDark()

	// 6 组提交图泳道色，包初始化一次构造，避免渲染闭包内动态分配 LightDark 对。
	themedGraphLaneColors = [6]s.Color{
		s.LightDark(s.Hex("#2563EB"), s.Hex("#60A5FA")),
		s.LightDark(s.Hex("#16A34A"), s.Hex("#4ADE80")),
		s.LightDark(s.Hex("#D97706"), s.Hex("#FBBF24")),
		s.LightDark(s.Hex("#9333EA"), s.Hex("#C084FC")),
		s.LightDark(s.Hex("#DC2626"), s.Hex("#F87171")),
		s.LightDark(s.Hex("#0891B2"), s.Hex("#22D3EE")),
	}

	shadowCardRaised = s.Shadow(s.BoxShadow{Y: 1, Blur: 3, Color: s.RGBA(0, 0, 0, 0.08)}, s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.06)})
	shadowComposer   = s.Shadow(s.BoxShadow{Y: 2, Blur: 6, Color: s.RGBA(0, 0, 0, 0.05)}, s.BoxShadow{Y: 6, Blur: 18, Color: s.RGBA(0, 0, 0, 0.04)})
	shadowModal      = s.Shadow(s.BoxShadow{Y: 4, Blur: 12, Color: s.RGBA(0, 0, 0, 0.14)}, s.BoxShadow{Y: 14, Blur: 36, Color: s.RGBA(0, 0, 0, 0.18)})

	stylePanelHeader   = s.Of(s.Background(Semantic.HeaderBg), s.BorderWidth(0, 0, 1, 0), s.BorderColor(s.Palette.Border))
	styleSidebarShell  = s.Of(s.Background(Semantic.SidebarBg), s.BorderWidth(0, 1, 0, 0), s.BorderColor(s.Palette.Border))
	styleCard          = s.Of(s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10))
	styleCardRaised    = s.Of(styleCard, shadowCardRaised)
	styleComposerDock  = s.Of(s.Background(Semantic.CardBg), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(16), shadowComposer)
	styleModalPanel    = s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(12), shadowModal)
	styleRowHover      = s.Of(s.Radius(6), s.Hover(s.Background(s.Palette.SurfaceHover)))
	styleGhostBtn      = s.Of(s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)), s.Pressed(s.Background(s.Palette.SurfacePressed)))
	styleGroupActions  = s.Of(s.Opacity(0), s.GroupHover(s.Opacity(1)), s.GroupFocusWithin(s.Opacity(1)))
	stylePrimaryBtn    = s.Of(s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.AccentHover)), s.Pressed(s.Background(s.Palette.AccentPressed)))
	styleSoftAccentBtn = s.Of(s.Background(Semantic.AccentSoft), s.TextColor(Semantic.Accent), s.BorderWidth(1), s.BorderColor(Semantic.AccentBorder), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
	styleSoftDangerBtn = s.Of(s.Background(Semantic.DangerSoft), s.TextColor(Semantic.Danger), s.BorderWidth(1), s.BorderColor(Semantic.DangerBorder), s.Radius(6), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfaceHover)))
	styleKeycap        = s.Of(s.Padding(1, 6), s.Radius(4), s.FontSize(10), s.Background(Semantic.SubtleBg), s.TextColor(s.Palette.TextMuted), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
)

// CrispLightTheme 返回定制浅色工作台主题（Calm Studio Light）。
func CrispLightTheme() *ui.Theme {
	t := ui.LightTheme()
	t.Dark = false
	t.Background, t.Surface = s.Hex("#FFFFFF"), s.Hex("#FFFFFF")
	t.SurfaceHover, t.SurfacePressed = s.Hex("#F4F4F2"), s.Hex("#EAEAE5")
	t.Border, t.BorderStrong = s.Hex("#E8E8E4"), s.Hex("#D4D4CE")
	t.Text, t.TextMuted = s.Hex("#18181B"), s.Hex("#71717A")
	t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#0F766E"), s.Hex("#0D9488"), s.Hex("#115E59")
	t.AccentText, t.InactiveAccent = s.Hex("#FFFFFF"), s.Hex("#71717A")
	t.Success, t.Warning, t.Danger = s.Hex("#15803D"), s.Hex("#B45309"), s.Hex("#DC2626")
	t.Selection, t.Focus = s.RGBA(15, 118, 110, 0.16), s.RGBA(15, 118, 110, 0.42)
	t.Radius, t.Spacing = 7, 4
	t.FocusRingWidth, t.FocusRingOffset = 2, 1
	t.MenuHighlight, t.MenuHighlightText = t.SurfaceHover, t.Text
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8, ThumbWidth: 5, Radius: 3, MinLength: 28,
		Thumb:  s.RGBA(24, 24, 27, 0.18),
		Hover:  s.RGBA(24, 24, 27, 0.34),
		Active: s.RGBA(24, 24, 27, 0.48),
	}
	return t
}

// SlateDarkTheme 返回定制深色工作台主题（Calm Studio Dark）。
func SlateDarkTheme() *ui.Theme {
	t := ui.DarkTheme()
	t.Dark = true
	t.Background, t.Surface = s.Hex("#131417"), s.Hex("#191B20")
	t.SurfaceHover, t.SurfacePressed = s.Hex("#22252D"), s.Hex("#2B2F3A")
	t.Border, t.BorderStrong = s.Hex("#262932"), s.Hex("#343846")
	t.Text, t.TextMuted = s.Hex("#F4F4F5"), s.Hex("#8E95A4")
	t.Accent, t.AccentHover, t.AccentPressed = s.Hex("#2DD4BF"), s.Hex("#5EEAD4"), s.Hex("#14B8A6")
	t.AccentText, t.InactiveAccent = s.Hex("#042F2E"), s.Hex("#64748B")
	t.Success, t.Warning, t.Danger = s.Hex("#4ADE80"), s.Hex("#FBBF24"), s.Hex("#F87171")
	t.Selection, t.Focus = s.RGBA(45, 212, 191, 0.22), s.RGBA(45, 212, 191, 0.50)
	t.Radius, t.Spacing = 7, 4
	t.FocusRingWidth, t.FocusRingOffset = 2, 1
	t.MenuHighlight, t.MenuHighlightText = t.SurfaceHover, t.Text
	t.ScrollbarStyle = ui.ScrollbarStyle{
		TrackWidth: 8, ThumbWidth: 5, Radius: 3, MinLength: 28,
		Thumb:  s.RGBA(244, 244, 245, 0.16),
		Hover:  s.RGBA(244, 244, 245, 0.30),
		Active: s.RGBA(244, 244, 245, 0.44),
	}
	return t
}

// BuildChatMarkdownTheme 返回与 Calm Studio 配色匹配的 Markdown 排版主题（跟随浅/深外观切换）。
func BuildChatMarkdownTheme() *markdown.Theme {
	return &markdown.Theme{
		FontSize:            13.5,
		LineHeight:          1.6,
		CodeLineHeight:      1.45,
		StrongWeight:        s.Semibold,
		Link:                Semantic.Accent,
		CodeSize:            0.875,
		InlineCodeSize:      0.88,
		InlineCodePadding:   0.25,
		CodeBackground:      Semantic.SubtleBg,
		BlockSpacing:        0.7,
		ItemSpacing:         0.25,
		QuoteBar:            Semantic.AccentBorder,
		QuoteBarWidth:       3,
		QuoteText:           s.Palette.TextMuted,
		CodeBlockBackground: Semantic.SubtleBg,
		CodeBlockBorder:     s.Palette.Border,
		CodeBlockRadius:     10,
		CodeBlockPadding:    0.85,
		TableBorder:         s.Palette.Border,
		TableHeader:         Semantic.SubtleBg,
	}
}

// IsDarkMode 根据用户主题模式与系统深浅偏好计算当前是否处于深色模式。
func IsDarkMode(mode string, systemDark bool) bool {
	switch mode {
	case app.ThemeLight:
		return false
	case app.ThemeDark:
		return true
	default:
		return systemDark
	}
}

// NextThemeMode 按 system -> light -> dark -> system 顺序循环切换主题模式。
func NextThemeMode(mode string) string {
	switch mode {
	case app.ThemeLight:
		return app.ThemeDark
	case app.ThemeDark:
		return app.ThemeSystem
	default:
		return app.ThemeLight
	}
}

// ThemeModeLabel 返回主题模式的中文展示名称。
func ThemeModeLabel(mode string) string {
	switch mode {
	case app.ThemeLight:
		return "浅色"
	case app.ThemeDark:
		return "深色"
	default:
		return "跟随系统"
	}
}

// BuildTheme 按主题模式与系统辅助设置构造并缓存 *ui.Theme 指针，避免 ui.Themed 无效重绘。
func BuildTheme(mode string, systemDark bool, prefs ui.Preferences) *ui.Theme {
	dark := IsDarkMode(mode, systemDark)
	scale := prefs.TextScale
	if math.IsNaN(float64(scale)) || scale < 0 {
		scale = 0
	}
	key := themeCacheKey{dark: dark, highContrast: prefs.HighContrast, textScale: scale}

	themeCacheMu.Lock()
	defer themeCacheMu.Unlock()
	if cached, ok := themeCache[key]; ok {
		return cached
	}

	base := CrispLightTheme()
	if dark {
		base = SlateDarkTheme()
	}
	p := prefs
	p.Accent = s.Color{}
	p.TextScale = scale
	built := base.WithPreferences(p)
	themeCache[key] = built
	return built
}

func semanticPalette(dark bool) SemanticPalette {
	if dark {
		return SemanticPalette{
			Accent: s.Hex("#2DD4BF"), AccentSoft: s.RGBA(45, 212, 191, 0.14), AccentBorder: s.RGBA(45, 212, 191, 0.28),
			Success: s.Hex("#4ADE80"), SuccessSoft: s.RGBA(74, 222, 128, 0.14),
			Warning: s.Hex("#FBBF24"), WarningText: s.Hex("#FBBF24"), WarningSoft: s.RGBA(251, 191, 36, 0.14), WarningBorder: s.RGBA(251, 191, 36, 0.30),
			Danger: s.Hex("#F87171"), DangerSoft: s.RGBA(248, 113, 113, 0.14), DangerBorder: s.RGBA(248, 113, 113, 0.30),
			SidebarBg: s.Hex("#0E0F12"), CardBg: s.Hex("#191B20"), SubtleBg: s.Hex("#1F2229"), HeaderBg: s.Hex("#131417"),
			UserBubbleBg: s.Hex("#1E2427"), ActiveBar: s.Hex("#2DD4BF"),
		}
	}
	return SemanticPalette{
		Accent: s.Hex("#0F766E"), AccentSoft: s.RGBA(15, 118, 110, 0.10), AccentBorder: s.RGBA(15, 118, 110, 0.24),
		Success: s.Hex("#15803D"), SuccessSoft: s.RGBA(21, 128, 61, 0.10),
		Warning: s.Hex("#D97706"), WarningText: s.Hex("#B45309"), WarningSoft: s.RGBA(217, 119, 6, 0.11), WarningBorder: s.RGBA(217, 119, 6, 0.26),
		Danger: s.Hex("#DC2626"), DangerSoft: s.RGBA(220, 38, 38, 0.10), DangerBorder: s.RGBA(220, 38, 38, 0.24),
		SidebarBg: s.Hex("#F7F7F5"), CardBg: s.Hex("#FFFFFF"), SubtleBg: s.Hex("#F4F4F2"), HeaderBg: s.Hex("#FFFFFF"),
		UserBubbleBg: s.Hex("#F1F5F4"), ActiveBar: s.Hex("#0F766E"),
	}
}

func buildSemanticLightDark() SemanticPalette {
	l, d := semanticPalette(false), semanticPalette(true)
	return SemanticPalette{
		Accent: s.LightDark(l.Accent, d.Accent), AccentSoft: s.LightDark(l.AccentSoft, d.AccentSoft), AccentBorder: s.LightDark(l.AccentBorder, d.AccentBorder),
		Success: s.LightDark(l.Success, d.Success), SuccessSoft: s.LightDark(l.SuccessSoft, d.SuccessSoft),
		Warning: s.LightDark(l.Warning, d.Warning), WarningText: s.LightDark(l.WarningText, d.WarningText), WarningSoft: s.LightDark(l.WarningSoft, d.WarningSoft), WarningBorder: s.LightDark(l.WarningBorder, d.WarningBorder),
		Danger: s.LightDark(l.Danger, d.Danger), DangerSoft: s.LightDark(l.DangerSoft, d.DangerSoft), DangerBorder: s.LightDark(l.DangerBorder, d.DangerBorder),
		SidebarBg: s.LightDark(l.SidebarBg, d.SidebarBg), CardBg: s.LightDark(l.CardBg, d.CardBg), SubtleBg: s.LightDark(l.SubtleBg, d.SubtleBg), HeaderBg: s.LightDark(l.HeaderBg, d.HeaderBg),
		UserBubbleBg: s.LightDark(l.UserBubbleBg, d.UserBubbleBg), ActiveBar: s.LightDark(l.ActiveBar, d.ActiveBar),
	}
}

// GraphLaneColor 返回指定 Git 提交图泳道索引对应的自适应颜色。
func GraphLaneColor(lane int) s.Color {
	if lane < 0 {
		lane = 0
	}
	return themedGraphLaneColors[lane%len(themedGraphLaneColors)]
}
