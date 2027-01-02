package views

import (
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
