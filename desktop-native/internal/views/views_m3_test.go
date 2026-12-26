package views

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func sampleAgents(t *testing.T) []app.AgentAvailability {
	t.Helper()
	var out []app.AgentAvailability
	raw := `[
		{"profile":{"id":"claude-code","roles":["planner"]},"available":true},
		{"profile":{"id":"codex-cli","roles":["builder"]},"available":true}
	]`
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("unmarshal sample agents: %v", err)
	}
	return out
}

func sampleSessionView(t *testing.T) *app.SessionView {
	t.Helper()
	var sv app.SessionView
	raw := `{
		"session":{"id":"s1","repo":"D:/repo/alpha","repo_name":"alpha","title":"Wave M1 迁移","profile_id":"claude-code"},
		"runtime_status":{"turns":2,"containment":{"mode":"tool-policy","sandbox":"read-only","mcp_attached":true}},
		"tributaries":[{
			"id":"t-auth","session_id":"s1","title":"修复鉴权","worker_profile":"codex-cli","status":"running",
			"worktree_path":"D:/wt/t-auth","worktree_branch":"dfs-flow/t-auth",
			"acceptance":{"has_spec":true,"has_evidence":true,"counts":{"passed":2,"failed":1}}
		}],
		"messages":[
			{"id":"u1","sender":"user","content":"请拆分并行任务"},
			{
				"id":"a1","sender":"assistant","profile_id":"claude-code",
				"content":"已分析：**中文强调**内容正常。",
				"thinking":"分析仓库依赖","thinking_ms":1200,
				"tools":[{"kind":"tool_call","title":"read_file","path":"main.go","status":"ok"}],
				"branch_proposals":[
					{"id":"p1","title":"鉴权修复","brief":"补齐单测","worker_profile":"codex-cli","status":"proposed"},
					{"id":"p2","title":"日志整理","brief":"收敛级别","worker_profile":"codex-cli","status":"proposed"}
				]
			}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &sv); err != nil {
		t.Fatalf("unmarshal sample session: %v", err)
	}
	return &sv
}

func TestM3StreamingProcessBarPersistenceProposalsAndWaterCards(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Agents.Set(sampleAgents(t))
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")
	st.SetLaneStream("s1:main", controller.LaneStreamState{
		SessionID: "s1", LaneID: "main", MessageID: "live-1", ProfileID: "claude-code",
		Thinking: "正在思考流式输出",
		Text:     "实时 **中文** 强调\n```go\nfmt.Println(\"hi\")",
		Tools:    []app.SessionToolEvent{{Kind: "tool_call", Title: "grep_search", Path: "views"}},
	})

	var launched []string
	sh := NewWorkbenchShell(st, Actions{
		OnLaunchProposal: func(_, propID, _ string) {
			launched = append(launched, propID)
		},
		OnSelectLane: func(laneID string) {
			st.ActiveLane.Set(laneID)
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	if !tt.HasText("只读护栏 · MCP") || !tt.HasText("运行中支流") || !tt.HasText("全部启动 (2)") {
		t.Fatalf("expected containment pill, water card, and launch-all button, got %v", tt.Texts())
	}
	if !tt.HasText("验收 2/3") {
		t.Fatalf("expected acceptance summary badge on river chip, got %v", tt.Texts())
	}
	if !tt.HasText("中文强调") || !tt.HasText("实时") {
		t.Fatalf("expected rendered markdown.View and markdown.Stream text, got %v", tt.Texts())
	}

	// Expand live execution process bar, push new delta, confirm it stays expanded.
	if err := tt.Click("执行过程:live-1"); err != nil {
		t.Fatalf("expand live process bar failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("正在思考流式输出") {
		t.Fatalf("expected thinking visible after expand, got %v", tt.Texts())
	}
	st.SetLaneStream("s1:main", controller.LaneStreamState{
		SessionID: "s1", LaneID: "main", MessageID: "live-1", ProfileID: "claude-code",
		Thinking: "正在思考流式输出，新增步骤",
		Text:     "实时 **中文** 强调\n```go\nfmt.Println(\"hi\")\n```\n追加段落。",
		Tools:    []app.SessionToolEvent{{Kind: "tool_call", Title: "grep_search", Path: "views"}, {Kind: "tool_call", Title: "run_test"}},
	})
	tt.Frame()
	if !tt.HasText("正在思考流式输出，新增步骤") {
		t.Fatalf("expected live process bar to remain expanded after streaming delta")
	}

	// Collapse live execution process bar, push another delta, confirm it stays collapsed.
	if err := tt.Click("执行过程:live-1"); err != nil {
		t.Fatalf("collapse live process bar failed: %v", err)
	}
	tt.Frame()
	st.SetLaneStream("s1:main", controller.LaneStreamState{
		SessionID: "s1", LaneID: "main", MessageID: "live-1", ProfileID: "claude-code",
		Thinking: "第三段思考不应冲开折叠",
		Text:     "完成更多文本",
		Tools:    []app.SessionToolEvent{{Kind: "tool_call", Title: "done_step"}},
	})
	tt.Frame()
	if tt.HasText("第三段思考不应冲开折叠") {
		t.Fatalf("expected live process bar to stay collapsed after streaming delta")
	}

	// Launch all proposals.
	if err := tt.Click("全部启动 (2)"); err != nil {
		t.Fatalf("click launch all failed: %v", err)
	}
	if len(launched) != 2 {
		t.Fatalf("expected 2 proposals launched, got %v", launched)
	}

	// Dive into tributary and return to main river.
	if err := tt.Click("支流:t-auth"); err != nil {
		t.Fatalf("click river chip failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("返回主河道") || !tt.HasText("运行测试") || !tt.HasText("打开 Worktree") || !tt.HasText("汇入主线") {
		t.Fatalf("expected tributary banner actions, got %v", tt.Texts())
	}
	if err := tt.Click("返回主河道"); err != nil {
		t.Fatalf("click back to main failed: %v", err)
	}
	tt.Frame()
	if st.ActiveLane.Peek() != "main" {
		t.Fatalf("expected lane back to main, got %q", st.ActiveLane.Peek())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM3ComposerCompletionAndIMEGuard(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Agents.Set(sampleAgents(t))
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")

	sentCount := 0
	sh := NewWorkbenchShell(st, Actions{
		OnSendMain: func(msg, _ string) {
			if strings.TrimSpace(msg) != "" {
				sentCount++
			}
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	// Slash completion popover.
	st.DraftMain.Set("/br")
	tt.Frame()
	if !tt.HasText("/branch") {
		t.Fatalf("expected /branch completion item, got %v", tt.Texts())
	}
	if err := tt.Click("补全:/branch"); err != nil {
		t.Fatalf("click /branch completion failed: %v", err)
	}
	tt.Frame()
	if !st.ShowBranchDrawer.Peek() {
		t.Fatal("expected branch drawer opened by /branch completion")
	}

	// Mention completion popover.
	st.ShowBranchDrawer.Set(false)
	st.DraftMain.Set("请查看 @auth")
	tt.Frame()
	if !tt.HasText("@t-auth") {
		t.Fatalf("expected @t-auth mention completion item, got %v", tt.Texts())
	}
	if err := tt.Click("补全:@t-auth"); err != nil {
		t.Fatalf("click @t-auth completion failed: %v", err)
	}
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "请查看 @t-auth " {
		t.Fatalf("draft after mention completion = %q, want %q", got, "请查看 @t-auth ")
	}

	// Chinese IME composing state: pressing Enter must NOT submit message.
	if err := tt.Focus("协调者输入框"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Compose("nihao", 5)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sentCount != 0 {
		t.Fatalf("expected Enter during IME composing NOT to send, sentCount=%d", sentCount)
	}

	// Clear IME composing state before testing keyboard completion and Enter submit.
	tt.Compose("", 0)
	tt.Frame()

	// Keyboard completion navigation (Down + Tab) and Escape dismiss.
	st.DraftMain.Set("/")
	tt.Frame()
	tt.Key(0, ui.KeyDown) // select /verify
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.CompletionDismissed.Peek() {
		t.Fatal("expected Escape to dismiss completion popover")
	}
	st.DraftMain.Set("@au")
	st.CompletionDismissed.Set(false)
	st.CompletionIdx.Set(0)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "@t-auth " {
		t.Fatalf("expected Tab mention completion '@t-auth ', got %q", got)
	}

	// Non-composing Enter MUST submit message.
	tt.Type("正常发送")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if sentCount != 1 {
		t.Fatalf("expected non-composing Enter to submit once, got %d", sentCount)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM3ComposerSurvivesBackgroundSessionAndSidebarUpdates(t *testing.T) {
	st := NewUIState()
	sv := sampleSessionView(t)
	st.ActiveSession.Set(sv)
	st.Agents.Set(sampleAgents(t))
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")

	var sent []string
	sh := NewWorkbenchShell(st, Actions{
		OnSendMain: func(msg, _ string) { sent = append(sent, msg) },
	})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.Frame()

	if err := tt.Focus("协调者输入框"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Type("输入中的草稿")
	tt.Frame()

	// Mutate ActiveSession (same session ID), TributaryViews, and LeftCollapsed.
	updated := *sv
	updated.RuntimeStatus.Turns = 3
	st.ActiveSession.Set(&updated)
	st.TributaryViews.Set(map[string]app.TributaryView{"t-auth": {Tributary: app.TributaryRecord{ID: "t-auth", SessionID: "s1", Title: "修复鉴权"}}})
	st.LeftCollapsed.Set(true)
	tt.Frame()

	// Focused TextArea must survive and submit intact on Enter.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(sent) != 1 || sent[0] != "输入中的草稿" {
		t.Fatalf("expected draft submitted intact after background updates, got %v", sent)
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
