package app

import "testing"

func TestWorkbenchExtensionRegistryAndOrdering(t *testing.T) {
	runParallel(t)
	reg := DefaultWorkbenchExtensionRegistry()
	reg.Register(ExtensionManifest{
		ID:      "plugin.terminal-pty",
		Name:    "Embedded Terminal",
		Version: "0.1.0",
		Panels: []PanelContribution{
			{ID: "terminal", Title: "终端", Scope: "both", Order: 15},
		},
		Commands: []CommandContribution{
			{ID: "terminal.toggle", Title: "切换内置终端", Category: "终端", When: "hasProject"},
		},
	})

	svc := newIsolatedTestService(t, Dependencies{Extensions: reg})
	cat := svc.ListExtensions()
	if len(cat.Manifests) != 2 {
		t.Fatalf("expected 2 manifests, got %d", len(cat.Manifests))
	}
	// graph(10), terminal(15), diff(20), files(30)
	wantOrder := []string{"graph", "terminal", "diff", "files"}
	if len(cat.Panels) != len(wantOrder) {
		t.Fatalf("expected %d panels, got %+v", len(wantOrder), cat.Panels)
	}
	for i, wantID := range wantOrder {
		if cat.Panels[i].ID != wantID {
			t.Fatalf("panel[%d] = %q, want %q", i, cat.Panels[i].ID, wantID)
		}
	}
	var foundCmd bool
	for _, c := range cat.Commands {
		if c.ID == "terminal.toggle" {
			foundCmd = true
		}
	}
	if !foundCmd {
		t.Fatalf("expected custom command terminal.toggle in catalog: %+v", cat.Commands)
	}
}

func TestDefaultWorkbenchExtensionRegistryIncludesThemeToggle(t *testing.T) {
	runParallel(t)
	cat := DefaultWorkbenchExtensionRegistry().Catalog()
	var found *CommandContribution
	for i := range cat.Commands {
		if cat.Commands[i].ID == "theme.toggle" {
			found = &cat.Commands[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected theme.toggle command registered in default catalog: %+v", cat.Commands)
	}
	if found.Title == "" {
		t.Fatalf("expected theme.toggle to have non-empty Title: %+v", *found)
	}
	if found.Category == "" {
		t.Fatalf("expected theme.toggle to have non-empty Category: %+v", *found)
	}
	if found.When != "always" {
		t.Fatalf("expected theme.toggle When == %q, got %q", "always", found.When)
	}
}
