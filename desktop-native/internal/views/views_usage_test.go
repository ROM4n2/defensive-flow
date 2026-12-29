package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestContextUsageInfo(t *testing.T) {
	tests := []struct {
		name      string
		usage     *workflow.ContextWindowUsage
		wantParts []string
		wantRatio float64
		wantTier  int
	}{
		{
			name:      "nil usage",
			usage:     nil,
			wantParts: []string{"上下文 未知"},
			wantRatio: 0,
			wantTier:  -1,
		},
		{
			name:      "zero size",
			usage:     &workflow.ContextWindowUsage{Used: 1200, Size: 0},
			wantParts: []string{"上下文 未知"},
			wantRatio: 0,
			wantTier:  -1,
		},
		{
			name:      "zero of 1M",
			usage:     &workflow.ContextWindowUsage{Used: 0, Size: 1048576},
			wantParts: []string{"0 / 1M", "0%"},
			wantRatio: 0,
			wantTier:  0,
		},
		{
			name:      "55 percent tier 1",
			usage:     &workflow.ContextWindowUsage{Used: 550000, Size: 1000000},
			wantParts: []string{"550K / 1M", "55%"},
			wantRatio: 0.55,
			wantTier:  1,
		},
		{
			name:      "80 percent tier 2",
			usage:     &workflow.ContextWindowUsage{Used: 800000, Size: 1000000},
			wantParts: []string{"800K / 1M", "80%"},
			wantRatio: 0.80,
			wantTier:  2,
		},
		{
			name:      "95 percent tier 3",
			usage:     &workflow.ContextWindowUsage{Used: 950000, Size: 1000000},
			wantParts: []string{"950K / 1M", "95%"},
			wantRatio: 0.95,
			wantTier:  3,
		},
		{
			name:      "used exceeds size clamps ratio",
			usage:     &workflow.ContextWindowUsage{Used: 1200000, Size: 1000000},
			wantParts: []string{"1.2M / 1M", "120%"},
			wantRatio: 1,
			wantTier:  3,
		},
		{
			name:      "fractional K formatting",
			usage:     &workflow.ContextWindowUsage{Used: 12300, Size: 100000},
			wantParts: []string{"12.3K / 100K", "12%"},
			wantRatio: 0.123,
			wantTier:  0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text, ratio, tier := contextUsageInfo(tc.usage)
			if tier != tc.wantTier {
				t.Fatalf("tier = %d, want %d (text=%q)", tier, tc.wantTier, text)
			}
			if ratio != tc.wantRatio {
				t.Fatalf("ratio = %v, want %v", ratio, tc.wantRatio)
			}
			for _, part := range tc.wantParts {
				if !strings.Contains(text, part) {
					t.Fatalf("text %q missing %q", text, part)
				}
			}
		})
	}
}

func TestComposerContextUsageRendering(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-ctrl",
			Repo:      "D:/repo/alpha",
			Title:     "用量测试会话",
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
		Usage:      nil,
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if !tt.HasText("上下文 未知") {
		t.Fatalf("expected unknown context usage when Usage is nil, got %v", tt.Texts())
	}

	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		SessionKey: "s-ctrl",
		LaneID:     "main",
		ProfileID:  "agy-acp",
		Connected:  true,
		Usage: &workflow.ContextWindowUsage{
			Used:      943718,
			Size:      1048576,
			UpdatedAt: time.Now(),
		},
	})
	tt.Frame()

	found90 := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "90%") {
			found90 = true
			break
		}
	}
	if !found90 {
		t.Fatalf("expected rendered context usage containing 90%%, got %v", tt.Texts())
	}

	st.Controls.Reset()
	tt.Frame()
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "上下文 ") {
			t.Fatalf("expected context usage hidden after Reset, found %q", txt)
		}
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
