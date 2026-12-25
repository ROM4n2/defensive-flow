package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const (
	tributaryFlockName       = "tributary.flock"
	checkpointFinalizeLimit  = 10 * time.Second
	checkpointSchemaMinMatch = 1
)

// ReconcileTributaryResult 描述崩溃/中断后对单条支流执行核对或恢复的结果。
type ReconcileTributaryResult struct {
	View        TributaryView                `json:"view"`
	Checkpoint  *workflow.AttemptCheckpoint  `json:"checkpoint,omitempty"`
	Observation workflow.RecoveryObservation `json:"observation"`
	Mutated     bool                         `json:"mutated"`
}

// ClaimRecoveredCandidateRequest 描述人工确认认领干净但无匹配 trailer 候选提交的请求。
type ClaimRecoveredCandidateRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	AttemptID   string `json:"attempt_id,omitempty"`
	Note        string `json:"note,omitempty"`
}

// AbandonUnconfirmedAttemptRequest 描述显式放弃待确认/中断尝试以解锁新派工的请求。
type AbandonUnconfirmedAttemptRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	AttemptID   string `json:"attempt_id,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

func newAttemptID(seq int) string {
	var b [3]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("att-%04d-%s", seq, hex.EncodeToString(b[:]))
}

func tributaryLockPath(tribDir string) string {
	return filepath.Join(tribDir, "locks", tributaryFlockName)
}

func checkpointErrToAppErr(err error, path string) *AppError {
	var verErr *evidence.SchemaVersionError
	if errors.As(err, &verErr) {
		return appErr("incompatible_schema",
			"检查点 schema 版本不受当前程序支持",
			fmt.Sprintf("disk=%d supported=%d..%d", verErr.DiskVersion, verErr.SupportedMin, verErr.SupportedMax),
			path, false)
	}
	if errors.Is(err, evidence.ErrUnsupportedSchemaVersion) {
		return appErr("incompatible_schema", "检查点 schema 版本不受当前程序支持", err.Error(), path, false)
	}
	if errors.Is(err, evidence.ErrCorruptRecord) {
		return appErr("corrupt_record", "检查点 JSON 已损坏或不符合契约", err.Error(), path, false)
	}
	return appErr("evidence", "读取检查点失败", err.Error(), path, false)
}

func checkpointErrObservation(err error, worktreePath string) workflow.RecoveryObservation {
	var verErr *evidence.SchemaVersionError
	if errors.As(err, &verErr) {
		return workflow.RecoveryObservation{
			Disposition:       workflow.RecoveryIncompatibleSchema,
			Reason:            fmt.Sprintf("磁盘检查点版本 v%d 超出当前支持范围 v%d..v%d", verErr.DiskVersion, verErr.SupportedMin, verErr.SupportedMax),
			WorktreePath:      worktreePath,
			DiskSchemaVersion: verErr.DiskVersion,
			SupportedMin:      verErr.SupportedMin,
			SupportedMax:      verErr.SupportedMax,
		}
	}
	if errors.Is(err, evidence.ErrCorruptRecord) {
		return workflow.RecoveryObservation{
			Disposition:  workflow.RecoveryCorruptRecord,
			Reason:       err.Error(),
			WorktreePath: worktreePath,
		}
	}
	var ae *AppError
	if errors.As(err, &ae) {
		if ae.Code == "incompatible_schema" {
			diskVer := 0
			if _, rest, ok := strings.Cut(ae.Detail, "disk="); ok {
				numStr, _, _ := strings.Cut(rest, " ")
				if parsed, pErr := strconv.Atoi(numStr); pErr == nil {
					diskVer = parsed
				}
			}
			return workflow.RecoveryObservation{
				Disposition:       workflow.RecoveryIncompatibleSchema,
				Reason:            ae.Detail,
				WorktreePath:      worktreePath,
				DiskSchemaVersion: diskVer,
				SupportedMin:      checkpointSchemaMinMatch,
				SupportedMax:      TributarySchemaVersion,
			}
		}
		if ae.Code == "corrupt_record" {
			return workflow.RecoveryObservation{
				Disposition:  workflow.RecoveryCorruptRecord,
				Reason:       ae.Detail,
				WorktreePath: worktreePath,
			}
		}
	}
	return workflow.RecoveryObservation{
		Disposition:  workflow.RecoveryNeedsConfirmation,
		Reason:       err.Error(),
		WorktreePath: worktreePath,
	}
}

func (s *Service) beginTributaryAttempt(
	tribDir string,
	mainRec SessionRecord,
	trib *TributaryRecord,
	wsSess workspace.Session,
	startSHA string,
) (workflow.AttemptCheckpoint, error) {
	guardRec, gErr := s.loadOrInitGuardState(tribDir, mainRec.ID, trib.ID)
	if gErr != nil {
		return workflow.AttemptCheckpoint{}, gErr
	}
	if guardRec.GuardState == workflow.GuardStatePausedFailure {
		return workflow.AttemptCheckpoint{}, appErr("guard_paused", "守卫处于 paused_guard_failure 状态，禁止启动新尝试", guardRec.PauseReason, guardStatePath(tribDir), false)
	}
	now := s.now()
	seq := trib.CurrentAttemptSeq + 1
	if seq < trib.TurnCount+1 {
		seq = trib.TurnCount + 1
	}
	policyVer := guardRec.PolicyVersion
	if policyVer == "" {
		policyVer = workflow.DefaultPolicyVersion
	}
	guardState := guardRec.GuardState
	if guardState == "" {
		guardState = workflow.GuardStateStandard
	}
	cp := workflow.AttemptCheckpoint{
		SchemaVersion: workflow.CheckpointSchemaVersion,
		TributaryID:   trib.ID,
		SessionID:     mainRec.ID,
		AttemptID:     newAttemptID(seq),
		AttemptSeq:    seq,
		WorktreePath:  wsSess.BuilderDir(),
		BranchRef:     wsSess.BranchRef(),
		StartSHA:      startSHA,
		Status:        workflow.AttemptStatusRunning,
		PolicyVersion: policyVer,
		GuardState:    guardState,
		StartedAt:     now,
		UpdatedAt:     now,
	}
	if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
		return workflow.AttemptCheckpoint{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	trib.CurrentAttemptID = cp.AttemptID
	trib.CurrentAttemptSeq = cp.AttemptSeq
	trib.WorktreeBranch = cp.BranchRef
	return cp, nil
}

// finishTributaryAttempt 使用 context.WithoutCancel 保证取消/中断路径仍能在文件锁保护下写入最终检查点。
func (s *Service) finishTributaryAttempt(
	ctx context.Context,
	tribDir string,
	cp *workflow.AttemptCheckpoint,
	candidateSHA string,
	src workflow.CandidateSource,
	status workflow.AttemptStatus,
) {
	if cp == nil || cp.AttemptID == "" {
		return
	}
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	detachedCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), checkpointFinalizeLimit)
	defer cancel()

	release, _, lockErr := s.acquireFileLock(detachedCtx, tributaryRuntimeKey(cp.SessionID, cp.TributaryID)+":cp", tributaryLockPath(tribDir), "block")
	if lockErr == nil {
		defer release()
	} else {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "checkpoint",
			Level:   "warn",
			Op:      "finish_attempt_lock",
			OK:      false,
			Code:    "lock_active",
			Message: "收尾检查点获取文件锁失败，继续尝试原子写入",
			Detail:  lockErr.Error(),
		})
	}
	if candidateSHA != "" {
		cp.CandidateSHA = candidateSHA
		cp.CandidateSource = src
	}
	cp.Status = status
	cp.UpdatedAt = s.now()
	if err := evidence.SaveAttemptCheckpoint(tribDir, *cp); err != nil {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "checkpoint",
			Level:   "error",
			Op:      "finish_attempt",
			OK:      false,
			Code:    "evidence",
			Message: "保存尝试检查点失败",
			Detail:  err.Error(),
			Meta: map[string]string{
				"tributary_id": cp.TributaryID,
				"attempt_id":   cp.AttemptID,
			},
		})
	}
}

func checkRecordSchemaVersion(data []byte, maxVersion int, label, path string) error {
	var header struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return appErr("corrupt_record", label+" JSON 已损坏", err.Error(), path, false)
	}
	if header.SchemaVersion != nil && (*header.SchemaVersion < 0 || *header.SchemaVersion > maxVersion) {
		return appErr("incompatible_schema",
			label+" schema 版本不受当前程序支持",
			fmt.Sprintf("disk=%d supported=1..%d", *header.SchemaVersion, maxVersion),
			path, false)
	}
	return nil
}

func checkCheckpointAbsorbAllowed(tribDir string) error {
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	if cp.Status == workflow.AttemptStatusNeedsConfirmation {
		return appErr("stale_gate", "当前支流存在待确认的恢复现场，暂不可汇入主线", cp.AttemptID, tribDir, false)
	}
	return nil
}

func needsCheckpointProbe(trib TributaryRecord, cp workflow.AttemptCheckpoint) bool {
	return cp.Status == workflow.AttemptStatusRunning ||
		cp.Status == workflow.AttemptStatusNeedsConfirmation ||
		trib.Status == "running"
}

func (s *Service) checkDispatchAllowed(tribDir string) error {
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	if cp.Status == workflow.AttemptStatusNeedsConfirmation {
		return appErr("stale_gate", "当前支流存在待人工确认的恢复现场，请先认领候选或显式放弃旧尝试", cp.AttemptID, tribDir, false)
	}
	return nil
}

// InspectTributaryCheckpoint 严格只读检查支流检查点与 Worktree Git 归属现场，绝不修改磁盘或派工。
func (s *Service) InspectTributaryCheckpoint(ctx context.Context, sessionID, tribID string) (ReconcileTributaryResult, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return ReconcileTributaryResult{}, err
	}
	mainRec, mainErr := loadSessionRecord(sessionDir)
	if mainErr != nil {
		return ReconcileTributaryResult{Observation: checkpointErrObservation(mainErr, "")}, nil
	}
	trib, tribErr := loadTributaryRecord(tribDir)
	if tribErr != nil {
		return ReconcileTributaryResult{Observation: checkpointErrObservation(tribErr, "")}, nil
	}
	rtStatus := s.sessions.Status(tributaryRuntimeKey(sessionID, tribID))
	cp, cpErr := evidence.LoadAttemptCheckpoint(tribDir)
	if cpErr != nil {
		if errors.Is(cpErr, os.ErrNotExist) {
			return ReconcileTributaryResult{
				View:        TributaryView{Tributary: trib, RuntimeStatus: rtStatus},
				Observation: workflow.RecoveryObservation{Disposition: workflow.RecoveryNone, WorktreePath: trib.WorktreePath},
			}, nil
		}
		return ReconcileTributaryResult{
			View:        TributaryView{Tributary: trib, RuntimeStatus: rtStatus},
			Observation: checkpointErrObservation(cpErr, trib.WorktreePath),
		}, nil
	}
	obs := s.observeCheckpointWorktree(ctx, mainRec.Repo, trib, cp)
	return ReconcileTributaryResult{
		View:        TributaryView{Tributary: trib, RuntimeStatus: rtStatus},
		Checkpoint:  &cp,
		Observation: obs,
	}, nil
}

func (s *Service) observeCheckpointWorktree(ctx context.Context, repo string, trib TributaryRecord, cp workflow.AttemptCheckpoint) workflow.RecoveryObservation {
	if needsCheckpointProbe(trib, cp) &&
		s.sessions.Status(tributaryRuntimeKey(cp.SessionID, cp.TributaryID)).State == executor.SessionBusy {
		return workflow.RecoveryObservation{
			Disposition:    workflow.RecoveryNone,
			AttemptID:      cp.AttemptID,
			WorktreePath:   cp.WorktreePath,
			ExpectedBranch: cp.BranchRef,
			StartSHA:       cp.StartSHA,
		}
	}
	if !needsCheckpointProbe(trib, cp) {
		return workflow.RecoveryObservation{
			Disposition:    workflow.RecoveryNone,
			AttemptID:      cp.AttemptID,
			WorktreePath:   cp.WorktreePath,
			ExpectedBranch: cp.BranchRef,
			StartSHA:       cp.StartSHA,
			HeadSHA:        cp.CandidateSHA,
			Clean:          true,
		}
	}
	own, err := s.workspaces.InspectWorktreeOwnership(ctx, workspace.OwnershipCheckRequest{
		Repo:         repo,
		WorktreePath: cp.WorktreePath,
		BranchRef:    cp.BranchRef,
		StartSHA:     cp.StartSHA,
		TributaryID:  cp.TributaryID,
		AttemptID:    cp.AttemptID,
	})
	if err != nil {
		return workflow.RecoveryObservation{
			Disposition:    workflow.RecoveryNeedsConfirmation,
			Reason:         err.Error(),
			AttemptID:      cp.AttemptID,
			WorktreePath:   cp.WorktreePath,
			ExpectedBranch: cp.BranchRef,
			StartSHA:       cp.StartSHA,
		}
	}
	obs := workflow.DecideRecoveryDisposition(own.ToProbeFacts())
	obs.AttemptID = cp.AttemptID
	obs.WorktreePath = cp.WorktreePath
	return obs
}

func (s *Service) recordCheckpointApprovalBinding(tribDir string, trib TributaryRecord, criterionID, candSHA string, spec workflow.AcceptanceSpec, note string, confirmedAt time.Time) {
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		return
	}
	attemptID := trib.CurrentAttemptID
	if attemptID == "" {
		attemptID = cp.AttemptID
	}
	policyVer := cp.PolicyVersion
	if policyVer == "" {
		policyVer = workflow.DefaultPolicyVersion
	}
	binding := workflow.ApprovalBinding{
		TributaryID:   trib.ID,
		AttemptID:     attemptID,
		CandidateSHA:  candSHA,
		SpecVersion:   spec.SpecVersion,
		SpecSHA256:    spec.SpecSHA256,
		PolicyVersion: policyVer,
		CriterionID:   criterionID,
		Note:          truncateUTF8(strings.TrimSpace(note), 200),
		ConfirmedAt:   confirmedAt,
	}
	replaced := false
	for i := range cp.ApprovalBindings {
		b := cp.ApprovalBindings[i]
		if b.CriterionID == criterionID && b.AttemptID == attemptID && b.CandidateSHA == candSHA &&
			b.SpecVersion == spec.SpecVersion && b.SpecSHA256 == spec.SpecSHA256 && b.PolicyVersion == policyVer {
			cp.ApprovalBindings[i] = binding
			replaced = true
			break
		}
	}
	if !replaced {
		cp.ApprovalBindings = append(cp.ApprovalBindings, binding)
	}
	cp.UpdatedAt = s.now()
	_ = evidence.SaveAttemptCheckpoint(tribDir, cp)
}

func applyValidCheckpointApprovals(root, tribDir string, trib TributaryRecord, spec workflow.AcceptanceSpec, table *workflow.AcceptanceEvidenceTable) {
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil || len(cp.ApprovalBindings) == 0 {
		return
	}
	attemptID := trib.CurrentAttemptID
	if attemptID == "" {
		attemptID = cp.AttemptID
	}
	policyVer := cp.PolicyVersion
	if policyVer == "" {
		policyVer = workflow.DefaultPolicyVersion
	}
	changed := false
	for i := range table.Items {
		item := &table.Items[i]
		if item.Kind != workflow.CriterionKindManual || item.Status != workflow.CriterionStatusPendingManual {
			continue
		}
		for _, b := range cp.ApprovalBindings {
			if b.CriterionID != item.CriterionID ||
				!workflow.IsApprovalBindingValid(b, trib.ID, attemptID, table.CandidateSHA, spec.SpecVersion, spec.SpecSHA256, policyVer) {
				continue
			}
			summaryText := "manual confirmed (restored)"
			if b.Note != "" {
				summaryText = b.Note
			}
			ref, saveErr := evidence.SaveCriterionEvidence(root, evidence.CriterionEvidenceRecord{
				Kind:         workflow.CriterionKindManual,
				CriterionID:  item.CriterionID,
				CandidateSHA: table.CandidateSHA,
				SpecVersion:  spec.SpecVersion,
				SpecSHA256:   spec.SpecSHA256,
				Status:       workflow.CriterionStatusPassed,
				Summary:      summaryText,
				CheckedAt:    b.ConfirmedAt,
			})
			if saveErr != nil {
				break
			}
			item.Status = workflow.CriterionStatusPassed
			item.Summary = summaryText
			item.CheckedAt = b.ConfirmedAt
			item.EvidenceRef = ref
			changed = true
			break
		}
	}
	if changed {
		agg := workflow.AggregateAcceptanceStatus(spec, table.Items)
		table.AllRequiredPassed = agg.AllRequiredPassed
		table.Counts = agg.Counts
	}
}
