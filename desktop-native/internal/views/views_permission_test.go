package views

import (
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestPermissionCardAndExperimentalReadOnlySetting(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{
			ID:        "s-perm",
			Repo:      "D:/repo/alpha",
			Title:     "审批测试",
			ProfileID: "codex-acp",
			UpdatedAt: time.Now(),
		},
	})
	st.Admin.Settings.Set(&app.WorkbenchSettings{
		BranchDispatchMode:       app.BranchDispatchAuto,
		ThemeMode:                app.ThemeLight,
		ExperimentalMainReadOnly: false,
	})

	var (
		gotReqID     string
		gotOptionID  string
		gotCancelled bool
		savedReq     *app.UpdateSettingsRequest
	)
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnRespondPermission: func(reqID, optionID string, cancelled bool) {
				gotReqID = reqID
				gotOptionID = optionID
				gotCancelled = cancelled
			},
		},
		AdminActions: AdminActions{
			OnSaveSettings: func(req app.UpdateSettingsRequest) {
				cp := req
				savedReq = &cp
			},
		},
	})

	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Hidden when empty.
	if tt.HasText("审批:允许一次") {
		t.Fatalf("expected permission card hidden when empty")
	}

	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{
		{
			RequestID:  "perm-7",
			SessionKey: "s-perm",
			Title:      "修改 main.go",
			Kind:       "edit",
			Paths:      []string{"main.go"},
			Detail:     "+fmt.Println(\"ok\")",
			Options: []workflow.PermissionOption{
				{ID: "allow-once", Name: "允许一次", Kind: "allow_once"},
				{ID: "reject-once", Name: "拒绝", Kind: "reject_once"},
			},
		},
	})
	tt.Frame()

	if !tt.HasText("修改 main.go") || !tt.HasText("路径: main.go") {
		t.Fatalf("expected permission card rendered, got %v", tt.Texts())
	}
	if err := tt.Click("审批:允许一次"); err != nil {
		t.Fatalf("click allow failed: %v", err)
	}
	if gotReqID != "perm-7" || gotOptionID != "allow-once" || gotCancelled {
		t.Fatalf("unexpected allow callback: req=%q opt=%q cancel=%v", gotReqID, gotOptionID, gotCancelled)
	}
	if err := tt.Click("审批:拒绝"); err != nil {
		t.Fatalf("click reject failed: %v", err)
	}
	if gotOptionID != "reject-once" || gotCancelled {
		t.Fatalf("unexpected reject callback: opt=%q cancel=%v", gotOptionID, gotCancelled)
	}

	// Open settings modal and verify experimental read-only checkbox submits true.
	st.Admin.SettingsOpen.Set(true)
	tt.Frame()
	if err := tt.Click("实验室与诊断"); err != nil {
		t.Fatalf("click diagnostics tab failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("主河道只读试验开关"); err != nil {
		t.Fatalf("click experimental read-only checkbox failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("本地协调者 MCP 开关"); err != nil {
		t.Fatalf("click coordinator mcp checkbox failed: %v", err)
	}
	tt.Frame()
	if err := tt.Click("保存设置"); err != nil {
		t.Fatalf("click save settings failed: %v", err)
	}
	if savedReq == nil || savedReq.ExperimentalMainReadOnly == nil || !*savedReq.ExperimentalMainReadOnly {
		t.Fatalf("expected ExperimentalMainReadOnly=true submitted, got %+v", savedReq)
	}
	if savedReq.CoordinatorMCPEnabled == nil || !*savedReq.CoordinatorMCPEnabled {
		t.Fatalf("expected CoordinatorMCPEnabled=true submitted, got %+v", savedReq)
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}

func TestPreferredAllowOptionIDOnlyMatchesAllowOnce(t *testing.T) {
	cases := []struct {
		name string
		opts []workflow.PermissionOption
		want string
	}{
		{
			name: "allow_once preferred even after allow_always",
			opts: []workflow.PermissionOption{
				{ID: "always", Name: "始终允许", Kind: "allow_always"},
				{ID: "reject", Name: "拒绝", Kind: "reject_once"},
				{ID: "once", Name: "允许一次", Kind: "allow_once"},
			},
			want: "once",
		},
		{
			name: "allow_always never selected by shortcut",
			opts: []workflow.PermissionOption{
				{ID: "always", Name: "始终允许", Kind: "allow_always"},
				{ID: "reject", Name: "拒绝", Kind: "reject_once"},
			},
			want: "",
		},
		{
			name: "unknown kind never selected by shortcut",
			opts: []workflow.PermissionOption{
				{ID: "custom", Name: "继续", Kind: "custom_allow"},
			},
			want: "",
		},
		{
			name: "empty options",
			opts: nil,
			want: "",
		},
	}
	for _, tc := range cases {
		if got := preferredAllowOptionID(workflow.PermissionPrompt{Options: tc.opts}); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestPermissionNeedsExpandThresholds(t *testing.T) {
	shortPrompt := workflow.PermissionPrompt{
		Paths:  []string{"a.go", "b.go"},
		Detail: strings.Repeat("x", 180),
	}
	if permissionNeedsExpand(shortPrompt) {
		t.Fatalf("expected 2 paths and 180-byte detail not to require expand")
	}
	if permissionNeedsExpand(workflow.PermissionPrompt{Detail: "l1\nl2\nl3\nl4"}) {
		t.Fatalf("expected 3 newlines (4 lines) not to require expand")
	}
	if !permissionNeedsExpand(workflow.PermissionPrompt{Paths: []string{"a.go", "b.go", "c.go"}}) {
		t.Fatalf("expected 3 paths to require expand")
	}
	if !permissionNeedsExpand(workflow.PermissionPrompt{Detail: strings.Repeat("x", 181)}) {
		t.Fatalf("expected 181-byte detail to require expand")
	}
	if !permissionNeedsExpand(workflow.PermissionPrompt{Detail: "l1\nl2\nl3\nl4\nl5"}) {
		t.Fatalf("expected 4 newlines to require expand")
	}
}

func TestPermissionCardAllowAlwaysWarningAndNoShortcutEscalation(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s-always", Repo: "D:/repo/alpha", Title: "永久授权测试", ProfileID: "codex-acp"},
	})
	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{
		{
			RequestID:  "perm-always",
			SessionKey: "s-always",
			Title:      "执行命令",
			Kind:       "execute",
			Detail:     "rm -rf build/",
			Options: []workflow.PermissionOption{
				{ID: "opt-always", Name: "Allow always", Kind: "allow_always"},
				{ID: "opt-reject", Name: "拒绝", Kind: "reject_once"},
			},
		},
	})

	calls := 0
	var gotOpt string
	var gotCancel bool
	sh := NewWorkbenchShell(st, Actions{
		ControlsActions: ControlsActions{
			OnRespondPermission: func(_, optionID string, cancelled bool) {
				calls++
				gotOpt = optionID
				gotCancel = cancelled
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.Frame()

	if !tt.HasText("请手动点击审批选项 · Ctrl+Shift+N 取消") {
		t.Fatalf("expected manual click hint when allow_once is absent, got %v", tt.Texts())
	}
	if tt.HasText("Ctrl+Shift+Y 允许一次 · Ctrl+Shift+N 取消") {
		t.Fatalf("must not advertise Ctrl+Shift+Y when only allow_always exists")
	}
	if !tt.HasText("永久") || !tt.HasText("含永久授权选项：请核对完整参数后手动点击，快捷键不会自动触发") {
		t.Fatalf("expected allow_always warning badge and caption, got %v", tt.Texts())
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyY)
	if calls != 0 {
		t.Fatalf("Ctrl+Shift+Y must not select allow_always, got %d calls (opt=%q)", calls, gotOpt)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyN)
	if calls != 1 || !gotCancel {
		t.Fatalf("Ctrl+Shift+N should cancel, got calls=%d cancel=%v", calls, gotCancel)
	}
	if err := tt.Click("审批:Allow always"); err != nil {
		t.Fatalf("explicit click allow_always failed: %v", err)
	}
	if calls != 2 || gotOpt != "opt-always" || gotCancel {
		t.Fatalf("expected explicit allow_always click, got calls=%d opt=%q cancel=%v", calls, gotOpt, gotCancel)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}

func TestPermissionCardExpandCollapseFullDetails(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(&app.SessionView{
		Session: app.SessionRecord{ID: "s-exp", Repo: "D:/repo/alpha", Title: "详情展开测试", ProfileID: "codex-acp"},
	})
	tailMarker := "TAIL_PARAM_SENTINEL_99"
	fullDetail := "line1\nline2\nline3\nline4\nline5\n" + strings.Repeat("arg ", 45) + tailMarker
	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{
		{
			RequestID:  "perm-short",
			SessionKey: "s-exp",
			Title:      "短请求",
			Paths:      []string{"a.go", "b.go"},
			Detail:     "ok",
			Options: []workflow.PermissionOption{
				{ID: "once", Name: "允许一次", Kind: "allow_once"},
			},
		},
	})

	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1280, 800)
	defer tt.Close()
	tt.Frame()
	if tt.HasText("展开完整参数") {
		t.Fatalf("short permission prompt must not show expand toggle")
	}

	st.Controls.PendingPermissions.Set([]workflow.PermissionPrompt{
		{
			RequestID:  "perm-long",
			SessionKey: "s-exp",
			Title:      "长请求",
			Paths:      []string{"a.go", "b.go", "c.go"},
			Detail:     fullDetail,
			Options: []workflow.PermissionOption{
				{ID: "once", Name: "允许一次", Kind: "allow_once"},
			},
		},
	})
	tt.Frame()
	if !tt.HasText("展开完整参数") {
		t.Fatalf("expected expand toggle on long permission prompt, got %v", tt.Texts())
	}
	if err := tt.Click("展开完整参数"); err != nil {
		t.Fatalf("click expand failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("收起详情") {
		t.Fatalf("expected collapse label after expanding")
	}
	if !tt.HasText("路径: a.go, b.go, c.go") || !tt.HasText(tailMarker) {
		t.Fatalf("expected full paths and detail tail visible when expanded")
	}
	if err := tt.Click("收起详情"); err != nil {
		t.Fatalf("click collapse failed: %v", err)
	}
	tt.Frame()
	if !tt.HasText("展开完整参数") {
		t.Fatalf("expected expand label restored after collapsing")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if ow := tt.OwnedWrites(); len(ow) > 0 {
		t.Fatalf("owned writes during build: %v", ow)
	}
}
