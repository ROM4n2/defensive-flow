package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestExternalMCPSettingsAndSystemicDupModal(t *testing.T) {
	st := NewUIState()
	var checkedCard *app.ConfluenceCard
	var copied string
	sh := NewWorkbenchShell(st, Actions{
		DeliveryActions: DeliveryActions{
			OnCheckSystemicDuplicates: func(c app.ConfluenceCard) { cp := c; checkedCard = &cp },
		},
		InspectorActions: InspectorActions{
			OnCopyText: func(text, _ string) { copied = text },
		},
	})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "sess-1", Repo: "D:/demo", RepoName: "demo", Title: "Demo", ProfileID: "coord"},
		Messages: []app.SessionMessage{{
			ID: "m1", Sender: "assistant", Kind: "confluence", Status: "completed",
			Confluence: &app.ConfluenceCard{
				TributaryID: "trib-1", Title: "ACP Fork", Tier: "L2",
				SystemicSuggestion: "Guard against busy fork timeout",
			},
		}},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	// L2 duplicate check button triggers callback.
	if err := tt.Click("查重 (gh)"); err != nil {
		t.Fatalf("click dup check failed: %v", err)
	}
	if checkedCard == nil || checkedCard.TributaryID != "trib-1" {
		t.Fatalf("expected dup check callback for trib-1, got %+v", checkedCard)
	}

	// Systemic duplicate modal displays hits and copies URL.
	st.Delivery.SystemicDupQuery.Set("ACP Fork timeout")
	st.Delivery.SystemicDupAvailable.Set(true)
	st.Delivery.SystemicDupHits.Set([]app.SystemicIssueHit{
		{Number: 21, Title: "Workbench roadmap", URL: "https://github.com/ROM4n2/defensive-flow/issues/21", State: "OPEN"},
	})
	st.Delivery.SystemicDupOpen.Set(true)
	tt.Frame()
	if err := tt.Click("复制 Issue 链接:21"); err != nil {
		t.Fatalf("click copy issue url failed: %v", err)
	}
	if copied != "https://github.com/ROM4n2/defensive-flow/issues/21" {
		t.Fatalf("unexpected copied URL: %q", copied)
	}
	st.Delivery.SystemicDupOpen.Set(false)

	// External MCP settings section add and delete.
	st.Admin.SettingsOpen.Set(true)
	st.Admin.MCPFormName.Set("context7")
	st.Admin.MCPFormTransport.Set(0)
	st.Admin.MCPFormCommand.Set("npx")
	st.Admin.MCPFormArgs.Set("-y @upstash/context7-mcp")
	tt.Frame()
	if err := tt.Click("Agent 与扩展"); err != nil {
		t.Fatalf("click agents & ext tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("添加外部 MCP"); err != nil {
		t.Fatalf("click add MCP failed: %v", err)
	}
	got := st.Admin.SettingsExternalMCPs.Peek()
	if len(got) != 1 || got[0].Name != "context7" || got[0].Transport != workflow.MCPTransportStdio {
		t.Fatalf("unexpected external MCPs after add: %+v", got)
	}
	tt.Frame()
	if err := tt.Click("删除外部 MCP:context7"); err != nil {
		t.Fatalf("click delete MCP failed: %v", err)
	}
	if len(st.Admin.SettingsExternalMCPs.Peek()) != 0 {
		t.Fatalf("expected MCP removed, got %+v", st.Admin.SettingsExternalMCPs.Peek())
	}
}
