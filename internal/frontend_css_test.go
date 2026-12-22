package internal_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestFrontendCSSContract(t *testing.T) {
	root := repoRoot(t)
	frontendSrc := filepath.Join(root, "desktop", "frontend", "src")

	// 1. 提取 desktop/frontend/src/*.css 中定义的所有 .class 选择器。
	cssFiles, err := filepath.Glob(filepath.Join(frontendSrc, "*.css"))
	if err != nil {
		t.Fatalf("glob css files: %v", err)
	}
	if len(cssFiles) == 0 {
		t.Fatal("expected at least one CSS file in desktop/frontend/src")
	}

	cssClassRe := regexp.MustCompile(`\.([a-zA-Z_][a-zA-Z0-9_-]*)`)
	definedClasses := make(map[string]bool)
	for _, cssFile := range cssFiles {
		data, err := os.ReadFile(cssFile)
		if err != nil {
			t.Fatalf("read %s: %v", cssFile, err)
		}
		for _, m := range cssClassRe.FindAllStringSubmatch(string(data), -1) {
			definedClasses[m[1]] = true
		}
	}

	// 明确登记的历史非布局语义类白名单（不在本次布局修复范围内）。
	legacyAllow := map[string]bool{
		"cmdk-dialog":          true,
		"diff-add":             true,
		"diff-del":             true,
		"exec-process-section": true,
		"sb-section":           true,
	}

	// 2. 递归扫描 desktop/frontend/src/**/*.tsx 中静态 className="..." token。
	classNameRe := regexp.MustCompile(`className="([^"]+)"`)
	missing := make(map[string][]string)

	err = filepath.WalkDir(frontendSrc, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(path, ".tsx") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		relSlash := filepath.ToSlash(rel)
		for _, m := range classNameRe.FindAllStringSubmatch(string(data), -1) {
			for _, cls := range strings.Fields(m[1]) {
				if definedClasses[cls] || legacyAllow[cls] {
					continue
				}
				if !slices.Contains(missing[cls], relSlash) {
					missing[cls] = append(missing[cls], relSlash)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk tsx files: %v", err)
	}

	if len(missing) > 0 {
		keys := make([]string, 0, len(missing))
		for k := range missing {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var b strings.Builder
		for _, k := range keys {
			slices.Sort(missing[k])
			b.WriteString("\n- ")
			b.WriteString(k)
			b.WriteString(" -> ")
			b.WriteString(strings.Join(missing[k], ", "))
		}
		t.Errorf("undefined CSS class names referenced in TSX:%s", b.String())
	}

	// 3. 显式断言核心视口锁定契约。
	appTSXPath := filepath.Join(frontendSrc, "App.tsx")
	appTSXBytes, err := os.ReadFile(appTSXPath)
	if err != nil {
		t.Fatalf("read App.tsx: %v", err)
	}
	appTSX := string(appTSXBytes)
	requiredAppMarkers := []string{
		`className="app-root"`,
		`className="shell"`,
		`className="shell-group"`,
		`className="panel-sep"`,
	}
	for _, marker := range requiredAppMarkers {
		if !strings.Contains(appTSX, marker) {
			t.Errorf("desktop/frontend/src/App.tsx must contain %s", marker)
		}
	}

	stylesCSSPath := filepath.Join(frontendSrc, "styles.css")
	stylesCSSBytes, err := os.ReadFile(stylesCSSPath)
	if err != nil {
		t.Fatalf("read styles.css: %v", err)
	}
	stylesCSS := string(stylesCSSBytes)

	ruleChecks := []struct {
		selector string
		mustHave []string
	}{
		{selector: ".app-root", mustHave: []string{"100vh", "overflow: hidden", "display: flex"}},
		{selector: ".shell", mustHave: []string{"flex: 1", "min-height: 0", "overflow: hidden"}},
		{selector: ".shell-group", mustHave: []string{"height: 100%"}},
	}
	for _, rc := range ruleChecks {
		block := extractCSSRuleBlock(stylesCSS, rc.selector)
		if block == "" {
			t.Errorf("styles.css missing rule block for %s", rc.selector)
			continue
		}
		for _, needle := range rc.mustHave {
			if !strings.Contains(block, needle) {
				t.Errorf("styles.css rule %s must contain %q (got: %s)", rc.selector, needle, strings.TrimSpace(block))
			}
		}
	}
}

func extractCSSRuleBlock(css, selector string) string {
	idx := strings.Index(css, selector+" {")
	if idx == -1 {
		idx = strings.Index(css, selector+"{")
	}
	if idx == -1 {
		return ""
	}
	open := strings.Index(css[idx:], "{")
	if open == -1 {
		return ""
	}
	start := idx + open + 1
	close := strings.Index(css[start:], "}")
	if close == -1 {
		return ""
	}
	return css[start : start+close]
}
