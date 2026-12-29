package views

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestModelPickerSearchFavoriteAndDedupe(t *testing.T) {
	choices := make([]workflow.ConfigOptionChoice, 0, 45)
	for i := range 43 {
		choices = append(choices, workflow.ConfigOptionChoice{
			Value: fmt.Sprintf("vendor/model-%02d", i),
			Name:  fmt.Sprintf("Model %02d", i),
			Group: "OpenCode",
		})
	}
	// Duplicate entry must be deduped.
	choices = append(choices, workflow.ConfigOptionChoice{Value: "vendor/model-05", Name: "Model 05 Dup", Group: "OpenCode"})
	choices = append(choices, workflow.ConfigOptionChoice{Value: "anthropic/claude-opus-4", Name: "Claude Opus 4", Group: "Anthropic"})

	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-mp",
			Repo:      "D:/repo/alpha",
			Title:     "模型选择器",
			ProfileID: "opencode-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "opencode-acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	})
	st.SelectedProfile.Set("opencode-acp")
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		SessionKey: "s-mp",
		LaneID:     "main",
		ProfileID:  "opencode-acp",
		Connected:  true,
		ConfigOptions: []workflow.SessionConfigOption{
			{
				ID:           "model",
				Name:         "Model",
				Category:     "model",
				CurrentValue: "vendor/model-00",
				Options:      choices,
			},
		},
	})

	var gotCfgID, gotVal, gotFav string
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnSetConfigOption: func(cfgID, val string) {
				gotCfgID = cfgID
				gotVal = val
			},
			OnToggleFavoriteModel: func(val string) {
				gotFav = val
				cur := slices.Clone(st.Controls.FavoriteModels.Peek())
				cur = append(cur, val)
				st.Controls.FavoriteModels.Set(cur)
			},
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 900)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Open searchable model picker via trigger button.
	if err := tt.Click("原生配置:model"); err != nil {
		t.Fatalf("open model picker failed: %v", err)
	}
	tt.Frame()
	if tt.HasText("Model 05 Dup") {
		t.Fatal("expected duplicate model value deduped")
	}

	// Search filters list down to Claude Opus 4 (Model 01 is not the active trigger and must disappear).
	st.Controls.ModelPickerQuery.Set("opus")
	tt.Frame()
	if !tt.HasText("Claude Opus 4") || tt.HasText("Model 01") {
		t.Fatalf("expected search to filter models to Claude Opus 4, got %v", tt.Texts())
	}

	// Toggle favorite pins model under 已收藏.
	if err := tt.Click("收藏模型:anthropic/claude-opus-4"); err != nil {
		t.Fatalf("click favorite failed: %v", err)
	}
	tt.Frame()
	if gotFav != "anthropic/claude-opus-4" || !tt.HasText("已收藏") {
		t.Fatalf("expected favorited model pinned under 已收藏, gotFav=%q texts=%v", gotFav, tt.Texts())
	}

	// Selecting model calls OnSetConfigOption and closes dialog.
	if err := tt.Click("Claude Opus 4"); err != nil {
		t.Fatalf("select Claude Opus 4 failed: %v", err)
	}
	tt.Frame()
	if gotCfgID != "model" || gotVal != "anthropic/claude-opus-4" || st.Controls.ModelPickerOpen.Peek() {
		t.Fatalf("unexpected select outcome: cfg=%q val=%q open=%v", gotCfgID, gotVal, st.Controls.ModelPickerOpen.Peek())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
