package views

import (
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestM4GuardBannerSilentWhenHealthyAndInvalidatesOldCandidate(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.ActiveLane.Set("t-auth")

	// Healthy tributary: banners completely silent.
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  1,
		Tributaries: []workflow.TributarySnapshot{
			{TributaryID: "t-auth", Phase: workflow.PhaseRunning, AttemptID: "att-1", CandidateSHA: "sha-old"},
		},
		PendingActions: []workflow.PendingAction{},
	})

	var resolved string
	sh := NewWorkbenchShell(st, Actions{
		DeliveryActions: DeliveryActions{
			OnResolveGuardApproval: func(tid string, act workflow.PendingAction, allow bool) {
				if allow {
					resolved = tid + ":" + act.ActionID + ":allow:" + act.AttemptID + ":" + act.PolicyVersion
				} else {
					resolved = tid + ":" + act.ActionID + ":deny:" + act.AttemptID + ":" + act.PolicyVersion
				}
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if tt.HasText("paused_guard_failure") || tt.HasText("允许一次") || tt.HasText("恢复现场待人工确认") {
		t.Fatalf("expected guard and recovery banners silent on healthy tributary, got %v", tt.Texts())
	}

	// Apply paused_guard_failure + pending guard_approval bound to sha-old.
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  2,
		Tributaries: []workflow.TributarySnapshot{
			{TributaryID: "t-auth", Phase: workflow.PhasePausedGuard, GuardState: "paused_guard_failure", PolicyVersion: "pol-v2", AttemptID: "att-1", CandidateSHA: "sha-old"},
		},
		PendingActions: []workflow.PendingAction{
			{ActionID: "act-1", Kind: workflow.PendingGuardApproval, TributaryID: "t-auth", AttemptID: "att-1", CandidateSHA: "sha-old", PolicyVersion: "pol-v2", Title: "需要外网访问授权"},
		},
	})
	tt.Frame()
	if !tt.HasText("paused_guard_failure") || !tt.HasText("att-1") || !tt.HasText("pol-v2") {
		t.Fatalf("expected guard banner metadata, got %v", tt.Texts())
	}
	if err := tt.Click("允许一次"); err != nil {
		t.Fatalf("click allow once failed: %v", err)
	}
	if resolved != "t-auth:act-1:allow:att-1:pol-v2" {
		t.Fatalf("unexpected resolve payload: %q", resolved)
	}

	// Advance CandidateSHA via L0 workflow.ApplyStateDelta -> old guard_approval must vanish!
	delta := workflow.StateDeltaEvent{
		SessionID:    "s1",
		StateVersion: 3,
		Kind:         workflow.StateDeltaTributaryChanged,
		TributaryID:  "t-auth",
		Tributary: &workflow.TributarySnapshot{
			TributaryID:  "t-auth",
			Phase:        workflow.PhaseRunning,
			AttemptID:    "att-2",
			CandidateSHA: "sha-new",
		},
	}
	out := workflow.ApplyStateDelta(st.Snapshot.Peek(), delta)
	st.Snapshot.Set(out.Snapshot)
	tt.Frame()
	if tt.HasText("需要外网访问授权") || tt.HasText("允许一次") {
		t.Fatalf("old candidate guard approval must disappear after CandidateSHA advances, got %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM4RecoveryBannerDualBadgesAndReadOnlyIncompatibleCorrupt(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.ActiveLane.Set("t-auth")

	// needs_confirmation with executor exited and acceptance NOT passed.
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  1,
		Tributaries: []workflow.TributarySnapshot{
			{
				TributaryID:     "t-auth",
				Phase:           workflow.PhaseNeedsConfirmation,
				ExecutorExited:  true,
				ExecutorOutcome: "exit_0",
				Recovery: &workflow.RecoveryObservation{
					Disposition:       workflow.RecoveryNeedsConfirmation,
					AttemptID:         "att-7",
					WorktreePath:      "D:/wt/t-auth",
					CanClaimCandidate: true,
					DirtyPaths:        []string{"a.go", "b.go"},
				},
			},
		},
		PendingActions: []workflow.PendingAction{},
	})
	sh := NewWorkbenchShell(st, Actions{})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	if !tt.HasText("执行器已退出") || !tt.HasText("尚未通过独立验收") {
		t.Fatalf("expected dual separated badges, got %v", tt.Texts())
	}
	if !tt.HasText("认领当前候选并独立验收") || !tt.HasText("重新核对") || !tt.HasText("放弃旧尝试") {
		t.Fatalf("expected recovery action buttons for needs_confirmation, got %v", tt.Texts())
	}

	// incompatible_schema: strictly read-only, hide claim/reconcile/abandon, keep open worktree!
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  2,
		Tributaries: []workflow.TributarySnapshot{
			{
				TributaryID: "t-auth",
				Recovery: &workflow.RecoveryObservation{
					Disposition:       workflow.RecoveryIncompatibleSchema,
					WorktreePath:      "D:/wt/t-auth",
					CanClaimCandidate: true,
					DiskSchemaVersion: 99,
					SupportedMin:      1,
					SupportedMax:      2,
				},
			},
		},
		PendingActions: []workflow.PendingAction{},
	})
	tt.Frame()
	if !tt.HasText("磁盘 v99") || !tt.HasText("打开目录人工处理") {
		t.Fatalf("expected incompatible_schema version info and open dir button, got %v", tt.Texts())
	}
	if tt.HasText("认领当前候选并独立验收") || tt.HasText("重新核对") || tt.HasText("放弃旧尝试") {
		t.Fatalf("incompatible_schema must hide mutating recovery buttons, got %v", tt.Texts())
	}

	// corrupt_record: strictly read-only too.
	st.Snapshot.Set(workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "s1",
		StateVersion:  3,
		Tributaries: []workflow.TributarySnapshot{
			{
				TributaryID: "t-auth",
				Recovery: &workflow.RecoveryObservation{
					Disposition:       workflow.RecoveryCorruptRecord,
					WorktreePath:      "D:/wt/t-auth",
					CanClaimCandidate: true,
				},
			},
		},
		PendingActions: []workflow.PendingAction{},
	})
	tt.Frame()
	if !tt.HasText("检查点记录损坏") || !tt.HasText("打开目录人工处理") {
		t.Fatalf("expected corrupt_record notice and open dir button, got %v", tt.Texts())
	}
	if tt.HasText("认领当前候选并独立验收") || tt.HasText("重新核对") || tt.HasText("放弃旧尝试") {
		t.Fatalf("corrupt_record must hide mutating recovery buttons, got %v", tt.Texts())
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}

func TestM4HandoffPreviewModalSafetyAndBusyLock(t *testing.T) {
	st := NewUIState()
	st.ActiveSession.Set(sampleSessionView(t))
	st.Agents.Set([]app.AgentAvailability{
		{Profile: app.AgentProfile{ID: "codex-cli", Roles: []workflow.Role{"builder"}}, Available: true},
		{Profile: app.AgentProfile{ID: "claude-code", Roles: []workflow.Role{"builder"}}, Available: true},
	})

	var acceptedSHA string
	var acceptedConfirmed bool
	sh := NewWorkbenchShell(st, Actions{
		DeliveryActions: DeliveryActions{
			OnAcceptHandoff: func(_, _, _, _, _ string, confirmed bool, expectedSHA string) {
				acceptedConfirmed = confirmed
				acceptedSHA = expectedSHA
			},
		},
	})
	tt := ui.NewTester(sh.Render, 1360, 860)
	defer tt.Close()
	tt.SetScale(1.5)
	tt.Frame()

	// Blocked preview (!CanAccept): confirm button must be disabled.
	st.Delivery.OpenHandoffPreview(HandoffPreviewState{
		SessionID: "s1",
		TribID:    "t-auth",
		Envelope: &workflow.HandoffEnvelope{
			HandoffID: "h-1",
			Kind:      "executor_switch",
			Goal:      "接续修复",
			Source:    workflow.HandoffSource{Role: "builder", ExecutorProfile: "codex-cli"},
			Target:    workflow.HandoffTarget{Role: "builder", ExecutorProfile: "codex-cli"},
		},
		Preview: workflow.HandoffPreview{
			HandoffID:     "h-1",
			Verdict:       "blocked",
			CanAccept:     false,
			ContentSHA256: "sha256-deadbeef",
			RiskFlags:     []workflow.HandoffRiskFlag{workflow.HandoffRiskGuardPaused},
		},
	})
	tt.Frame()
	if !tt.HasText("守卫已暂停") {
		t.Fatalf("expected mapped HandoffRiskFlag badge, got %v", tt.Texts())
	}
	if !tt.HasText("确认接续") {
		t.Fatal("expected confirm accept button rendered")
	}
	if err := tt.Click("确认接续"); err == nil && acceptedSHA != "" {
		t.Fatalf("blocked handoff must not accept")
	}

	// Allowed preview, override target_profile -> resets confirmed=false!
	st.Delivery.OpenHandoffPreview(HandoffPreviewState{
		SessionID: "s1",
		TribID:    "t-auth",
		Envelope: &workflow.HandoffEnvelope{
			HandoffID: "h-2",
			Kind:      "executor_switch",
			Goal:      "切换执行器",
			Source:    workflow.HandoffSource{Role: "builder", ExecutorProfile: "codex-cli"},
			Target:    workflow.HandoffTarget{Role: "builder", ExecutorProfile: "codex-cli"},
		},
		Preview: workflow.HandoffPreview{
			HandoffID:                "h-2",
			Verdict:                  "allow",
			CanAccept:                true,
			RequiresExplicitApproval: false,
			ContentSHA256:            "sha256-cafe1234",
		},
	})
	if st.Delivery.HandoffConfirmed.Peek() {
		t.Fatal("OpenHandoffPreview must NEVER pre-check HandoffConfirmed=true")
	}
	// Backend escalation RequiresExplicitApproval false -> true keeps HandoffConfirmed=false.
	st.Delivery.HandoffConfirmed.Set(true)
	st.Delivery.UpdateHandoffPreview("s1", "t-auth", workflow.HandoffPreview{
		HandoffID:                "h-2",
		Verdict:                  "needs_confirmation",
		CanAccept:                true,
		RequiresExplicitApproval: true,
		ContentSHA256:            "sha256-cafe1234",
	})
	tt.Frame()
	if st.Delivery.HandoffConfirmed.Peek() {
		t.Fatal("UpdateHandoffPreview must reset HandoffConfirmed=false on escalation")
	}
	st.Delivery.HandoffConfirmed.Set(true)
	tt.Frame()
	st.Delivery.HandoffTargetProfile.Set("claude-code")
	tt.Frame()
	if st.Delivery.HandoffConfirmed.Peek() {
		t.Fatal("overriding target_profile must reset HandoffConfirmed=false")
	}
	// Check explicit confirmation and submit.
	st.Delivery.HandoffConfirmed.Set(true)
	tt.Frame()
	if err := tt.Click("确认接续"); err != nil {
		t.Fatalf("click confirm accept failed: %v", err)
	}
	if acceptedSHA != "sha256-cafe1234" || !acceptedConfirmed {
		t.Fatalf("unexpected accept payload: sha=%q confirmed=%v", acceptedSHA, acceptedConfirmed)
	}

	// While busy=true, pressing Escape MUST keep dialog open.
	st.Delivery.HandoffBusy.Set(true)
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !st.Delivery.HandoffPreviewOpen.Peek() {
		t.Fatal("expected Escape blocked while HandoffBusy=true")
	}

	if u := tt.Untracked(); len(u) != 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if w := tt.OwnedWrites(); len(w) != 0 {
		t.Fatalf("unexpected owned writes: %v", w)
	}
}
