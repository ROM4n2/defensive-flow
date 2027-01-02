package app

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// compactionTurnOutcome 汇总一次压缩回合的权威分类结果与副作用事实，供主河道与支流分别落盘和组装视图。
type compactionTurnOutcome struct {
	providerSessionID string
	result            workflow.CompactionResult
	unexpectedDirty   []string
	resultErr         *AppError
}

// executeCompactionTurn 统一执行压缩 Prompt、前后工作树漂移检测与终态分类，避免主河道/支流策略漂移。
func (s *Service) executeCompactionTurn(
	ctx context.Context,
	workDir string,
	req executor.SessionTurnRequest,
	laneID, driftPrefix string,
) compactionTurnOutcome {
	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, workDir)
	res, invErr := s.sessions.Prompt(ctx, req)
	afterDirty := snapshotWorkingTree(context.WithoutCancel(ctx), s.workspaces, workDir)
	unexpectedDirty := diffWorkingTreeSnapshots(beforeDirty, afterDirty)
	drifted := len(unexpectedDirty) > 0
	driftReason := ""
	if drifted {
		driftReason = driftPrefix + strings.Join(unexpectedDirty, ", ")
	}
	compRes := classifyCompactionOutcome(ctx.Err(), invErr, res, drifted, laneID, driftReason)
	return compactionTurnOutcome{
		providerSessionID: res.SessionID,
		result:            compRes,
		unexpectedDirty:   unexpectedDirty,
		resultErr:         compactionResultError(compRes, invErr),
	}
}

func (s *Service) sendMainCompactTurn(
	ctx context.Context,
	sessionDir string,
	rec SessionRecord,
	msg string,
	attSums []workflow.AttachmentSummary,
	req SendSessionMessageRequest,
) (SendSessionMessageResult, error) {
	profileID := rec.ProfileID
	if strings.TrimSpace(req.OverrideProfile) != "" {
		profileID = strings.TrimSpace(req.OverrideProfile)
	}
	if profileID == "" {
		profileID = s.resolveCoordinatorProfileID("")
	}
	prof, err := s.validateRoleProfile(profileID, workflow.RolePlanner)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	supported, unsupportedReason, guardErr := s.checkCompactSupported(ctx, rec.ID, "main", req.OverrideProfile, prof)
	if guardErr != nil {
		return SendSessionMessageResult{}, guardErr
	}
	if !supported {
		compRes := unsupportedCompactionResult("main", unsupportedReason)
		outErr := compactionResultError(compRes, nil)
		view, _ := s.InspectSession(rec.ID)
		return SendSessionMessageResult{
			View:    view,
			Message: s.newCompactionAssistantMessage(prof.ID, compRes, outErr.Error(), nil),
		}, outErr
	}

	userMsg := s.newCompactionUserMessage(msg, attSums)
	mu := s.sessionFileMu(rec.ID)
	mu.Lock()
	appendErr := appendSessionMessage(sessionDir, userMsg)
	mu.Unlock()
	if appendErr != nil {
		return SendSessionMessageResult{}, appendErr
	}

	switchingProfile := rec.ProfileID != "" && rec.ProfileID != profileID
	resumeID := rec.ProviderSessionID
	if switchingProfile {
		resumeID = ""
	}
	turn := s.executeCompactionTurn(ctx, rec.Repo, executor.SessionTurnRequest{
		SessionKey: rec.ID,
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    rec.Repo,
		Permission: s.mainRiverPermission(),
		Prompt:     msg,
		ResumeID:   resumeID,
		DenyWrites: true,
	}, "main", "压缩期间检测到主工作区出现未预期改动: ")
	outErr := turn.resultErr
	errText := ""
	if outErr != nil {
		errText = outErr.Error()
	}
	assistantMsg := s.newCompactionAssistantMessage(prof.ID, turn.result, errText, turn.unexpectedDirty)

	mu.Lock()
	_ = appendSessionMessage(sessionDir, assistantMsg)
	latestMsgs, loadErr := s.loadSessionMessages(sessionDir)
	if loadErr != nil {
		latestMsgs = []SessionMessage{userMsg, assistantMsg}
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	if turn.providerSessionID != "" {
		latestRec.ProviderSessionID = turn.providerSessionID
	}
	latestRec.MessageCount = len(latestMsgs)
	latestRec.UpdatedAt = s.now()
	saveErr := saveSessionRecord(sessionDir, latestRec)
	mu.Unlock()
	if saveErr != nil && outErr == nil {
		return SendSessionMessageResult{}, saveErr
	}

	view := SessionView{
		Session:       latestRec,
		Messages:      latestMsgs,
		Tributaries:   s.listTributarySummaries(latestRec.ID),
		RuntimeStatus: s.sessions.Status(latestRec.ID),
	}
	var retErr error
	if outErr != nil {
		retErr = outErr
	}
	return SendSessionMessageResult{View: view, User: userMsg, Message: assistantMsg}, retErr
}

func (s *Service) sendTributaryCompactTurn(
	ctx context.Context,
	sessionDir, tribDir string,
	mainRec SessionRecord,
	msg string,
	attSums []workflow.AttachmentSummary,
	req SendTributaryMessageRequest,
) (SendTributaryMessageResult, error) {
	rtKey := tributaryRuntimeKey(req.SessionID, req.TributaryID)
	tribMu := s.sessionFileMu(rtKey)
	tribMu.Lock()
	trib, tErr := loadTributaryRecord(tribDir)
	tribMu.Unlock()
	if tErr != nil {
		return SendTributaryMessageResult{}, tErr
	}
	if trib.Status == "running" || s.sessions.Status(rtKey).State == executor.SessionBusy {
		return SendTributaryMessageResult{}, appErr("input", "当前支流正在执行", "", "", true)
	}
	if dErr := s.checkDispatchAllowed(tribDir); dErr != nil {
		return SendTributaryMessageResult{}, dErr
	}
	guardCfg, allowedScope, gErr := s.resolveTributaryGuard(ctx, mainRec.ID, trib.ID, tribDir, trib.CurrentAttemptID)
	if gErr != nil {
		return SendTributaryMessageResult{}, gErr
	}
	prof, err := s.validateRoleProfile(trib.WorkerProfile, workflow.RoleBuilder)
	if err != nil {
		return SendTributaryMessageResult{}, err
	}
	supported, unsupportedReason, guardErr := s.checkCompactSupported(ctx, mainRec.ID, trib.ID, "", prof)
	if guardErr != nil {
		return SendTributaryMessageResult{}, guardErr
	}
	if !supported {
		compRes := unsupportedCompactionResult(trib.ID, unsupportedReason)
		outErr := compactionResultError(compRes, nil)
		view, _ := s.InspectTributary(mainRec.ID, trib.ID)
		return SendTributaryMessageResult{
			View:    view,
			Message: s.newCompactionAssistantMessage(prof.ID, compRes, outErr.Error(), nil),
		}, outErr
	}

	workDir := strings.TrimSpace(trib.WorktreePath)
	if workDir == "" {
		workDir = mainRec.Repo
	}
	turn := s.executeCompactionTurn(ctx, workDir, executor.SessionTurnRequest{
		SessionKey:   rtKey,
		TributaryID:  trib.ID,
		AttemptID:    trib.CurrentAttemptID,
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      workDir,
		Permission:   executor.PermWorktreeWrite,
		AllowedScope: allowedScope,
		Guard:        guardCfg,
		DenyWrites:   true,
		Prompt:       msg,
	}, trib.ID, "压缩期间检测到支流工作树出现带外改动（未提交）: ")
	outErr := turn.resultErr
	errText := ""
	if outErr != nil {
		errText = outErr.Error()
	}

	userMsg := s.newCompactionUserMessage(msg, attSums)
	assistantMsg := s.newCompactionAssistantMessage(prof.ID, turn.result, errText, turn.unexpectedDirty)

	// 支流压缩严禁覆写 AttemptID、checkpoint.json、ApprovalBindings、LatestCommitSHA、NoEdit、TurnCount、ConfluenceTier 或 Verify*。
	tribMu.Lock()
	_ = appendSessionMessage(tribDir, userMsg)
	_ = appendSessionMessage(tribDir, assistantMsg)
	current, loadRecErr := loadTributaryRecord(tribDir)
	if loadRecErr == nil {
		trib = current
	}
	allMsgs, loadErr := s.loadSessionMessages(tribDir)
	if loadErr != nil {
		allMsgs = []SessionMessage{userMsg, assistantMsg}
	}
	trib.MessageCount = len(allMsgs)
	trib.UpdatedAt = s.now()
	saveErr := saveTributaryRecord(tribDir, trib)
	tribMu.Unlock()
	if saveErr != nil && outErr == nil {
		return SendTributaryMessageResult{}, saveErr
	}
	refreshTributaryAcceptance(tribDir, &trib)
	view := TributaryView{
		Tributary:     trib,
		Messages:      allMsgs,
		RuntimeStatus: s.sessions.Status(rtKey),
	}
	var retErr error
	if outErr != nil {
		retErr = outErr
	}
	return SendTributaryMessageResult{View: view, User: userMsg, Message: assistantMsg}, retErr
}
