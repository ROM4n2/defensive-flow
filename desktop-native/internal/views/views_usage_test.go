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

func TestFormatDurationShort(t *testing.T) {
	cases := []struct {
		ms   int64
		want string
	}{
		{0, ""},
		{-5, ""},
		{850, "850ms"},
		{4000, "4s"},
		{4200, "4.2s"},
		{72000, "1m12s"},
	}
	for _, tc := range cases {
		if got := formatDurationShort(tc.ms); got != tc.want {
			t.Fatalf("formatDurationShort(%d) = %q, want %q", tc.ms, got, tc.want)
		}
	}
}

func TestContextTelemetryPopoverAndActions(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-tel",
			Repo:      "D:/repo/alpha",
			Title:     "遥测会话",
			ProfileID: "codex-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "codex-acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	})
	st.SelectedProfile.Set("codex-acp")
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		SessionKey: "s-tel",
		LaneID:     "main",
		ProfileID:  "codex-acp",
		Connected:  true,
		Usage:      &workflow.ContextWindowUsage{Used: 820000, Size: 1000000},
		Telemetry: &workflow.TurnTelemetry{
			Protocol:         "acp",
			Turns:            3,
			LastDurationMs:   4200,
			InputTokens:      15000,
			OutputTokens:     2400,
			CachedReadTokens: 8000,
			TotalTokens:      25400,
		},
		Commands: []workflow.SlashCommand{{Name: "review", Source: "agent"}},
	})

	var compactCalls, freshCalls int
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnTriggerCompact:    func() { compactCalls++ },
			OnStartFreshSession: func() { freshCalls++ },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.Frame()

	// L0 显示紧凑耗时。
	if !tt.HasText("· 4.2s") {
		t.Fatalf("expected L0 latency badge · 4.2s, got %v", tt.Texts())
	}

	// 打开 L1 Popover：未声明 compact 时不应显示压缩按钮。
	if err := tt.Click("会话上下文与遥测"); err != nil {
		t.Fatalf("click telemetry anchor failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"协议层轮次遥测", "轮次 3 · 最近耗时 4.2s", "输入 15K", "来自最新 usage_update", "新建干净对话"} {
		if !tt.HasText(want) {
			t.Fatalf("popover missing %q in %v", want, tt.Texts())
		}
	}
	if tt.HasText("压缩上下文 (/compact)") {
		t.Fatalf("unexpected compact button when agent did not declare compact")
	}

	// 点击新建干净对话应关闭 Popover 并触发回调。
	if err := tt.Click("新建干净对话"); err != nil {
		t.Fatalf("click fresh session failed: %v", err)
	}
	tt.Frame()
	if freshCalls != 1 || st.Controls.ContextPopoverOpen.Peek() {
		t.Fatalf("expected freshCalls=1 and popover closed, got %d open=%v", freshCalls, st.Controls.ContextPopoverOpen.Peek())
	}

	// 声明 /compact 后重新打开，应出现并触发压缩按钮。
	snap := st.Controls.Snapshot.Peek()
	snap.Commands = []workflow.SlashCommand{{Name: "compact", Source: "agent"}}
	st.Controls.Snapshot.Set(snap)
	st.Controls.ContextPopoverOpen.Set(true)
	tt.Frame()
	if err := tt.Click("压缩上下文 (/compact)"); err != nil {
		t.Fatalf("click compact failed: %v", err)
	}
	tt.Frame()
	if compactCalls != 1 {
		t.Fatalf("expected compactCalls=1, got %d", compactCalls)
	}
	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}
