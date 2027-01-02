package views

import (
	"slices"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

type countingTerminalPane struct {
	text    string
	renders int
	closed  int
}

func (p *countingTerminalPane) Render() {
	p.renders++
	ui.Text(p.text)
}
func (p *countingTerminalPane) SelectedText() string { return "" }
func (p *countingTerminalPane) ClearScreen()         {}
func (p *countingTerminalPane) Close() error         { p.closed++; return nil }

func TestTerminalDockSwitchNoDoubleMountAndNoClose(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	pane := &countingTerminalPane{text: "SINGLE-MOUNT-TERM"}
	st.Terminal.Tabs.Set([]TerminalTab{{ID: "term-1", Label: "主仓库", Dir: "repo/alpha", Pane: pane}})
	st.Terminal.ActiveTabID.Set("term-1")
	st.Terminal.Collapsed.Set(false)
	st.Terminal.DockMode.Set(workflow.TerminalDockBottom)

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("SINGLE-MOUNT-TERM") {
		t.Fatalf("expected terminal rendered at bottom dock, got %v", tt.Texts())
	}
	if tt.HasText("插件 · 预留") {
		t.Fatal("removed dead sidebar placeholder 插件 · 预留 must not render")
	}

	// 切到右侧停靠位：仅渲染 1 次，不双挂载且不关闭底层 Pane。
	before := pane.renders
	if err := tt.Click("切换终端停靠位置"); err != nil {
		t.Fatalf("click dock right failed: %v", err)
	}
	tt.Frame()
	if st.Terminal.DockMode.Peek() != workflow.TerminalDockRight {
		t.Fatalf("expected DockMode=right, got %q", st.Terminal.DockMode.Peek())
	}
	if st.Inspector.TabID() != InspectorTabTerminal || st.Inspector.Collapsed.Peek() {
		t.Fatalf("expected inspector opened on terminal tab, tab=%q collapsed=%v", st.Inspector.TabID(), st.Inspector.Collapsed.Peek())
	}
	if delta := pane.renders - before; delta != 1 {
		t.Fatalf("expected exactly 1 render after switching to right dock (no double mount), got delta=%d", delta)
	}
	if pane.closed != 0 {
		t.Fatalf("dock switch must never close terminal pane, closed=%d", pane.closed)
	}

	// 切回底部停靠位：同样仅 1 次挂载且隐藏检查器终端标签。
	before = pane.renders
	if err := tt.Click("切换终端停靠位置"); err != nil {
		t.Fatalf("click dock bottom failed: %v", err)
	}
	tt.Frame()
	if st.Terminal.DockMode.Peek() != workflow.TerminalDockBottom {
		t.Fatalf("expected DockMode=bottom, got %q", st.Terminal.DockMode.Peek())
	}
	if st.Inspector.TabsState().TerminalVisible.Peek() || st.Inspector.TabID() == InspectorTabTerminal {
		t.Fatalf("expected terminal tab hidden after docking bottom, visible=%v tab=%q", st.Inspector.TabsState().TerminalVisible.Peek(), st.Inspector.TabID())
	}
	if delta := pane.renders - before; delta != 1 {
		t.Fatalf("expected exactly 1 render after switching to bottom dock (no double mount), got delta=%d", delta)
	}
	if pane.closed != 0 {
		t.Fatalf("dock switch must never close terminal pane, closed=%d", pane.closed)
	}

	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}

func TestInspectorTabsStableMappingAndNarrowWrap(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Inspector.Collapsed.Set(false)
	st.Inspector.Width.Set(320)

	var seenTabs []string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnChangeInspectorTab: func(tabID string) { seenTabs = append(seenTabs, tabID) },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	for _, want := range []string{"Git Graph", "改动 Diff", "项目文件", "旁聊"} {
		if !tt.HasText(want) {
			t.Fatalf("expected inspector tab %q at 320px narrow width, got %v", want, tt.Texts())
		}
	}
	texts := tt.Texts()
	if slices.Contains(texts, "预览") || slices.Contains(texts, "终端") {
		t.Fatalf("on-demand tabs preview/terminal must stay hidden by default, got %v", texts)
	}

	// 点击旁聊标签并按需显示预览与终端。
	if err := tt.Click("旁聊"); err != nil {
		t.Fatalf("click side_chat tab failed: %v", err)
	}
	tt.Frame()
	if st.Inspector.TabID() != InspectorTabSideChat || st.Inspector.ActiveTab.Peek() != -1 {
		t.Fatalf("expected side_chat active with legacy=-1, tab=%q legacy=%d", st.Inspector.TabID(), st.Inspector.ActiveTab.Peek())
	}
	if !tt.HasText("只读旁聊") || !tt.HasText("随时在旁聊中追问") {
		t.Fatalf("expected wired side_chat tab content, got %v", tt.Texts())
	}

	ts := st.Inspector.TabsState()
	ts.SetPreviewVisible(st.Inspector, true)
	st.Inspector.SetTabID(InspectorTabPreview)
	tt.Frame()
	if !tt.HasText("预览") || !tt.HasText("暂无预览产物") {
		t.Fatalf("expected preview tab and empty state, got %v", tt.Texts())
	}

	// 隐藏 preview 时应回退到有效的非终端标签。
	ts.SetTerminalVisible(st.Inspector, true)
	tt.Frame()
	if idx := ts.SegIndex.Peek(); idx != 4 {
		t.Fatalf("expected preview at SegIndex=4, got %d", idx)
	}
	ts.SetPreviewVisible(st.Inspector, false)
	tt.Frame()
	if st.Inspector.TabID() != InspectorTabSideChat {
		t.Fatalf("expected fallback to side_chat after hiding preview, got %q", st.Inspector.TabID())
	}
	if len(seenTabs) == 0 || seenTabs[0] != InspectorTabSideChat {
		t.Fatalf("expected OnChangeInspectorTab(side_chat), got %v", seenTabs)
	}

	// 外部兼容写 ActiveTab(1) 仍可切回 diff。
	st.Inspector.ActiveTab.Set(1)
	tt.Frame()
	if st.Inspector.TabID() != InspectorTabDiff || ts.SegIndex.Peek() != 1 {
		t.Fatalf("expected legacy ActiveTab=1 synced to diff, tab=%q seg=%d", st.Inspector.TabID(), ts.SegIndex.Peek())
	}

	if u, ow := tt.Untracked(), tt.OwnedWrites(); len(u) != 0 || len(ow) != 0 {
		t.Fatalf("reactivity leak untracked=%v owned=%v", u, ow)
	}
}
