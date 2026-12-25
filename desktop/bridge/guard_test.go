package bridge

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestGuardBindings_MissingSessionReturnsStructuredError(t *testing.T) {
	svc := NewWorkbenchService(app.NewServiceWithDeps(app.Dependencies{
		SessionsDir: t.TempDir(),
	}))
	if res := svc.InspectGuardState("missing-s", "missing-t"); res.Error == nil {
		t.Fatal("expected error from InspectGuardState for missing session")
	}
	if res := svc.RevokeCapability(app.RevokeCapabilityRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
		Capability:  "write_file",
	}); res.Error == nil {
		t.Fatal("expected error from RevokeCapability for missing session")
	}
	if res := svc.ResolveGuardApproval(app.ResolveGuardApprovalRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
		ActionID:    "ask-1",
	}); res.Error == nil {
		t.Fatal("expected error from ResolveGuardApproval for missing session")
	}
	if res := svc.RunTributaryReview(app.RunTributaryReviewRequest{
		SessionID:   "missing-s",
		TributaryID: "missing-t",
	}); res.Error == nil {
		t.Fatal("expected error from RunTributaryReview for missing session")
	}
}
