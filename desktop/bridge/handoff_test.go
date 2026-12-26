package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestHandoffBindings_MissingAndRoundTrip(t *testing.T) {
	sessionsDir := t.TempDir()
	coreSvc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})
	wb := NewWorkbenchService(coreSvc)

	if res := wb.ListHandoffs("missing-s", "missing-t"); res.Error == nil {
		t.Fatal("expected error from ListHandoffs for missing session")
	}
	if res := wb.PreviewHandoff(app.PreviewHandoffRequest{SessionID: "missing-s", TributaryID: "missing-t", HandoffID: "ho-1"}); res.Error == nil {
		t.Fatal("expected error from PreviewHandoff for missing session")
	}

	repo, _, _ := makeDesktopFixture(t)
	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sid := created.Session.Session.ID
	tid := "trib-bridge-ho"
	tribDir := filepath.Join(sessionsDir, sid, "tributaries", tid)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("b", 40)
	meta := `{"schema_version":1,"id":"` + tid + `","session_id":"` + sid + `","title":"Bridge HO","status":"completed","latest_commit_sha":"` + sha + `","current_attempt_id":"att-1","current_attempt_seq":1}`
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}

	exp := wb.ExportHandoff(app.ExportHandoffRequest{
		SessionID:    sid,
		TributaryID:  tid,
		Kind:         workflow.HandoffKindExecutor,
		TargetRole:   workflow.RoleBuilder,
		AllowedScope: []string{"internal/app"},
		Goal:         "bridge export test",
	})
	if exp.Error != nil || exp.Result == nil || exp.Result.Envelope.HandoffID == "" {
		t.Fatalf("ExportHandoff failed: %+v", exp)
	}
	hoID := exp.Result.Envelope.HandoffID

	pre := wb.PreviewHandoff(app.PreviewHandoffRequest{
		SessionID:   sid,
		TributaryID: tid,
		HandoffID:   hoID,
	})
	if pre.Error != nil || pre.Result == nil || !pre.Result.Preview.RequiresExplicitApproval {
		t.Fatalf("PreviewHandoff failed: %+v", pre)
	}

	listed := wb.ListHandoffs(sid, tid)
	if listed.Error != nil || listed.Result == nil || len(listed.Result.Envelopes) != 1 {
		t.Fatalf("ListHandoffs failed: %+v", listed)
	}

	// 未确认接续应返回结构化错误。
	acc := wb.AcceptHandoff(app.AcceptHandoffRequest{
		SessionID:   sid,
		TributaryID: tid,
		HandoffID:   hoID,
	})
	if acc.Error == nil {
		t.Fatal("expected unconfirmed AcceptHandoff to fail")
	}

	// 不存在的绑定撤销应返回 not_found。
	rev := wb.RevokeHandoff(app.RevokeHandoffRequest{
		SessionID:   sid,
		TributaryID: tid,
		HandoffID:   "ho-missing",
	})
	if rev.Error == nil || rev.Error.Code != "not_found" {
		t.Fatalf("expected not_found on missing revoke, got %+v", rev.Error)
	}
}

func TestPickFileBinding(t *testing.T) {
	coreSvc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: t.TempDir()})
	wb := NewWorkbenchService(coreSvc)

	if res := wb.PickFile("", "", ""); res.Error == nil || res.Error.Code != "input" {
		t.Fatalf("expected input error when picker unset, got %+v", res.Error)
	}

	var gotTitle, gotName, gotPattern string
	wb.SetPickers(nil, func(title, filterName, filterPattern string) (string, error) {
		gotTitle, gotName, gotPattern = title, filterName, filterPattern
		return `D:\tmp\handoff.json`, nil
	})
	res := wb.PickFile("导入交接信封", "JSON 文件", "*.json")
	if res.Error != nil || res.Path != `D:\tmp\handoff.json` {
		t.Fatalf("unexpected PickFile result: %+v", res)
	}
	if gotTitle != "导入交接信封" || gotName != "JSON 文件" || gotPattern != "*.json" {
		t.Fatalf("picker args mismatch: title=%q name=%q pattern=%q", gotTitle, gotName, gotPattern)
	}

	// 空参数应回落默认值。
	_ = wb.PickFile("", "", "")
	if gotTitle != "选择文件" || gotName != "JSON 文件" || gotPattern != "*.json" {
		t.Fatalf("default picker args mismatch: title=%q name=%q pattern=%q", gotTitle, gotName, gotPattern)
	}
}
