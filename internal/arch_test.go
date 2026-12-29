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
	nativePkgs := listPackages(t, filepath.Join(root, "desktop-native"), "./...")

	allPkgs := append(slices.Clone(rootPkgs), nativePkgs...)
	if len(allPkgs) == 0 {
		t.Fatal("expected non-empty package list")
	}

	forbiddenEntryImports := []string{
		modulePrefix + "internal/proc",
		modulePrefix + "internal/workspace",
		modulePrefix + "internal/executor",
		modulePrefix + "internal/verifier",
		modulePrefix + "internal/evidence",
		modulePrefix + "internal/speech",
	}
	leafPrefixes := []string{
		modulePrefix + "internal/proc",
		modulePrefix + "internal/evidence",
		modulePrefix + "internal/workspace",
		modulePrefix + "internal/executor",
		modulePrefix + "internal/verifier",
		modulePrefix + "internal/speech",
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

		// 规则 2：入口层（cmd/dfs-flow、desktop-native 及其子包）禁止穿透依赖底层适配器包。
		if p.ImportPath == modulePrefix+"cmd/dfs-flow" || strings.HasPrefix(p.ImportPath, modulePrefix+"cmd/dfs-flow/") ||
			p.ImportPath == modulePrefix+"desktop-native" || strings.HasPrefix(p.ImportPath, modulePrefix+"desktop-native/") {
			for _, imp := range p.Imports {
				if isPkgOrSubpkg(imp, forbiddenEntryImports) {
					violations = append(violations, p.ImportPath+" must not import "+imp)
				}
			}
		}

		// 规则 9（ADR-0014 Wave M4 Wails 退场护栏）：严禁重新引入 desktop/* 或 Wails 依赖。
		for _, imp := range p.Imports {
			if imp == modulePrefix+"desktop" || strings.HasPrefix(imp, modulePrefix+"desktop/") ||
				imp == "github.com/wailsapp/wails" || strings.HasPrefix(imp, "github.com/wailsapp/wails/") {
				violations = append(violations, p.ImportPath+" must not import decommissioned Wails/desktop package "+imp)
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

	// 规则 9（ADR-0014 Wave M4 Wails/React 退场护栏）：禁止 Wails 入口、桥接与前端目录回归。
	decommissionedWailsPaths := []string{
		filepath.Join("desktop", "go.mod"),
		filepath.Join("desktop", "main.go"),
		filepath.Join("desktop", "bridge", "service.go"),
		filepath.Join("desktop", "frontend", "package.json"),
		filepath.Join("desktop", "frontend", "src", "App.tsx"),
		filepath.Join("internal", "frontend_css_test.go"),
	}
	for _, rel := range decommissionedWailsPaths {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			violations = append(violations, "ADR-0014 Wave M4 decommissioned Wails/React file must not exist: "+filepath.ToSlash(rel))
		}
	}

	// 规则 6：根模块 go.mod 禁止未审视的 replace 指令，且严禁引入 github.com/egoist/mygo。
	violations = append(violations, validateRootGoModFile(filepath.Join(root, "go.mod"))...)

	// 规则 8（ADR-0014 Zero-Patch Gate）：desktop-native/go.mod 仅允许 replace 指向根模块，严禁补丁或 fork MyGo。
	violations = append(violations, validateNativeGoModFile(filepath.Join(root, "desktop-native", "go.mod"))...)

	if len(violations) > 0 {
		t.Fatalf("architecture guardrail violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

type goModRef struct {
	Path    string `json:"Path"`
	Version string `json:"Version"`
}

type goModReplace struct {
	Old goModRef `json:"Old"`
	New goModRef `json:"New"`
}

type goModFile struct {
	Require []goModRef     `json:"Require"`
	Exclude []goModRef     `json:"Exclude"`
	Tool    []goModRef     `json:"Tool"`
	Replace []goModReplace `json:"Replace"`
}

func parseGoMod(modPath string) (goModFile, error) {
	cmd := exec.Command("go", "mod", "edit", "-json", modPath)
	cmd.Dir = filepath.Dir(modPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return goModFile{}, &goModParseError{msg: strings.TrimSpace(stderr.String()), err: err}
	}
	var parsed goModFile
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		return goModFile{}, err
	}
	return parsed, nil
}

type goModParseError struct {
	msg string
	err error
}

func (e *goModParseError) Error() string {
	if e.msg != "" {
		return e.err.Error() + ": " + e.msg
	}
	return e.err.Error()
}

func isMyGoPath(path string) bool {
	const mygoModule = "github.com/egoist/mygo"
	return path == mygoModule || strings.HasPrefix(path, mygoModule+"/")
}

func formatGoModReplace(r goModReplace) string {
	oldPart := r.Old.Path
	if r.Old.Version != "" {
		oldPart += " " + r.Old.Version
	}
	newPart := r.New.Path
	if r.New.Version != "" {
		newPart += " " + r.New.Version
	}
	return oldPart + " => " + newPart
}

func validateRootGoModFile(modPath string) []string {
	parsed, err := parseGoMod(modPath)
	if err != nil {
		return []string{"invalid root go.mod: " + err.Error()}
	}
	var violations []string
	for _, r := range parsed.Replace {
		violations = append(violations, "disallowed root go.mod replace directive: "+formatGoModReplace(r))
		if isMyGoPath(r.Old.Path) || isMyGoPath(r.New.Path) {
			violations = append(violations, "disallowed MyGo reference in root go.mod replace: "+formatGoModReplace(r))
		}
	}
	for _, ref := range parsed.Require {
		if isMyGoPath(ref.Path) {
			violations = append(violations, "disallowed MyGo reference in root go.mod require: "+ref.Path)
		}
	}
	for _, ref := range parsed.Exclude {
		if isMyGoPath(ref.Path) {
			violations = append(violations, "disallowed MyGo reference in root go.mod exclude: "+ref.Path)
		}
	}
	for _, ref := range parsed.Tool {
		if isMyGoPath(ref.Path) {
			violations = append(violations, "disallowed MyGo reference in root go.mod tool: "+ref.Path)
		}
	}
	return violations
}

func validateNativeGoModFile(modPath string) []string {
	parsed, err := parseGoMod(modPath)
	if err != nil {
		return []string{"invalid desktop-native/go.mod: " + err.Error()}
	}
	var violations []string
	for _, r := range parsed.Replace {
		if r.Old.Path == "github.com/ROM4n2/defensive-flow" && r.Old.Version == "" && r.New.Path == ".." && r.New.Version == "" {
			continue
		}
		violations = append(violations, "disallowed desktop-native/go.mod replace directive (Zero-Patch Gate): "+formatGoModReplace(r))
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

func writeSyntheticGoMod(t *testing.T, content string) string {
	t.Helper()
	modPath := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(modPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return modPath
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
			name: "reject_bare_cr_mygo_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace\rgithub.com/egoist/mygo => ./patch\n",
			wantCount: 1,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_quoted_paren_then_mygo_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace (\n" +
				"\t\"example.com/a\" => \"./dir(1)/a\"\n" +
				"\tgithub.com/egoist/mygo => ./patch\n" +
				")\n",
			wantCount: 2,
			wantSub:   "github.com/egoist/mygo",
		},
		{
			name: "reject_hex_escaped_mygo_replace",
			content: "module github.com/ROM4n2/defensive-flow/desktop-native\n" +
				"replace \"github.com/egoist/\\x6dygo\" => ./patch\n",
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
			wantSub:   "invalid desktop-native/go.mod",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			modPath := writeSyntheticGoMod(t, tc.content)
			got := validateNativeGoModFile(modPath)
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
			name: "reject_hex_escaped_require_mygo",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"require \"github.com/egoist/\\x6dygo\" v1.0.0-beta.16\n",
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
		{
			name: "reject_root_replace",
			content: "module github.com/ROM4n2/defensive-flow\n" +
				"replace github.com/foo/bar => ./bar\n",
			wantCount: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			modPath := writeSyntheticGoMod(t, tc.content)
			got := validateRootGoModFile(modPath)
			if len(got) != tc.wantCount {
				t.Fatalf("got %d violations %v, want %d", len(got), got, tc.wantCount)
			}
		})
	}
}
