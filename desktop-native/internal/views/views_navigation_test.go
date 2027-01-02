package views

import (
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestDeleteSessionCancelAndShortcutsModal(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{{Repo: "repo", RepoName: "demo", Registered: true}})
	st.Sessions.Set([]app.SessionSummary{{ID: "s1", Repo: "repo", RepoName: "demo", Title: "重要对话", ProfileID: "coord"}})
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "重要对话", ProfileID: "coord"},
	})
	st.Nav.CanNavBack.Set(true)
	st.Nav.CanNavForward.Set(false)

	var deleted, backCalls, exportCalls int
	sh := NewWorkbenchShell(st, Actions{
		OnDeleteSession: func(string) { deleted++ },
		NavigationActions: NavigationActions{
			OnNavBack:               func() { backCalls++ },
			OnExportSessionMarkdown: func(string, string, string, bool) { exportCalls++ },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	defer tt.Close()
	tt.Frame()

	// 删除二次确认：取消不会误删。
	_ = tt.Hover("重要对话")
	tt.Frame()
	if err := tt.Click("删除对话:重要对话"); err != nil {
		t.Fatalf("click delete failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("确认删除对话") {
		t.Fatal("expected delete confirmation dialog")
	}
	if err := tt.Click("取消"); err != nil {
		t.Fatalf("click cancel delete failed: %v", err)
	}
	tt.Frame()
	if deleted != 0 {
		t.Fatalf("cancel must not delete session, got %d", deleted)
	}

	// 顶栏后退按钮与导出菜单触发。
	if err := tt.Click("后退导航"); err != nil {
		t.Fatalf("click back nav failed: %v", err)
	}
	if backCalls != 1 {
		t.Fatalf("expected backCalls=1, got %d", backCalls)
	}
	if !tt.HasText("更多 ⋯") {
		t.Fatal("expected 更多 ⋯ menu button in chat header")
	}
	if err := tt.Click("更多操作"); err != nil {
		t.Fatalf("click more menu failed: %v", err)
	}
	tt.Frame()
	for _, want := range []string{"导出 MD（精简）…", "在外部终端打开仓库", "终端停靠：底部", "终端停靠：右侧"} {
		if !tt.HasText(want) {
			t.Fatalf("expected %q in chat header more menu, got %v", want, tt.Texts())
		}
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	_ = exportCalls

	// Ctrl+/ 打开快捷键速查表并展示原生 ShortcutText。
	tt.Key(ui.Cmd, ui.KeySlash)
	tt.Frame()
	if !st.Nav.ShortcutsOpen.Peek() || !tt.HasText("快捷键速查表") || !tt.HasText("按最近使用循环切换对话") {
		t.Fatalf("expected shortcuts modal open, open=%v texts=%v", st.Nav.ShortcutsOpen.Peek(), tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestQueueReorderSendNowAndTelemetrySplit(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "demo", Title: "队列遥测", ProfileID: "coord"},
	})
	st.Media.SetQueueForLane("s1:main", controller.LaneQueueState{
		Paused:      true,
		PauseReason: "等待确认",
		Items: []controller.QueuedPrompt{
			{ID: "q1", Text: "第一条"},
			{ID: "q2", Text: "第二条"},
		},
	})
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		Connected: true,
		Usage:     &workflow.ContextWindowUsage{Used: 50000, Size: 100000},
		Telemetry: &workflow.TurnTelemetry{
			Protocol:               "acp",
			Model:                  "claude-sonnet-4",
			Source:                 "acp_prompt_response",
			Turns:                  2,
			UsageTurns:             1,
			LastDurationMs:         1200,
			InputTokens:            3000,
			OutputTokens:           500,
			TotalTokens:            3500,
			CacheReported:          false,
			CumulativeInputTokens:  9000,
			CumulativeOutputTokens: 1200,
			CumulativeTotalTokens:  10200,
			CumulativeDurationMs:   3400,
		},
	})

	var movedID, sendNowID string
	var movedDelta int
	sh := NewWorkbenchShell(st, Actions{
		ComposerMediaActions: ComposerMediaActions{
			OnMoveQueued:    func(_, id string, d int) { movedID = id; movedDelta = d },
			OnSendQueuedNow: func(_, id string) { sendNowID = id },
		},
	})
	tt := ui.NewTester(sh.Render, 1320, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Click("下移队列:q1"); err != nil {
		t.Fatalf("click move down failed: %v", err)
	}
	if err := tt.Click("立即发送队列:q2"); err != nil {
		t.Fatalf("click send now failed: %v", err)
	}
	if movedID != "q1" || movedDelta != 1 || sendNowID != "q2" {
		t.Fatalf("unexpected queue callbacks: moved=(%q,%d) sendNow=%q", movedID, movedDelta, sendNowID)
	}

	// 忙碌时隐藏「立即发」按钮。
	st.SetMainSending("s1", true)
	tt.Frame()
	if tt.HasText("立即发") {
		t.Fatal("send-now button must be hidden while lane is busy")
	}

	// 展开遥测 Popover，确认分列字段。
	st.Controls.ContextPopoverOpen.Set(true)
	tt.Frame()
	joined := strings.Join(tt.Texts(), "\n")
	for _, want := range []string{"协议层轮次遥测", "模型 claude-sonnet-4", "缓存 未知", "会话累计 · 已计量 1/2 轮", "总计 10.2K"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing telemetry text %q in:\n%s", want, joined)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
