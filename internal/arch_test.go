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

	allPkgs := append(slices.Clone(rootPkgs), desktopPkgs...)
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
		"slices": true, "strconv": true, "strings": true,
		"unicode": true, "unicode/utf8": true,
	}

	var violations []string
	for _, p := range allPkgs {
		// 规则 1：严禁保留已淘汰的 internal/trial 包。
		if p.ImportPath == modulePrefix+"internal/trial" || strings.HasPrefix(p.ImportPath, modulePrefix+"internal/trial/") {
			violations = append(violations, "legacy package must not exist: "+p.ImportPath)
		}

		// 规则 2：入口层（cmd/dfs-flow、desktop/bridge 及其子包）禁止穿透依赖底层适配器包。
		if p.ImportPath == modulePrefix+"cmd/dfs-flow" || strings.HasPrefix(p.ImportPath, modulePrefix+"cmd/dfs-flow/") ||
			p.ImportPath == modulePrefix+"desktop/bridge" || strings.HasPrefix(p.ImportPath, modulePrefix+"desktop/bridge/") {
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

	// 规则 6：根模块 go.mod 外部依赖必须符合 ADR-0006/ADR-0007 白名单
	// （仅允许 golang.org/x/* 与精确模块 github.com/coder/acp-go-sdk）。
	goModData, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	inRequire := false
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
			continue
		}
		if (directive == "require" && len(fields) > 1 && strings.HasPrefix(fields[1], "(")) || strings.HasPrefix(directive, "require(") {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		var mod string
		if inRequire {
			mod = fields[0]
		} else if directive == "require" && len(fields) > 1 {
			mod = fields[1]
		}
		if mod == "" {
			continue
		}
		if !isAllowedRootModule(mod) {
			violations = append(violations, "disallowed root go.mod dependency (ADR-0006/ADR-0007 whitelist): "+mod)
		}
	}

	if len(violations) > 0 {
		t.Fatalf("architecture guardrail violations:\n- %s", strings.Join(violations, "\n- "))
	}
}

func isAllowedRootModule(mod string) bool {
	return strings.HasPrefix(mod, "golang.org/x/") || mod == "github.com/coder/acp-go-sdk"
}

func TestIsAllowedRootModule(t *testing.T) {
	allowed := []string{
		"golang.org/x/sys",
		"golang.org/x/sync",
		"github.com/coder/acp-go-sdk",
	}
	for _, mod := range allowed {
		if !isAllowedRootModule(mod) {
			t.Errorf("expected %q to be allowed", mod)
		}
	}
	rejected := []string{
		"github.com/coder/acp-go-sdk/subpkg",
		"github.com/coder/acp-go-sdk-fork",
		"github.com/example/other",
	}
	for _, mod := range rejected {
		if isAllowedRootModule(mod) {
			t.Errorf("expected %q to be rejected", mod)
		}
	}
}

func isPkgOrSubpkg(importPath string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if importPath == prefix || strings.HasPrefix(importPath, prefix+"/") {
			return true
		}
	}
	return false
}
