package app

import (
	"path/filepath"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestExternalMCPSettingsValidationAndRepoScoping(t *testing.T) {
	cfgDir := filepath.Join(t.TempDir(), "cfg")
	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: filepath.Join(t.TempDir(), "sessions"),
		IndexStore:  NewFileRunIndexStore(filepath.Join(cfgDir, "index.json")),
		AgentStore:  NewFileAgentConfigStore(filepath.Join(cfgDir, "agents.json")),
		DiagLog:     NewFileDiagLogStore(filepath.Join(cfgDir, "diag.jsonl")),
	})

	// Reject reserved name.
	badReserved := []workflow.ExternalMCPServer{{Name: "dfs-flow", Transport: workflow.MCPTransportHTTP, URL: "http://127.0.0.1:9999/mcp"}}
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{ExternalMCPServers: &badReserved}); err == nil {
		t.Fatal("expected reserved name rejection")
	}

	// Reject duplicate names (case-insensitive).
	dup := []workflow.ExternalMCPServer{
		{Name: "Context7", Transport: workflow.MCPTransportStdio, Command: "node"},
		{Name: "context7", Transport: workflow.MCPTransportHTTP, URL: "https://example.com/mcp"},
	}
	if _, err := svc.UpdateSettings(UpdateSettingsRequest{ExternalMCPServers: &dup}); err == nil {
		t.Fatal("expected duplicate name rejection")
	}

	disabled := false
	enabled := true
	repoA := filepath.Join(t.TempDir(), "repo-a")
	repoB := filepath.Join(t.TempDir(), "repo-b")
	valid := []workflow.ExternalMCPServer{
		{Name: "global-stdio", Transport: workflow.MCPTransportStdio, Command: "node", Args: []string{"srv.js"}, Enabled: &enabled},
		{Name: "scoped-a", Transport: workflow.MCPTransportHTTP, URL: "http://127.0.0.1:8081/mcp", RepoScope: repoA},
		{Name: "off-sse", Transport: workflow.MCPTransportSSE, URL: "http://127.0.0.1:8082/sse", Enabled: &disabled},
	}
	ws, err := svc.UpdateSettings(UpdateSettingsRequest{ExternalMCPServers: &valid})
	if err != nil {
		t.Fatalf("UpdateSettings valid failed: %v", err)
	}
	if len(ws.ExternalMCPServers) != 3 {
		t.Fatalf("expected 3 servers persisted, got %d", len(ws.ExternalMCPServers))
	}

	gotA := svc.resolveSessionExternalMCPs(repoA)
	if len(gotA) != 2 || gotA[0].Name != "global-stdio" || gotA[1].Name != "scoped-a" {
		t.Fatalf("unexpected repoA MCPs: %+v", gotA)
	}
	gotB := svc.resolveSessionExternalMCPs(repoB)
	if len(gotB) != 1 || gotB[0].Name != "global-stdio" {
		t.Fatalf("unexpected repoB MCPs: %+v", gotB)
	}
}
