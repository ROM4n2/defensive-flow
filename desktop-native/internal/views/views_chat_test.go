package views

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func sampleM5ChatSession(t *testing.T) *app.SessionView {
	t.Helper()
	var sv app.SessionView
	raw := `{
		"session":{"id":"s1","repo":"D:/repo/alpha","repo_name":"alpha","title":"M2-B 视觉打磨","profile_id":"claude-code"},
		"runtime_status":{"turns":3,"containment":{"mode":"tool-policy","sandbox":"read-only","mcp_attached":true}},
		"tributaries":[
			{"id":"t-run","session_id":"s1","title":"并行主修复","worker_profile":"codex-cli","status":"running","worktree_branch":"dfs-flow/t-run"},
			{"id":"t-l1","session_id":"s1","title":"L1提醒","worker_profile":"codex-cli","status":"needs_attention","confluence_tier":"L1"},
			{"id":"t-l2","session_id":"s1","title":"L2冲突","worker_profile":"codex-cli","status":"error","confluence_tier":"L2"},
			{"id":"t-ok","session_id":"s1","title":"已汇入分支","worker_profile":"codex-cli","status":"done","absorbed":true,"confluence_tier":"L0"}
		],
		"messages":[
			{"id":"u1","sender":"user","content":"请检查河道与消息样式"},
			{"id":"a-err","sender":"assistant","profile_id":"claude-code","status":"error","error":"模拟错误"},
			{"id":"a-can","sender":"assistant","profile_id":"claude-code","status":"cancelled","content":"部分输出"},
			{
				"id":"a1","sender":"assistant","profile_id":"claude-code",
				"content":"已整理：**视觉层**状态正常。",
				"thinking":"检查主题语义令牌与布局间距","thinking_ms":1400,
				"tools":[{"kind":"tool_call","title":"read_file","path":"theme.go","status":"ok","detail":"读取 theme.go 成功"}],
				"branch_proposals":[
					{"id":"p1","title":"补齐测试","brief":"覆盖双主题","worker_profile":"codex-cli","status":"proposed"},
					{"id":"p2","title":"已派分支","brief":"进行中","worker_profile":"codex-cli","status":"launched","tributary_id":"t-run"},
					{"id":"p3","title":"忽略分支","brief":"无需实施","worker_profile":"codex-cli","status":"dismissed"}
				]
			}
		]
	}`
	if err := json.Unmarshal([]byte(raw), &sv); err != nil {
		t.Fatalf("unmarshal sampleM5ChatSession: %v", err)
	}
	return &sv
}

func TestM5ChatRiverComposerAndIMELightDark(t *testing.T) {
	for _, mode := range []string{app.ThemeLight, app.ThemeDark} {
		t.Run(mode, func(t *testing.T) {
			st := NewUIState()
			st.ThemeMode.Set(mode)
			st.LeftCollapsed.Set(true)
			st.Agents.Set(sampleAgents(t))
			st.SelectedProfile.Set("claude-code")
			st.WorkerProfile.Set("codex-cli")
			sv := sampleM5ChatSession(t)
			sv.Messages = nil
			st.ActiveSession.Set(sv)

			var sent []string
			var launchedProp, startedTitle string
			var cancelledMain bool
			sh := NewWorkbenchShell(st, Actions{
				OnSelectLane: func(lane string) { st.ActiveLane.Set(lane) },
				OnSendMain:   func(msg, _ string) { sent = append(sent, msg) },
				OnCancelMain: func() { cancelledMain = true },
				OnStartTributary: func(title, _, _ string) {
					startedTitle = title
				},
				OnLaunchProposal: func(_, propID, _ string) { launchedProp = propID },
			})

			tt := ui.NewTester(sh.Render, 1320, 880)
			defer tt.Close()
			tt.SetScale(1.5)
			tt.Advance(16 * time.Millisecond)
			tt.Frame()

			// Empty chat notice + expand sidebar iconButton.
			if !tt.HasText("和协调者聊聊「alpha」") {
				t.Fatalf("expected empty chat notice, got %v", tt.Texts())
			}
			if err := tt.Click("展开左侧栏"); err != nil {
				t.Fatalf("click expand sidebar failed: %v", err)
			}
			tt.Frame()
			if st.LeftCollapsed.Peek() {
				t.Fatal("expected LeftCollapsed false after clicking 展开左侧栏")
			}

			// Populate full messages, stream, snapshot & quotes.
			full := sampleM5ChatSession(t)
			st.ActiveSession.Set(full)
			st.Snapshot.Set(workflow.SessionSnapshot{
				SchemaVersion: workflow.SnapshotSchemaVersion,
				SessionID:     "s1",
				Tributaries:   []workflow.TributarySnapshot{{TributaryID: "t-run", CandidateSHA: "newsha9999"}},
			})
			st.SetLaneStream("s1:main", controller.LaneStreamState{
				SessionID: "s1", LaneID: "main", MessageID: "live-m5", ProfileID: "claude-code",
				Thinking: "流式思考", Text: "实时输出 **Markdown** 内容",
			})
			st.Delivery.AddQuote("s1:main", controller.EvidenceQuote{
				ID: "q-fresh", Source: controller.QuoteSourceDiff, Path: "chat_pane.go", StartLine: 10, EndLine: 20, CandidateSHA: "newsha9999",
			})
			st.Delivery.AddQuote("s1:t-run", controller.EvidenceQuote{
				ID: "q-stale", Source: controller.QuoteSourceLog, Path: "run.log", StartLine: 3, CandidateSHA: "oldsha1234",
			})
			tt.Frame()

			if !tt.HasText("长会话 · 第 3 轮") || !tt.HasText("已取消") || !tt.HasText("出错") || !tt.HasText("运行中支流") {
				t.Fatalf("expected header/status/water cards, got %v", tt.Texts())
			}
			if !tt.HasText("已派发支流：已派分支") || !tt.HasText("已忽略拟派支流：忽略分支") {
				t.Fatalf("expected launched and dismissed proposals, got %v", tt.Texts())
			}

			// Process bar expand/collapse + tool detail.
			if err := tt.Click("执行过程:a1"); err != nil {
				t.Fatalf("expand process bar failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("read_file"); err != nil {
				t.Fatalf("select tool pill failed: %v", err)
			}
			tt.Frame()
			if !tt.HasText("读取 theme.go 成功") {
				t.Fatalf("expected tool detail visible, got %v", tt.Texts())
			}
			if err := tt.Click("执行过程:a1"); err != nil {
				t.Fatalf("collapse process bar failed: %v", err)
			}
			tt.Frame()

			// Launch proposal.
			if err := tt.Click("启动支流"); err != nil {
				t.Fatalf("click launch proposal failed: %v", err)
			}
			if launchedProp != "p1" {
				t.Fatalf("expected p1 launched, got %q", launchedProp)
			}

			// River map switch to t-run, verify stale quote chip & removal, then return to main.
			if err := tt.Click("支流:t-run"); err != nil {
				t.Fatalf("click tributary capsule failed: %v", err)
			}
			tt.Frame()
			if !tt.HasText("旧候选 · oldsha12") {
				t.Fatalf("expected stale quote badge on t-run, got %v", tt.Texts())
			}
			if err := tt.Click("移除引用:q-stale"); err != nil {
				t.Fatalf("remove quote chip failed: %v", err)
			}
			tt.Frame()
			if len(st.Delivery.DraftQuotes.Peek()["s1:t-run"]) != 0 {
				t.Fatal("expected q-stale removed")
			}
			if err := tt.Click("返回主河道"); err != nil {
				t.Fatalf("return main failed: %v", err)
			}
			tt.Frame()

			// Branch drawer open, close via icon button, reopen, quote reply & submit.
			if err := tt.Click("+ 新支流"); err != nil {
				t.Fatalf("open branch drawer failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("关闭新支流抽屉"); err != nil {
				t.Fatalf("close branch drawer failed: %v", err)
			}
			tt.Frame()
			if st.ShowBranchDrawer.Peek() {
				t.Fatal("expected branch drawer closed")
			}
			if err := tt.Click("开启新支流"); err != nil {
				t.Fatalf("reopen branch drawer failed: %v", err)
			}
			tt.Frame()
			st.BranchTitle.Set("视觉任务")
			if err := tt.Click("引用协调者最近回复"); err != nil {
				t.Fatalf("quote last reply failed: %v", err)
			}
			tt.Frame()
			if err := tt.Click("启动并行支流"); err != nil {
				t.Fatalf("start tributary failed: %v", err)
			}
			if startedTitle != "视觉任务" {
				t.Fatalf("expected startedTitle=视觉任务, got %q", startedTitle)
			}

			// Composer completion popup + IME guard + abort toggle.
			st.DraftMain.Set("@run")
			tt.Frame()
			if !tt.HasText("@t-run") {
				t.Fatalf("expected @t-run completion item, got %v", tt.Texts())
			}
			st.DraftMain.Set("")
			tt.Frame()

			if err := tt.Focus("协调者输入框"); err != nil {
				t.Fatalf("focus composer failed: %v", err)
			}
			tt.Compose("zhongwen", 8)
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(sent) != 0 {
				t.Fatalf("IME composing Enter must not send, got %v", sent)
			}
			tt.Compose("", 0)
			tt.Type("确认双主题渲染")
			tt.Frame()
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(sent) != 1 || !strings.Contains(sent[0], "确认双主题渲染") {
				t.Fatalf("expected message sent after IME end, got %v", sent)
			}

			st.SetMainSending("s1", true)
			tt.Frame()
			if err := tt.Click("中止"); err != nil {
				t.Fatalf("click abort failed: %v", err)
			}
			if !cancelledMain {
				t.Fatal("expected OnCancelMain invoked")
			}

			if u := tt.Untracked(); len(u) != 0 {
				t.Fatalf("unexpected untracked reads: %v", u)
			}
			if w := tt.OwnedWrites(); len(w) != 0 {
				t.Fatalf("unexpected owned writes: %v", w)
			}
		})
	}
}

func TestRiverMapHiddenWhenNoTributaries(t *testing.T) {
	st := NewUIState()
	st.Agents.Set(sampleAgents(t))
	st.ActiveSession.Set(&app.SessionView{
		Session:  app.SessionRecord{ID: "s-solo", Repo: "D:/repo/a", RepoName: "a", Title: "独行对话", ProfileID: "claude-code"},
		Messages: []app.SessionMessage{{ID: "m1", Sender: "user", Content: "你好"}},
	})
	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.Frame()
	if slices.Contains(tt.Texts(), "主河道") {
		t.Fatalf("expected river map hidden when session has zero tributaries, got %v", tt.Texts())
	}

	st.ActiveSession.Set(&app.SessionView{
		Session:     app.SessionRecord{ID: "s-solo", Repo: "D:/repo/a", RepoName: "a", Title: "独行对话", ProfileID: "claude-code"},
		Messages:    []app.SessionMessage{{ID: "m1", Sender: "user", Content: "你好"}},
		Tributaries: []app.TributarySummary{{ID: "t1", Title: "并行任务", WorkerProfile: "codex-cli", Status: "running"}},
	})
	tt.Frame()
	if !slices.Contains(tt.Texts(), "主河道") || !tt.HasText("并行任务") {
		t.Fatalf("expected river map shown once tributary exists, got %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
