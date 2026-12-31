package internal_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	forbiddenChronoFilenameRe = regexp.MustCompile(`(?i)(^|_)wave[0-9a-z]*(_|\.)|(^|_)m[0-9]+(_|\.)|_ux(_test)?\.go$`)
	forbiddenChronoTypeRe     = regexp.MustCompile(`^(Wave[0-9A-Za-z]*|UX)(State|Actions)$`)

	allowedViewsMyGoImports = map[string]bool{
		"github.com/egoist/mygo/style":       true,
		"github.com/egoist/mygo/ui":          true,
		"github.com/egoist/mygo/ui/editor":   true,
		"github.com/egoist/mygo/ui/markdown": true,
	}
	forbiddenViewsImports = map[string]bool{
		"os":                      true,
		"os/exec":                 true,
		"io/fs":                   true,
		"net/http":                true,
		"regexp":                  true,
		"github.com/egoist/mygo":  true,
		"github.com/sahilm/fuzzy": true,
	}
	unifiedSearchAllowlist = map[string]bool{
		"search_match.go": true,
		"chat_search.go":  true,
	}
)

func isForbiddenChronoFilename(baseName string) bool {
	if !strings.HasSuffix(baseName, ".go") {
		return false
	}
	return forbiddenChronoFilenameRe.MatchString(baseName)
}

func isForbiddenChronoTypeName(name string) bool {
	return forbiddenChronoTypeRe.MatchString(name)
}

func isForbiddenControllerImport(imp string) bool {
	return imp == "github.com/egoist/mygo" || strings.HasPrefix(imp, "github.com/egoist/mygo/")
}

func isForbiddenViewsImport(imp string) bool {
	if forbiddenViewsImports[imp] {
		return true
	}
	if strings.HasPrefix(imp, "github.com/egoist/mygo/") && !allowedViewsMyGoImports[imp] {
		return true
	}
	return false
}

func findHandRolledContainsToLower(fset *token.FileSet, file *ast.File, label string) []string {
	var hits []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Contains" {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || pkg.Name != "strings" {
			return true
		}
		arg0, ok := call.Args[0].(*ast.CallExpr)
		if !ok {
			return true
		}
		sel0, ok := arg0.Fun.(*ast.SelectorExpr)
		if !ok || sel0.Sel.Name != "ToLower" {
			return true
		}
		pkg0, ok := sel0.X.(*ast.Ident)
		if !ok || pkg0.Name != "strings" {
			return true
		}
		pos := fset.Position(call.Pos())
		hits = append(hits, label+":"+strconvItoa(pos.Line)+": forbidden hand-rolled strings.Contains(strings.ToLower(...), ...); use controller.FuzzyMatchText/FuzzyRankIndices")
		return true
	})
	return hits
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func countFileLines(path string) (int, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSuffix(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
	if trimmed == "" {
		return 0, nil
	}
	return len(strings.Split(trimmed, "\n")), nil
}

// Rule 10：禁止按波次/里程碑/临时标签命名 Go 文件或顶层 State/Actions 结构体。
func TestArchitectureDomainNamingGate(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	scanRoots := []string{
		filepath.Join(root, "internal"),
		filepath.Join(root, "cmd"),
		filepath.Join(root, "desktop-native"),
	}
	var violations []string
	for _, sr := range scanRoots {
		err := filepath.WalkDir(sr, func(path string, d fs.DirEntry, walkErr error) error {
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
			rel, _ := filepath.Rel(root, path)
			relSlash := filepath.ToSlash(rel)
			if isForbiddenChronoFilename(d.Name()) {
				violations = append(violations, "Rule 10 forbidden chronological filename: "+relSlash)
			}
			if strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, decl := range file.Decls {
				gd, ok := decl.(*ast.GenDecl)
				if !ok || gd.Tok != token.TYPE {
					continue
				}
				for _, spec := range gd.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if ok && isForbiddenChronoTypeName(ts.Name.Name) {
						violations = append(violations, "Rule 10 forbidden chronological type "+ts.Name.Name+" in "+relSlash)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", sr, err)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("domain naming gate violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

// Rule 11：限制 desktop-native 内部子包导入边界，禁止杂乱引用穿透。
func TestArchitectureDesktopLayerImportGate(t *testing.T) {
	root := repoRoot(t)
	pkgs := listPackages(t, filepath.Join(root, "desktop-native"), "./...")
	var violations []string
	for _, p := range pkgs {
		switch p.ImportPath {
		case modulePrefix + "desktop-native/internal/controller":
			for _, imp := range p.Imports {
				if isForbiddenControllerImport(imp) {
					violations = append(violations, "Rule 11 controller must not import "+imp)
				}
			}
		case modulePrefix + "desktop-native/internal/views":
			for _, imp := range p.Imports {
				if isForbiddenViewsImport(imp) {
					violations = append(violations, "Rule 11 views must not import "+imp)
				}
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("desktop layer import gate violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

// Rule 12：禁止在 controller/views 中重复手写 strings.Contains(strings.ToLower(...), ...)。
func TestArchitectureUnifiedSearchGate(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	dirs := []string{
		filepath.Join(root, "desktop-native", "internal", "controller"),
		filepath.Join(root, "desktop-native", "internal", "views"),
	}
	var violations []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read %s: %v", dir, err)
		}
		for _, ent := range entries {
			name := ent.Name()
			if ent.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || unifiedSearchAllowlist[name] {
				continue
			}
			full := filepath.Join(dir, name)
			file, err := parser.ParseFile(fset, full, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatalf("parse %s: %v", full, err)
			}
			rel, _ := filepath.Rel(root, full)
			violations = append(violations, findHandRolledContainsToLower(fset, file, filepath.ToSlash(rel))...)
		}
	}
	if len(violations) > 0 {
		t.Fatalf("unified search gate violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

// Rule 13：历史监控大文件只降不升棘轮门禁（禁止继续堆砌新子系统逻辑）。
func TestArchitectureGodFileRatchetGate(t *testing.T) {
	root := repoRoot(t)
	ratchets := map[string]int{
		filepath.Join("internal", "app", "session.go"):              350,
		filepath.Join("internal", "app", "tributary_exec.go"):       410,
		filepath.Join("internal", "executor", "acp.go"):             320,
		filepath.Join("internal", "executor", "session_runtime.go"): 410,
	}
	for rel, maxLines := range ratchets {
		lines, err := countFileLines(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("count lines %s: %v", rel, err)
		}
		if lines > maxLines {
			t.Errorf("Rule 13 god-file ratchet exceeded: %s has %d lines (> %d)", filepath.ToSlash(rel), lines, maxLines)
		}
	}
}

// 门禁自证：确保各条静态检查能精确区分合规代码与典型违规样本。
func TestArchitectureHygienePredicates(t *testing.T) {
	for _, bad := range []string{"state_wave_c.go", "views_wave1_ux_test.go", "views_m2_test.go", "wire_ux.go", "wave2_ctrl_test.go"} {
		if !isForbiddenChronoFilename(bad) {
			t.Fatalf("expected %q rejected by Rule 10 filename gate", bad)
		}
	}
	for _, good := range []string{"state_navigation.go", "wire_composer_media.go", "views_sidebar_nav_test.go", "session_export.go"} {
		if isForbiddenChronoFilename(good) {
			t.Fatalf("expected %q allowed by Rule 10 filename gate", good)
		}
	}
	for _, badType := range []string{"WaveAState", "WaveBActions", "Wave2State", "UXState", "UXActions"} {
		if !isForbiddenChronoTypeName(badType) {
			t.Fatalf("expected type %q rejected by Rule 10", badType)
		}
	}
	for _, goodType := range []string{"NavigationState", "ChatFlowActions", "ComposerMediaState", "GitOpsActions"} {
		if isForbiddenChronoTypeName(goodType) {
			t.Fatalf("expected type %q allowed by Rule 10", goodType)
		}
	}
	if !isForbiddenControllerImport("github.com/egoist/mygo/ui") || isForbiddenControllerImport("github.com/sahilm/fuzzy") {
		t.Fatal("Rule 11 controller predicate mismatch")
	}
	for _, badImp := range []string{"os", "regexp", "github.com/egoist/mygo", "github.com/egoist/mygo/plugins/terminal", "github.com/sahilm/fuzzy"} {
		if !isForbiddenViewsImport(badImp) {
			t.Fatalf("expected views import %q rejected by Rule 11", badImp)
		}
	}
	for _, goodImp := range []string{"github.com/egoist/mygo/ui", "github.com/egoist/mygo/ui/editor", "github.com/egoist/mygo/style"} {
		if isForbiddenViewsImport(goodImp) {
			t.Fatalf("expected views import %q allowed by Rule 11", goodImp)
		}
	}
	fset := token.NewFileSet()
	badSrc := `package p; import "strings"; func f(a, b string) bool { return strings.Contains(strings.ToLower(a), b) }`
	parsed, err := parser.ParseFile(fset, "sample.go", badSrc, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if hits := findHandRolledContainsToLower(fset, parsed, "sample.go"); len(hits) != 1 {
		t.Fatalf("expected Rule 12 to catch hand-rolled Contains(ToLower), got %v", hits)
	}
	goodSrc := `package p; func f(a, b string) bool { return FuzzyMatchText(a, b) }`
	parsedGood, err := parser.ParseFile(fset, "good.go", goodSrc, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	if hits := findHandRolledContainsToLower(fset, parsedGood, "good.go"); len(hits) != 0 {
		t.Fatalf("expected Rule 12 to allow unified helper, got %v", hits)
	}
}
