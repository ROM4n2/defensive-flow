package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestComposerNativeSlashCompletionAndControls(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-ctrl",
			Repo:      "D:/repo/alpha",
			Title:     "原生控制",
			ProfileID: "agy-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "agy-acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	})
	st.SelectedProfile.Set("agy-acp")
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		SessionKey: "s-ctrl",
		LaneID:     "main",
		ProfileID:  "agy-acp",
		Connected:  true,
		Commands: []workflow.SlashCommand{
			{Name: "review", Description: "审查当前改动", InputHint: "ref", Source: "agent"},
			{Name: "compact", Description: "压缩历史上下文", Source: "agent"},
		},
		ConfigOptions: []workflow.SessionConfigOption{
			{
				ID:           "model",
				Name:         "Model",
				Category:     "model",
				CurrentValue: "gemini-4-neon",
				Options: []workflow.ConfigOptionChoice{
					{Value: "gemini-4-neon", Name: "Gemini Neon"},
					{Value: "claude-opus", Name: "Claude Opus"},
				},
			},
			{
				ID:           "thought_level",
				Name:         "Thinking Level",
				Category:     "thought_level",
				CurrentValue: "high",
				Options: []workflow.ConfigOptionChoice{
					{Value: "low", Name: "Low"},
					{Value: "high", Name: "High"},
				},
			},
			{
				ID:           "mode",
				Name:         "Mode",
				Category:     "mode",
				CurrentValue: "default",
				Options: []workflow.ConfigOptionChoice{
					{Value: "default", Name: "Default"},
					{Value: "plan", Name: "Plan"},
				},
			},
		},
	})

	var gotCfgID, gotCfgVal string
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnSetConfigOption: func(configID, value string) {
				gotCfgID = configID
				gotCfgVal = value
			},
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Verify model, thought_level, mode dropdowns render.
	if !tt.HasText("模型") || !tt.HasText("思考") || !tt.HasText("模式") {
		t.Fatalf("expected native config labels, got %v", tt.Texts())
	}

	// Verify clicking '/' shows both builtin and native commands, and picking native inserts draft.
	st.DraftMain.Set("请帮我 /rev")
	tt.Frame()
	if !tt.HasText("/review") || !tt.HasText("原生") {
		t.Fatalf("expected native /review completion row, got %v", tt.Texts())
	}
	if err := tt.Click("补全:/review"); err != nil {
		t.Fatalf("click /review completion failed: %v", err)
	}
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "请帮我 /review " {
		t.Fatalf("expected native command inserted into draft, got %q", got)
	}

	// Verify switching config option triggers callback cleanly.
	if err := tt.Click("原生配置:model"); err != nil {
		t.Fatalf("open model select failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Claude Opus"); err != nil {
		t.Fatalf("choose Claude Opus failed: %v", err)
	}
	tt.Frame()
	if gotCfgID != "model" || gotCfgVal != "claude-opus" {
		t.Fatalf("expected OnSetConfigOption(model, claude-opus), got (%q, %q)", gotCfgID, gotCfgVal)
	}

	// Verify undeclared capabilities hide native dropdowns.
	st.Controls.Reset()
	tt.Frame()
	if tt.HasText("原生配置:model") || tt.HasText("思考") {
		t.Fatalf("expected controls hidden when disconnected/undeclared")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
