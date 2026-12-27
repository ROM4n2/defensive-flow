package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

func TestM4CommandPaletteShortcutsFilterAndDispatch(t *testing.T) {
	st := NewUIState()
	st.Admin.Extensions.Set(app.ExtensionCatalog{
		Commands: []app.CommandContribution{
			{ID: "project.add", Title: "添加本地项目文件夹", Category: "项目", When: "always"},
			{ID: "session.new", Title: "在当前项目新建协调者对话", Category: "会话", When: "hasProject"},
			{ID: "session.abort", Title: "中止当前会话", Category: "会话", When: "hasSession"},
			{ID: "settings.open", Title: "打开设置与诊断日志", Category: "工作台", When: "always"},
		},
	})
	st.Projects.Set([]app.ProjectGroup{{Repo: "D:/repo/demo", RepoName: "demo"}})

	var dispatched []string
	var selectedRepo string
	sh := NewWorkbenchShell(st, Actions{
		OnSelectProject: func(repo string) { selectedRepo = repo },
		AdminActions: AdminActions{
			OnRunPaletteCommand: func(id string) { dispatched = append(dispatched, id) },
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	// Cmd+K opens palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if !st.Admin.PaletteOpen.Peek() {
		t.Fatal("expected Cmd+K to open CommandPalette")
	}
	// Without project/session, hasProject/hasSession commands are hidden.
	if tt.HasText("在当前项目新建协调者对话") || tt.HasText("中止当前会话") {
		t.Fatalf("expected gated commands hidden without project/session, got %v", tt.Texts())
	}

	// Escape closes without dispatching.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if st.Admin.PaletteOpen.Peek() || len(dispatched) != 0 {
		t.Fatalf("expected Escape to close without dispatch, open=%v dispatched=%v", st.Admin.PaletteOpen.Peek(), dispatched)
	}

	// Set project, open with Cmd+Shift+P, filter and press Enter.
	st.SelectedRepo.Set("D:/repo/demo")
	tt.Key(ui.Cmd|ui.Shift, ui.KeyP)
	tt.Frame()
	if !st.Admin.PaletteOpen.Peek() {
		t.Fatal("expected Cmd+Shift+P to open CommandPalette")
	}
	if !tt.HasText("在当前项目新建协调者对话") {
		t.Fatalf("expected hasProject command visible, got %v", tt.Texts())
	}
	st.Admin.PaletteSelectedIdx.Set(2)
	st.Admin.PaletteQuery.Set("settings.open")
	tt.Frame()
	if got := st.Admin.PaletteSelectedIdx.Peek(); got != 0 {
		t.Fatalf("expected PaletteSelectedIdx reset to 0 on query change, got %d", got)
	}
	if err := tt.Focus("命令搜索框"); err != nil {
		t.Fatalf("focus palette search failed: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if st.Admin.PaletteOpen.Peek() {
		t.Fatal("expected Enter to close CommandPalette")
	}
	if len(dispatched) != 1 || dispatched[0] != "settings.open" {
		t.Fatalf("expected dispatched=[settings.open], got %v", dispatched)
	}

	// Selecting a project entry dispatches OnSelectProject.
	st.Admin.PaletteOpen.Set(true)
	st.Admin.PaletteQuery.Set("D:/repo/demo")
	tt.Frame()
	if err := tt.Click("命令项:proj:D:/repo/demo"); err != nil {
		t.Fatalf("click project palette item failed: %v", err)
	}
	tt.Frame()
	if selectedRepo != "D:/repo/demo" {
		t.Fatalf("expected selectedRepo=D:/repo/demo, got %q", selectedRepo)
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestM4TopBannersAndToastOverlay(t *testing.T) {
	st := NewUIState()
	st.LastError.Set(&app.AppError{
		Code:      "run_locked",
		Message:   "会话繁忙",
		Detail:    "请稍后重试",
		Retryable: true,
	})
	st.StatusNotice.Set("已保存设置")

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	for _, want := range []string{"[run_locked] 会话繁忙", "可重试", "请稍后重试", "已保存设置"} {
		if !tt.HasText(want) {
			t.Fatalf("expected banner/toast text %q, got %v", want, tt.Texts())
		}
	}

	if err := tt.Click("关闭提示"); err != nil {
		t.Fatalf("dismiss error banner failed: %v", err)
	}
	if err := tt.Click("关闭状态提示"); err != nil {
		t.Fatalf("dismiss toast failed: %v", err)
	}
	tt.Frame()
	if st.LastError.Peek() != nil || st.StatusNotice.Peek() != "" {
		t.Fatalf("expected error and notice cleared")
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}

func TestM4SafeRenderCatchesPanicRedactsAndRecovers(t *testing.T) {
	st := NewUIState()
	shouldPanic := true
	var gotMsg, gotStack string
	render := func() {
		SafeRender(st, func(msg, stack string) {
			gotMsg = msg
			gotStack = stack
		}, func() {
			if shouldPanic {
				panic("boom sk-proj-1234567890abcdef1234")
			}
			ui.Text("正常界面内容")
		})
	}

	tt := ui.NewTester(render, 800, 600)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if !tt.HasText("界面遇到渲染异常") || !tt.HasText("恢复界面") {
		t.Fatalf("expected degraded fallback panel, got %v", tt.Texts())
	}
	if strings.Contains(gotMsg, "sk-proj-1234567890abcdef1234") || !strings.Contains(gotMsg, "[REDACTED]") {
		t.Fatalf("expected panic message redacted, got %q", gotMsg)
	}
	if strings.TrimSpace(gotStack) == "" {
		t.Fatal("expected non-empty stack trace")
	}

	shouldPanic = false
	if err := tt.Click("恢复界面"); err != nil {
		t.Fatalf("click recover failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("正常界面内容") {
		t.Fatalf("expected recovered normal UI, got %v", tt.Texts())
	}
	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("owned writes: %v", w)
	}
}
