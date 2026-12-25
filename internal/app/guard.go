package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (s *Service) loadOrInitGuardState(tribDir, sessionID, tribID string) (GuardStateRecord, error) {
	rec, err := loadGuardState(tribDir)
	if err == nil {
		return rec, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return defaultGuardState(sessionID, tribID, s.now()), nil
	}
	return GuardStateRecord{}, err
}

func (s *Service) guardTribDir(sessionID, tribID string) (string, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return "", err
	}
	if !validSessionID(tribID) {
		return "", appErr("input", "非法支流 ID", tribID, "", false)
	}
	return filepath.Join(sessionDir, tributariesDirName, tribID), nil
}

func (s *Service) guardViewFrom(tribDir string, rec GuardStateRecord) GuardStateView {
	red := proc.DefaultEnvRedactor()
	decisions, skipped := loadGuardDecisions(tribDir, 50)
	if skipped > 0 {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "guard",
			Level:   "warn",
			Op:      "load_decisions",
			OK:      false,
			Code:    "corrupt_record",
			Message: fmt.Sprintf("跳过 %d 条损坏的守卫裁决记录", skipped),
		})
	}
	return GuardStateView{
		SchemaVersion:    rec.SchemaVersion,
		TributaryID:      rec.TributaryID,
		SessionID:        rec.SessionID,
		AttemptID:        rec.AttemptID,
		PolicyVersion:    rec.PolicyVersion,
		PolicySeq:        rec.PolicySeq,
		GuardMode:        rec.GuardMode,
		GuardState:       rec.GuardState,
		PauseReason:      red.Redact(rec.PauseReason),
		Charter:          rec.Charter,
		Revocations:      rec.Revocations,
		PendingApprovals: rec.PendingApprovals,
		RecentDecisions:  decisions,
		UpdatedAt:        rec.UpdatedAt,
	}
}

// EnsureGuardState 在启动严格模式执行前确保 guard/state.json 已持久化，
// 使运行中缺失状态文件可被 CheckCapabilityAllowed 视为异常并 Fail-Closed 拒绝。
func (s *Service) EnsureGuardState(sessionID, tribID string, charter *workflow.ExecutionCharter) (GuardStateRecord, error) {
	tribDir, err := s.guardTribDir(sessionID, tribID)
	if err != nil {
		return GuardStateRecord{}, err
	}
	unlock := lockGuardDir(tribDir)
	defer unlock()

	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tribID)
	if err != nil {
		return GuardStateRecord{}, err
	}
	if charter != nil {
		rec.GuardMode = charter.GuardMode
		rec.AttemptID = charter.AttemptID
		rec.Charter = charter
	}
	rec.UpdatedAt = s.now()
	if err := saveGuardState(tribDir, rec); err != nil {
		return GuardStateRecord{}, err
	}
	return rec, nil
}

// InspectGuardState 返回只读的支流守卫状态、生效撤权表与最近脱敏裁决记录。
func (s *Service) InspectGuardState(sessionID, tributaryID string) (GuardStateView, error) {
	tribDir, err := s.guardTribDir(sessionID, tributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return GuardStateView{}, err
	}
	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	return s.guardViewFrom(tribDir, rec), nil
}

// RevokeCapability 持久化能力撤权并同步标记检查点旧审批失效，重启/重连/换执行器不可复活。
func (s *Service) RevokeCapability(ctx context.Context, req RevokeCapabilityRequest) (GuardStateView, error) {
	if strings.TrimSpace(req.Capability) == "" {
		return GuardStateView{}, appErr("input", "撤权能力名不能为空", "", "", false)
	}
	tribDir, err := s.guardTribDir(req.SessionID, req.TributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return GuardStateView{}, err
	}
	unlock := lockGuardDir(tribDir)
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		unlock()
		return GuardStateView{}, err
	}
	now := s.now()
	red := proc.DefaultEnvRedactor()
	rev := workflow.CapabilityRevocation{
		RevocationID:  fmt.Sprintf("rev-%d", now.UnixNano()),
		TributaryID:   req.TributaryID,
		Capability:    strings.TrimSpace(req.Capability),
		TargetPrefix:  strings.TrimSpace(req.TargetPrefix),
		PolicyVersion: rec.PolicyVersion,
		Reason:        red.Redact(strings.TrimSpace(req.Reason)),
		RevokedAt:     now,
		Active:        true,
	}
	rec.Revocations = append(rec.Revocations, rev)
	for i := range rec.Grants {
		if workflow.IsCapabilityRevoked(rec.Revocations, req.TributaryID, rec.Grants[i].Operation, rec.Grants[i].TargetPath, rec.PolicyVersion) {
			rec.Grants[i].Revoked = true
		}
	}
	keptPending := rec.PendingApprovals[:0]
	for _, p := range rec.PendingApprovals {
		if !workflow.IsCapabilityRevoked(rec.Revocations, req.TributaryID, p.Operation, p.TargetPath, rec.PolicyVersion) {
			keptPending = append(keptPending, p)
		}
	}
	rec.PendingApprovals = keptPending
	rec.UpdatedAt = now
	if err := saveGuardState(tribDir, rec); err != nil {
		unlock()
		return GuardStateView{}, err
	}
	unlock()

	if syncErr := s.syncGuardToCheckpoint(ctx, tribDir, rec, true); syncErr != nil {
		return s.guardViewFrom(tribDir, rec), appErr("evidence", "撤权已落盘但同步检查点旧审批失败", syncErr.Error(), guardStatePath(tribDir), false)
	}
	if revErr := s.syncRevocationToHandoffLedger(ctx, tribDir, rec); revErr != nil {
		return s.guardViewFrom(tribDir, rec), appErr("evidence", "撤权已落盘但同步交接账本失败", revErr.Error(), guardStatePath(tribDir), false)
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// ReauthorizePolicy 在收到显式新证据后递增 PolicyVersion 并清除旧暂停/撤权作用域。
func (s *Service) ReauthorizePolicy(ctx context.Context, req ReauthorizePolicyRequest) (GuardStateView, error) {
	if strings.TrimSpace(req.Evidence) == "" {
		return GuardStateView{}, appErr("input", "重新授权必须提供显式新证据", "", "", false)
	}
	tribDir, err := s.guardTribDir(req.SessionID, req.TributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return GuardStateView{}, err
	}
	unlock := lockGuardDir(tribDir)
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		unlock()
		return GuardStateView{}, err
	}
	now := s.now()
	rec.PolicySeq++
	rec.PolicyVersion = fmt.Sprintf("strict-v%d", rec.PolicySeq)
	rec.GuardState = workflow.GuardStateStandard
	rec.PauseReason = ""
	for i := range rec.Revocations {
		rec.Revocations[i].Active = false
	}
	for i := range rec.Grants {
		rec.Grants[i].Revoked = true
	}
	rec.PendingApprovals = nil
	rec.UpdatedAt = now
	if err := saveGuardState(tribDir, rec); err != nil {
		unlock()
		return GuardStateView{}, err
	}
	unlock()

	if syncErr := s.syncGuardToCheckpoint(ctx, tribDir, rec, false); syncErr != nil {
		return s.guardViewFrom(tribDir, rec), appErr("evidence", "重新授权已落盘但同步检查点失败", syncErr.Error(), guardStatePath(tribDir), false)
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// RequestGuardApproval 将例外 Ask 请求持久化，使权威快照投影 PendingGuardApproval。
func (s *Service) RequestGuardApproval(sessionID, tribID string, pending PendingGuardApprovalRecord) error {
	tribDir, err := s.guardTribDir(sessionID, tribID)
	if err != nil {
		return err
	}
	unlock := lockGuardDir(tribDir)
	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tribID)
	if err != nil {
		unlock()
		return err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		unlock()
		return appErr("guard_paused", "守卫已暂停，禁止新增授权请求", rec.PauseReason, "", false)
	}
	red := proc.DefaultEnvRedactor()
	pending.TributaryID = tribID
	pending.Reason = red.Redact(pending.Reason)
	pending.TargetPath = red.Redact(pending.TargetPath)
	if pending.RequestedAt.IsZero() {
		pending.RequestedAt = s.now()
	}
	if pending.PolicyVersion == "" {
		pending.PolicyVersion = rec.PolicyVersion
	}
	rec.PendingApprovals = append(rec.PendingApprovals, pending)
	rec.UpdatedAt = s.now()
	err = saveGuardState(tribDir, rec)
	unlock()
	if err != nil {
		return err
	}
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaPendingChanged)
	return nil
}

// ResolveGuardApproval 严格校验 attempt_id、policy_version 与撤权表后核销单次例外审批。
func (s *Service) ResolveGuardApproval(ctx context.Context, req ResolveGuardApprovalRequest) (GuardStateView, error) {
	if strings.TrimSpace(req.ActionID) == "" {
		return GuardStateView{}, appErr("input", "审批 action_id 不能为空", "", "", false)
	}
	if strings.TrimSpace(req.AttemptID) == "" || strings.TrimSpace(req.PolicyVersion) == "" {
		return GuardStateView{}, appErr("input", "审批必须绑定非空 attempt_id 与 policy_version", "", "", false)
	}
	tribDir, err := s.guardTribDir(req.SessionID, req.TributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return GuardStateView{}, err
	}
	unlock := lockGuardDir(tribDir)
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		unlock()
		return GuardStateView{}, err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		unlock()
		return GuardStateView{}, appErr("guard_paused", "守卫已处于暂停态，请先复核并重新授权", rec.PauseReason, "", false)
	}
	if req.PolicyVersion != rec.PolicyVersion {
		unlock()
		return GuardStateView{}, appErr("stale_gate", "审批策略版本已过期", req.PolicyVersion, "", false)
	}
	if trib.CurrentAttemptID != "" && req.AttemptID != trib.CurrentAttemptID {
		unlock()
		return GuardStateView{}, appErr("stale_gate", "审批尝试 ID 已过期", req.AttemptID, "", false)
	}
	idx := -1
	for i, p := range rec.PendingApprovals {
		if p.ActionID == req.ActionID {
			idx = i
			break
		}
	}
	if idx < 0 {
		unlock()
		return GuardStateView{}, appErr("stale_gate", "未找到对应的待审批守卫请求", req.ActionID, "", false)
	}
	pending := rec.PendingApprovals[idx]
	if pending.PolicyVersion != rec.PolicyVersion || req.AttemptID != pending.AttemptID || (trib.CurrentAttemptID != "" && pending.AttemptID != trib.CurrentAttemptID) {
		unlock()
		return GuardStateView{}, appErr("stale_gate", "待审批记录已与当前尝试或策略版本失配", pending.ActionID, "", false)
	}
	if req.Allow && workflow.IsCapabilityRevoked(rec.Revocations, req.TributaryID, pending.Operation, pending.TargetPath, rec.PolicyVersion) {
		unlock()
		return GuardStateView{}, appErr("capability_revoked", "目标能力已被撤销，禁止放行", pending.Operation, "", false)
	}
	rec.PendingApprovals = append(rec.PendingApprovals[:idx], rec.PendingApprovals[idx+1:]...)
	now := s.now()
	if req.Allow {
		rec.Grants = append(rec.Grants, workflow.GuardApprovalGrant{
			GrantID:       fmt.Sprintf("gr-%d", now.UnixNano()),
			TributaryID:   req.TributaryID,
			AttemptID:     pending.AttemptID,
			Operation:     pending.Operation,
			TargetPath:    pending.TargetPath,
			PolicyVersion: rec.PolicyVersion,
			Reason:        proc.DefaultEnvRedactor().Redact(req.Reason),
			GrantedAt:     now,
		})
	}
	rec.UpdatedAt = now
	err = saveGuardState(tribDir, rec)
	unlock()
	if err != nil {
		return GuardStateView{}, err
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaPendingChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// ConsumeGuardGrant 原子核销一条仍有效的单次例外授权（过期、已用、已撤权均拒绝）。
func (s *Service) ConsumeGuardGrant(sessionID, tribID, attemptID, operation, targetPath, policyVersion string) (workflow.GuardApprovalGrant, bool, error) {
	tribDir, err := s.guardTribDir(sessionID, tribID)
	if err != nil {
		return workflow.GuardApprovalGrant{}, false, err
	}
	unlock := lockGuardDir(tribDir)
	defer unlock()

	rec, err := loadGuardState(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return workflow.GuardApprovalGrant{}, false, nil
		}
		return workflow.GuardApprovalGrant{}, false, err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure || policyVersion == "" || policyVersion != rec.PolicyVersion {
		return workflow.GuardApprovalGrant{}, false, nil
	}
	if workflow.IsCapabilityRevoked(rec.Revocations, tribID, operation, targetPath, rec.PolicyVersion) {
		return workflow.GuardApprovalGrant{}, false, nil
	}
	for i := range rec.Grants {
		if workflow.IsGuardApprovalGrantValid(rec.Grants[i], tribID, attemptID, operation, targetPath, rec.PolicyVersion) {
			rec.Grants[i].Used = true
			rec.UpdatedAt = s.now()
			if err := saveGuardState(tribDir, rec); err != nil {
				return workflow.GuardApprovalGrant{}, false, err
			}
			return rec.Grants[i], true, nil
		}
	}
	return workflow.GuardApprovalGrant{}, false, nil
}

// RecordGuardPause 在运行中守卫健康检查失败时，使用 context.WithoutCancel 持久化暂停态并同步检查点。
func (s *Service) RecordGuardPause(ctx context.Context, sessionID, tribID, reason string) error {
	tribDir, err := s.guardTribDir(sessionID, tribID)
	if err != nil {
		return err
	}
	unlock := lockGuardDir(tribDir)
	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tribID)
	if err != nil {
		unlock()
		return err
	}
	rec.GuardState = workflow.GuardStatePausedFailure
	rec.PauseReason = proc.DefaultEnvRedactor().Redact(reason)
	rec.UpdatedAt = s.now()
	if err := saveGuardState(tribDir, rec); err != nil {
		unlock()
		return err
	}
	unlock()

	if syncErr := s.syncGuardToCheckpoint(ctx, tribDir, rec, false); syncErr != nil {
		return appErr("evidence", "守卫暂停已落盘但同步检查点失败", syncErr.Error(), guardStatePath(tribDir), false)
	}
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaTributaryChanged)
	return nil
}

// CheckCapabilityAllowed 从磁盘最新权威状态 Fail-Closed 复核目标能力是否未被暂停且未被撤销。
func (s *Service) CheckCapabilityAllowed(sessionID, tribID, capability, targetPath, policyVersion string) bool {
	tribDir, err := s.guardTribDir(sessionID, tribID)
	if err != nil {
		return false
	}
	rec, err := loadGuardState(tribDir)
	if err != nil {
		return false
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		return false
	}
	if policyVersion == "" || policyVersion != rec.PolicyVersion {
		return false
	}
	return !workflow.IsCapabilityRevoked(rec.Revocations, tribID, capability, targetPath, rec.PolicyVersion)
}
