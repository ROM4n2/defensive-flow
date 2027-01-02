package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestProjectHomeEnterStartsAndShiftEnterNewlines(t *testing.T) {
	st := NewUIState()
	st.SelectedRepo.Set(t.TempDir())
	st.ProjectPrompt.Set("第一行问题")

	var gotRepo, gotOpening string
	var calls int
	sh := NewWorkbenchShell(st, Actions{
		OnNewSession: func(repo, opening string) {
			calls++
			gotRepo = repo
			gotOpening = opening
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	if !tt.HasText("Enter 发送 · Shift+Enter 换行") {
		t.Fatalf("expected updated Enter hint text on project home")
	}
	if tt.HasText("只读护栏保护主仓库") {
		t.Fatalf("obsolete ADR-0012 copy should be removed from project home")
	}

	tt.Click("开始和协调者对话：直接探讨方案、审查代码，或随时分出隔离支流 Worktree 并行实施…")
	tt.Key(ui.Shift, ui.KeyEnter)
	if calls != 0 {
		t.Fatalf("Shift+Enter must not submit project home prompt, got %d calls", calls)
	}
	tt.Key(0, ui.KeyEnter)
	if calls != 1 || gotRepo == "" || !strings.Contains(gotOpening, "第一行问题") {
		t.Fatalf("Enter should submit project home prompt: calls=%d repo=%q opening=%q", calls, gotRepo, gotOpening)
	}
}

func TestModelPickerKeyboardNavigationAndSelection(t *testing.T) {
	st := NewUIState()
	st.Controls.Snapshot.Set(workflow.SessionControlsSnapshot{
		Connected: true,
		ConfigOptions: []workflow.SessionConfigOption{
			{
				ID:           "model",
				Category:     "model",
				CurrentValue: "alpha",
				Options: []workflow.ConfigOptionChoice{
					{Value: "alpha", Name: "Alpha"},
					{Value: "beta", Name: "Beta"},
					{Value: "gamma", Name: "Gamma"},
				},
			},
		},
	})
	st.Controls.FavoriteModels.Set([]string{"gamma"})
	st.Controls.ModelPickerConfigID.Set("model")
	st.Controls.ModelPickerOpen.Set(true)

	var pickedID, pickedVal string
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnSetConfigOption: func(configID, value string) {
				pickedID = configID
				pickedVal = value
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	// 已收藏组排首位：gamma(0), alpha(1), beta(2)。向下一次再回车应选中 alpha。
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if pickedID != "model" || pickedVal != "alpha" {
		t.Fatalf("expected keyboard selection (model, alpha), got (%q, %q)", pickedID, pickedVal)
	}
	if st.Controls.ModelPickerOpen.Peek() {
		t.Fatalf("expected model picker dialog closed after Enter")
	}
}

func TestKeyboardCopyLastReplyAndPermissionApproval(t *testing.T) {
	st := NewUIState()
	ts := time.Date(2027, 1, 2, 14, 35, 0, 0, time.Local)
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "repo", Title: "测试", ProfileID: "codex-acp"},
		Messages: []app.SessionMessage{
			{ID: "u1", Sender: "user", Content: "请说明", CreatedAt: ts},
			{ID: "a1", Sender: "assistant", Content: "这是最终回复正文", CreatedAt: ts},
		},
	})
	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{
		{
			RequestID:  "req-1",
			SessionKey: "s1",
			Title:      "执行命令",
			Options: []workflow.PermissionOption{
				{ID: "opt-reject", Name: "拒绝", Kind: "reject_once"},
				{ID: "opt-allow", Name: "允许一次", Kind: "allow_once"},
			},
		},
	})

	var copiedText, copiedLabel string
	var permReq, permOpt string
	var permCancelled bool
	sh := NewWorkbenchShell(st, Actions{
		OnCopyText: func(text, label string) {
			copiedText = text
			copiedLabel = label
		},
		ControlsActions: ControlsActions{
			OnRespondPermission: func(reqID, optionID string, cancelled bool) {
				permReq = reqID
				permOpt = optionID
				permCancelled = cancelled
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	if !tt.HasText("14:35") {
		t.Fatalf("expected formatted message timestamp 14:35")
	}
	if !tt.HasText("Ctrl+Shift+Y 允许一次 · Ctrl+Shift+N 取消") {
		t.Fatalf("expected permission shortcut hint on first card")
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if copiedText != "这是最终回复正文" || copiedLabel != "已复制最新助手回复" {
		t.Fatalf("unexpected copy result: text=%q label=%q", copiedText, copiedLabel)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	if permReq != "req-1" || permOpt != "opt-allow" || permCancelled {
		t.Fatalf("unexpected allow shortcut result: req=%q opt=%q cancelled=%v", permReq, permOpt, permCancelled)
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyN)
	if permReq != "req-1" || !permCancelled {
		t.Fatalf("unexpected cancel shortcut result: req=%q opt=%q cancelled=%v", permReq, permOpt, permCancelled)
	}
}

func TestErrorBannerCopyAndDiffOpenAndCommentSubmit(t *testing.T) {
	st := NewUIState()
	rawSecret := strings.Join([]string{"sk", "9999999999abcdef123456"}, "-")
	st.LastError.Set(&app.AppError{
		Code:    "io_err",
		Message: "操作失败",
		Detail:  "secret=" + rawSecret,
	})
	st.Inspector.Collapsed.Set(false)
	st.Inspector.ActiveTab.Set(1)
	st.Inspector.DiffSourceMode.Set("working")
	st.Inspector.WTDiff.Set(&app.WorkingTreeDiffResult{
		HeadSHA: "abc123",
		Files: []app.WorkingTreeFile{
			{Path: "pkg/a.go", Status: "M", Additions: 1, Deletions: 0},
		},
		Patch: "diff --git a/pkg/a.go b/pkg/a.go\n--- a/pkg/a.go\n+++ b/pkg/a.go\n@@ -1,1 +1,2 @@\n package pkg\n+// hi\n",
	})

	var copiedErr, openedPath string
	sh := NewWorkbenchShell(st, Actions{
		InspectorActions: InspectorActions{
			OnCopyText: func(text, _ string) {
				copiedErr = text
			},
			OnOpenRepoFile: func(path string) {
				openedPath = path
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 820)
	tt.Click("复制错误详情")
	if !strings.Contains(copiedErr, "[io_err] 操作失败") {
		t.Fatalf("expected error code and message copied, got %q", copiedErr)
	}
	if strings.Contains(copiedErr, rawSecret) {
		t.Fatalf("expected secret redacted in copied error detail")
	}

	tt.Click("打开文件:pkg/a.go")
	if openedPath != "pkg/a.go" {
		t.Fatalf("expected OnOpenRepoFile(pkg/a.go), got %q", openedPath)
	}

	tt.Click("批注:pkg/a.go")
	st.ReviewQueue.ComposerText.Set("这里需要补边界测试")
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if len(st.ReviewQueue.Comments.Peek()) != 1 {
		t.Fatalf("expected Enter to submit inline diff review comment, got %d", len(st.ReviewQueue.Comments.Peek()))
	}
}

func TestRightTerminalFallbackToggleLeavesTerminalTab(t *testing.T) {
	st := NewUIState()
	st.Terminal.DockMode.Set(workflow.TerminalDockRight)
	st.Terminal.Collapsed.Set(false)
	st.Inspector.TabsState().SetTerminalVisible(st.Inspector, true)
	st.Inspector.SetTabID(InspectorTabTerminal)
	st.Inspector.Collapsed.Set(false)
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s1", Repo: "repo", RepoName: "repo", Title: "终端测试"},
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 820)
	tt.Click("内置终端")
	if !st.Terminal.Collapsed.Peek() {
		t.Fatalf("expected terminal collapsed after toggling off")
	}
	if st.Inspector.TabID() == InspectorTabTerminal {
		t.Fatalf("expected inspector to leave terminal tab on fallback close")
	}
}
