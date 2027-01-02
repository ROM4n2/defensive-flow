package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// ExportHandoffEnvelope 从支流权威版本化记录生成最小脱敏交接信封（严禁读取原始聊天记录或其他项目）。
func (s *Service) ExportHandoffEnvelope(_ context.Context, req ExportHandoffRequest) (ExportHandoffResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return ExportHandoffResult{}, err
	}
	if !validSessionID(req.TributaryID) {
		return ExportHandoffResult{}, appErr("input", "非法支流 ID", req.TributaryID, "", false)
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return ExportHandoffResult{}, err
	}
	tribDir := filepath.Join(sessionDir, tributariesDirName, req.TributaryID)
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return ExportHandoffResult{}, err
	}
	guardRec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		return ExportHandoffResult{}, err
	}
	cp, cpErr := evidence.LoadAttemptCheckpoint(tribDir)
	hasCP := cpErr == nil

	kind := req.Kind
	if kind == "" {
		kind = workflow.HandoffKindExecutor
	}
	if !workflow.ValidHandoffKind(kind) {
		return ExportHandoffResult{}, appErr("input", "不支持的交接类型", string(kind), "", false)
	}
	targetRole := req.TargetRole
	if targetRole == "" {
		if kind == workflow.HandoffKindRole {
			targetRole = workflow.RoleReviewer
		} else {
			targetRole = workflow.RoleBuilder
		}
	}
	sourceRole := workflow.RoleBuilder
	var allowedScope []string
	if guardRec.Charter != nil {
		if guardRec.Charter.Role != "" {
			sourceRole = guardRec.Charter.Role
		}
		if kind != workflow.HandoffKindRole && len(req.AllowedScope) == 0 {
			allowedScope = append([]string(nil), guardRec.Charter.AllowedScope...)
		}
	}
	if len(req.AllowedScope) > 0 {
		allowedScope = append([]string(nil), req.AllowedScope...)
	}

	attemptID := trib.CurrentAttemptID
	if hasCP && cp.AttemptID != "" {
		attemptID = cp.AttemptID
	}
	if !workflow.ValidAttemptID(attemptID) {
		attemptID = "att-0001-legacy"
	}
	candSHA := strings.TrimSpace(trib.LatestCommitSHA)
	if candSHA == "" && hasCP {
		candSHA = cp.CandidateSHA
	}
	goal := strings.TrimSpace(req.Goal)
	if goal == "" {
		brief := strings.TrimSpace(trib.Brief)
		title := strings.TrimSpace(trib.Title)
		switch {
		case brief != "" && title != "" && !strings.Contains(brief, title):
			goal = title + ": " + brief
		case brief != "":
			goal = brief
		default:
			goal = title
		}
	}
	goal = scrubAndBoundText(goal, maxHandoffGoalBytes, req.Redactor)
	if goal == "" {
		return ExportHandoffResult{}, appErr("input", "交接目标摘要不能为空", "", "", false)
	}

	var specVersion int
	var specSHA string
	var evidenceRefs []string
	specs, sErr := evidence.ListAcceptanceSpecs(acceptanceRoot(tribDir))
	if sErr != nil && !errors.Is(sErr, os.ErrNotExist) {
		return ExportHandoffResult{}, appErr("evidence", "读取验收规约失败", sErr.Error(), acceptanceRoot(tribDir), false)
	}
	if len(specs) > 0 {
		latest := specs[len(specs)-1]
		specVersion = latest.SpecVersion
		specSHA = latest.SpecSHA256
		if len(specSHA) >= 8 && len(candSHA) >= 8 {
			ref := fmt.Sprintf("runs/%s-%s/table.json", specSHA[:8], candSHA[:8])
			if _, stErr := os.Stat(filepath.Join(acceptanceRoot(tribDir), filepath.FromSlash(ref))); stErr == nil {
				evidenceRefs = append(evidenceRefs, ref)
			}
		}
	}
	decisionRefs := scrubBoundedList(req.DecisionRefs, req.Redactor)
	if len(decisionRefs) == 0 && hasCP {
		for _, b := range cp.ApprovalBindings {
			if !b.Revoked && len(decisionRefs) < maxHandoffListItems {
				decisionRefs = append(decisionRefs, "approval:"+b.CriterionID)
			}
		}
	}

	env := workflow.HandoffEnvelope{
		SchemaVersion: workflow.HandoffSchemaVersion,
		HandoffID:     newHandoffID(),
		Kind:          kind,
		CreatedAt:     s.now().UTC(),
		Source: workflow.HandoffSource{
			RepoID:          repoIDForRepo(mainRec.Repo),
			SessionID:       mainRec.ID,
			TributaryID:     trib.ID,
			AttemptID:       attemptID,
			Role:            sourceRole,
			ExecutorProfile: trib.WorkerProfile,
			WorktreePath:    trib.WorktreePath,
			BranchRef:       trib.WorktreeBranch,
		},
		Target: workflow.HandoffTarget{
			Role:            targetRole,
			ExecutorProfile: strings.TrimSpace(req.TargetProfile),
			AllowedScope:    allowedScope,
		},
		Goal:            goal,
		SpecVersion:     specVersion,
		SpecSHA256:      specSHA,
		CandidateSHA:    candSHA,
		DecisionRefs:    decisionRefs,
		EvidenceRefs:    scrubBoundedList(evidenceRefs, req.Redactor),
		UnfinishedItems: scrubBoundedList(req.UnfinishedItems, req.Redactor),
		BlockingReason:  scrubAndBoundText(req.BlockingReason, maxHandoffTextBytes, req.Redactor),
		PolicyVersion:   guardRec.PolicyVersion,
		GuardState:      guardRec.GuardState,
	}
	sum, err := evidence.ComputeHandoffContentSHA256(env)
	if err != nil {
		return ExportHandoffResult{}, appErr("evidence", "计算交接信封摘要失败", err.Error(), "", false)
	}
	env.ContentSHA256 = sum
	if raw, mErr := json.Marshal(env); mErr == nil && len(raw) > maxHandoffEnvelopeBytes {
		return ExportHandoffResult{}, appErr("input", "交接信封超出大小上限", fmt.Sprintf("bytes=%d max=%d", len(raw), maxHandoffEnvelopeBytes), "", false)
	}
	savedPath, err := evidence.SaveHandoffEnvelope(tribDir, env)
	if err != nil {
		return ExportHandoffResult{}, appErr("evidence", "保存交接信封失败", err.Error(), tribDir, false)
	}
	offlinePath := strings.TrimSpace(req.OutputPath)
	if offlinePath != "" {
		if err := evidence.SaveHandoffEnvelopeFile(offlinePath, env); err != nil {
			return ExportHandoffResult{}, appErr("evidence", "导出离线交接信封失败", err.Error(), offlinePath, false)
		}
	}
	return ExportHandoffResult{Envelope: env, Path: savedPath, OfflinePath: offlinePath}, nil
}

func (s *Service) loadPreviewEnvelope(tribDir string, req PreviewHandoffRequest) (workflow.HandoffEnvelope, string, *workflow.HandoffPreview, error) {
	switch {
	case req.Envelope != nil:
		return *req.Envelope, "", nil, nil
	case strings.TrimSpace(req.EnvelopePath) != "":
		p := strings.TrimSpace(req.EnvelopePath)
		env, err := evidence.LoadHandoffEnvelopeFile(p)
		if err != nil {
			if preview := previewFromLoadErr(err); preview != nil {
				return workflow.HandoffEnvelope{}, p, preview, nil
			}
			return workflow.HandoffEnvelope{}, p, nil, err
		}
		return env, p, nil, nil
	case strings.TrimSpace(req.HandoffID) != "":
		id := strings.TrimSpace(req.HandoffID)
		env, err := evidence.LoadHandoffEnvelope(tribDir, id)
		if err != nil {
			if preview := previewFromLoadErr(err); preview != nil {
				return workflow.HandoffEnvelope{}, id, preview, nil
			}
			return workflow.HandoffEnvelope{}, id, nil, err
		}
		return env, filepath.Join(tribDir, evidence.HandoffsDirName, id+".json"), nil, nil
	default:
		return workflow.HandoffEnvelope{}, "", nil, appErr("input", "请提供 handoff_id、envelope_path 或 envelope", "", "", false)
	}
}

func previewFromLoadErr(err error) *workflow.HandoffPreview {
	var verErr *evidence.SchemaVersionError
	if errors.As(err, &verErr) {
		return &workflow.HandoffPreview{
			Verdict:                  workflow.HandoffVerdictBlockedInvalid,
			TrustBoundary:            workflow.TrustHandoffContext,
			RequiresExplicitApproval: true,
			CanAccept:                false,
			RiskFlags:                []workflow.HandoffRiskFlag{workflow.HandoffRiskIncompatibleSchema},
			Reasons:                  []string{verErr.Error()},
		}
	}
	if errors.Is(err, evidence.ErrCorruptRecord) {
		return &workflow.HandoffPreview{
			Verdict:                  workflow.HandoffVerdictBlockedInvalid,
			TrustBoundary:            workflow.TrustHandoffContext,
			RequiresExplicitApproval: true,
			CanAccept:                false,
			RiskFlags:                []workflow.HandoffRiskFlag{workflow.HandoffRiskUntrustedOrigin},
			Reasons:                  []string{err.Error()},
		}
	}
	return nil
}

// PreviewHandoffEnvelope 严格只读执行交接一致性核验：零写入、零工作树变更、零执行器派工。
func (s *Service) PreviewHandoffEnvelope(ctx context.Context, req PreviewHandoffRequest) (PreviewHandoffResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return PreviewHandoffResult{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return PreviewHandoffResult{}, err
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return PreviewHandoffResult{}, err
	}
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return PreviewHandoffResult{}, err
	}
	env, srcPath, loadPreview, loadErr := s.loadPreviewEnvelope(tribDir, req)
	if loadErr != nil {
		if errors.Is(loadErr, os.ErrNotExist) {
			return PreviewHandoffResult{}, appErr("not_found", "未找到交接信封", loadErr.Error(), srcPath, false)
		}
		return PreviewHandoffResult{}, appErr("input", "读取交接信封失败", loadErr.Error(), srcPath, false)
	}
	if loadPreview != nil {
		return PreviewHandoffResult{Preview: *loadPreview, SourcePath: srcPath}, nil
	}
	guardRec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		return PreviewHandoffResult{}, err
	}
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return PreviewHandoffResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName))
	}
	envCopy := env
	return PreviewHandoffResult{
		Envelope:   &envCopy,
		Preview:    s.evaluateHandoffPreviewWithFacts(ctx, mainRec, tribDir, trib, guardRec, ledger, env, false),
		SourcePath: srcPath,
	}, nil
}

func (s *Service) evaluateHandoffPreviewWithFacts(
	ctx context.Context,
	mainRec SessionRecord,
	tribDir string,
	trib TributaryRecord,
	guardRec GuardStateRecord,
	ledger workflow.HandoffLedger,
	env workflow.HandoffEnvelope,
	targetProfileOverride bool,
) workflow.HandoffPreview {
	targetRepoID := repoIDForRepo(mainRec.Repo)
	facts := workflow.HandoffPreviewFacts{
		TargetRepoID:          targetRepoID,
		TargetTributaryID:     trib.ID,
		CurrentCandidateSHA:   trib.LatestCommitSHA,
		WorktreeClean:         true,
		CurrentPolicyVer:      guardRec.PolicyVersion,
		CurrentGuardState:     guardRec.GuardState,
		TargetProfileOverride: targetProfileOverride,
	}
	if env.Source.RepoID == targetRepoID && env.Source.TributaryID == trib.ID && guardRec.Charter != nil {
		facts.SourceAllowedScope = guardRec.Charter.AllowedScope
	}
	if sum, cErr := evidence.ComputeHandoffContentSHA256(env); cErr != nil || env.ContentSHA256 == "" || env.ContentSHA256 != sum {
		facts.ContentHashMismatch = true
	}
	if a, found := findAcceptanceByID(ledger, env.HandoffID); found {
		facts.Duplicate = true
		if a.Revoked {
			facts.CapabilityRevoked = true
		}
	}
	if handoffScopeHitByRevocation(guardRec.Revocations, trib.ID, guardRec.PolicyVersion, env.Target.Role, env.Target.AllowedScope) {
		facts.CapabilityRevoked = true
	}
	if trib.WorktreePath != "" {
		own, oErr := s.workspaces.InspectWorktreeOwnership(ctx, workspace.OwnershipCheckRequest{
			Repo: mainRec.Repo, WorktreePath: trib.WorktreePath, BranchRef: trib.WorktreeBranch,
			StartSHA: trib.BaseSHA, TributaryID: trib.ID, AttemptID: trib.CurrentAttemptID,
		})
		if oErr != nil || !own.Exists {
			facts.WorktreeClean = false
		} else {
			facts.WorktreeClean = own.Clean
			if own.HeadSHA != "" {
				facts.CurrentCandidateSHA = own.HeadSHA
			}
		}
	}
	if specs, sErr := evidence.ListAcceptanceSpecs(acceptanceRoot(tribDir)); sErr != nil && !errors.Is(sErr, os.ErrNotExist) {
		facts.UntrustedOrigin = true
	} else if len(specs) > 0 {
		latest := specs[len(specs)-1]
		facts.CurrentSpecVersion = latest.SpecVersion
		facts.CurrentSpecSHA256 = latest.SpecSHA256
	}
	return workflow.EvaluateHandoffPreview(env, facts)
}

// ListHandoffEnvelopes 只读返回支流的交接信封列表与接纳账本。
func (s *Service) ListHandoffEnvelopes(sessionID, tribID string) (ListHandoffsResult, error) {
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return ListHandoffsResult{}, err
	}
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return ListHandoffsResult{}, err
	}
	envs, err := evidence.ListHandoffEnvelopes(tribDir)
	if err != nil {
		return ListHandoffsResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.HandoffsDirName))
	}
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return ListHandoffsResult{}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName))
	}
	return ListHandoffsResult{Envelopes: envs, Ledger: ledger}, nil
}

func (s *Service) updateHandoffLedgerRevocations(ctx context.Context, sessionID, tribID, tribDir string, match func(workflow.HandoffAcceptance) bool) (int, error) {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	detachedCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), checkpointFinalizeLimit)
	defer cancel()
	release, _, lockErr := s.acquireFileLock(detachedCtx, tributaryRuntimeKey(sessionID, tribID)+":handoff", handoffLockPath(tribDir), "block")
	if lockErr != nil {
		return 0, lockErr
	}
	defer release()
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return 0, err
	}
	changed := 0
	for i := range ledger.Acceptances {
		if !ledger.Acceptances[i].Revoked && match(ledger.Acceptances[i]) {
			ledger.Acceptances[i].Revoked = true
			changed++
		}
	}
	if changed == 0 {
		return 0, nil
	}
	ledger.UpdatedAt = s.now().UTC()
	if err := evidence.SaveHandoffLedger(tribDir, ledger); err != nil {
		return 0, err
	}
	return changed, nil
}

// RevokeHandoffAcceptance 显式撤销一条已接纳交接绑定，重启后不可复活。
func (s *Service) RevokeHandoffAcceptance(ctx context.Context, req RevokeHandoffRequest) (workflow.HandoffLedger, error) {
	if !workflow.ValidHandoffID(req.HandoffID) {
		return workflow.HandoffLedger{}, appErr("input", "非法 handoff_id", req.HandoffID, "", false)
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return workflow.HandoffLedger{}, err
	}
	if _, err := loadTributaryRecord(tribDir); err != nil {
		return workflow.HandoffLedger{}, err
	}
	changed, err := s.updateHandoffLedgerRevocations(ctx, req.SessionID, req.TributaryID, tribDir, func(a workflow.HandoffAcceptance) bool {
		return a.HandoffID == req.HandoffID
	})
	if err != nil {
		return workflow.HandoffLedger{}, appErr("evidence", "撤销交接绑定失败", err.Error(), tribDir, false)
	}
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return workflow.HandoffLedger{}, appErr("evidence", "读取交接账本失败", err.Error(), tribDir, false)
	}
	if changed == 0 {
		if _, found := findAcceptanceByID(ledger, req.HandoffID); !found {
			return workflow.HandoffLedger{}, appErr("not_found", "未找到对应的已接纳交接记录", req.HandoffID, tribDir, false)
		}
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	return ledger, nil
}

func (s *Service) syncRevocationToHandoffLedger(ctx context.Context, tribDir string, rec GuardStateRecord) error {
	_, err := s.updateHandoffLedgerRevocations(ctx, rec.SessionID, rec.TributaryID, tribDir, func(a workflow.HandoffAcceptance) bool {
		return handoffScopeHitByRevocation(rec.Revocations, rec.TributaryID, rec.PolicyVersion, a.RecipientRole, a.AllowedScope)
	})
	return err
}
