package workflow

import (
	"strings"
	"testing"
	"time"
)

const (
	testStartSHA = "1111111111111111111111111111111111111111"
	testCandSHA  = "2222222222222222222222222222222222222222"
	testSpecSHA  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testOtherSHA = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func validTestCheckpoint() AttemptCheckpoint {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	return AttemptCheckpoint{
		SchemaVersion:   CheckpointSchemaVersion,
		TributaryID:     "trib-001",
		SessionID:       "sess-001",
		AttemptID:       "att-0001-a1b2c3",
		AttemptSeq:      1,
		WorktreePath:    "/tmp/wt/builder",
		BranchRef:       "refs/heads/dfs/wb-sess-001-trib-001",
		StartSHA:        testStartSHA,
		CandidateSHA:    testCandSHA,
		CandidateSource: CandidateSourceFlowCommit,
		Status:          AttemptStatusRunning,
		PolicyVersion:   DefaultPolicyVersion,
		GuardState:      GuardStateStandard,
		HandoffID:       "handoff-001",
		Handoff: &HandoffSummary{
			HandoffID: "handoff-001",
			Goal:      "implement checkpoint contract",
			Scope:     []string{"internal/workflow"},
			NextStep:  "verify tests",
		},
		ApprovalBindings: []ApprovalBinding{
			{
				TributaryID:   "trib-001",
				AttemptID:     "att-0001-a1b2c3",
				CandidateSHA:  testCandSHA,
				SpecVersion:   1,
				SpecSHA256:    testSpecSHA,
				PolicyVersion: DefaultPolicyVersion,
				CriterionID:   "manual-ui",
				ConfirmedAt:   now,
			},
		},
		ExternalRefs: map[string]string{
			"dfs_cli_receipt": "rcpt-001",
		},
		StartedAt: now,
		UpdatedAt: now,
	}
}

func TestValidateAttemptCheckpoint(t *testing.T) {
	if err := ValidateAttemptCheckpoint(validTestCheckpoint()); err != nil {
		t.Fatalf("expected valid checkpoint to pass, got: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*AttemptCheckpoint)
	}{
		{name: "bad-schema-version", mutate: func(cp *AttemptCheckpoint) { cp.SchemaVersion = 2 }},
		{name: "zero-schema-version", mutate: func(cp *AttemptCheckpoint) { cp.SchemaVersion = 0 }},
		{name: "empty-tributary-id", mutate: func(cp *AttemptCheckpoint) { cp.TributaryID = " " }},
		{name: "empty-session-id", mutate: func(cp *AttemptCheckpoint) { cp.SessionID = "" }},
		{name: "invalid-attempt-id-upper", mutate: func(cp *AttemptCheckpoint) { cp.AttemptID = "ATT-1" }},
		{name: "invalid-attempt-id-slash", mutate: func(cp *AttemptCheckpoint) { cp.AttemptID = "att/1" }},
		{name: "invalid-attempt-id-long", mutate: func(cp *AttemptCheckpoint) { cp.AttemptID = strings.Repeat("a", 65) }},
		{name: "zero-attempt-seq", mutate: func(cp *AttemptCheckpoint) { cp.AttemptSeq = 0 }},
		{name: "empty-worktree-path", mutate: func(cp *AttemptCheckpoint) { cp.WorktreePath = "" }},
		{name: "empty-branch-ref", mutate: func(cp *AttemptCheckpoint) { cp.BranchRef = "" }},
		{name: "bad-start-sha", mutate: func(cp *AttemptCheckpoint) { cp.StartSHA = "abc" }},
		{name: "bad-candidate-sha", mutate: func(cp *AttemptCheckpoint) { cp.CandidateSHA = "not-a-sha" }},
		{name: "unknown-candidate-source", mutate: func(cp *AttemptCheckpoint) { cp.CandidateSource = "magic" }},
		{name: "unknown-status", mutate: func(cp *AttemptCheckpoint) { cp.Status = "mystery" }},
		{name: "bad-approval-spec-sha", mutate: func(cp *AttemptCheckpoint) { cp.ApprovalBindings[0].SpecSHA256 = "short" }},
		{name: "bad-approval-criterion-id", mutate: func(cp *AttemptCheckpoint) { cp.ApprovalBindings[0].CriterionID = "BAD!" }},
		{name: "bad-approval-zero-spec-version", mutate: func(cp *AttemptCheckpoint) { cp.ApprovalBindings[0].SpecVersion = 0 }},
		{name: "bad-handoff-scope-escape", mutate: func(cp *AttemptCheckpoint) { cp.Handoff.Scope = []string{"../secret"} }},
		{name: "missing-started-at", mutate: func(cp *AttemptCheckpoint) { cp.StartedAt = time.Time{} }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cp := validTestCheckpoint()
			tc.mutate(&cp)
			if err := ValidateAttemptCheckpoint(cp); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestDecideRecoveryDisposition(t *testing.T) {
	baseFacts := func() WorktreeProbeFacts {
		return WorktreeProbeFacts{
			Exists:           true,
			PathMatched:      true,
			CommonDirMatched: true,
			ExpectedBranch:   "refs/heads/dfs/wb-sess-001-trib-001",
			ActualBranch:     "refs/heads/dfs/wb-sess-001-trib-001",
			DetachedHEAD:     false,
			Clean:            true,
			StartSHA:         testStartSHA,
			HeadSHA:          testCandSHA,
			StartIsAncestor:  true,
			AttemptIDMatched: true,
			TributaryMatched: true,
		}
	}

	t.Run("recovered-candidate-with-matching-trailer", func(t *testing.T) {
		obs := DecideRecoveryDisposition(baseFacts())
		if obs.Disposition != RecoveryRecoveredCandidate || !obs.CanClaimCandidate {
			t.Fatalf("expected recovered_candidate with CanClaimCandidate=true, got %+v", obs)
		}
	})

	t.Run("interrupted-no-edit-when-head-equals-start", func(t *testing.T) {
		f := baseFacts()
		f.HeadSHA = testStartSHA
		f.AttemptIDMatched = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryInterruptedNoEdit || obs.CanClaimCandidate {
			t.Fatalf("expected interrupted_no_edit with CanClaimCandidate=false, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-when-dirty", func(t *testing.T) {
		f := baseFacts()
		f.Clean = false
		f.DirtyPaths = []string{"a.go"}
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for dirty tree, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-when-dirty-even-at-start-sha", func(t *testing.T) {
		f := baseFacts()
		f.HeadSHA = testStartSHA
		f.Clean = false
		f.DirtyPaths = []string{"untracked.txt"}
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for dirty tree at start sha, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-trailerless-commit-allows-manual-claim", func(t *testing.T) {
		f := baseFacts()
		f.AttemptIDMatched = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || !obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation with CanClaimCandidate=true for clean trailerless commit, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-mismatched-tributary-trailer", func(t *testing.T) {
		f := baseFacts()
		f.TributaryMatched = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || !obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation when tributary trailer missing/mismatched, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-detached-head", func(t *testing.T) {
		f := baseFacts()
		f.DetachedHEAD = true
		f.ActualBranch = "HEAD"
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for detached HEAD, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-wrong-branch", func(t *testing.T) {
		f := baseFacts()
		f.ActualBranch = "refs/heads/main"
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for wrong branch, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-non-ancestor", func(t *testing.T) {
		f := baseFacts()
		f.StartIsAncestor = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for rewritten history, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-missing-worktree", func(t *testing.T) {
		f := baseFacts()
		f.Exists = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for missing worktree, got %+v", obs)
		}
	})

	t.Run("needs-confirmation-path-mismatch", func(t *testing.T) {
		f := baseFacts()
		f.PathMatched = false
		obs := DecideRecoveryDisposition(f)
		if obs.Disposition != RecoveryNeedsConfirmation || obs.CanClaimCandidate {
			t.Fatalf("expected needs_confirmation without claim for path mismatch, got %+v", obs)
		}
	})
}

func TestIsApprovalBindingValid(t *testing.T) {
	cp := validTestCheckpoint()
	binding := cp.ApprovalBindings[0]
	if !IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testCandSHA, 1, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("expected exact matching binding to be valid")
	}
	if IsApprovalBindingValid(binding, "trib-002", "att-0001-a1b2c3", testCandSHA, 1, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("different tributary must invalidate binding")
	}
	if IsApprovalBindingValid(binding, "trib-001", "att-0002-other", testCandSHA, 1, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("different attempt must invalidate binding")
	}
	if IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testStartSHA, 1, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("different candidate SHA must invalidate binding")
	}
	if IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testCandSHA, 2, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("different spec version must invalidate binding")
	}
	if IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testCandSHA, 1, testOtherSHA, DefaultPolicyVersion) {
		t.Fatal("different spec SHA must invalidate binding")
	}
	if IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testCandSHA, 1, testSpecSHA, "strict-v2") {
		t.Fatal("different policy version must invalidate binding")
	}
	binding.Revoked = true
	if IsApprovalBindingValid(binding, "trib-001", "att-0001-a1b2c3", testCandSHA, 1, testSpecSHA, DefaultPolicyVersion) {
		t.Fatal("revoked binding must be invalid")
	}
}
