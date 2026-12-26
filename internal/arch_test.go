package internal_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const modulePrefix = "github.com/ROM4n2/defensive-flow/"

type listedPackage struct {
	ImportPath string   `json:"ImportPath"`
	Imports    []string `json:"Imports"`
}

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, ".."))
}

func listPackages(t *testing.T, dir string, patterns ...string) []listedPackage {
	t.Helper()
	args := append([]string{"list", "-json"}, patterns...)
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("go %v in %s failed: %v\n%s", args, dir, err, stderr.String())
	}
	dec := json.NewDecoder(&stdout)
	var pkgs []listedPackage
	for {
		var p listedPackage
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		pkgs = append(pkgs, p)
	}
	return pkgs
}

func TestArchitectureGuardrails(t *testing.T) {
	root := repoRoot(t)
	rootPkgs := listPackages(t, root, "./internal/...", "./cmd/...")
	desktopPkgs := listPackages(t, filepath.Join(root, "desktop"), "./bridge/...")
	nativePkgs := listPackages(t, filepath.Join(root, "desktop-native"), "./...")

	allPkgs := append(slices.Clone(rootPkgs), desktopPkgs...)
	allPkgs = append(allPkgs, nativePkgs...)
	if len(allPkgs) == 0 {
		t.Fatal("expected non-empty package list")
	}

	forbiddenEntryImports := []string{
		modulePrefix + "internal/proc",
		modulePrefix + "internal/workspace",
		modulePrefix + "internal/executor",
		modulePrefix + "internal/verifier",
		modulePrefix + "internal/evidence",
	}
	leafPrefixes := []string{
		modulePrefix + "internal/proc",
		modulePrefix + "internal/evidence",
		modulePrefix + "internal/workspace",
		modulePrefix + "internal/executor",
		modulePrefix + "internal/verifier",
	}
	pureWorkflowAllow := map[string]bool{
		"cmp": true, "errors": true, "fmt": true, "maps": true,
		"slices": true, "strconv": true, "strings": true, "time": true,
		"unicode": true, "unicode/utf8": true,
	}

	var violations []string
	for _, p := range allPkgs {
		// 规则 1：严禁保留已淘汰的 internal/trial 包。
		if p.ImportPath == modulePrefix+"internal/trial" || strings.HasPrefix(p.ImportPath, modulePrefix+"internal/trial/") {
			violations = append(violations, "legacy package must not exist: "+p.ImportPath)
		}

		// 规则 2：入口层（cmd/dfs-flow、desktop/bridge、desktop-native 及其子包）禁止穿透依赖底层适配器包。
		if p.ImportPath == modulePrefix+"cmd/dfs-flow" || strings.HasPrefix(p.ImportPath, modulePrefix+"cmd/dfs-flow/") ||
			p.ImportPath == modulePrefix+"desktop/bridge" || strings.HasPrefix(p.ImportPath, modulePrefix+"desktop/bridge/") ||
			p.ImportPath == modulePrefix+"desktop-native" || strings.HasPrefix(p.ImportPath, modulePrefix+"desktop-native/") {
			for _, imp := range p.Imports {
				if slices.Contains(forbiddenEntryImports, imp) {
					violations = append(violations, p.ImportPath+" must not import "+imp)
				}
			}
		}

		// 规则 3：internal/workflow 保持纯内存零 I/O。
		if p.ImportPath == modulePrefix+"internal/workflow" {
			for _, imp := range p.Imports {
				if !pureWorkflowAllow[imp] {
					violations = append(violations, "internal/workflow must stay pure (disallowed import: "+imp+")")
				}
			}
		}

		// 规则 4：叶子适配器包及其子包禁止反向依赖 internal/app。
		if isPkgOrSubpkg(p.ImportPath, leafPrefixes) {
			for _, imp := range p.Imports {
				if imp == modulePrefix+"internal/app" || strings.HasPrefix(imp, modulePrefix+"internal/app/") {
					violations = append(violations, p.ImportPath+" must not reverse-import "+imp)
				}
			}
		}

		// 规则 5：业务包中仅 internal/proc 允许导入 os/exec。
		if p.ImportPath != modulePrefix+"internal/proc" && slices.Contains(p.Imports, "os/exec") {
			violations = append(violations, p.ImportPath+" must not import os/exec directly (use internal/proc)")
		}
	}

	// 物理目录检查：确保磁盘上也不存在残留 internal/trial 目录。
	if _, err := os.Stat(filepath.Join(root, "internal", "trial")); !os.IsNotExist(err) {
		violations = append(violations, "internal/trial directory must be deleted")
	}

	// 规则 7：M6 旧双轨退场护栏，防止遗留阻塞派工、硬状态机与旧 RunWorkspace 回归。
	decommissionedPaths := []string{
		filepath.Join("internal", "app", "session_dispatch.go"),
		filepath.Join("internal", "workflow", "workbench.go"),
		filepath.Join("desktop", "frontend", "src", "components", "RunWorkspace.tsx"),
		filepath.Join("desktop", "frontend", "src", "NewRunModal.tsx"),
	}
	for _, rel := range decommissionedPaths {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			violations = append(violations, "M6 decommissioned legacy file must not exist: "+filepath.ToSlash(rel))
		}
	}

	// 规则 6：根模块 go.mod 禁止未审视的 replace 指令，且严禁引入 github.com/egoist/mygo。
	goModData, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, rawLine := range strings.Split(string(goModData), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		directive := fields[0]
		if directive == "replace" || strings.HasPrefix(directive, "replace(") {
			violations = append(violations, "disallowed root go.mod replace directive: "+line)
		}
	}
	violations = append(violations, validateRootGoModNoMyGo(goModData)...)

	// 规则 8（ADR-0014 Zero-Patch Gate）：desktop-native/go.mod 仅允许 replace 指向根模块，严禁补丁或 fork MyGo。
	nativeGoModData, err := os.ReadFile(filepath.Join(root, "desktop-native", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	violations = append(violations, validateNativeGoMod(nativeGoModData)...)

	if len(violations) > 0 {
		t.Fatalf("architecture guardrail violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

func stripGoModComment(raw string) string {
	inQuote := false
	for i := 0; i < len(raw); i++ {
		switch raw[i] {
		case '"':
			inQuote = !inQuote
		case '/':
			if !inQuote && i+1 < len(raw) && raw[i+1] == '/' {
				return strings.TrimSpace(raw[:i])
			}
		}
	}
	return strings.TrimSpace(raw)
}

func checkNativeReplaceEntry(entry string) string {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return ""
	}
	fields := strings.Fields(entry)
	if len(fields) == 3 && fields[0] == "github.com/ROM4n2/defensive-flow" && fields[1] == "=>" && fields[2] == ".." {
		return ""
	}
	return "disallowed desktop-native/go.mod replace directive (Zero-Patch Gate): " + entry
}

func validateNativeGoMod(data []byte) []string {
	var violations []string
	inReplaceBlock := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := stripGoModComment(rawLine)
		if line == "" {
			continue
		}
		if inReplaceBlock {
			if closeIdx := strings.IndexByte(line, ')'); closeIdx >= 0 {
				if msg := checkNativeReplaceEntry(line[:closeIdx]); msg != "" {
					violations = append(violations, msg)
				}
				inReplaceBlock = false
				continue
			}
			if msg := checkNativeReplaceEntry(line); msg != "" {
				violations = append(violations, msg)
			}
			continue
		}
		if line != "replace" && !strings.HasPrefix(line, "replace ") && !strings.HasPrefix(line, "replace\t") && !strings.HasPrefix(line, "replace(") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(line, "replace"))
		if strings.HasPrefix(rest, "(") {
			body := strings.TrimSpace(rest[1:])
			if closeIdx := strings.IndexByte(body, ')'); closeIdx >= 0 {
				if msg := checkNativeReplaceEntry(body[:closeIdx]); msg != "" {
					violations = append(violations, msg)
				}
				continue
			}
			inReplaceBlock = true
			if msg := checkNativeReplaceEntry(body); msg != "" {
				violations = append(violations, msg)
			}
			continue
		}
		if msg := checkNativeReplaceEntry(rest); msg != "" {
			violations = append(violations, msg)
		}
	}
	if inReplaceBlock {
		violations = append(violations, "unclosed replace block in desktop-native/go.mod")
	}
	return violations
}

func validateRootGoModNoMyGo(data []byte) []string {
	const mygoModule = "github.com/egoist/mygo"
	var violations []string
	for _, rawLine := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := stripGoModComment(rawLine)
		if line == "" {
			continue
		}
		normalized := strings.NewReplacer("(", " ", ")", " ", `"`, " ").Replace(line)
		for _, tok := range strings.Fields(normalized) {
			if tok == mygoModule || strings.HasPrefix(tok, mygoModule+"/") {
				violations = append(violations, "disallowed MyGo reference in root go.mod: "+line)
				break
			}
		}
	}
	return violations
}

func isPkgOrSubpkg(importPath string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
			return true
		}
	}
	return false
}

func TestValidateNativeGoModZeroPatchGate(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		wantCount int
		wantSub   string
	}{
		{
			name: "allow_root_module_relative_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"go 1.27.3\n" +
				"replace github.com/ROM4n2/defensive-flow => ..\n",
			wantCount: 0,
		},
		{
			name: "allow_block_root_module_relative_replace_and_comment",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"// replace github.com/egoist/mygo => ./doc-only\n" +
				"replace (\n" +
				"\t// 唯一允许指向根模块\n" +
				"\tgithub.com/ROM4n2/defensive-flow => .. // local root\n" +
				")\n",
			wantCount: 0,
		},
		{
			name: "reject_single_line_mygo_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace github.com/egoist/mygo => ./patch\n",
			wantCount: 1,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_versioned_mygo_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace github.com/egoist/mygo v1.0.0-beta.16 => ../mygo-fork\n",
			wantCount: 1,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_block_mygo_replace_crlf",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\r\n" +
				"replace (\r\n" +
				"\tgithub.com/ROM4n2/defensive-flow => ..\r\n" +
				"\tgithub.com/egoist/mygo => ../fork\r\n" +
				")\r\n",
			wantCount: 1,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_inline_paren_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace (github.com/egoist/mygo => ./patch)\n",
			wantCount: 1,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_root_module_wrong_target",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace github.com/ROM4n2/defensive-flow => ../other\n",
			wantCount: 1,
			wantSub:   "defensive-flow",
		},
		{
			name: "reject_unclosed_replace_block",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace (\n" +
				"\tgithub.com/ROM4n2/defensive-flow => ..\n",
			wantCount: 1,
			wantSub:   "unclosed",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := validateNativeGoMod([]byte(tc.content))
			if len(got) != tc.wantCount {
				t.Fatalf("got %d violations %v, want %d", len(got), got, tc.wantCount)
			}
			if tc.wantSub != "" && !strings.Contains(strings.Join(got, "\n"), tc.wantSub) {
				t.Fatalf("violations %v do not contain %q", got, tc.wantSub)
			}
		})
	}
}

func TestValidateRootGoModNoMyGo(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		wantCount int
	}{
		{
			name: "allow_clean_root_go_mod",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"// github.com/egoist/mygo lives in desktop-native only\n" +
				"go 1.27.3\n" +
				"require golang.org/x/sys v0.51.0\n",
			wantCount: 0,
		},
		{
			name: "reject_require_mygo",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"require github.com/egoist/mygo v1.0.0-beta.16\n",
			wantCount: 1,
		},
		{
			name: "reject_block_require_mygo",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"require (\n" +
				"\tgithub.com/egoist/mygo v1.0.0-beta.16\n" +
				")\n",
			wantCount: 1,
		},
		{
			name: "reject_tool_mygo",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"tool github.com/egoist/mygo/cmd/mygo\n",
			wantCount: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := validateRootGoModNoMyGo([]byte(tc.content))
			if len(got) != tc.wantCount {
				t.Fatalf("got %d violations %v, want %d", len(got), got, tc.wantCount)
			}
		})
	}
}
