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
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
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

var guardDirLocks sync.Map

func lockGuardDir(tribDir string) func() {
	key := filepath.Clean(tribDir)
	if abs, err := filepath.Abs(key); err == nil {
		key = abs
	}
	muAny, _ := guardDirLocks.LoadOrStore(key, &sync.Mutex{})
	mu := muAny.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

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
	SchemaVersion    int                             `json:"schema_version"`
	TributaryID      string                          `json:"tributary_id"`
	SessionID        string                          `json:"session_id"`
	AttemptID        string                          `json:"attempt_id,omitempty"`
	PolicyVersion    string                          `json:"policy_version"`
	PolicySeq        int                             `json:"policy_seq"`
	GuardMode        workflow.GuardMode              `json:"guard_mode"`
	GuardState       string                          `json:"guard_state"`
	PauseReason      string                          `json:"pause_reason,omitempty"`
	Charter          *workflow.ExecutionCharter      `json:"charter,omitempty"`
	Revocations      []workflow.CapabilityRevocation `json:"revocations,omitempty"`
	PendingApprovals []PendingGuardApprovalRecord    `json:"pending_approvals,omitempty"`
	Grants           []workflow.GuardApprovalGrant   `json:"grants,omitempty"`
	UpdatedAt        time.Time                       `json:"updated_at"`
}

// GuardStateView 是 CLI/Bridge/UI 消费的只读脱敏守卫状态视图。
type GuardStateView struct {
	SchemaVersion    int                             `json:"schema_version"`
	TributaryID      string                          `json:"tributary_id"`
	SessionID        string                          `json:"session_id"`
	AttemptID        string                          `json:"attempt_id,omitempty"`
	PolicyVersion    string                          `json:"policy_version"`
	PolicySeq        int                             `json:"policy_seq"`
	GuardMode        workflow.GuardMode              `json:"guard_mode"`
	GuardState       string                          `json:"guard_state"`
	PauseReason      string                          `json:"pause_reason,omitempty"`
	Charter          *workflow.ExecutionCharter      `json:"charter,omitempty"`
	Revocations      []workflow.CapabilityRevocation `json:"revocations,omitempty"`
	PendingApprovals []PendingGuardApprovalRecord    `json:"pending_approvals,omitempty"`
	RecentDecisions  []workflow.GuardDecisionRecord  `json:"recent_decisions,omitempty"`
	UpdatedAt        time.Time                       `json:"updated_at"`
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

func loadGuardDecisions(tribDir string, limit int) ([]workflow.GuardDecisionRecord, int) {
	if limit <= 0 {
		limit = maxGuardDecisions
	}
	data, err := readRegularFile(guardDecisionsPath(tribDir))
	if err != nil {
		return nil, 0
	}
	var all []workflow.GuardDecisionRecord
	skipped := 0
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var rec workflow.GuardDecisionRecord
		if json.Unmarshal([]byte(line), &rec) == nil {
			all = append(all, rec)
		} else {
			skipped++
		}
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
	}
	return all, skipped
}

// AppendGuardDecision 在目录锁保护下以原子重写方式将脱敏裁决追加至有界 decisions.jsonl。
func (s *Service) AppendGuardDecision(sessionID, tribID string, d workflow.GuardDecisionRecord) error {
	if !validSessionID(tribID) {
		return appErr("input", "非法支流 ID", tribID, "", false)
	}
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	unlock := lockGuardDir(tribDir)
	defer unlock()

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
	existing, skipped := loadGuardDecisions(tribDir, maxGuardDecisions-1)
	if skipped > 0 {
		s.RecordDiagEvent(DiagLogEntry{
			Source:  "guard",
			Level:   "warn",
			Op:      "append_decision",
			OK:      false,
			Code:    "corrupt_record",
			Message: fmt.Sprintf("重写裁决日志时跳过 %d 条损坏记录", skipped),
		})
	}
	var b strings.Builder
	for _, item := range existing {
		if enc, mErr := json.Marshal(item); mErr == nil {
			b.Write(enc)
			b.WriteByte('\n')
		}
	}
	b.Write(raw)
	b.WriteByte('\n')
	return writeAtomicBytes(guardDecisionsPath(tribDir), []byte(b.String()))
}

func (s *Service) syncGuardToCheckpoint(ctx context.Context, tribDir string, rec GuardStateRecord, revokeBindings bool) error {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	detachedCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), checkpointFinalizeLimit)
	defer cancel()

	release, _, lockErr := s.acquireFileLock(detachedCtx, tributaryRuntimeKey(rec.SessionID, rec.TributaryID)+":cp", tributaryLockPath(tribDir), "block")
	if lockErr != nil {
		return fmt.Errorf("guard sync checkpoint lock: %w", lockErr)
	}
	defer release()

	cp, err := evidence.LoadAttemptCheckpoint(tribDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("guard load checkpoint: %w", err)
	}
	cp.PolicyVersion = rec.PolicyVersion
	cp.GuardState = rec.GuardState
	if revokeBindings {
		for i := range cp.ApprovalBindings {
			cp.ApprovalBindings[i].Revoked = true
		}
	}
	cp.UpdatedAt = s.now()
	if err := evidence.SaveAttemptCheckpoint(tribDir, cp); err != nil {
		return fmt.Errorf("guard save checkpoint: %w", err)
	}
	return nil
}

// NewStrictGuardConfig 构造绑定后端权威撤权表、单次授权核销、审计日志与暂停持久化的严格守卫配置。
func (s *Service) NewStrictGuardConfig(
	ctx context.Context,
	sessionID, tribID, attemptID, policyVersion, platform string,
	charter *workflow.ExecutionCharter,
	extraReadRoots []string,
	redactor *proc.SecretRedactor,
) *executor.StrictGuardConfig {
	return &executor.StrictGuardConfig{
		Mode:           workflow.GuardModeStrict,
		Platform:       platform,
		TributaryID:    tribID,
		AttemptID:      attemptID,
		Charter:        charter,
		PolicyVersion:  policyVersion,
		ExtraReadRoots: extraReadRoots,
		Redactor:       redactor,
		RevocationCheck: func(capability, targetPath, polVer string) bool {
			return !s.CheckCapabilityAllowed(sessionID, tribID, capability, targetPath, polVer)
		},
		AskHandler: func(_ context.Context, askReq executor.GuardAskRequest) (executor.GuardAskResponse, error) {
			grant, ok, err := s.ConsumeGuardGrant(sessionID, tribID, askReq.AttemptID, askReq.Operation, askReq.TargetPath, askReq.PolicyVersion)
			if err != nil {
				return executor.GuardAskResponse{Allowed: false, Reason: err.Error()}, err
			}
			if !ok {
				return executor.GuardAskResponse{Allowed: false, Reason: "no valid operator approval grant"}, nil
			}
			return executor.GuardAskResponse{Allowed: true, ApprovalRef: grant.GrantID, Reason: grant.Reason}, nil
		},
		OnDecision: func(dec workflow.GuardDecisionRecord) {
			if err := s.AppendGuardDecision(sessionID, tribID, dec); err != nil {
				s.RecordDiagEvent(DiagLogEntry{
					Source:  "guard",
					Level:   "error",
					Op:      "append_decision",
					OK:      false,
					Code:    "evidence",
					Message: "写入守卫裁决记录失败",
					Detail:  err.Error(),
				})
			}
		},
		OnPaused: func(reason string) {
			if err := s.RecordGuardPause(context.WithoutCancel(ctx), sessionID, tribID, reason); err != nil {
				s.RecordDiagEvent(DiagLogEntry{
					Source:  "guard",
					Level:   "error",
					Op:      "record_pause",
					OK:      false,
					Code:    "evidence",
					Message: "持久化守卫暂停状态失败",
					Detail:  err.Error(),
				})
			}
		},
	}
}
