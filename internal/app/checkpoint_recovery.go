package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func (s *Service) verifyRecoveredCandidate(ctx context.Context, mainRec SessionRecord, trib *TributaryRecord, tribDir string) error {
	if !hasAcceptanceSpec(tribDir) && !acceptanceEverConfirmed(*trib) {
		return nil
	}
	releaseVerify, _, lockErr := s.acquireAcceptanceVerifyLock(ctx, mainRec.ID, trib.ID, tribDir, "block")
	if lockErr != nil {
		return lockErr
	}
	defer releaseVerify()
	start := time.Now()
	view, err := s.verifyTributaryAcceptance(ctx, mainRec, trib, tribDir)
	if err != nil {
		return err
	}
	card := acceptanceVerifyCard(view, trib.LatestCommitSHA, time.Since(start).Milliseconds())
	l0 := acceptanceSummaryFromView(view)
	trib.Acceptance = &l0
	applyTributaryVerification(trib, card)
	tier, reason := classifyTributaryTier(*trib, card, "")
	trib.ConfluenceTier = tier
	trib.TierReason = reason
	if tier == TierL1 || tier == TierL2 {
		trib.Status = "needs_attention"
	} else {
		trib.Status = "completed"
	}
	return nil
}

func (s *Service) persistClaimedCandidateAndVerify(
	ctx context.Context,
	mainRec SessionRecord,
	trib *TributaryRecord,
	tribDir string,
	cp *workflow.AttemptCheckpoint,
	candSHA string,
	src workflow.CandidateSource,
) error {
	cp.CandidateSHA = candSHA
	cp.CandidateSource = src
	cp.Status = workflow.AttemptStatusRecovered
	cp.UpdatedAt = s.now()
	if err := evidence.SaveAttemptCheckpoint(tribDir, *cp); err != nil {
		return checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	trib.LatestCommitSHA = candSHA
	trib.CurrentAttemptID = cp.AttemptID
	trib.CurrentAttemptSeq = cp.AttemptSeq
	trib.WorktreeBranch = cp.BranchRef
	trib.NoEdit = false
	trib.Status = "completed"
	clearTributaryVerification(trib)
	if trib.BaseSHA != "" {
		diffCtx, cancelDiff := context.WithTimeout(context.WithoutCancel(ctx), s.diffTimeout)
		diffRes, dErr := s.workspaces.ReadCommitDiff(diffCtx, mainRec.Repo, trib.BaseSHA, candSHA, workspace.DiffOptions{StatOnly: true})
		cancelDiff()
		if dErr == nil {
			trib.ChangedFilesCount = len(diffRes.Files)
		}
	}
	trib.UpdatedAt = s.now()
	// 先落盘已认领候选，确保后续独立验收即便失败也不会让 tributary.json 滞留 running/空候选。
	if err := saveTributaryRecord(tribDir, *trib); err != nil {
		return err
	}
	if vErr := s.verifyRecoveredCandidate(ctx, mainRec, trib, tribDir); vErr != nil {
		return vErr
	}
	trib.UpdatedAt = s.now()
	if err := saveTributaryRecord(tribDir, *trib); err != nil {
		return err
	}
	if trib.Acceptance != nil {
		s.syncConfluenceAcceptance(mainRec.ID, trib.ID, *trib.Acceptance)
	}
	return nil
}

// ReconcileTributaryAttempt 在跨进程文件锁保护下核对崩溃/中断现场：
// - 活跃运行中的支流（SessionBusy）直接跳过，绝不误判为崩溃现场；
// - 匹配 DFS-Attempt-ID/DFS-Tributary-ID trailer 的干净提交自动认领并强制走 A1 独立验收（不重跑 Builder）；
// - 脏区、无 trailer 自提交或异常分支停在 needs_confirmation（绝不清理或自动重派）；
// - 重复调用严格幂等。
func (s *Service) ReconcileTributaryAttempt(ctx context.Context, sessionID, tribID string) (ReconcileTributaryResult, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	rtKey := tributaryRuntimeKey(sessionID, tribID)
	release, _, lockErr := s.acquireFileLock(ctx, rtKey+":cp", tributaryLockPath(tribDir), "try")
	if lockErr != nil {
		return ReconcileTributaryResult{}, lockErr
	}
	defer release()

	mainRec, mainErr := loadSessionRecord(sessionDir)
	if mainErr != nil {
		return ReconcileTributaryResult{Observation: checkpointErrObservation(mainErr, "")}, mainErr
	}
	trib, tribErr := loadTributaryRecord(tribDir)
	if tribErr != nil {
		return ReconcileTributaryResult{Observation: checkpointErrObservation(tribErr, "")}, tribErr
	}
	rtStatus := s.sessions.Status(rtKey)
	cp, cpErr := evidence.LoadAttemptCheckpoint(tribDir)
	if cpErr != nil {
		if errors.Is(cpErr, os.ErrNotExist) {
			msgs, _ := loadSessionMessages(tribDir)
			return ReconcileTributaryResult{
				View:        TributaryView{Tributary: trib, Messages: msgs, RuntimeStatus: rtStatus},
				Observation: workflow.RecoveryObservation{Disposition: workflow.RecoveryNone, WorktreePath: trib.WorktreePath},
			}, nil
		}
		return ReconcileTributaryResult{Observation: checkpointErrObservation(cpErr, trib.WorktreePath)}, checkpointErrToAppErr(cpErr, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	if needsCheckpointProbe(trib, cp) && rtStatus.State == executor.SessionBusy {
		msgs, _ := loadSessionMessages(tribDir)
		return ReconcileTributaryResult{
			View:        TributaryView{Tributary: trib, Messages: msgs, RuntimeStatus: rtStatus},
			Checkpoint:  &cp,
			Observation: workflow.RecoveryObservation{Disposition: workflow.RecoveryNone, AttemptID: cp.AttemptID, WorktreePath: cp.WorktreePath},
		}, nil
	}

	obs := s.observeCheckpointWorktree(ctx, mainRec.Repo, trib, cp)
	mutated := false
	switch obs.Disposition {
	case workflow.RecoveryRecoveredCandidate:
		if err := s.persistClaimedCandidateAndVerify(ctx, mainRec, &trib, tribDir, &cp, obs.HeadSHA, workflow.CandidateSourceRecoveredTrailer); err != nil {
			return ReconcileTributaryResult{}, err
		}
		mutated = true
	case workflow.RecoveryInterruptedNoEdit:
		cp.Status = workflow.AttemptStatusInterrupted
		cp.UpdatedAt = s.now()
		if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
			return ReconcileTributaryResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
		}
		if trib.Status == "running" {
			trib.Status = "cancelled"
		}
		trib.UpdatedAt = s.now()
		if err := saveTributaryRecord(tribDir, trib); err != nil {
			return ReconcileTributaryResult{}, err
		}
		mutated = true
	case workflow.RecoveryNeedsConfirmation:
		if cp.Status != workflow.AttemptStatusNeedsConfirmation || trib.Status != "needs_attention" {
			cp.Status = workflow.AttemptStatusNeedsConfirmation
			cp.UpdatedAt = s.now()
			if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
				return ReconcileTributaryResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
			}
			trib.Status = "needs_attention"
			trib.TierReason = obs.Reason
			trib.UpdatedAt = s.now()
			if err := saveTributaryRecord(tribDir, trib); err != nil {
				return ReconcileTributaryResult{}, err
			}
			mutated = true
		}
	}
	msgs, _ := loadSessionMessages(tribDir)
	refreshTributaryAcceptance(tribDir, &trib)
	if mutated {
		s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaTributaryChanged)
	}
	return ReconcileTributaryResult{
		View:        TributaryView{Tributary: trib, Messages: msgs, RuntimeStatus: rtStatus},
		Checkpoint:  &cp,
		Observation: obs,
		Mutated:     mutated,
	}, nil
}

// ClaimRecoveredCandidate 在工作树干净且 HEAD 为 start_sha 后代时由人工显式认领候选提交，并强制进入 A1 独立验收。
func (s *Service) ClaimRecoveredCandidate(ctx context.Context, req ClaimRecoveredCandidateRequest) (ReconcileTributaryResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	rtKey := tributaryRuntimeKey(req.SessionID, req.TributaryID)
	release, _, lockErr := s.acquireFileLock(ctx, rtKey+":cp", tributaryLockPath(tribDir), "try")
	if lockErr != nil {
		return ReconcileTributaryResult{}, lockErr
	}
	defer release()

	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		return ReconcileTributaryResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	if req.AttemptID != "" && cp.AttemptID != req.AttemptID {
		return ReconcileTributaryResult{}, appErr("stale_gate", "尝试 ID 已变更，请刷新后重试", req.AttemptID, "", false)
	}
	obs := s.observeCheckpointWorktree(ctx, mainRec.Repo, trib, cp)
	if !obs.CanClaimCandidate || !obs.Clean || obs.HeadSHA == "" || obs.HeadSHA == cp.StartSHA {
		return ReconcileTributaryResult{}, appErr("drift", "当前工作树不满足人工认领条件（须干净、分支匹配且 HEAD 为起始提交后代）", obs.Reason, cp.WorktreePath, false)
	}
	if err := s.persistClaimedCandidateAndVerify(ctx, mainRec, &trib, tribDir, &cp, obs.HeadSHA, workflow.CandidateSourceManualClaim); err != nil {
		return ReconcileTributaryResult{}, err
	}
	msgs, _ := loadSessionMessages(tribDir)
	refreshTributaryAcceptance(tribDir, &trib)
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return ReconcileTributaryResult{
		View:        TributaryView{Tributary: trib, Messages: msgs, RuntimeStatus: s.sessions.Status(rtKey)},
		Checkpoint:  &cp,
		Observation: obs,
		Mutated:     true,
	}, nil
}

// AbandonUnconfirmedAttempt 显式将待确认或中断尝试标记为 abandoned（保留现场与日志），解锁新派工。
func (s *Service) AbandonUnconfirmedAttempt(ctx context.Context, req AbandonUnconfirmedAttemptRequest) (ReconcileTributaryResult, error) {
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	rtKey := tributaryRuntimeKey(req.SessionID, req.TributaryID)
	release, _, lockErr := s.acquireFileLock(ctx, rtKey+":cp", tributaryLockPath(tribDir), "try")
	if lockErr != nil {
		return ReconcileTributaryResult{}, lockErr
	}
	defer release()

	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		return ReconcileTributaryResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	if req.AttemptID != "" && cp.AttemptID != req.AttemptID {
		return ReconcileTributaryResult{}, appErr("stale_gate", "尝试 ID 已变更，请刷新后重试", req.AttemptID, "", false)
	}
	cp.Status = workflow.AttemptStatusAbandoned
	cp.UpdatedAt = s.now()
	if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
		return ReconcileTributaryResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	trib.Status = "cancelled"
	if reason := strings.TrimSpace(req.Reason); reason != "" {
		trib.TierReason = truncateUTF8(reason, 200)
	}
	trib.UpdatedAt = s.now()
	if err := saveTributaryRecord(tribDir, trib); err != nil {
		return ReconcileTributaryResult{}, err
	}
	msgs, _ := loadSessionMessages(tribDir)
	refreshTributaryAcceptance(tribDir, &trib)
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return ReconcileTributaryResult{
		View:        TributaryView{Tributary: trib, Messages: msgs, RuntimeStatus: s.sessions.Status(rtKey)},
		Checkpoint:  &cp,
		Observation: workflow.RecoveryObservation{Disposition: workflow.RecoveryNone, AttemptID: cp.AttemptID, WorktreePath: cp.WorktreePath},
		Mutated:     true,
	}, nil
}
