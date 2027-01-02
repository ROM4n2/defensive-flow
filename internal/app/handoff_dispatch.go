package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func (s *Service) checkHandoffAcceptState(
	ctx context.Context,
	mainRec SessionRecord,
	tribDir string,
	env workflow.HandoffEnvelope,
	req AcceptHandoffRequest,
) (TributaryRecord, GuardStateRecord, workflow.HandoffLedger, workflow.HandoffPreview, *workflow.HandoffAcceptance, error) {
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		return trib, GuardStateRecord{}, workflow.HandoffLedger{}, workflow.HandoffPreview{}, nil, err
	}
	guardRec, err := s.loadOrInitGuardState(tribDir, req.SessionID, req.TributaryID)
	if err != nil {
		return trib, guardRec, workflow.HandoffLedger{}, workflow.HandoffPreview{}, nil, err
	}
	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return trib, guardRec, ledger, workflow.HandoffPreview{}, nil, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName))
	}
	preview := s.evaluateHandoffPreviewWithFacts(ctx, mainRec, tribDir, trib, guardRec, ledger, env, isTargetProfileOverridden(req.TargetProfile, env))
	// 先阻断无效/篡改/守卫暂停/撤权，再做幂等重放判断，避免伪造或撤权后借 duplicate 快路径放行。
	if preview.Verdict == workflow.HandoffVerdictBlockedInvalid || preview.Verdict == workflow.HandoffVerdictBlockedGuard {
		return trib, guardRec, ledger, preview, nil, rejectPreviewAppErr(preview)
	}
	if existing, found := findAcceptanceByID(ledger, env.HandoffID); found {
		if existing.Revoked {
			return trib, guardRec, ledger, preview, nil, appErr("capability_revoked", "该交接绑定已被撤销，禁止重放", env.HandoffID, "", false)
		}
		if existing.ContentSHA256 != env.ContentSHA256 {
			return trib, guardRec, ledger, preview, nil, appErr("handoff_content_mismatch", "重复 handoff_id 的内容摘要与已接纳记录不一致", env.HandoffID, "", false)
		}
		return trib, guardRec, ledger, preview, &existing, nil
	}
	if err := validateAcceptPreviewAndBinding(preview, env, req); err != nil {
		return trib, guardRec, ledger, preview, nil, err
	}
	if _, err := resolveAcceptedScope(req.AcceptedScope, env.Target.AllowedScope, guardRec.Charter); err != nil {
		return trib, guardRec, ledger, preview, nil, err
	}
	return trib, guardRec, ledger, preview, nil, nil
}

// AcceptHandoffEnvelope 在跨进程文件锁保护下完成幂等去重、显式绑定校验并启动新尝试（绝不宣称恢复外部 CLI 会话）。
func (s *Service) AcceptHandoffEnvelope(ctx context.Context, req AcceptHandoffRequest) (AcceptHandoffResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return AcceptHandoffResult{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return AcceptHandoffResult{}, err
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return AcceptHandoffResult{}, err
	}
	env, srcPath, loadPreview, loadErr := s.loadPreviewEnvelope(tribDir, PreviewHandoffRequest{
		SessionID: req.SessionID, TributaryID: req.TributaryID,
		HandoffID: req.HandoffID, EnvelopePath: req.EnvelopePath, Envelope: req.Envelope,
	})
	if loadErr != nil {
		if errors.Is(loadErr, os.ErrNotExist) {
			return AcceptHandoffResult{}, appErr("not_found", "未找到交接信封", loadErr.Error(), srcPath, false)
		}
		return AcceptHandoffResult{}, appErr("input", "读取交接信封失败", loadErr.Error(), srcPath, false)
	}
	if loadPreview != nil {
		return AcceptHandoffResult{Preview: *loadPreview}, rejectPreviewAppErr(*loadPreview)
	}
	if env.Target.Role == workflow.RoleReviewer && env.Kind == workflow.HandoffKindRole {
		revProfile := strings.TrimSpace(req.TargetProfile)
		if revProfile == "" {
			revProfile = strings.TrimSpace(env.Target.ExecutorProfile)
		}
		_, acc, replayed, preview, rErr := s.runTributaryReviewWithHandoff(ctx, RunTributaryReviewRequest{
			SessionID: req.SessionID, TributaryID: req.TributaryID,
			ReviewerProfile: revProfile, HandoffID: env.HandoffID, Platform: req.Platform,
		}, &env, req.ConfirmedByUser, req.ExpectedContentSHA256)
		if rErr != nil {
			return AcceptHandoffResult{Preview: preview}, rErr
		}
		return AcceptHandoffResult{AlreadyAccepted: replayed, Acceptance: acc, Preview: preview}, nil
	}

	// 严格只读预检：未确认、摘要不匹配或已阻断请求在获取 locks/handoff.flock 前拒收，确保零目录副作用。
	if _, _, _, prePreview, preExisting, preErr := s.checkHandoffAcceptState(ctx, mainRec, tribDir, env, req); preErr != nil {
		return AcceptHandoffResult{Preview: prePreview}, preErr
	} else if preExisting != nil {
		return AcceptHandoffResult{AlreadyAccepted: true, Acceptance: *preExisting, Preview: prePreview}, nil
	}

	rtKey := tributaryRuntimeKey(req.SessionID, req.TributaryID)
	release, _, lockErr := s.acquireFileLock(ctx, rtKey+":handoff", handoffLockPath(tribDir), "block")
	if lockErr != nil {
		return AcceptHandoffResult{}, lockErr
	}
	trib, guardRec, ledger, preview, existing, checkErr := s.checkHandoffAcceptState(ctx, mainRec, tribDir, env, req)
	if checkErr != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, checkErr
	}
	if existing != nil {
		release()
		return AcceptHandoffResult{AlreadyAccepted: true, Acceptance: *existing, Preview: preview}, nil
	}
	if trib.Status == "running" || s.sessions.Status(rtKey).State == executor.SessionBusy {
		release()
		return AcceptHandoffResult{Preview: preview}, appErr("input", "当前支流正在执行", "", "", true)
	}
	if dErr := s.checkDispatchAllowed(tribDir); dErr != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, dErr
	}
	acceptedScope, scopeErr := resolveAcceptedScope(req.AcceptedScope, env.Target.AllowedScope, guardRec.Charter)
	if scopeErr != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, scopeErr
	}
	if handoffScopeHitByRevocation(guardRec.Revocations, trib.ID, guardRec.PolicyVersion, env.Target.Role, acceptedScope) {
		release()
		return AcceptHandoffResult{Preview: preview}, appErr("capability_revoked", "目标允许范围命中生效撤权项", strings.Join(acceptedScope, ","), "", false)
	}
	targetProfileID := strings.TrimSpace(req.TargetProfile)
	if targetProfileID == "" {
		targetProfileID = strings.TrimSpace(env.Target.ExecutorProfile)
	}
	if targetProfileID == "" {
		targetProfileID = trib.WorkerProfile
	}
	prof, err := s.validateRoleProfile(targetProfileID, env.Target.Role)
	if err != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, err
	}
	parentSHA := trib.LatestCommitSHA
	if parentSHA == "" {
		parentSHA = trib.BaseSHA
	}
	wtOutDir := filepath.Join(tribDir, "worktree")
	wsSess, err := s.workspaces.Open(ctx, wtOutDir, parentSHA, max(trib.TurnCount+1, 2))
	if err != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, appErr("git", "打开支流隔离 Worktree 失败", err.Error(), wtOutDir, false)
	}
	prevProfile := trib.WorkerProfile
	snap := captureHandoffStartSnapshot(tribDir, ledger)
	cp, cpErr := s.beginTributaryAttempt(tribDir, mainRec, &trib, wsSess, parentSHA)
	if cpErr != nil {
		release()
		return AcceptHandoffResult{Preview: preview}, cpErr
	}
	nextStep := ""
	if len(env.UnfinishedItems) > 0 {
		nextStep = env.UnfinishedItems[0]
	}
	cp.HandoffID = env.HandoffID
	cp.Handoff = &workflow.HandoffSummary{
		HandoffID: env.HandoffID, Kind: env.Kind, ContentSHA256: env.ContentSHA256,
		Goal: scrubAndBoundText(env.Goal, 200, nil), Scope: slices.Clone(acceptedScope), NextStep: scrubAndBoundText(nextStep, 200, nil),
	}
	if err := s.persistHandoffCheckpoint(tribDir, cp); err != nil {
		s.rollbackHandoffStart(tribDir, snap, false)
		release()
		return AcceptHandoffResult{Preview: preview}, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.CheckpointFileName))
	}
	acceptance := workflow.HandoffAcceptance{
		HandoffID: env.HandoffID, ContentSHA256: env.ContentSHA256, Kind: env.Kind,
		RecipientProfile: prof.ID, RecipientRole: env.Target.Role,
		TargetRepoID: repoIDForRepo(mainRec.Repo), TargetTributaryID: trib.ID,
		AllowedScope: slices.Clone(acceptedScope), PolicyVersion: guardRec.PolicyVersion,
		NewAttemptID: cp.AttemptID, ConfirmedByUser: req.ConfirmedByUser, AcceptedAt: s.now().UTC(),
	}
	ledger.SchemaVersion = workflow.HandoffSchemaVersion
	ledger.Acceptances = append(ledger.Acceptances, acceptance)
	ledger.UpdatedAt = acceptance.AcceptedAt
	if err := s.persistHandoffLedger(tribDir, ledger); err != nil {
		s.rollbackHandoffStart(tribDir, snap, false)
		release()
		return AcceptHandoffResult{Preview: preview}, appErr("evidence", "写入交接接纳账本失败", err.Error(), tribDir, false)
	}
	trib.WorkerProfile = prof.ID
	trib.Status = "running"
	trib.UpdatedAt = s.now()
	if err := s.persistHandoffTributary(tribDir, trib); err != nil {
		s.rollbackHandoffStart(tribDir, snap, true)
		release()
		return AcceptHandoffResult{Preview: preview}, err
	}
	release()

	if prevProfile != "" && prevProfile != prof.ID {
		_ = s.sessions.Close(context.WithoutCancel(ctx), rtKey)
	}
	view, runErr := s.runHandoffAttemptTurn(ctx, mainRec, tribDir, &trib, wsSess, parentSHA, prof, guardRec, env, acceptedScope, &cp, req)
	return AcceptHandoffResult{AlreadyAccepted: false, Acceptance: acceptance, Preview: preview, View: &view}, runErr
}

func (s *Service) runHandoffAttemptTurn(
	ctx context.Context,
	mainRec SessionRecord,
	tribDir string,
	trib *TributaryRecord,
	wsSess workspace.Session,
	parentSHA string,
	prof executor.AgentProfile,
	guardRec GuardStateRecord,
	env workflow.HandoffEnvelope,
	acceptedScope []string,
	cp *workflow.AttemptCheckpoint,
	req AcceptHandoffRequest,
) (TributaryView, error) {
	redactor := proc.DefaultEnvRedactor()
	var guardCfg *executor.StrictGuardConfig
	if guardRec.GuardMode == workflow.GuardModeStrict {
		charter := workflow.ExecutionCharter{
			TributaryID: trib.ID, AttemptID: cp.AttemptID, Role: env.Target.Role,
			GuardMode: workflow.GuardModeStrict, PolicyVersion: guardRec.PolicyVersion,
			AllowedScope: slices.Clone(acceptedScope),
			ActiveGuards: []string{"strict-guard", "handoff-context-boundary"},
			DeclaredAt:   s.now().UTC(),
		}
		if _, err := s.EnsureGuardState(mainRec.ID, trib.ID, &charter); err != nil {
			trib.Status = "error"
			trib.UpdatedAt = s.now()
			if saveErr := saveTributaryRecord(tribDir, *trib); saveErr != nil {
				s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "reset_status", OK: false, Code: "evidence", Message: "守卫初始化失败后回写支流状态失败", Detail: saveErr.Error()})
			}
			s.finishTributaryAttempt(ctx, tribDir, cp, "", "", workflow.AttemptStatusFailed)
			return TributaryView{Tributary: *trib}, guardErrToAppErr(err)
		}
		guardCfg = s.NewStrictGuardConfig(ctx, mainRec.ID, trib.ID, cp.AttemptID, guardRec.PolicyVersion, req.Platform, &charter, nil, redactor)
	}
	perm := executor.PermReadOnly
	if env.Target.Role == workflow.RoleBuilder {
		perm = executor.PermWorktreeWrite
	}
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey: tributaryRuntimeKey(mainRec.ID, trib.ID), TributaryID: trib.ID,
		AttemptID: cp.AttemptID, Role: env.Target.Role, Profile: prof,
		WorkDir: wsSess.BuilderDir(), Permission: perm,
		Prompt:       buildBoundedHandoffPromptForTributary(tribDir, env, acceptedScope, redactor),
		AllowedScope: slices.Clone(acceptedScope), Guard: guardCfg, ResumeID: "",
	})
	finalAttemptStatus := workflow.AttemptStatusCompleted
	var (
		candSHA string
		candSrc workflow.CandidateSource
		outErr  error
	)
	if env.Target.Role != workflow.RoleBuilder {
		checkCtx, cancelCheck := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		driftErr := wsSess.CheckBuilder(checkCtx, parentSHA)
		cancelCheck()
		switch {
		case driftErr != nil:
			trib.Status = "error"
			finalAttemptStatus = workflow.AttemptStatusFailed
			outErr = appErr("drift", "只读交接角色执行后检测到工作树被修改", driftErr.Error(), "", false)
		case invErr != nil:
			if ctx.Err() != nil {
				trib.Status = "cancelled"
				finalAttemptStatus = workflow.AttemptStatusCancelled
			} else {
				trib.Status = "error"
				finalAttemptStatus = workflow.AttemptStatusFailed
				outErr = appErr(classifyStepErr(ctx, invErr, "executor"), "交接接续执行失败", redactor.Redact(invErr.Error()), "", true)
			}
		default:
			trib.NoEdit = true
			trib.Status = "completed"
			trib.Summary = truncateUTF8(redactor.Redact(res.Text), 400)
		}
	} else if invErr != nil {
		if ctx.Err() != nil {
			trib.Status = "cancelled"
			finalAttemptStatus = workflow.AttemptStatusCancelled
		} else {
			trib.Status = "error"
			finalAttemptStatus = workflow.AttemptStatusFailed
			outErr = appErr(classifyStepErr(ctx, invErr, "executor"), "交接接续执行失败", redactor.Redact(invErr.Error()), "", true)
		}
	} else {
		commitMsg := workspace.FormatCommitMessageWithTrailers(
			"dfs-flow("+trib.ID+"): handoff "+env.HandoffID,
			[]workspace.CommitTrailer{
				{Key: workspace.TrailerTributaryID, Value: trib.ID},
				{Key: workspace.TrailerAttemptID, Value: cp.AttemptID},
			},
		)
		commitCtx, cancelCommit := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		sha, cErr := wsSess.Commit(commitCtx, parentSHA, commitMsg)
		cancelCommit()
		switch {
		case errors.Is(cErr, workspace.ErrNoEdit):
			trib.NoEdit = true
			trib.Status = "completed"
		case cErr != nil:
			trib.Status = "error"
			finalAttemptStatus = workflow.AttemptStatusFailed
			outErr = appErr("git", "交接提交候选失败", cErr.Error(), "", false)
		default:
			trib.NoEdit = false
			if sha != trib.LatestCommitSHA {
				clearTributaryVerification(trib)
			}
			trib.LatestCommitSHA = sha
			candSHA = sha
			candSrc = workflow.CandidateSourceFlowCommit
			trib.Status = "completed"
		}
		trib.Summary = truncateUTF8(redactor.Redact(res.Text), 400)
	}
	trib.TurnCount++
	trib.UpdatedAt = s.now()
	if saveErr := saveTributaryRecord(tribDir, *trib); saveErr != nil {
		s.RecordDiagEvent(DiagLogEntry{Source: "handoff", Level: "warn", Op: "save_tributary", OK: false, Code: "evidence", Message: "保存交接支流记录失败", Detail: saveErr.Error()})
		if outErr == nil {
			outErr = appErr("evidence", "保存交接支流记录失败", saveErr.Error(), tribDir, false)
		}
	}
	s.finishTributaryAttempt(ctx, tribDir, cp, candSHA, candSrc, finalAttemptStatus)
	s.publishSessionDelta(mainRec.ID, trib.ID, workflow.StateDeltaTributaryChanged)
	msgs, _ := loadSessionMessages(tribDir)
	return TributaryView{Tributary: *trib, Messages: msgs, RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(mainRec.ID, trib.ID))}, outErr
}

// prepareAndReserveRoleHandoff 为 Builder -> Reviewer 同任务角色交接执行无打扰预检与幂等登记。
func (s *Service) prepareAndReserveRoleHandoff(
	ctx context.Context,
	mainRec SessionRecord,
	tribDir string,
	trib TributaryRecord,
	guardRec GuardStateRecord,
	profile executor.AgentProfile,
	reviewID, reqHandoffID string,
	preloadedEnv *workflow.HandoffEnvelope,
	confirmedByUser bool,
	expectedContentSHA string,
) (workflow.HandoffEnvelope, workflow.HandoffAcceptance, bool, workflow.HandoffPreview, *RunTributaryReviewResult, GuardStateRecord, error) {
	if s.beforeRoleHandoffLock != nil {
		s.beforeRoleHandoffLock()
	}
	var env workflow.HandoffEnvelope
	switch {
	case preloadedEnv != nil:
		env = *preloadedEnv
	case strings.TrimSpace(reqHandoffID) != "":
		loaded, err := evidence.LoadHandoffEnvelope(tribDir, strings.TrimSpace(reqHandoffID))
		if err != nil {
			if p := previewFromLoadErr(err); p != nil {
				return env, workflow.HandoffAcceptance{}, false, *p, nil, guardRec, rejectPreviewAppErr(*p)
			}
			return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, appErr("not_found", "未找到指定的 role_handoff 信封", err.Error(), reqHandoffID, false)
		}
		env = loaded
	default:
		exp, err := s.ExportHandoffEnvelope(ctx, ExportHandoffRequest{
			SessionID: mainRec.ID, TributaryID: trib.ID, Kind: workflow.HandoffKindRole,
			TargetRole: workflow.RoleReviewer, TargetProfile: profile.ID, Goal: "",
		})
		if err != nil {
			return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, err
		}
		env = exp.Envelope
	}
	rtKey := tributaryRuntimeKey(mainRec.ID, trib.ID)
	release, _, lockErr := s.acquireFileLock(ctx, rtKey+":handoff", handoffLockPath(tribDir), "block")
	if lockErr != nil {
		return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, lockErr
	}
	defer release()

	freshTrib, tErr := loadTributaryRecord(tribDir)
	if tErr != nil {
		return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, tErr
	}
	freshGuard, gErr := s.loadOrInitGuardState(tribDir, mainRec.ID, trib.ID)
	if gErr != nil {
		return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, gErr
	}
	trib, guardRec = freshTrib, freshGuard

	ledger, err := evidence.LoadHandoffLedger(tribDir)
	if err != nil {
		return env, workflow.HandoffAcceptance{}, false, workflow.HandoffPreview{}, nil, guardRec, checkpointErrToAppErr(err, filepath.Join(tribDir, evidence.HandoffsDirName, evidence.HandoffLedgerFileName))
	}
	override := isTargetProfileOverridden(profile.ID, env) && (preloadedEnv != nil || strings.TrimSpace(reqHandoffID) != "")
	preview := s.evaluateHandoffPreviewWithFacts(ctx, mainRec, tribDir, trib, guardRec, ledger, env, override)
	// 先阻断无效/篡改/守卫暂停/撤权，再允许幂等重放返回历史评审结果。
	if preview.Verdict == workflow.HandoffVerdictBlockedInvalid || preview.Verdict == workflow.HandoffVerdictBlockedGuard {
		return env, workflow.HandoffAcceptance{}, false, preview, nil, guardRec, rejectPreviewAppErr(preview)
	}
	if existing, found := findAcceptanceByID(ledger, env.HandoffID); found {
		if existing.Revoked {
			return env, existing, false, preview, nil, guardRec, appErr("capability_revoked", "该角色交接绑定已被撤销", env.HandoffID, "", false)
		}
		if existing.ContentSHA256 != env.ContentSHA256 {
			return env, existing, false, preview, nil, guardRec, appErr("handoff_content_mismatch", "重复 role_handoff 的内容摘要与已接纳记录不一致", env.HandoffID, "", false)
		}
		if prev := loadCompletedReviewResult(tribDir, existing.NewAttemptID); prev != nil {
			return env, existing, true, preview, prev, guardRec, nil
		}
		if sum, ok := loadSavedReviewSummary(tribDir, existing.NewAttemptID); ok {
			return env, existing, false, preview, nil, guardRec, appErr("review_failed", "相同 role_handoff 评审未成功完成（"+sum.Status+"）", sum.Summary, filepath.Join(tribDir, reviewsDirName, existing.NewAttemptID), false)
		}
		return env, existing, false, preview, nil, guardRec, appErr("duplicate_handoff", "相同 role_handoff 已处理，禁止重复评审", env.HandoffID, "", false)
	}
	if err := validateAcceptPreviewAndBinding(preview, env, AcceptHandoffRequest{
		ConfirmedByUser: confirmedByUser, ExpectedContentSHA256: expectedContentSHA,
	}); err != nil {
		return env, workflow.HandoffAcceptance{}, false, preview, nil, guardRec, err
	}
	acc := workflow.HandoffAcceptance{
		HandoffID: env.HandoffID, ContentSHA256: env.ContentSHA256, Kind: env.Kind,
		RecipientProfile: profile.ID, RecipientRole: workflow.RoleReviewer,
		TargetRepoID: repoIDForRepo(mainRec.Repo), TargetTributaryID: trib.ID,
		PolicyVersion: guardRec.PolicyVersion, NewAttemptID: reviewID,
		ConfirmedByUser: confirmedByUser, AcceptedAt: s.now().UTC(),
	}
	ledger.SchemaVersion = workflow.HandoffSchemaVersion
	ledger.Acceptances = append(ledger.Acceptances, acc)
	ledger.UpdatedAt = acc.AcceptedAt
	if err := evidence.SaveHandoffLedger(tribDir, ledger); err != nil {
		return env, acc, false, preview, nil, guardRec, appErr("evidence", "写入角色交接账本失败", err.Error(), tribDir, false)
	}
	return env, acc, false, preview, nil, guardRec, nil
}
