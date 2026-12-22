package executor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestIsPathAllowedGuardsGitRootAndDanglingSymlink(t *testing.T) {
	parent := t.TempDir()
	workDir := filepath.Join(parent, "wt")
	if err := os.MkdirAll(filepath.Join(workDir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	// .git pointer file inside worktree must never be readable or writable.
	if err := os.WriteFile(filepath.Join(workDir, ".git"), []byte("gitdir: /tmp/real\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := isPathAllowed(workDir, nil, ".git", true); err == nil {
		t.Fatal("expected .git write to be denied")
	}
	if _, err := isPathAllowed(workDir, nil, ".git", false); err == nil {
		t.Fatal("expected .git read to be denied")
	}
	if _, err := isPathAllowed(workDir, nil, ".git/config", true); err == nil {
		t.Fatal("expected .git/config write to be denied")
	}
	if _, err := isPathAllowed(workDir, nil, ".GIT", true); err == nil {
		t.Fatal("expected .GIT write to be denied (case-insensitive guard)")
	}
	if _, err := isPathAllowed(workDir, nil, ".Git/config", false); err == nil {
		t.Fatal("expected .Git/config read to be denied (case-insensitive guard)")
	}

	// Root directory '.' must be denied for writes when AllowedScope is set.
	req := InvokeRequest{
		Role:         workflow.RoleBuilder,
		WorkDir:      workDir,
		Permission:   PermWorktreeWrite,
		AllowedScope: []string{"src"},
	}
	allow, _ := evaluatePermission(req, acp.ToolCallUpdate{
		ToolCallId: "tc-rm-root",
		Kind:       acp.PatchSet(acp.ToolKindDelete),
		Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: "."}}),
	})
	if allow {
		t.Fatal("expected delete '.' under non-empty AllowedScope to be denied")
	}

	// Dangling symlink pointing outside worktree must be refused rather than resolved to parent + raw name.
	linkPath := filepath.Join(workDir, "src", "evil")
	outsideTarget := filepath.Join(parent, "missing-outside.txt")
	if err := os.Symlink(outsideTarget, linkPath); err == nil {
		_, err = isPathAllowed(workDir, []string{"src"}, linkPath, true)
		if err == nil || !strings.Contains(err.Error(), "dangling symlink") {
			t.Fatalf("expected dangling symlink refusal, got %v", err)
		}
	}
}

func TestEvaluatePermissionAllowsCoordinatorMCPToolsInReadOnly(t *testing.T) {
	req := InvokeRequest{
		Role:       workflow.RolePlanner,
		WorkDir:    t.TempDir(),
		Permission: PermReadOnly,
	}
	for _, title := range []string{"dfs-flow_dispatch_tributary", "dfs-flow_list_tributaries"} {
		allow, _ := evaluatePermission(req, acp.ToolCallUpdate{
			ToolCallId: "tc-mcp",
			Kind:       acp.PatchSet(acp.ToolKindOther),
			Title:      acp.PatchSet(title),
		})
		if !allow {
			t.Fatalf("expected coordinator MCP tool %q allowed in read_only", title)
		}
	}
	// 仍严禁任意 edit / delete / execute 工具。
	if allow, _ := evaluatePermission(req, acp.ToolCallUpdate{
		ToolCallId: "tc-exec",
		Kind:       acp.PatchSet(acp.ToolKindExecute),
		Title:      acp.PatchSet("bash"),
	}); allow {
		t.Fatal("expected arbitrary execute tool denied in read_only")
	}
	if allow, _ := evaluatePermission(req, acp.ToolCallUpdate{
		ToolCallId: "tc-mcp-loc",
		Kind:       acp.PatchSet(acp.ToolKindEdit),
		Title:      acp.PatchSet("dfs-flow_dispatch_tributary"),
		Locations:  acp.PatchSet([]acp.ToolCallLocation{{Path: "main.go"}}),
	}); allow {
		t.Fatal("expected tool with file locations denied even if title matches MCP tool")
	}
}
