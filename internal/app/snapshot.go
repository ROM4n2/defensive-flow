package app

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func deriveTributaryPhase(rec TributaryRecord, live tributaryLiveState, obs *workflow.RecoveryObservation, acc *AcceptanceView, rtBusy bool) workflow.LifecyclePhase {
	if obs != nil && (obs.Disposition == workflow.RecoveryNeedsConfirmation ||
		obs.Disposition == workflow.RecoveryIncompatibleSchema ||
		obs.Disposition == workflow.RecoveryCorruptRecord) {
		return workflow.PhaseNeedsConfirmation
	}
	if rec.Absorbed {
		return workflow.PhaseAbsorbed
	}
	if live.verifying {
		return workflow.PhaseVerifying
	}
	if rtBusy || rec.Status == "running" {
		return workflow.PhaseRunning
	}
	if acc != nil && acc.HasSpec && acc.IsCurrent {
		if acc.Counts.Failed > 0 || acc.Counts.Blocked > 0 {
			return workflow.PhaseFailed
		}
		if acc.Counts.PendingManual > 0 {
			return workflow.PhaseAwaitingManual
		}
		if acc.GateEligible && acc.AllRequiredPassed {
			return workflow.PhaseReadyToAbsorb
		}
	}
	switch rec.Status {
	case "cancelled":
		return workflow.PhaseCancelled
	case "error":
		return workflow.PhaseFailed
	case "needs_attention":
		return workflow.PhaseNeedsConfirmation
	case "completed":
		if rec.LatestCommitSHA != "" && (acc == nil || !acc.HasSpec) {
			return workflow.PhaseReadyToAbsorb
		}
		return workflow.PhaseIdle
	default:
		return workflow.PhaseIdle
	}
}

func toAcceptanceSnapshot(sum AcceptanceSummary) *workflow.TributaryAcceptanceSnapshot {
	return &workflow.TributaryAcceptanceSnapshot{
		HasSpec:           sum.HasSpec,
		HasEvidence:       sum.HasEvidence,
		SpecVersion:       sum.SpecVersion,
		SpecSHA256:        sum.SpecSHA256,
		AllRequiredPassed: sum.AllRequiredPassed,
		Counts:            sum.Counts,
		Label:             sum.Label,
		GateEligible:      sum.GateEligible,
		GateReason:        sum.GateReason,
	}
}

// GetSessionSnapshot 返回严格只读的会话权威投影（含恢复现场、归一化生命周期与待办动作）。
// 永不启动 Builder、永不修改 Worktree、永不自动提交审批、也不递增 StateVersion。
func (s *Service) GetSessionSnapshot(ctx context.Context, sessionID string) (workflow.SessionSnapshot, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return workflow.SessionSnapshot{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return workflow.SessionSnapshot{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	mainPhase := workflow.PhaseIdle
	if s.sessions.Status(rec.ID).State == executor.SessionBusy {
		mainPhase = workflow.PhaseRunning
	}

	snap := workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      rec.ID,
		StateVersion:   s.currentStateVersion(rec.ID, rec.LastStateVersion),
		GeneratedAt:    s.now(),
		MainPhase:      mainPhase,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}

	tribsRoot := filepath.Join(sessionDir, tributariesDirName)
	if entries, rErr := os.ReadDir(tribsRoot); rErr == nil {
		for _, entry := range entries {
			if !entry.IsDir() || !validSessionID(entry.Name()) {
				continue
			}
			tid := entry.Name()
			tribDir := filepath.Join(tribsRoot, tid)
			ts, actions := s.projectTributarySnapshot(ctx, rec, tid, tribDir)
			snap.Tributaries = append(snap.Tributaries, ts)
			snap.PendingActions = append(snap.PendingActions, actions...)
		}
	}
	slices.SortFunc(snap.Tributaries, func(a, b workflow.TributarySnapshot) int {
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.TributaryID, a.TributaryID)
	})

	if msgs, mErr := loadSessionMessages(sessionDir); mErr == nil {
		for _, m := range msgs {
			for _, p := range m.BranchProposals {
				if p.Status == ProposalStatusProposed {
					snap.PendingActions = append(snap.PendingActions, workflow.PendingAction{
						ActionID: "prop:" + m.ID + ":" + p.ID,
						Kind:     workflow.PendingBranchProposal,
						Title:    p.Title,
						Reason:   "协调者提案等待确认派发",
					})
				}
			}
		}
	}
	return snap, nil
}

func (s *Service) projectTributarySnapshot(ctx context.Context, mainRec SessionRecord, tid, tribDir string) (workflow.TributarySnapshot, []workflow.PendingAction) {
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		obs := checkpointErrObservation(err, "")
		return workflow.TributarySnapshot{
				TributaryID: tid,
				Title:       tid,
				Phase:       workflow.PhaseNeedsConfirmation,
				Recovery:    &obs,
				UpdatedAt:   s.now(),
			}, []workflow.PendingAction{{
				ActionID:    "recover:" + tid,
				Kind:        workflow.PendingConfirmRecovery,
				TributaryID: tid,
				Title:       "需要处理异常支流记录",
				Reason:      obs.Reason,
			}}
	}

	rtBusy := s.sessions.Status(tributaryRuntimeKey(mainRec.ID, tid)).State == executor.SessionBusy
	live, hasLive := s.liveSnapshot(mainRec.ID, tid)
	ts := workflow.TributarySnapshot{
		TributaryID:   trib.ID,
		Title:         trib.Title,
		WorkerProfile: trib.WorkerProfile,
		AttemptID:     trib.CurrentAttemptID,
		AttemptSeq:    trib.CurrentAttemptSeq,
		StartSHA:      trib.BaseSHA,
		CandidateSHA:  trib.LatestCommitSHA,
		PolicyVersion: workflow.DefaultPolicyVersion,
		GuardState:    workflow.GuardStateStandard,
		UpdatedAt:     trib.UpdatedAt,
	}

	var obsPtr *workflow.RecoveryObservation
	cp, cpErr := evidence.LoadAttemptCheckpoint(tribDir)
	if cpErr == nil {
		if ts.AttemptID == "" {
			ts.AttemptID = cp.AttemptID
			ts.AttemptSeq = cp.AttemptSeq
		}
		if cp.StartSHA != "" {
			ts.StartSHA = cp.StartSHA
		}
		if cp.PolicyVersion != "" {
			ts.PolicyVersion = cp.PolicyVersion
		}
		if cp.GuardState != "" {
			ts.GuardState = cp.GuardState
		}
		ts.ExternalRefs = cp.ExternalRefs
		obs := s.observeCheckpointWorktree(ctx, mainRec.Repo, trib, cp)
		if obs.Disposition != workflow.RecoveryNone || cp.Status == workflow.AttemptStatusNeedsConfirmation {
			obsPtr = &obs
		}
	} else if !errors.Is(cpErr, os.ErrNotExist) {
		obs := checkpointErrObservation(cpErr, trib.WorktreePath)
		obsPtr = &obs
	}
	ts.Recovery = obsPtr

	var effectiveLive tributaryLiveState
	if hasLive && !workflow.IsStaleAttemptEvent(ts.AttemptID, live.attemptID) {
		effectiveLive = live
		ts.ExecutorExited = live.executorExited
		ts.ExecutorOutcome = live.executorOutcome
		ts.LastLifecycle = live.lastLifecycle
	}

	var accViewPtr *AcceptanceView
	if accView, aErr := buildAcceptanceView(tribDir, trib, 0); aErr == nil {
		accViewPtr = &accView
		ts.Acceptance = toAcceptanceSnapshot(acceptanceSummaryFromView(accView))
	} else {
		ts.Acceptance = toAcceptanceSnapshot(acceptanceSummaryFor(tribDir, trib))
	}

	ts.Phase = deriveTributaryPhase(trib, effectiveLive, obsPtr, accViewPtr, rtBusy)
	var actions []workflow.PendingAction
	if gRec, gErr := loadGuardState(tribDir); gErr == nil {
		if gRec.PolicyVersion != "" {
			ts.PolicyVersion = gRec.PolicyVersion
		}
		if gRec.GuardState != "" {
			ts.GuardState = gRec.GuardState
		}
		if gRec.GuardState == workflow.GuardStatePausedFailure {
			ts.Phase = workflow.PhasePausedGuard
		}
		for _, p := range gRec.PendingApprovals {
			actions = append(actions, workflow.PendingAction{
				ActionID:      p.ActionID,
				Kind:          workflow.PendingGuardApproval,
				TributaryID:   trib.ID,
				AttemptID:     p.AttemptID,
				PolicyVersion: p.PolicyVersion,
				Title:         "待确认严格守卫操作：" + p.Operation,
				Reason:        p.Reason,
			})
		}
	} else if !errors.Is(gErr, os.ErrNotExist) {
		ts.Phase = workflow.PhasePausedGuard
		ts.GuardState = workflow.GuardStatePausedFailure
		actions = append(actions, workflow.PendingAction{
			ActionID:      "guard-err:" + trib.ID,
			Kind:          workflow.PendingConfirmRecovery,
			TributaryID:   trib.ID,
			AttemptID:     ts.AttemptID,
			PolicyVersion: ts.PolicyVersion,
			Title:         "守卫状态异常：" + trib.Title,
			Reason:        gErr.Error(),
		})
	}
	if obsPtr != nil && (obsPtr.Disposition == workflow.RecoveryNeedsConfirmation ||
		obsPtr.Disposition == workflow.RecoveryIncompatibleSchema ||
		obsPtr.Disposition == workflow.RecoveryCorruptRecord) {
		actions = append(actions, workflow.PendingAction{
			ActionID:      "recover:" + trib.ID + ":" + ts.AttemptID,
			Kind:          workflow.PendingConfirmRecovery,
			TributaryID:   trib.ID,
			AttemptID:     ts.AttemptID,
			CandidateSHA:  obsPtr.HeadSHA,
			PolicyVersion: ts.PolicyVersion,
			Title:         "待确认恢复现场：" + trib.Title,
			Reason:        obsPtr.Reason,
		})
	}
	if accViewPtr != nil && accViewPtr.HasSpec && accViewPtr.IsCurrent && accViewPtr.Table != nil {
		for _, item := range accViewPtr.Table.Items {
			if item.Kind == workflow.CriterionKindManual && item.Status == workflow.CriterionStatusPendingManual {
				actions = append(actions, workflow.PendingAction{
					ActionID:      "manual:" + trib.ID + ":" + item.CriterionID + ":" + item.CandidateSHA,
					Kind:          workflow.PendingManualCriterion,
					TributaryID:   trib.ID,
					AttemptID:     ts.AttemptID,
					CandidateSHA:  item.CandidateSHA,
					SpecVersion:   item.SpecVersion,
					CriterionID:   item.CriterionID,
					PolicyVersion: ts.PolicyVersion,
					Title:         "待人工确认：" + item.CriterionID,
					Reason:        "独立检出已就绪，等待人工审核确认",
				})
			}
		}
	}
	if ts.Phase == workflow.PhaseReadyToAbsorb && !trib.Absorbed {
		actions = append(actions, workflow.PendingAction{
			ActionID:      "absorb:" + trib.ID + ":" + ts.CandidateSHA,
			Kind:          workflow.PendingAbsorbTributary,
			TributaryID:   trib.ID,
			AttemptID:     ts.AttemptID,
			CandidateSHA:  ts.CandidateSHA,
			PolicyVersion: ts.PolicyVersion,
			Title:         "可汇入主线：" + trib.Title,
			Reason:        "已满足当前汇流前置条件",
		})
	}
	return ts, actions
}
