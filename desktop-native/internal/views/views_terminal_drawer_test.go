package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

type fakeTerminalPane struct {
	text    string
	sel     string
	cleared int
	closed  int
}

func (f *fakeTerminalPane) Render()              { ui.Text(f.text) }
func (f *fakeTerminalPane) SelectedText() string { return f.sel }
func (f *fakeTerminalPane) ClearScreen()         { f.cleared++ }
func (f *fakeTerminalPane) Close() error         { f.closed++; return nil }

func TestWave2TerminalDrawerLifecycleAndActions(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	pane1 := &fakeTerminalPane{text: "TERM-BODY-1", sel: "FAIL TestAlpha"}
	pane2 := &fakeTerminalPane{text: "TERM-BODY-2"}

	var toggled int
	var selectedID, closedID, clearedID, quotedID, externalDir string
	sh := NewWorkbenchShell(st, Actions{
		OnOpenTerminal: func(dir string) { externalDir = dir },
		TerminalActions: TerminalActions{
			OnToggleTerminalDrawer:   func() { toggled++; st.Terminal.Collapsed.Set(!st.Terminal.Collapsed.Peek()) },
			OnSelectTerminalTab:      func(id string) { selectedID = id; st.Terminal.ActiveTabID.Set(id) },
			OnCloseTerminalTab:       func(id string) { closedID = id },
			OnClearTerminal:          func(id string) { clearedID = id },
			OnQuoteTerminalSelection: func(id string) { quotedID = id },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	// 默认折叠：主界面存在「内置终端」开关，不渲染抽屉正文。
	if !st.Terminal.Collapsed.Peek() {
		t.Fatal("expected terminal drawer collapsed by default")
	}
	if err := tt.Click("内置终端"); err != nil {
		t.Fatalf("click toggle terminal button failed: %v", err)
	}
	tt.Frame()
	if toggled != 1 || st.Terminal.Collapsed.Peek() {
		t.Fatalf("expected drawer opened via toggle button, toggled=%d collapsed=%v", toggled, st.Terminal.Collapsed.Peek())
	}
	if !tt.HasText("按 Ctrl+` 或点击「新建」在当前仓库打开内置终端") {
		t.Fatalf("expected empty terminal prompt, got %v", tt.Texts())
	}

	// 挂载两个标签页：第 1 个有选区，第 2 个已退出。
	st.Terminal.Tabs.Set([]TerminalTab{
		{ID: "term-1", Label: "主仓库", Dir: "repo/alpha", HasSelection: true, Pane: pane1},
		{ID: "term-2", Label: "支流 WT", Dir: "wt/auth", Exited: true, ExitCode: 2, Pane: pane2},
	})
	st.Terminal.ActiveTabID.Set("term-1")
	tt.Frame()
	if !tt.HasText("TERM-BODY-1") || !tt.HasText("已退出(2)") {
		t.Fatalf("expected pane 1 content and exited badge, got %v", tt.Texts())
	}

	if err := tt.Click("引用终端选区到对话"); err != nil {
		t.Fatalf("click quote selection failed: %v", err)
	}
	if err := tt.Click("清空终端屏幕"); err != nil {
		t.Fatalf("click clear terminal failed: %v", err)
	}
	if err := tt.Click("在外部终端打开当前目录"); err != nil {
		t.Fatalf("click open external terminal failed: %v", err)
	}
	if quotedID != "term-1" || clearedID != "term-1" || externalDir != "repo/alpha" {
		t.Fatalf("unexpected callbacks: quoted=%q cleared=%q external=%q", quotedID, clearedID, externalDir)
	}

	// 切换标签并关闭标签。
	if err := tt.Click("切换终端:term-2"); err != nil {
		t.Fatalf("click switch tab failed: %v", err)
	}
	tt.Frame()
	if selectedID != "term-2" || !tt.HasText("TERM-BODY-2") {
		t.Fatalf("expected switched to term-2, selected=%q texts=%v", selectedID, tt.Texts())
	}
	if err := tt.Click("关闭终端:term-2"); err != nil {
		t.Fatalf("click close tab failed: %v", err)
	}
	if closedID != "term-2" {
		t.Fatalf("expected closedID=term-2, got %q", closedID)
	}

	// 收起抽屉。
	if err := tt.Click("收起内置终端"); err != nil {
		t.Fatalf("click collapse drawer failed: %v", err)
	}
	tt.Frame()
	if !st.Terminal.Collapsed.Peek() {
		t.Fatal("expected drawer collapsed after close icon")
	}
	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}

func TestWave2InteractiveTakeoverBannerAndActions(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Terminal.Collapsed.Set(false)
	pane := &fakeTerminalPane{text: "INTERACTIVE-OUT"}
	snap := workflow.InteractiveTerminalSnapshot{
		ID:          "it-1",
		TaskTitle:   "人工确认夹具",
		WorktreeDir: "wt/c2",
		PID:         9527,
		Phase:       workflow.InteractivePhaseAwaitingHuman,
		Owner:       workflow.TerminalOwnerAgent,
		WaitReason:  "等待人工输入 continue",
	}
	st.Terminal.Tabs.Set([]TerminalTab{{
		ID:          "interactive:it-1",
		Label:       "人工确认夹具",
		Dir:         "wt/c2",
		Interactive: &snap,
		Pane:        pane,
	}})
	st.Terminal.ActiveTabID.Set("interactive:it-1")

	var took, handed, cancelled string
	sh := NewWorkbenchShell(st, Actions{
		TerminalActions: TerminalActions{
			OnTakeOverInteractive: func(id string) { took = id },
			OnHandBackInteractive: func(id string) { handed = id },
			OnCancelInteractive:   func(id string) { cancelled = id },
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	for _, want := range []string{"等待人工接管", "待接管", "等待原因：等待人工输入 continue", "PID 9527", "不用于密码/验证码/Token"} {
		if !tt.HasText(want) {
			t.Fatalf("missing interactive banner text %q in %v", want, tt.Texts())
		}
	}
	if err := tt.Click("接管键盘"); err != nil {
		t.Fatalf("click take over failed: %v", err)
	}
	if took != "it-1" {
		t.Fatalf("expected took=it-1, got %q", took)
	}

	// 切换为人工接管态，应显示「交回给 Agent」。
	snap.Owner = workflow.TerminalOwnerHuman
	snap.Phase = workflow.InteractivePhaseHumanActive
	cp := snap
	st.Terminal.Tabs.Set([]TerminalTab{{
		ID:          "interactive:it-1",
		Label:       "人工确认夹具",
		Dir:         "wt/c2",
		Interactive: &cp,
		Pane:        pane,
	}})
	tt.Frame()
	if !tt.HasText("人工接管中 · Agent 已阻断") {
		t.Fatalf("expected human_active badge, got %v", tt.Texts())
	}
	if err := tt.Click("交回给 Agent"); err != nil {
		t.Fatalf("click hand back failed: %v", err)
	}
	if err := tt.Click("中止交互进程"); err != nil {
		t.Fatalf("click cancel interactive failed: %v", err)
	}
	if handed != "it-1" || cancelled != "it-1" {
		t.Fatalf("unexpected callbacks: handed=%q cancelled=%q", handed, cancelled)
	}
	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}
