package workflow

import "testing"

func TestNormalizeWindowLayoutDefaultsAndClamps(t *testing.T) {
	def := NormalizeWindowLayout(WindowLayoutConfig{})
	if def.Width != DefaultWindowWidth || def.Height != DefaultWindowHeight || def.SidebarWidth != DefaultSidebarWidth || def.HasPos || def.TerminalDock != TerminalDockBottom {
		t.Fatalf("unexpected defaults: %+v", def)
	}
	clamped := NormalizeWindowLayout(WindowLayoutConfig{
		Width: 400, Height: 9999, X: -99999, Y: 100, HasPos: true, SidebarWidth: 90, TerminalDock: "floating", LastRepo: "  repo  ", LastSessionID: " s1 ",
	})
	if clamped.Width != MinWindowWidth || clamped.Height != MaxWindowHeight || clamped.HasPos || clamped.SidebarWidth != MinSidebarWidth || clamped.TerminalDock != TerminalDockBottom {
		t.Fatalf("unexpected clamp result: %+v", clamped)
	}
	if clamped.LastRepo != "repo" || clamped.LastSessionID != "s1" {
		t.Fatalf("expected trimmed last context: %+v", clamped)
	}
	okPos := NormalizeWindowLayout(WindowLayoutConfig{Width: 1400, Height: 900, X: 120, Y: 80, HasPos: true, SidebarWidth: 300, TerminalDock: " right "})
	if !okPos.HasPos || okPos.X != 120 || okPos.Y != 80 || okPos.SidebarWidth != 300 || okPos.TerminalDock != TerminalDockRight {
		t.Fatalf("valid layout should be preserved: %+v", okPos)
	}
	if got := NormalizeTerminalDock(""); got != TerminalDockBottom {
		t.Fatalf("empty terminal dock should default to bottom, got %q", got)
	}
}
