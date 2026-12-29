package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestComposerCodexMultiControlsAndFooterNoDrop(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-codex",
			Repo:      "D:/repo/alpha",
			Title:     "Codex 多控件",
			ProfileID: "codex-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "codex-acp", Roles: []workflow.Role{workflow.RolePlanner}}, Available: true},
	})
	st.SelectedProfile.Set("codex-acp")
	st.Inspector.Collapsed.Set(false)
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		SessionKey: "s-codex",
		LaneID:     "main",
		ProfileID:  "codex-acp",
		Connected:  true,
		Usage: &workflow.ContextWindowUsage{
			Used:      120000,
			Size:      400000,
			UpdatedAt: time.Now(),
		},
		ConfigOptions: []workflow.SessionConfigOption{
			{
				ID:           "model",
				Name:         "Model",
				Category:     "model",
				CurrentValue: "astra-6.3",
				Options: []workflow.ConfigOptionChoice{
					{Value: "astra-6.3", Name: "6.3 Astra"},
				},
			},
			{
				ID:           "thought_level",
				Name:         "Thinking Level",
				Category:     "thought_level",
				CurrentValue: "high",
				Options: []workflow.ConfigOptionChoice{
					{Value: "high", Name: "High"},
				},
			},
			{
				ID:           "mode",
				Name:         "Mode",
				Category:     "mode",
				CurrentValue: "auto",
				Options: []workflow.ConfigOptionChoice{
					{Value: "auto", Name: "Auto review"},
				},
			},
			{
				ID:           "speed",
				Name:         "Speed",
				CurrentValue: "standard",
				Options: []workflow.ConfigOptionChoice{
					{Value: "standard", Name: "Standard"},
					{Value: "fast", Name: "Fast"},
				},
			},
			{
				ID:           "collaboration_mode",
				Name:         "Collaboration Mode",
				CurrentValue: "pair",
				Options: []workflow.ConfigOptionChoice{
					{Value: "pair", Name: "Pair"},
				},
			},
		},
	})

	var gotID, gotVal string
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnSetConfigOption: func(id, val string) {
				gotID = id
				gotVal = val
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	for _, want := range []string{"协调者", "模型", "思考", "模式", "速度", "协作", "开启新支流", "发送"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q rendered in codex composer, got %v", want, tt.Texts())
		}
	}
	foundUsage := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "上下文") && strings.Contains(txt, "30%") {
			foundUsage = true
			break
		}
	}
	if !foundUsage {
		t.Fatalf("expected context usage footer in codex composer, got %v", tt.Texts())
	}
	if err := tt.Click("原生配置:speed"); err != nil {
		t.Fatalf("open speed select failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Fast"); err != nil {
		t.Fatalf("choose Fast failed: %v", err)
	}
	tt.Frame()
	if gotID != "speed" || gotVal != "fast" {
		t.Fatalf("expected OnSetConfigOption(speed, fast), got (%q, %q)", gotID, gotVal)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}

func TestDiffCompareSelectorShowsCommitSubjectNotRawHash(t *testing.T) {
	const (
		fromSHA = "8ba1adf1218c1b8f00041363b01e66e164a0d88e"
		toSHA   = "f5d3b1c999999999999999999999999999999999"
	)
	sv := sampleSessionView(t)
	sv.Tributaries = []app.TributarySummary{
		{ID: "trib-1", Title: "修复Diff选择器", LatestCommitSHA: toSHA},
	}

	st := NewUIState()
	st.ActiveSession.Set(sv)
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("compare")
	st.Inspector.SelectedFromSHA.Set(fromSHA)
	st.Inspector.SelectedToSHA.Set(toSHA)
	st.Inspector.Graph.Set(&app.GitGraphView{
		Repo:    "D:/repo/alpha",
		Branch:  "main",
		HeadSHA: fromSHA,
		Nodes: []app.GitGraphNode{
			{SHA: fromSHA, ShortSHA: "8ba1adf", Refs: []string{"HEAD -> main"}, Subject: "feat(native-shell): ACP 原生外壳控制"},
			{SHA: toSHA, ShortSHA: "f5d3b1c", Subject: "test(proc): 放宽 ticker 空闲窗口"},
		},
	})

	var gotFrom, gotTo string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnCompareCommits: func(from, to string) {
				gotFrom = from
				gotTo = to
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	allText := strings.Join(tt.Texts(), "\n")
	if strings.Contains(allText, fromSHA) || strings.Contains(allText, toSHA) {
		t.Fatalf("diff compare selector must not show raw 40-char hashes:\n%s", allText)
	}
	if !strings.Contains(allText, "8ba1adf") || !strings.Contains(allText, "feat(native-shell)") {
		t.Fatalf("expected readable from commit label, got:\n%s", allText)
	}
	if !strings.Contains(allText, "[支流] f5d3b1c") || !strings.Contains(allText, "放宽 ticker") {
		t.Fatalf("expected readable tributary target commit label, got:\n%s", allText)
	}

	if err := tt.Click("对调基准与目标"); err != nil {
		t.Fatalf("click swap failed: %v", err)
	}
	tt.Frame()
	if gotFrom != toSHA || gotTo != fromSHA {
		t.Fatalf("swap expected full SHAs (%q, %q), got (%q, %q)", toSHA, fromSHA, gotFrom, gotTo)
	}
	gotFrom, gotTo = "", ""
	if err := tt.Click("对比"); err != nil {
		t.Fatalf("click compare failed: %v", err)
	}
	if gotFrom != toSHA || gotTo != fromSHA {
		t.Fatalf("compare expected full SHAs (%q, %q), got (%q, %q)", toSHA, fromSHA, gotFrom, gotTo)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}

func TestInspectorHeaderNoInlineSyncOverlapAtNarrowWidth(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.Width.Set(320)
	st.Inspector.LastRefreshedAt.Set("20:22:41")

	var refreshed int
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnRefreshInspector: func() { refreshed++ },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	for _, want := range []string{"Git Graph", "改动 Diff", "项目文件"} {
		if !tt.HasText(want) {
			t.Fatalf("expected inspector tab %q at narrow width, got %v", want, tt.Texts())
		}
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "同步 20:22:41") {
			t.Fatalf("inspector header must not render inline sync timestamp %q", txt)
		}
	}
	if err := tt.Click("刷新当前面板"); err != nil {
		t.Fatalf("click refresh failed: %v", err)
	}
	if refreshed != 1 {
		t.Fatalf("expected refreshed=1, got %d", refreshed)
	}
	if err := tt.Click("放大右侧面板"); err != nil {
		t.Fatalf("click maximize failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("收起右侧面板"); err != nil {
		t.Fatalf("click collapse failed: %v", err)
	}
	tt.Frame()
	if !st.Inspector.Collapsed.Peek() {
		t.Fatal("expected inspector collapsed")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) != 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
