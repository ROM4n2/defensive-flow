package main

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/views"
	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWireFileLineJumpAndSafePRURL(t *testing.T) {
	st := views.NewUIState()
	st.SelectedRepo.Set("repo-a")
	st.Inspector.FilesRepo.Set("repo-a")
	lines := make([]string, 80)
	for i := range lines {
		lines[i] = "line content"
	}
	file := app.FileContentView{
		Scope:      "repo",
		Path:       "main.go",
		Kind:       "code",
		Content:    strings.Join(lines, "\n"),
		TotalBytes: 1024,
	}
	st.Inspector.FileCache.Set(map[string]app.FileContentView{"repo:main.go": file})

	var opened []string
	w := newRuntimeWiring(st, &closeGuard{}, nil)
	w.openExternalURLFn = func(u string) { opened = append(opened, u) }

	w.openRepoFileAtLine("main.go", 42)
	ed := st.Inspector.CodeEditorFor("repo:main.go", file)
	if ed.CursorPos().Line != 41 {
		t.Fatalf("expected editor cursor jumped to 0-based line 41, got %d", ed.CursorPos().Line)
	}

	w.openSafePRURL("javascript:alert(1)")
	w.openSafePRURL("http://evil.example.com/pr/1")
	w.openSafePRURL("https://github.com/ROM4n2/defensive-flow/pull/75")
	if len(opened) != 1 || opened[0] != "https://github.com/ROM4n2/defensive-flow/pull/75" {
		t.Fatalf("expected only safe https URL opened, got %v", opened)
	}
}
