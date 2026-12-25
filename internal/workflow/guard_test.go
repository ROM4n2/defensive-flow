package workflow

import (
	"testing"
	"time"
)

func TestValidateExecutionCharter(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	valid := ExecutionCharter{
		TributaryID:    "trib-1",
		AttemptID:      "att-1",
		Role:           RoleBuilder,
		GuardMode:      GuardModeStrict,
		PolicyVersion:  "strict-v1",
		AllowedScope:   []string{"internal/workflow", "docs/specs"},
		ActiveGuards:   []string{"windows-acp-preflight", "path-boundary"},
		TimeoutSeconds: 300,
		StopConditions: []string{"guard_health_failure", "capability_revoked"},
		DeclaredAt:     now,
	}
	if err := ValidateExecutionCharter(valid); err != nil {
		t.Fatalf("expected valid charter, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*ExecutionCharter)
	}{
		{"empty tributary", func(c *ExecutionCharter) { c.TributaryID = "" }},
		{"invalid attempt", func(c *ExecutionCharter) { c.AttemptID = "BAD!" }},
		{"invalid role", func(c *ExecutionCharter) { c.Role = Role("admin") }},
		{"unknown guard mode", func(c *ExecutionCharter) { c.GuardMode = GuardMode("permissive") }},
		{"empty policy version", func(c *ExecutionCharter) { c.PolicyVersion = "   " }},
		{"empty scope", func(c *ExecutionCharter) { c.AllowedScope = nil }},
		{"invalid scope path", func(c *ExecutionCharter) { c.AllowedScope = []string{"../escape"} }},
		{"duplicate scope path", func(c *ExecutionCharter) { c.AllowedScope = []string{"a/b", "a/b"} }},
		{"negative timeout", func(c *ExecutionCharter) { c.TimeoutSeconds = -1 }},
		{"zero declared at", func(c *ExecutionCharter) { c.DeclaredAt = time.Time{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := valid
			tc.mutate(&c)
			if err := ValidateExecutionCharter(c); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestValidateExecutionCharter_ReviewerAllowsEmptyScope(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	rev := ExecutionCharter{
		TributaryID:   "trib-1",
		AttemptID:     "att-1",
		Role:          RoleReviewer,
		GuardMode:     GuardModeStrict,
		PolicyVersion: "strict-v1",
		ActiveGuards:  []string{"readonly-reviewer"},
		DeclaredAt:    now,
	}
	if err := ValidateExecutionCharter(rev); err != nil {
		t.Fatalf("expected reviewer charter without write scope to pass, got: %v", err)
	}
}

func TestValidateGuardDecisionRecord(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	valid := GuardDecisionRecord{
		RecordID:           "dec-1",
		TributaryID:        "trib-1",
		AttemptID:          "att-1",
		PolicyVersion:      "strict-v1",
		Operation:          "write_file",
		TargetPath:         "internal/workflow/guard.go",
		InputTrustBoundary: TrustSystem,
		Decision:           GuardDecisionAllow,
		Reason:             "in allowed scope",
		DurationMs:         2,
		DecidedAt:          now,
	}
	if err := ValidateGuardDecisionRecord(valid); err != nil {
		t.Fatalf("expected valid decision record, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*GuardDecisionRecord)
	}{
		{"empty record id", func(r *GuardDecisionRecord) { r.RecordID = "" }},
		{"empty tributary", func(r *GuardDecisionRecord) { r.TributaryID = "" }},
		{"invalid attempt", func(r *GuardDecisionRecord) { r.AttemptID = "" }},
		{"empty policy version", func(r *GuardDecisionRecord) { r.PolicyVersion = "" }},
		{"empty operation", func(r *GuardDecisionRecord) { r.Operation = "  " }},
		{"unknown trust boundary", func(r *GuardDecisionRecord) { r.InputTrustBoundary = InputTrustBoundary("untrusted_guess") }},
		{"unknown decision", func(r *GuardDecisionRecord) { r.Decision = GuardDecision("allow_always") }},
		{"negative duration", func(r *GuardDecisionRecord) { r.DurationMs = -5 }},
		{"zero decided at", func(r *GuardDecisionRecord) { r.DecidedAt = time.Time{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := valid
			tc.mutate(&r)
			if err := ValidateGuardDecisionRecord(r); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestIsCapabilityRevoked(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	revocations := []CapabilityRevocation{
		{
			RevocationID:  "rev-1",
			TributaryID:   "trib-1",
			Capability:    "write_file",
			TargetPrefix:  "internal/app",
			PolicyVersion: "strict-v1",
			Reason:        "operator revoked app writes",
			RevokedAt:     now,
			Active:        true,
		},
		{
			RevocationID:  "rev-2",
			TributaryID:   "trib-1",
			Capability:    "read_file",
			PolicyVersion: "strict-v1",
			Reason:        "old inactive revocation",
			RevokedAt:     now,
			Active:        false,
		},
		{
			RevocationID:  "rev-3",
			TributaryID:   "trib-1",
			Capability:    "mcp_dispatch",
			PolicyVersion: "strict-v1",
			Reason:        "global capability ban",
			RevokedAt:     now,
			Active:        true,
		},
	}

	if !IsCapabilityRevoked(revocations, "trib-1", "write_file", "internal/app/guard.go", "strict-v1") {
		t.Fatal("expected write_file under internal/app to be revoked")
	}
	for _, bypass := range []string{
		`internal\app\guard.go`,
		"internal/x/../app/guard.go",
		"internal//app/guard.go",
		"INTERNAL/APP/guard.go",
		"./internal/app/guard.go",
	} {
		if !IsCapabilityRevoked(revocations, "trib-1", "write_file", bypass, "strict-v1") {
			t.Fatalf("revocation bypass via unnormalized path %q", bypass)
		}
	}
	if IsCapabilityRevoked(revocations, "trib-1", "write_file", "internal/app2/file.go", "strict-v1") {
		t.Fatal("prefix boundary must not falsely match internal/app2")
	}
	if IsCapabilityRevoked(revocations, "trib-1", "write_file", "internal/workflow/guard.go", "strict-v1") {
		t.Fatal("unrelated path should not be revoked")
	}
	if IsCapabilityRevoked(revocations, "trib-1", "read_file", "internal/app/guard.go", "strict-v1") {
		t.Fatal("inactive revocation must not block")
	}
	if !IsCapabilityRevoked(revocations, "trib-1", "mcp_dispatch", "", "strict-v1") {
		t.Fatal("capability-wide revocation must block")
	}
	// 策略版本升级前的撤权不匹配新显式授权的 policy_version；
	// 同版本或空版本撤权必须拦截。
	if IsCapabilityRevoked(revocations, "trib-1", "write_file", "internal/app/guard.go", "strict-v2") {
		t.Fatal("revocation scoped to strict-v1 must not match reauthorized strict-v2")
	}
	if IsCapabilityRevoked(revocations, "trib-2", "write_file", "internal/app/guard.go", "strict-v1") {
		t.Fatal("revocation for trib-1 must not affect trib-2")
	}
	// 验证 GuardApprovalGrant 过期策略版本拒绝。
	grant := GuardApprovalGrant{
		GrantID:       "gr-1",
		TributaryID:   "trib-1",
		AttemptID:     "att-1",
		Operation:     "write_file",
		TargetPath:    "internal/workflow/guard.go",
		PolicyVersion: "strict-v1",
		GrantedAt:     now,
	}
	if !IsGuardApprovalGrantValid(grant, "trib-1", "att-1", "write_file", "internal/workflow/guard.go", "strict-v1") {
		t.Fatal("expected matching grant to be valid")
	}
	if IsGuardApprovalGrantValid(grant, "trib-1", "att-1", "write_file", "internal/workflow/guard.go", "strict-v2") {
		t.Fatal("stale policy_version grant must be rejected")
	}
	grant.Revoked = true
	if IsGuardApprovalGrantValid(grant, "trib-1", "att-1", "write_file", "internal/workflow/guard.go", "strict-v1") {
		t.Fatal("revoked grant must be rejected")
	}
}

func TestGuardSnapshotConstants(t *testing.T) {
	if PhasePausedGuard != "paused_guard_failure" {
		t.Fatalf("unexpected PhasePausedGuard: %q", PhasePausedGuard)
	}
	if PendingGuardApproval != "guard_approval" {
		t.Fatalf("unexpected PendingGuardApproval: %q", PendingGuardApproval)
	}
	if GuardStatePausedFailure != "paused_guard_failure" {
		t.Fatalf("unexpected GuardStatePausedFailure: %q", GuardStatePausedFailure)
	}
}
