package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// GuardStateSchemaVersion 标识 guard/state.json 当前支持的 schema 版本。
	GuardStateSchemaVersion = 1

	guardDirName          = "guard"
	guardStateFileName    = "state.json"
	guardDecisionFileName = "decisions.jsonl"
	maxGuardDecisions     = 200
)

// PendingGuardApprovalRecord 描述持久化在权威状态中的待审批例外操作。
type PendingGuardApprovalRecord struct {
	ActionID      string    `json:"action_id"`
	TributaryID   string    `json:"tributary_id"`
	AttemptID     string    `json:"attempt_id"`
	Operation     string    `json:"operation"`
	TargetPath    string    `json:"target_path,omitempty"`
	PolicyVersion string    `json:"policy_version"`
	Reason        string    `json:"reason,omitempty"`
	RequestedAt   time.Time `json:"requested_at"`
}

// GuardStateRecord 是落盘于 <tributaryDir>/guard/state.json 的权威策略与撤权状态。
type GuardStateRecord struct {
	SchemaVersion    int                           `json:"schema_version"`
	TributaryID      string                        `json:"tributary_id"`
	SessionID        string                        `json:"session_id"`
	AttemptID        string                        `json:"attempt_id,omitempty"`
	PolicyVersion    string                        `json:"policy_version"`
	PolicySeq        int                           `json:"policy_seq"`
	GuardMode        workflow.GuardMode            `json:"guard_mode"`
	GuardState       string                        `json:"guard_state"`
	PauseReason      string                        `json:"pause_reason,omitempty"`
	Charter          *workflow.ExecutionCharter    `json:"charter,omitempty"`
	Revocations      []workflow.CapabilityRevocation `json:"revocations,omitempty"`
	PendingApprovals []PendingGuardApprovalRecord  `json:"pending_approvals,omitempty"`
	Grants           []workflow.GuardApprovalGrant `json:"grants,omitempty"`
	UpdatedAt        time.Time                     `json:"updated_at"`
}

// GuardStateView 是 CLI/Bridge/UI 消费的只读脱敏守卫状态视图。
type GuardStateView struct {
	SchemaVersion    int                            `json:"schema_version"`
	TributaryID      string                         `json:"tributary_id"`
	SessionID        string                         `json:"session_id"`
	AttemptID        string                         `json:"attempt_id,omitempty"`
	PolicyVersion    string                         `json:"policy_version"`
	PolicySeq        int                            `json:"policy_seq"`
	GuardMode        workflow.GuardMode             `json:"guard_mode"`
	GuardState       string                         `json:"guard_state"`
	PauseReason      string                         `json:"pause_reason,omitempty"`
	Charter          *workflow.ExecutionCharter     `json:"charter,omitempty"`
	Revocations      []workflow.CapabilityRevocation `json:"revocations,omitempty"`
	PendingApprovals []PendingGuardApprovalRecord   `json:"pending_approvals,omitempty"`
	RecentDecisions  []workflow.GuardDecisionRecord `json:"recent_decisions,omitempty"`
	UpdatedAt        time.Time                      `json:"updated_at"`
}

// RevokeCapabilityRequest 描述后端持有的能力撤权请求。
type RevokeCapabilityRequest struct {
	SessionID    string `json:"session_id"`
	TributaryID  string `json:"tributary_id"`
	Capability   string `json:"capability"`
	TargetPrefix string `json:"target_prefix,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

// ReauthorizePolicyRequest 描述需要显式新证据并升级 PolicyVersion 的重新授权请求。
type ReauthorizePolicyRequest struct {
	SessionID   string `json:"session_id"`
	TributaryID string `json:"tributary_id"`
	Evidence    string `json:"evidence"`
	Reason      string `json:"reason,omitempty"`
}

// ResolveGuardApprovalRequest 描述对单条 pending guard_approval 的人工决议。
type ResolveGuardApprovalRequest struct {
	SessionID     string `json:"session_id"`
	TributaryID   string `json:"tributary_id"`
	ActionID      string `json:"action_id"`
	AttemptID     string `json:"attempt_id"`
	PolicyVersion string `json:"policy_version"`
	Allow         bool   `json:"allow"`
	Reason        string `json:"reason,omitempty"`
}

func guardStatePath(tribDir string) string {
	return filepath.Join(tribDir, guardDirName, guardStateFileName)
}

func guardDecisionsPath(tribDir string) string {
	return filepath.Join(tribDir, guardDirName, guardDecisionFileName)
}

func defaultGuardState(sessionID, tribID string, now time.Time) GuardStateRecord {
	return GuardStateRecord{
		SchemaVersion: GuardStateSchemaVersion,
		TributaryID:   tribID,
		SessionID:     sessionID,
		PolicyVersion: workflow.DefaultPolicyVersion,
		PolicySeq:     1,
		GuardMode:     workflow.GuardModeStandard,
		GuardState:    workflow.GuardStateStandard,
		UpdatedAt:     now,
	}
}

func loadGuardState(tribDir string) (GuardStateRecord, error) {
	path := guardStatePath(tribDir)
	data, err := readRegularFile(path)
	if err != nil {
		return GuardStateRecord{}, err
	}
	var head struct {
		SchemaVersion int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return GuardStateRecord{}, appErr("corrupt_record", "守卫状态文件损坏", err.Error(), path, false)
	}
	if head.SchemaVersion != GuardStateSchemaVersion {
		return GuardStateRecord{}, appErr("incompatible_schema",
			fmt.Sprintf("不支持的守卫状态 schema 版本 %d（当前支持 %d）", head.SchemaVersion, GuardStateSchemaVersion),
			path, path, false)
	}
	var rec GuardStateRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return GuardStateRecord{}, appErr("corrupt_record", "守卫状态解析失败", err.Error(), path, false)
	}
	return rec, nil
}

func saveGuardState(tribDir string, rec GuardStateRecord) error {
	dir := filepath.Join(tribDir, guardDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	rec.SchemaVersion = GuardStateSchemaVersion
	return writeAtomicJSON(guardStatePath(tribDir), rec)
}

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

func loadGuardDecisions(tribDir string, limit int) []workflow.GuardDecisionRecord {
	if limit <= 0 {
		limit = maxGuardDecisions
	}
	data, err := readRegularFile(guardDecisionsPath(tribDir))
	if err != nil {
		return nil
	}
	var all []workflow.GuardDecisionRecord
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec workflow.GuardDecisionRecord
		if json.Unmarshal([]byte(line), &rec) == nil {
			all = append(all, rec)
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all
}

func (s *Service) guardViewFrom(tribDir string, rec GuardStateRecord) GuardStateView {
	red := proc.DefaultEnvRedactor()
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
		RecentDecisions:  loadGuardDecisions(tribDir, 50),
		UpdatedAt:        rec.UpdatedAt,
	}
}

// InspectGuardState 返回只读的支流守卫状态、生效撤权表与最近脱敏裁决记录。
func (s *Service) InspectGuardState(sessionID, tributaryID string) (GuardStateView, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return GuardStateView{}, err
	}
	if !validSessionID(tributaryID) {
		return GuardStateView{}, appErr("input", "非法支流 ID", tributaryID, "", false)
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tributaryID)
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
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return GuardStateView{}, err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, req.TributaryID)
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return GuardStateView{}, err
	}
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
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
	// 作废所有匹配当前撤权项的既有单次授权与待审批项。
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
		return GuardStateView{}, err
	}
	s.syncGuardToCheckpoint(tribDir, rec, true)
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// ReauthorizePolicy 在收到显式新证据后递增 PolicyVersion 并清除旧暂停/撤权作用域。
func (s *Service) ReauthorizePolicy(ctx context.Context, req ReauthorizePolicyRequest) (GuardStateView, error) {
	if strings.TrimSpace(req.Evidence) == "" {
		return GuardStateView{}, appErr("input", "重新授权必须提供显式新证据", "", "", false)
	}
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return GuardStateView{}, err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, req.TributaryID)
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return GuardStateView{}, err
	}
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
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
		return GuardStateView{}, err
	}
	s.syncGuardToCheckpoint(tribDir, rec, false)
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// RequestGuardApproval 将例外 Ask 请求持久化，使权威快照投影 PendingGuardApproval。
func (s *Service) RequestGuardApproval(sessionID, tribID string, pending PendingGuardApprovalRecord) error {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tribID)
	if err != nil {
		return err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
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
	if err := saveGuardState(tribDir, rec); err != nil {
		return err
	}
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaPendingChanged)
	return nil
}

// ResolveGuardApproval 严格校验 attempt_id、policy_version 与撤权表后核销单次例外审批。
func (s *Service) ResolveGuardApproval(ctx context.Context, req ResolveGuardApprovalRequest) (GuardStateView, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return GuardStateView{}, err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, req.TributaryID)
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return GuardStateView{}, err
	}
	rec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		return GuardStateView{}, err
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		return GuardStateView{}, appErr("guard_paused", "守卫已处于暂停态，请先复核并重新授权", rec.PauseReason, "", false)
	}
	if req.PolicyVersion != "" && req.PolicyVersion != rec.PolicyVersion {
		return GuardStateView{}, appErr("stale_gate", "审批策略版本已过期", req.PolicyVersion, "", false)
	}
	if trib.CurrentAttemptID != "" && req.AttemptID != "" && req.AttemptID != trib.CurrentAttemptID {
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
		return GuardStateView{}, appErr("stale_gate", "未找到对应的待审批守卫请求", req.ActionID, "", false)
	}
	pending := rec.PendingApprovals[idx]
	if req.Allow && workflow.IsCapabilityRevoked(rec.Revocations, req.TributaryID, pending.Operation, pending.TargetPath, rec.PolicyVersion) {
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
	if err := saveGuardState(tribDir, rec); err != nil {
		return GuardStateView{}, err
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaPendingChanged)
	return s.guardViewFrom(tribDir, rec), nil
}

// RecordGuardPause 在运行中守卫健康检查失败时，使用 context.WithoutCancel 持久化暂停态。
func (s *Service) RecordGuardPause(ctx context.Context, sessionID, tribID, reason string) error {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	_, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), checkpointFinalizeLimit)
	defer cancel()

	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	rec, err := s.loadOrInitGuardState(tribDir, sessionID, tribID)
	if err != nil {
		return err
	}
	rec.GuardState = workflow.GuardStatePausedFailure
	rec.PauseReason = proc.DefaultEnvRedactor().Redact(reason)
	rec.UpdatedAt = s.now()
	if err := saveGuardState(tribDir, rec); err != nil {
		return err
	}
	s.syncGuardToCheckpoint(tribDir, rec, false)
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaTributaryChanged)
	return nil
}

// CheckCapabilityAllowed 从磁盘最新权威状态复核目标能力是否未被暂停且未被撤销。
func (s *Service) CheckCapabilityAllowed(sessionID, tribID, capability, targetPath, policyVersion string) bool {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return false
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	rec, err := loadGuardState(tribDir)
	if err != nil {
		return errors.Is(err, os.ErrNotExist)
	}
	if rec.GuardState == workflow.GuardStatePausedFailure {
		return false
	}
	if policyVersion != "" && rec.PolicyVersion != "" && policyVersion != rec.PolicyVersion {
		return false
	}
	return !workflow.IsCapabilityRevoked(rec.Revocations, tribID, capability, targetPath, rec.PolicyVersion)
}

// AppendGuardDecision 将脱敏后的单条裁决追加至有界 decisions.jsonl。
func (s *Service) AppendGuardDecision(sessionID, tribID string, d workflow.GuardDecisionRecord) error {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	dir := filepath.Join(tribDir, guardDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	red := proc.DefaultEnvRedactor()
	d.Reason = red.Redact(d.Reason)
	d.TargetPath = red.Redact(d.TargetPath)
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	path := guardDecisionsPath(tribDir)
	existing := loadGuardDecisions(tribDir, maxGuardDecisions-1)
	var b strings.Builder
	for _, item := range existing {
		if enc, mErr := json.Marshal(item); mErr == nil {
			b.Write(enc)
			b.WriteByte('\n')
		}
	}
	b.Write(raw)
	b.WriteByte('\n')
	return os.WriteFile(path, []byte(b.String()), 0o600)
}

func (s *Service) syncGuardToCheckpoint(tribDir string, rec GuardStateRecord, revokeBindings bool) {
	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		return
	}
	cp.PolicyVersion = rec.PolicyVersion
	cp.GuardState = rec.GuardState
	if revokeBindings {
		for i := range cp.ApprovalBindings {
			cp.ApprovalBindings[i].Revoked = true
		}
	}
	cp.UpdatedAt = s.now()
	_ = evidence.SaveAttemptCheckpoint(tribDir, cp)
}
