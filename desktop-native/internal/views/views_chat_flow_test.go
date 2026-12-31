package views

import (
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestWave1PerSessionDraftIsolation(t *testing.T) {
	st := NewUIState()
	st.DraftMain.Set("draft for s1")
	st.SaveMainDraft("s1")

	st.RestoreMainDraft("s2")
	if got := st.DraftMain.Peek(); got != "" {
		t.Fatalf("expected empty draft for s2, got %q", got)
	}
	st.DraftMain.Set("draft for s2")
	st.SaveMainDraft("s2")

	st.RestoreMainDraft("s1")
	if got := st.DraftMain.Peek(); got != "draft for s1" {
		t.Fatalf("expected restored s1 draft, got %q", got)
	}
	st.PruneSessionDraft("s1")
	st.RestoreMainDraft("s1")
	if got := st.DraftMain.Peek(); got != "" {
		t.Fatalf("expected empty draft after prune, got %q", got)
	}
}

func TestWave1MentionFileCompletionAndMessageActions(t *testing.T) {
	st := NewUIState()
	sv := &app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo-a", RepoName: "alpha", Title: "UX 测试", ProfileID: "codex-acp"},
		Messages: []app.SessionMessage{
			{ID: "m1", Sender: "user", Content: "请排查超时原因", CreatedAt: time.Now()},
			{ID: "m2", Sender: "assistant", Content: "执行中断", Status: "error", ProfileID: "codex-acp", CreatedAt: time.Now()},
		},
	}
	st.ActiveSession.Set(sv)
	st.SelectedRepo.Set("repo-a")
	st.ChatFlow.MentionFiles.Set([]app.WorkspaceFileEntry{
		{Path: "internal/app/session.go", Name: "session.go", IsDir: false},
	})

	var copied, retryLane, retryPrompt, searched string
	acts := Actions{
		InspectorActions: InspectorActions{
			OnCopyText: func(text, _ string) { copied = text },
		},
		ChatFlowActions: ChatFlowActions{
			OnMentionFileSearch: func(q string) { searched = q },
			OnRetryMessage: func(lane, prompt string) {
				retryLane = lane
				retryPrompt = prompt
			},
		},
	}

	sh := NewWorkbenchShell(st, acts)
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	// 复制助手消息正文。
	if err := tt.Click("复制消息:m2"); err != nil {
		t.Fatalf("click copy failed: %v", err)
	}
	if copied != "执行中断" {
		t.Fatalf("expected copied message %q, got %q", "执行中断", copied)
	}

	// 重试失败助手消息应携带前一条用户指令。
	if err := tt.Click("重试消息:m2"); err != nil {
		t.Fatalf("click retry failed: %v", err)
	}
	if retryLane != "main" || retryPrompt != "请排查超时原因" {
		t.Fatalf("expected retry (main, 请排查超时原因), got (%q, %q)", retryLane, retryPrompt)
	}

	// 编辑用户消息回填输入框。
	if err := tt.Click("编辑重发:m1"); err != nil {
		t.Fatalf("click edit failed: %v", err)
	}
	if got := st.DraftMain.Peek(); got != "请排查超时原因" {
		t.Fatalf("expected edited draft, got %q", got)
	}

	// @file 补全显示文件徽章与候选，点击后插入 @path。
	st.DraftMain.Set("看下 @sess")
	tt.Frame()
	if !tt.HasText("文件") {
		t.Fatal("expected 文件 badge in @file completion menu")
	}
	if err := tt.Click("补全:@internal/app/session.go"); err != nil {
		t.Fatalf("click completion failed: %v", err)
	}
	if got := st.DraftMain.Peek(); got != "看下 @internal/app/session.go " {
		t.Fatalf("expected file mention applied, got %q", got)
	}

	// OnChange 触发 @file 检索回调。
	st.DraftMain.Set("再看 ")
	tt.Frame()
	if err := tt.Click("协调者输入框"); err != nil {
		t.Fatalf("click composer failed: %v", err)
	}
	tt.Type("@main")
	if searched != "main" {
		t.Fatalf("expected mention search query %q, got %q", "main", searched)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestWave1ShortcutsExpandedComposerAndSidebarFilter(t *testing.T) {
	st := NewUIState()
	st.Projects.Set([]app.ProjectGroup{
		{Repo: "repo-a", RepoName: "alpha", Registered: true},
		{Repo: "repo-b", RepoName: "beta", Registered: true},
	})
	st.Sessions.Set([]app.SessionSummary{
		{ID: "s1", Repo: "repo-a", RepoName: "alpha", Title: "正在运行", ProfileID: "codex-acp", UpdatedAt: time.Now()},
		{ID: "s2", Repo: "repo-b", RepoName: "beta", Title: "待审批会话", ProfileID: "agy-acp", UpdatedAt: time.Now()},
	})
	st.SelectedRepo.Set("repo-a")
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s2", Repo: "repo-b", RepoName: "beta", Title: "待审批会话", ProfileID: "agy-acp"},
	})
	st.SetMainSending("s1", true)
	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{{RequestID: "p1", Title: "运行命令"}})
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		Connected: true,
		ConfigOptions: []workflow.SessionConfigOption{
			{ID: "model", Category: "model", CurrentValue: "m1", Options: []workflow.ConfigOptionChoice{{Value: "m1", Name: "Model 1"}}},
		},
	})

	var newSessRepo, sentMain string
	sh := NewWorkbenchShell(st, Actions{
		OnNewSession: func(repo, _ string) { newSessRepo = repo },
		OnSendMain:   func(msg, _ string) { sentMain = msg },
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	defer tt.Close()
	tt.Frame()

	// 侧栏显示「运行中」与「待处理」徽章。
	if !tt.HasText("运行中") {
		t.Fatal("expected 运行中 badge in sidebar")
	}
	if !tt.HasText("待处理") {
		t.Fatal("expected 待处理 badge in sidebar")
	}

	// 筛选到「待处理」仅保留 s2。
	st.ChatFlow.SidebarFilter.Set(2)
	tt.Frame()
	if tt.HasText("正在运行") {
		t.Fatal("expected working session hidden under 待处理 filter")
	}
	if !tt.HasText("待审批会话") {
		t.Fatal("expected needs_input session visible under 待处理 filter")
	}
	st.ChatFlow.SidebarFilter.Set(0)
	tt.Frame()

	// 快捷键：Ctrl+B 折叠左栏，Ctrl+\ 折叠右栏，Ctrl+N 新建对话，Ctrl+Shift+M 打开模型选择器。
	leftBefore := st.LeftCollapsed.Peek()
	tt.Key(ui.Cmd, ui.KeyB)
	if st.LeftCollapsed.Peek() == leftBefore {
		t.Fatal("Ctrl+B should toggle left sidebar")
	}
	inspBefore := st.Inspector.Collapsed.Peek()
	tt.Key(ui.Cmd, ui.KeyBackslash)
	if st.Inspector.Collapsed.Peek() == inspBefore {
		t.Fatal("Ctrl+\\ should toggle right inspector")
	}
	tt.Key(ui.Cmd, ui.KeyN)
	if newSessRepo != "repo-a" {
		t.Fatalf("Ctrl+N expected repo-a, got %q", newSessRepo)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyM)
	if !st.Controls.ModelPickerOpen.Peek() {
		t.Fatal("Ctrl+Shift+M should open model picker")
	}
	st.Controls.ModelPickerOpen.Set(false)
	tt.Frame()

	// 展开大输入框：Enter 换行不发送，Ctrl+Enter 发送。
	if err := tt.Click("切换大输入框"); err != nil {
		t.Fatalf("click expand composer failed: %v", err)
	}
	if !st.ChatFlow.ComposerExpanded.Peek() {
		t.Fatal("expected ComposerExpanded=true after toggle")
	}
	st.DraftMain.Set("长提示第一行")
	tt.Frame()
	if err := tt.Click("协调者输入框"); err != nil {
		t.Fatalf("click composer failed: %v", err)
	}
	tt.Key(0, ui.KeyEnter)
	if sentMain != "" {
		t.Fatalf("plain Enter in expanded mode must not send, got %q", sentMain)
	}
	tt.Key(ui.Cmd, ui.KeyEnter)
	if sentMain != "长提示第一行" {
		t.Fatalf("Ctrl+Enter in expanded mode should send, got %q", sentMain)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) > 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
