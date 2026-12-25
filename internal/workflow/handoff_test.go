package workflow

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func validTestHandoffEnvelope(kind HandoffKind) HandoffEnvelope {
	now := time.Date(2026, 12, 25, 14, 0, 0, 0, time.UTC)
	targetRole := RoleReviewer
	targetProfile := "opencode-acp"
	var scope []string
	if kind != HandoffKindRole {
		targetRole = RoleBuilder
		targetProfile = "codex-cli"
		scope = []string{"internal/workflow", "internal/evidence"}
	}
	return HandoffEnvelope{
		SchemaVersion: HandoffSchemaVersion,
		HandoffID:     "ho-0001-a1b2c3",
		Kind:          kind,
		CreatedAt:     now,
		Source: HandoffSource{
			RepoID:          "repo-deadbeef1234",
			SessionID:       "sess-001",
			TributaryID:     "trib-001",
			AttemptID:       "att-0001-a1b2c3",
			Role:            RoleBuilder,
			ExecutorProfile: "claude-code",
			WorktreePath:    "C:/wt/trib-001",
			BranchRef:       "refs/heads/dfs/wb-sess-001-trib-001",
		},
		Target: HandoffTarget{
			Role:            targetRole,
			ExecutorProfile: targetProfile,
			AllowedScope:    scope,
		},
		Goal:            "complete portable handoff envelope",
		SpecVersion:     1,
		SpecSHA256:      testSpecSHA,
		CandidateSHA:    testCandSHA,
		DecisionRefs:    []string{"dec-001"},
		EvidenceRefs:    []string{"runs/aaa-bbb/table.json"},
		UnfinishedItems: []string{"finish M2 store"},
		PolicyVersion:   DefaultPolicyVersion,
		GuardState:      GuardStateStandard,
		ContentSHA256:   testSpecSHA,
		ExternalRefs:    map[string]string{"issue": "#14"},
	}
}

func validTestHandoffLedger() HandoffLedger {
	now := time.Date(2026, 12, 25, 14, 5, 0, 0, time.UTC)
	return HandoffLedger{
		SchemaVersion: HandoffSchemaVersion,
		Acceptances: []HandoffAcceptance{
			{
				HandoffID:         "ho-0001-a1b2c3",
				ContentSHA256:     testSpecSHA,
				Kind:              HandoffKindExecutor,
				RecipientProfile:  "codex-cli",
				RecipientRole:     RoleBuilder,
				TargetRepoID:      "repo-deadbeef1234",
				TargetTributaryID: "trib-001",
				AllowedScope:      []string{"internal/workflow"},
				PolicyVersion:     DefaultPolicyVersion,
				NewAttemptID:      "att-0002-b2c3d4",
				ConfirmedByUser:   true,
				AcceptedAt:        now,
			},
		},
		UpdatedAt: now,
	}
}

func TestValidateHandoffEnvelope(t *testing.T) {
	for _, kind := range []HandoffKind{HandoffKindRole, HandoffKindExecutor, HandoffKindCrossProject} {
		if err := ValidateHandoffEnvelope(validTestHandoffEnvelope(kind)); err != nil {
			t.Fatalf("expected valid %s envelope, got: %v", kind, err)
		}
	}

	cases := []struct {
		name   string
		mutate func(*HandoffEnvelope)
	}{
		{name: "schema-0", mutate: func(e *HandoffEnvelope) { e.SchemaVersion = 0 }},
		{name: "schema-2", mutate: func(e *HandoffEnvelope) { e.SchemaVersion = 2 }},
		{name: "bad-handoff-id-upper", mutate: func(e *HandoffEnvelope) { e.HandoffID = "HO-1" }},
		{name: "bad-handoff-id-slash", mutate: func(e *HandoffEnvelope) { e.HandoffID = "ho/1" }},
		{name: "bad-handoff-id-long", mutate: func(e *HandoffEnvelope) { e.HandoffID = strings.Repeat("a", 65) }},
		{name: "unknown-kind", mutate: func(e *HandoffEnvelope) { e.Kind = "magic_handoff" }},
		{name: "missing-created-at", mutate: func(e *HandoffEnvelope) { e.CreatedAt = time.Time{} }},
		{name: "missing-source-repo", mutate: func(e *HandoffEnvelope) { e.Source.RepoID = "" }},
		{name: "missing-source-session", mutate: func(e *HandoffEnvelope) { e.Source.SessionID = " " }},
		{name: "missing-source-tributary", mutate: func(e *HandoffEnvelope) { e.Source.TributaryID = "" }},
		{name: "bad-source-attempt", mutate: func(e *HandoffEnvelope) { e.Source.AttemptID = "BAD!" }},
		{name: "bad-source-role", mutate: func(e *HandoffEnvelope) { e.Source.Role = "admin" }},
		{name: "bad-target-role", mutate: func(e *HandoffEnvelope) { e.Target.Role = "superuser" }},
		{name: "scope-traversal", mutate: func(e *HandoffEnvelope) { e.Target.AllowedScope = []string{"../secrets"} }},
		{name: "scope-windows-sep", mutate: func(e *HandoffEnvelope) { e.Target.AllowedScope = []string{`internal\app`} }},
		{name: "duplicate-scope", mutate: func(e *HandoffEnvelope) { e.Target.AllowedScope = []string{"internal/app", "internal/app"} }},
		{name: "empty-goal", mutate: func(e *HandoffEnvelope) { e.Goal = "   " }},
		{name: "bad-candidate-sha", mutate: func(e *HandoffEnvelope) { e.CandidateSHA = "deadbeef" }},
		{name: "bad-spec-sha", mutate: func(e *HandoffEnvelope) { e.SpecSHA256 = "short" }},
		{name: "spec-version-without-sha", mutate: func(e *HandoffEnvelope) { e.SpecVersion = 2; e.SpecSHA256 = "" }},
		{name: "spec-sha-without-version", mutate: func(e *HandoffEnvelope) { e.SpecVersion = 0; e.SpecSHA256 = testSpecSHA }},
		{name: "missing-policy-version", mutate: func(e *HandoffEnvelope) { e.PolicyVersion = "" }},
		{name: "bad-content-sha", mutate: func(e *HandoffEnvelope) { e.ContentSHA256 = "XYZ" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := validTestHandoffEnvelope(HandoffKindExecutor)
			tc.mutate(&e)
			if err := ValidateHandoffEnvelope(e); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestValidateHandoffLedger(t *testing.T) {
	if err := ValidateHandoffLedger(validTestHandoffLedger()); err != nil {
		t.Fatalf("expected valid ledger, got: %v", err)
	}
	cases := []struct {
		name   string
		mutate func(*HandoffLedger)
	}{
		{name: "bad-schema", mutate: func(l *HandoffLedger) { l.SchemaVersion = 99 }},
		{name: "duplicate-handoff-id", mutate: func(l *HandoffLedger) { l.Acceptances = append(l.Acceptances, l.Acceptances[0]) }},
		{name: "bad-content-sha", mutate: func(l *HandoffLedger) { l.Acceptances[0].ContentSHA256 = "short" }},
		{name: "missing-target-repo", mutate: func(l *HandoffLedger) { l.Acceptances[0].TargetRepoID = "" }},
		{name: "bad-recipient-role", mutate: func(l *HandoffLedger) { l.Acceptances[0].RecipientRole = "root" }},
		{name: "scope-escape", mutate: func(l *HandoffLedger) { l.Acceptances[0].AllowedScope = []string{"../etc"} }},
		{name: "missing-accepted-at", mutate: func(l *HandoffLedger) { l.Acceptances[0].AcceptedAt = time.Time{} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := validTestHandoffLedger()
			tc.mutate(&l)
			if err := ValidateHandoffLedger(l); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestIsScopeExpandedAndRoleEscalated(t *testing.T) {
	if IsScopeExpanded([]string{"internal/workflow", "internal/evidence"}, []string{"internal/workflow/handoff.go"}) {
		t.Fatal("narrowing inside allowed prefix must not be marked expanded")
	}
	if !IsScopeExpanded([]string{"internal/workflow"}, []string{"internal/app"}) {
		t.Fatal("outside allowed prefix must be marked expanded")
	}
	if !IsScopeExpanded([]string{"internal/workflow"}, nil) {
		t.Fatal("dropping scope whitelist must be marked expanded")
	}
	if !IsScopeExpanded(nil, []string{"internal/workflow"}) {
		t.Fatal("unspecified source scope with target write scope must fail closed as expanded")
	}
	if IsRoleEscalated(RoleBuilder, RoleReviewer) || IsRoleEscalated(RoleBuilder, RoleBuilder) {
		t.Fatal("same or lower privilege role must not be marked escalated")
	}
	if !IsRoleEscalated(RoleReviewer, RoleBuilder) {
		t.Fatal("reviewer -> builder must be marked escalated")
	}
}

func TestEvaluateHandoffPreviewMatrix(t *testing.T) {
	freshFacts := func(repoID, tribID string) HandoffPreviewFacts {
		return HandoffPreviewFacts{
			TargetRepoID:        repoID,
			TargetTributaryID:   tribID,
			CurrentCandidateSHA: testCandSHA,
			WorktreeClean:       true,
			CurrentSpecVersion:  1,
			CurrentSpecSHA256:   testSpecSHA,
			CurrentPolicyVer:    DefaultPolicyVersion,
			CurrentGuardState:   GuardStateStandard,
			SourceAllowedScope:  []string{"internal/workflow", "internal/evidence"},
		}
	}

	t.Run("role-handoff-fresh-no-popup", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		p := EvaluateHandoffPreview(env, freshFacts(env.Source.RepoID, env.Source.TributaryID))
		if p.Verdict != HandoffVerdictReady || p.RequiresExplicitApproval || !p.CanAccept || len(p.RiskFlags) != 0 {
			t.Fatalf("unexpected role handoff preview: %+v", p)
		}
		if p.TrustBoundary != TrustHandoffContext {
			t.Fatalf("expected TrustHandoffContext, got %q", p.TrustBoundary)
		}
	})

	t.Run("executor-handoff-requires-explicit-approval", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindExecutor)
		p := EvaluateHandoffPreview(env, freshFacts(env.Source.RepoID, env.Source.TributaryID))
		if p.Verdict != HandoffVerdictReady || !p.RequiresExplicitApproval || !p.CanAccept {
			t.Fatalf("unexpected executor handoff preview: %+v", p)
		}
	})

	t.Run("executor-handoff-dropped-scope-flagged-expanded", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindExecutor)
		env.Target.AllowedScope = nil
		p := EvaluateHandoffPreview(env, freshFacts(env.Source.RepoID, env.Source.TributaryID))
		if p.Verdict != HandoffVerdictNeedsConfirmation || !slices.Contains(p.RiskFlags, HandoffRiskScopeExpanded) {
			t.Fatalf("expected dropped scope to trigger scope_expanded, got %+v", p)
		}
	})

	t.Run("stale-candidate-and-dirty-worktree", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.CurrentCandidateSHA = testStartSHA
		f.WorktreeClean = false
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictNeedsConfirmation || !p.RequiresExplicitApproval || !slices.Contains(p.RiskFlags, HandoffRiskStaleCandidate) {
			t.Fatalf("expected stale_candidate needs_confirmation, got %+v", p)
		}
	})

	t.Run("stale-spec", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.CurrentSpecVersion = 2
		f.CurrentSpecSHA256 = testOtherSHA
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictNeedsConfirmation || !p.RequiresExplicitApproval || !slices.Contains(p.RiskFlags, HandoffRiskStaleSpec) {
			t.Fatalf("expected stale_spec needs_confirmation, got %+v", p)
		}
	})

	t.Run("cross-project-and-scope-expanded", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		env.Target.Role = RoleBuilder
		env.Target.AllowedScope = []string{"internal/app"}
		f := freshFacts("repo-other999", "trib-other")
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictNeedsConfirmation || !p.RequiresExplicitApproval {
			t.Fatalf("expected needs_confirmation with approval, got %+v", p)
		}
		if !slices.Contains(p.RiskFlags, HandoffRiskCrossProject) || !slices.Contains(p.RiskFlags, HandoffRiskScopeExpanded) {
			t.Fatalf("expected cross_project and scope_expanded flags, got %+v", p.RiskFlags)
		}
	})

	t.Run("duplicate-handoff-blocked", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.Duplicate = true
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictBlockedDuplicate || p.CanAccept || !slices.Contains(p.RiskFlags, HandoffRiskDuplicate) {
			t.Fatalf("expected blocked_duplicate, got %+v", p)
		}
	})

	t.Run("guard-paused-and-revoked-blocked", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.CurrentGuardState = GuardStatePausedFailure
		f.CapabilityRevoked = true
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictBlockedGuard || p.CanAccept {
			t.Fatalf("expected blocked_guard, got %+v", p)
		}
		if !slices.Contains(p.RiskFlags, HandoffRiskGuardPaused) || !slices.Contains(p.RiskFlags, HandoffRiskCapabilityRevoked) {
			t.Fatalf("expected guard_paused and capability_revoked flags, got %+v", p.RiskFlags)
		}
	})

	t.Run("tampered-content-hash-untrusted-origin", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.ContentHashMismatch = true
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictBlockedInvalid || p.CanAccept || !slices.Contains(p.RiskFlags, HandoffRiskUntrustedOrigin) {
			t.Fatalf("expected blocked_invalid with untrusted_origin, got %+v", p)
		}
	})

	t.Run("missing-content-hash-untrusted-origin", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		env.ContentSHA256 = ""
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictBlockedInvalid || p.CanAccept || !slices.Contains(p.RiskFlags, HandoffRiskUntrustedOrigin) {
			t.Fatalf("expected blocked_invalid with untrusted_origin for empty hash, got %+v", p)
		}
	})

	t.Run("incompatible-schema-blocked", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		env.SchemaVersion = 99
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictBlockedInvalid || p.CanAccept || !slices.Contains(p.RiskFlags, HandoffRiskIncompatibleSchema) {
			t.Fatalf("expected blocked_invalid with incompatible_schema, got %+v", p)
		}
	})

	t.Run("role-handoff-builder-and-profile-override-require-approval", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		env.Target.Role = RoleBuilder
		env.Target.AllowedScope = []string{"internal/workflow"}
		p := EvaluateHandoffPreview(env, freshFacts(env.Source.RepoID, env.Source.TributaryID))
		if !p.RequiresExplicitApproval {
			t.Fatalf("non-reviewer role_handoff must require explicit approval, got %+v", p)
		}
		roleEnv := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(roleEnv.Source.RepoID, roleEnv.Source.TributaryID)
		f.TargetProfileOverride = true
		p2 := EvaluateHandoffPreview(roleEnv, f)
		if p2.Verdict != HandoffVerdictNeedsConfirmation || !p2.RequiresExplicitApproval {
			t.Fatalf("profile override must require explicit approval, got %+v", p2)
		}
	})

	t.Run("stale-policy-version-and-missing-candidate", func(t *testing.T) {
		env := validTestHandoffEnvelope(HandoffKindRole)
		f := freshFacts(env.Source.RepoID, env.Source.TributaryID)
		f.CurrentPolicyVer = "strict-v2"
		f.CurrentCandidateSHA = ""
		p := EvaluateHandoffPreview(env, f)
		if p.Verdict != HandoffVerdictNeedsConfirmation || !p.RequiresExplicitApproval {
			t.Fatalf("expected needs_confirmation on stale policy/missing candidate, got %+v", p)
		}
		if !slices.Contains(p.RiskFlags, HandoffRiskStalePolicy) || !slices.Contains(p.RiskFlags, HandoffRiskStaleCandidate) {
			t.Fatalf("expected stale_policy and stale_candidate flags, got %+v", p.RiskFlags)
		}
	})
}

func TestIsScopeRevokedHandlesEmptyScopeAndSubpathOverlap(t *testing.T) {
	revs := []CapabilityRevocation{
		{
			RevocationID:  "rev-1",
			TributaryID:   "trib-1",
			Capability:    "write_file",
			TargetPrefix:  "internal/app/guard.go",
			PolicyVersion: DefaultPolicyVersion,
			Active:        true,
		},
	}
	if !IsScopeRevoked(revs, "trib-1", "write_file", []string{"internal/app"}, DefaultPolicyVersion) {
		t.Fatal("parent scope containing revoked subpath must be blocked")
	}
	if !IsScopeRevoked(revs, "trib-1", "write_file", nil, DefaultPolicyVersion) {
		t.Fatal("empty unrestricted scope must be blocked by active capability revocation")
	}
	if IsScopeRevoked(revs, "trib-1", "write_file", []string{"internal/workflow"}, DefaultPolicyVersion) {
		t.Fatal("disjoint scope must not be blocked")
	}
	if IsScopeRevoked(revs, "trib-1", "read_file", nil, DefaultPolicyVersion) {
		t.Fatal("unrelated capability must not be blocked")
	}
}

func TestValidateAttemptCheckpointHandoffSummaryFields(t *testing.T) {
	cp := validTestCheckpoint()
	cp.Handoff.Kind = HandoffKindExecutor
	cp.Handoff.ContentSHA256 = testSpecSHA
	if err := ValidateAttemptCheckpoint(cp); err != nil {
		t.Fatalf("expected refined HandoffSummary to pass, got: %v", err)
	}
	cp.Handoff.Kind = "bogus"
	if err := ValidateAttemptCheckpoint(cp); err == nil {
		t.Fatal("expected invalid HandoffSummary.Kind to fail")
	}
	cp.Handoff.Kind = HandoffKindRole
	cp.Handoff.ContentSHA256 = "short"
	if err := ValidateAttemptCheckpoint(cp); err == nil {
		t.Fatal("expected invalid HandoffSummary.ContentSHA256 to fail")
	}
}
