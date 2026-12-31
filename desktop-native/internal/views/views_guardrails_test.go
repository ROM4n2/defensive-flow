package views

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func countGoLines(src []byte) int {
	trimmed := strings.TrimSuffix(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	if trimmed == "" {
		return 0
	}
	return len(strings.Split(trimmed, "\n"))
}

func styleImportAlias(file *ast.File) string {
	for _, imp := range file.Imports {
		if strings.Trim(imp.Path.Value, `"`) == "github.com/egoist/mygo/style" {
			if imp.Name != nil {
				return imp.Name.Name
			}
			return "style"
		}
	}
	return ""
}

func TestM5StaticViewsColorAndAliasGuard(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read views dir: %v", err)
	}
	fset := token.NewFileSet()
	deprecated := map[string]bool{
		"jadeColor":   true,
		"jadeBgSoft":  true,
		"amberBgSoft": true,
		"dangerSoft":  true,
	}
	forbiddenColorFn := map[string]bool{"RGB": true, "RGBA": true, "Hex": true}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		stylePkg := styleImportAlias(file)
		isTest := strings.HasSuffix(name, "_test.go")

		ast.Inspect(file, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && deprecated[id.Name] {
				pos := fset.Position(id.Pos())
				t.Errorf("%s:%d: forbidden deprecated color alias %q", name, pos.Line, id.Name)
			}
			if isTest || name == "theme.go" || stylePkg == "" {
				return true
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == stylePkg && forbiddenColorFn[sel.Sel.Name] {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: forbidden literal color %s.%s(...) outside theme.go", name, pos.Line, stylePkg, sel.Sel.Name)
			}
			return true
		})
	}
}

func TestM5StaticDesktopNativeLineBudgetAndNoSkip(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("resolve desktop-native root %s: %v", root, err)
	}
	fset := token.NewFileSet()
	var checked int

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "dist", "bin", "node_modules":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		checked++
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		if lines := countGoLines(src); lines > 350 {
			t.Errorf("%s has %d lines (> 350 hard cap)", filepath.ToSlash(rel), lines)
		}
		if !strings.HasSuffix(d.Name(), "_test.go") {
			if bytes.Contains(src, []byte(`"os/exec"`)) {
				t.Errorf("%s imports forbidden os/exec", filepath.ToSlash(rel))
			}
			return nil
		}
		file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if recv, ok := sel.X.(*ast.Ident); ok && recv.Name == "t" {
				if sel.Sel.Name == "Skip" || sel.Sel.Name == "Skipf" || sel.Sel.Name == "SkipNow" {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d: forbidden test skip call t.%s", filepath.ToSlash(rel), pos.Line, sel.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("walk desktop-native: %v", err)
	}
	if checked == 0 {
		t.Fatal("expected at least one .go file checked under desktop-native")
	}
}
