package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestM5IconsCatalogIntegrity(t *testing.T) {
	icons := allIcons()
	if len(icons) < 24 {
		t.Fatalf("expected at least 24 icons in catalog, got %d", len(icons))
	}
	seen := make(map[string]bool, len(icons))
	for _, ic := range icons {
		if ic.svg == nil {
			t.Fatalf("icon %q is nil", ic.name)
		}
		if seen[ic.name] {
			t.Fatalf("duplicate icon name %q", ic.name)
		}
		seen[ic.name] = true
		w, h := ic.svg.Size()
		if w != 16 || h != 16 {
			t.Fatalf("icon %q Size() = (%v, %v), want (16, 16)", ic.name, w, h)
		}
		if unsup := ic.svg.Unsupported(); len(unsup) != 0 {
			t.Fatalf("icon %q has unsupported SVG elements: %v", ic.name, unsup)
		}
	}

	if got := themeIconForMode(app.ThemeLight, true); got != iconSun {
		t.Fatalf("expected iconSun for light mode")
	}
	if got := themeIconForMode(app.ThemeDark, false); got != iconMoon {
		t.Fatalf("expected iconMoon for dark mode")
	}
	if got := themeIconForMode(app.ThemeSystem, true); got != iconMonitor {
		t.Fatalf("expected iconMonitor for system mode")
	}
}

func TestM5ThemeHelpersAndBuildThemeMemoization(t *testing.T) {
	cycleCases := []struct{ in, next, label string }{
		{app.ThemeSystem, app.ThemeLight, "跟随系统"},
		{app.ThemeLight, app.ThemeDark, "浅色"},
		{app.ThemeDark, app.ThemeSystem, "深色"},
		{"", app.ThemeLight, "跟随系统"},
	}
	for _, tc := range cycleCases {
		if got := NextThemeMode(tc.in); got != tc.next {
			t.Fatalf("NextThemeMode(%q) = %q, want %q", tc.in, got, tc.next)
		}
		if got := ThemeModeLabel(tc.in); got != tc.label {
			t.Fatalf("ThemeModeLabel(%q) = %q, want %q", tc.in, got, tc.label)
		}
	}

	darkCases := []struct {
		mode       string
		systemDark bool
		want       bool
	}{
		{app.ThemeLight, false, false},
		{app.ThemeLight, true, false},
		{app.ThemeDark, false, true},
		{app.ThemeDark, true, true},
		{app.ThemeSystem, false, false},
		{app.ThemeSystem, true, true},
		{"", true, true},
	}
	for _, tc := range darkCases {
		if got := IsDarkMode(tc.mode, tc.systemDark); got != tc.want {
			t.Fatalf("IsDarkMode(%q, %v) = %v, want %v", tc.mode, tc.systemDark, got, tc.want)
		}
	}

	lightAccent := CrispLightTheme().Accent
	darkAccent := SlateDarkTheme().Accent
	if lightAccent == darkAccent {
		t.Fatal("expected distinct curated light and dark accents")
	}

	overrideAccent := s.Hex("#FF00FF")
	otherAccent := s.Hex("#112233")
	for _, tc := range []struct {
		mode       string
		systemDark bool
		wantDark   bool
	}{
		{app.ThemeLight, true, false},
		{app.ThemeDark, false, true},
		{app.ThemeSystem, false, false},
		{app.ThemeSystem, true, true},
	} {
		wantAccent := lightAccent
		if tc.wantDark {
			wantAccent = darkAccent
		}

		basePrefs := ui.Preferences{Accent: overrideAccent, TextScale: 1.0}
		t1 := BuildTheme(tc.mode, tc.systemDark, basePrefs)
		t2 := BuildTheme(tc.mode, tc.systemDark, ui.Preferences{Accent: otherAccent, TextScale: 1.0})
		if t1 != t2 {
			t.Fatalf("expected BuildTheme pointer memoization for (%q, %v) regardless of prefs.Accent", tc.mode, tc.systemDark)
		}
		if t1.Dark != tc.wantDark {
			t.Fatalf("BuildTheme(%q, %v).Dark = %v, want %v", tc.mode, tc.systemDark, t1.Dark, tc.wantDark)
		}
		if t1.Accent != wantAccent {
			t.Fatalf("BuildTheme(%q, %v).Accent = %v, want curated %v (prefs.Accent leaked)", tc.mode, tc.systemDark, t1.Accent, wantAccent)
		}

		hc := BuildTheme(tc.mode, tc.systemDark, ui.Preferences{Accent: overrideAccent, HighContrast: true, TextScale: 1.0})
		if hc == t1 || hc.Accent != wantAccent {
			t.Fatalf("expected distinct HighContrast theme preserving curated accent for (%q, %v)", tc.mode, tc.systemDark)
		}

		scaled := BuildTheme(tc.mode, tc.systemDark, ui.Preferences{Accent: overrideAccent, HighContrast: true, TextScale: 1.35})
		if scaled == hc || scaled.FontSize <= hc.FontSize || scaled.Accent != wantAccent {
			t.Fatalf("expected TextScale=1.35 to scale FontSize (%v -> %v) and preserve accent", hc.FontSize, scaled.FontSize)
		}
	}

	for lane := -1; lane <= 6; lane++ {
		if c := GraphLaneColor(lane); c == (s.Color{}) {
			t.Fatalf("GraphLaneColor(%d) returned zero color", lane)
		}
	}
}

func TestM5WorkbenchShellDualThemeAndSystemTracking(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Agents.Set(sampleAgents(t))
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")
	st.StatusNotice.Set("主题系统验收提示")

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)

	assertMode := func(name, mode string, systemDark, wantDark bool) {
		t.Helper()
		tt.SetDark(systemDark)
		st.SyncThemeMode(mode)
		tt.Frame()
		if !tt.HasText("主题系统验收提示") || !tt.HasText("Wave M1 迁移") {
			t.Fatalf("[%s] expected shell text rendered, got %v", name, tt.Texts())
		}
		img := tt.Image()
		if img == nil {
			t.Fatalf("[%s] expected non-nil rendered image", name)
		}
		px := img.RGBAAt(8, 8)
		if wantDark && px.R > 80 {
			t.Fatalf("[%s] expected dark theme pixel at (8,8), got %+v", name, px)
		}
		if !wantDark && px.R < 180 {
			t.Fatalf("[%s] expected light theme pixel at (8,8), got %+v", name, px)
		}
		if u := tt.Untracked(); len(u) != 0 {
			t.Fatalf("[%s] unexpected untracked signal reads: %v", name, u)
		}
		if w := tt.OwnedWrites(); len(w) != 0 {
			t.Fatalf("[%s] unexpected owned writes: %v", name, w)
		}
	}

	assertMode("explicit-light-with-dark-os", app.ThemeLight, true, false)
	assertMode("explicit-dark-with-light-os", app.ThemeDark, false, true)
	assertMode("system-tracks-light-os", app.ThemeSystem, false, false)
	assertMode("system-tracks-dark-os", app.ThemeSystem, true, true)

	// HighContrast 偏好变化也应在双主题下保持零 Untracked / OwnedWrites。
	tt.SetPreferences(ui.Preferences{HighContrast: true, TextScale: 1.25})
	assertMode("high-contrast-dark", app.ThemeDark, false, true)
	assertMode("high-contrast-light", app.ThemeLight, true, false)
}
