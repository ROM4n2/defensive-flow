package views

import (
	"fmt"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestComposerCompletionTabEnterCursorAndScroll(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Agents.Set(sampleAgents(t))
	st.SelectedProfile.Set("claude-code")
	st.WorkerProfile.Set("codex-cli")

	cmds := []workflow.SlashCommand{
		{Name: "compact", Description: "压缩上下文"},
		{Name: "init", Description: "初始化项目配置"},
		{Name: "review", Description: "代码审阅"},
	}
	for i := 1; i <= 10; i++ {
		cmds = append(cmds, workflow.SlashCommand{
			Name:        fmt.Sprintf("cmd-%02d", i),
			Description: fmt.Sprintf("示例命令 %d", i),
		})
	}
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		Connected: true,
		Commands:  cmds,
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	// 1) 真实键入 "/" 后按 Down 选到 agent 命令并按 Tab，验证补全内容与光标在末尾。
	if err := tt.Focus("协调者输入框"); err != nil {
		t.Fatalf("focus composer failed: %v", err)
	}
	tt.Type("/")
	tt.Frame()
	// 内置有 /branch, /verify, /term, /clear, /btw (5 项)，再按 5 次 Down 选中 /compact。
	for range 5 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "/compact " {
		t.Fatalf("after Tab completion draft = %q, want %q", got, "/compact ")
	}
	tt.Type("hi")
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "/compact hi" {
		t.Fatalf("cursor after Tab completion did not move to end: draft = %q, want %q", got, "/compact hi")
	}

	// 2) 清空后用 Enter 补全 agent 命令，验证光标在末尾。
	st.DraftMain.Set("")
	tt.Frame()
	if err := tt.Focus("协调者输入框"); err != nil {
		t.Fatalf("refocus composer failed: %v", err)
	}
	tt.Type("/")
	tt.Frame()
	// 按 6 次 Down 选中 /init。
	for range 6 {
		tt.Key(0, ui.KeyDown)
	}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "/init " {
		t.Fatalf("after Enter completion draft = %q, want %q", got, "/init ")
	}
	tt.Type("ok")
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "/init ok" {
		t.Fatalf("cursor after Enter completion did not move to end: draft = %q, want %q", got, "/init ok")
	}

	// 3) 12+ 条命令连按 Down 至最后一项，验证索引正确、无 panic、无未追踪读取或越权写入。
	st.DraftMain.Set("/")
	st.CompletionDismissed.Set(false)
	st.CompletionIdx.Set(0)
	tt.Frame()
	// 5 builtin + 13 agent = 18 items，按 17 次 Down 到最后一项。
	for range 17 {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	if got := st.CompletionIdx.Peek(); got != 17 {
		t.Fatalf("expected CompletionIdx=17 at last item, got %d", got)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if got := st.DraftMain.Peek(); got != "/cmd-10 " {
		t.Fatalf("expected last item '/cmd-10 ' after Tab, got %q", got)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
