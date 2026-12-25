package bridge

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func TestGuardBindings_MissingSessionAndRoundTrip(t *testing.T) {
	sessionsDir := t.TempDir()
	coreSvc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})
	wb := NewWorkbenchService(coreSvc)

	if res := wb.InspectGuardState("missing-s", "missing-t"); res.Error == nil {
		t.Fatal("expected error from InspectGuardState for missing session")
	}
	if res := wb.RevokeCapability(app.RevokeCapabilityRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
		Capability:  "write_file",
	}); res.Error == nil {
		t.Fatal("expected error from RevokeCapability for missing session")
	}
	if res := wb.ResolveGuardApproval(app.ResolveGuardApprovalRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
		ActionID:    "ask-1",
	}); res.Error == nil {
		t.Fatal("expected error from ResolveGuardApproval for missing session")
	}
	if res := wb.RunTributaryReview(app.RunTributaryReviewRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
	}); res.Error == nil {
		t.Fatal("expected error from RunTributaryReview for missing session")
	}

	// Round-trip: 创建会话与支流，覆盖 inspect -> request -> resolve -> revoke -> review refusal。
	repo, _, _ := makeDesktopFixture(t)
	created := wb.CreateSession(app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if created.Error != nil || created.Session == nil {
		t.Fatalf("CreateSession failed: %+v", created.Error)
	}
	sid := created.Session.Session.ID
	tid := "trib-bridge-rt"
	tribDir := filepath.Join(sessionsDir, sid, "tributaries", tid)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("a", 40)
	meta := `{"schema_version":1,"id":"` + tid + `","session_id":"` + sid + `","title":"RT","status":"completed","latest_commit_sha":"` + sha + `","current_attempt_id":"att-1","current_attempt_seq":1}`
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := coreSvc.EnsureGuardState(sid, tid, nil); err != nil {
		t.Fatal(err)
	}
	ins := wb.InspectGuardState(sid, tid)
	if ins.Error != nil || ins.Guard == nil || ins.Guard.PolicyVersion != workflow.DefaultPolicyVersion {
		t.Fatalf("unexpected inspect response: %+v", ins)
	}
	if err := coreSvc.RequestGuardApproval(sid, tid, app.PendingGuardApprovalRecord{
		ActionID:      "ask-rt",
		AttemptID:     "att-1",
		Operation:     "write_file",
		TargetPath:    "docs/rt.md",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Reason:        "bridge round-trip",
	}); err != nil {
		t.Fatal(err)
	}
	resolved := wb.ResolveGuardApproval(app.ResolveGuardApprovalRequest{
		SessionID:     sid,
		TributaryID:   tid,
		ActionID:      "ask-rt",
		AttemptID:     "att-1",
		PolicyVersion: workflow.DefaultPolicyVersion,
		Allow:         true,
	})
	if resolved.Error != nil || resolved.Guard == nil || len(resolved.Guard.PendingApprovals) != 0 {
		t.Fatalf("unexpected resolve response: %+v", resolved)
	}
	revoked := wb.RevokeCapability(app.RevokeCapabilityRequest{
		SessionID:   sid,
		TributaryID: tid,
		Capability:  "write_file",
		Reason:      "bridge revoke",
	})
	if revoked.Error != nil || revoked.Guard == nil || len(revoked.Guard.Revocations) != 1 {
		t.Fatalf("unexpected revoke response: %+v", revoked)
	}
	_ = context.Background()
	revRes := wb.RunTributaryReview(app.RunTributaryReviewRequest{
		SessionID:       sid,
		TributaryID:     tid,
		ReviewerProfile: "codex-cli",
		CandidateSHA:    sha,
		Platform:        "windows",
	})
	if revRes.Error == nil || revRes.Error.Code != "unsupported_strict_guard" {
		t.Fatalf("expected unsupported_strict_guard from RunTributaryReview, got %+v", revRes.Error)
	}
}
