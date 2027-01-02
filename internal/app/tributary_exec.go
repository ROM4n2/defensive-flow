package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// StartTributary 在主河道下新建一条拥有独立 Git Worktree、独立并发锁与独立消息流的并行支流。
// 完工后自动静默执行轻量验证，并按 L0 / L1 / L2 分级生成汇流卡落回主河道。
func (s *Service) StartTributary(ctx context.Context, req StartTributaryRequest) (StartTributaryResult, error) {
	start := time.Now()
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return StartTributaryResult{}, err
	}
	brief := strings.TrimSpace(req.Brief)
	if brief == "" {
		return StartTributaryResult{}, appErr("input", "支流任务说明不能为空", "", "", false)
	}
	if len(brief) > MaxSessionMessageBytes {
		return StartTributaryResult{}, appErr("input", "支流任务说明超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(brief), MaxSessionMessageBytes), "", false)
	}

	s.sessionFileMu(req.SessionID).Lock()
	mainRec, recErr := loadSessionRecord(sessionDir)
	s.sessionFileMu(req.SessionID).Unlock()
	if recErr != nil {
		return StartTributaryResult{}, recErr
	}

	workerID := strings.TrimSpace(req.WorkerProfile)
	if workerID == "" {
		workerID = s.resolveDefaultRoles(nil).Builder
	}
	prof, err := s.validateRoleProfile(workerID, workflow.RoleBuilder)
	if err != nil {
		return StartTributaryResult{}, err
	}

	repoInfo, err := s.workspaces.InspectRepo(ctx, mainRec.Repo)
	if err != nil {
		return StartTributaryResult{}, appErr("git", "源仓库不可用", err.Error(), mainRec.Repo, false)
	}
	baseSHA := repoInfo.HeadSHA
	if reqBase := strings.TrimSpace(req.BaseSHA); reqBase != "" {
		if !isHexSHA40(reqBase) {
			return StartTributaryResult{}, appErr("input", "分叉起始提交 SHA 格式无效（需 40 位小写十六进制）", reqBase, mainRec.Repo, false)
		}
		if _, dErr := s.workspaces.ReadCommitDetail(ctx, mainRec.Repo, reqBase, 1); dErr != nil {
			return StartTributaryResult{}, appErr("git", "指定的分叉起始提交不存在", dErr.Error(), reqBase, false)
		}
		baseSHA = reqBase
	}

	tribID := newTributaryID()
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	wtOutDir := filepath.Join(tribDir, "worktree")
	if err := os.MkdirAll(wtOutDir, 0o700); err != nil {
		return StartTributaryResult{}, appErr("git", "创建支流 Worktree 目录失败", err.Error(), wtOutDir, false)
	}
	task := workflow.Task{
		BaseSHA:    baseSHA,
		Brief:      clipTitleRunes(brief, 120),
		Acceptance: "silent-background",
	}
	if err := writeAtomicJSON(filepath.Join(wtOutDir, "task.json"), task); err != nil {
		return StartTributaryResult{}, appErr("git", "写入支流 Worktree 任务快照失败", err.Error(), wtOutDir, false)
	}
	wsSess, err := s.workspaces.Prepare(workspace.WithAllowDirtySource(ctx), mainRec.Repo, wtOutDir, mainRec.ID+"-"+tribID, task)
	if err != nil {
		return StartTributaryResult{}, appErr("git", "创建支流隔离 Worktree 失败", err.Error(), mainRec.Repo, false)
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = clipTitleRunes(brief, 36)
	}
	now := s.now()
	trib := TributaryRecord{
		SchemaVersion:  TributarySchemaVersion,
		ID:             tribID,
		SessionID:      mainRec.ID,
		Title:          clipTitleRunes(title, 48),
		Brief:          brief,
		WorkerProfile:  prof.ID,
		Status:         "running",
		WorktreePath:   wsSess.BuilderDir(),
		WorktreeBranch: wsSess.BranchRef(),
		BaseSHA:        baseSHA,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := saveTributaryRecord(tribDir, trib); err != nil {
		return StartTributaryResult{}, err
	}

	// 首条消息完整保留原始派工任务书，确保潜入支流后始终可追溯。
	userMsg := SessionMessage{
		ID:        newMessageID(),
		Sender:    "user",
		Kind:      "chat",
		Content:   brief,
		CreatedAt: now,
	}
	tribMu := s.sessionFileMu(tributaryRuntimeKey(mainRec.ID, tribID))
	tribMu.Lock()
	appendErr := appendSessionMessage(tribDir, userMsg)
	if appendErr == nil {
		trib.MessageCount = 1
		_ = saveTributaryRecord(tribDir, trib)
	}
	tribMu.Unlock()
	if appendErr != nil {
		return StartTributaryResult{}, appendErr
	}

	s.emitHook(ctx, HookPayload{Event: HookTributaryStarted, SessionID: mainRec.ID, TributaryID: trib.ID, Repo: mainRec.Repo, CommitSHA: trib.BaseSHA, Meta: map[string]string{"worker_profile": trib.WorkerProfile}})
	if req.OnStarted != nil {
		initTribView := TributaryView{
			Tributary:     trib,
			Messages:      []SessionMessage{userMsg},
			RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(mainRec.ID, tribID)),
		}
		mainView, _ := s.InspectSession(mainRec.ID)
		req.OnStarted(initTribView, mainView)
	}

	assistantMsg, card, verifyCard, finishPlan, outErr := s.executeTributaryTurn(
		ctx, mainRec, &trib, tribDir, wsSess, baseSHA,
		prof, buildTributaryWorkerPrompt(brief), req.VerifyCommand, req.SkipAutoVerify, req.OnDelta, nil,
	)
	if finishPlan.skipped {
		return s.finalizeStartTributarySkipped(mainRec, trib, tribDir, tribMu, userMsg, outErr)
	}

	tribMu.Lock()
	_ = appendSessionMessage(tribDir, assistantMsg)
	if verifyCard != nil {
		_ = appendSessionMessage(tribDir, SessionMessage{
			ID:           newMessageID(),
			Sender:       "assistant",
			Kind:         "verify_result",
			VerifyResult: verifyCard,
			Status:       "completed",
			CreatedAt:    s.now(),
		})
	}
	allTribMsgs, loadErr := s.loadSessionMessages(tribDir)
	if loadErr != nil {
		allTribMsgs = []SessionMessage{userMsg, assistantMsg}
	}
	trib.MessageCount = len(allTribMsgs)
	trib.TurnCount++
	trib.UpdatedAt = s.now()
	saveTribErr := saveTributaryRecord(tribDir, trib)
	tribMu.Unlock()
	if saveTribErr == nil {
		s.finishTributaryAttempt(ctx, tribDir, &finishPlan.cp, finishPlan.candidateSHA, finishPlan.candidateSource, finishPlan.status)
	}

	card.DurationMs = time.Since(start).Milliseconds()
	confCard := &ConfluenceCard{
		TributaryID:        trib.ID,
		Title:              trib.Title,
		WorkerProfile:      trib.WorkerProfile,
		Tier:               trib.ConfluenceTier,
		Reason:             trib.TierReason,
		Summary:            trib.Summary,
		SystemicSuggestion: trib.SystemicSuggestion,
		WorktreeDir:        trib.WorktreePath,
		WorktreeBranch:     trib.WorktreeBranch,
		BaseSHA:            trib.BaseSHA,
		CommitSHA:          card.CommitSHA,
		Files:              card.Files,
		Patch:              card.Patch,
		Truncated:          card.Truncated,
		NoEdit:             card.NoEdit,
		VerifyRan:          trib.VerifyRan,
		VerifyPassed:       trib.VerifyPassed,
		VerifyExitCode:     trib.VerifyExitCode,
		Absorbed:           trib.Absorbed,
		Acceptance:         trib.Acceptance,
		DurationMs:         card.DurationMs,
	}
	if verifyCard != nil {
		confCard.VerifyOutput = verifyCard.Output
	}
	confMsg := SessionMessage{
		ID:         newMessageID(),
		Sender:     "assistant",
		Kind:       "confluence",
		ProfileID:  prof.ID,
		Content:    trib.Summary,
		Confluence: confCard,
		Status:     assistantMsg.Status,
		Error:      assistantMsg.Error,
		CreatedAt:  s.now(),
	}
	mainView, _ := s.appendConfluenceToMain(mainRec.ID, sessionDir, confMsg)
	s.publishSessionDelta(mainRec.ID, trib.ID, workflow.StateDeltaTributaryChanged)

	view := TributaryView{
		Tributary:     trib,
		Messages:      allTribMsgs,
		RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(mainRec.ID, trib.ID)),
	}
	return StartTributaryResult{
		View:          view,
		MainView:      mainView,
		ConfluenceMsg: &confMsg,
	}, outErr
}

// InspectTributary 读取指定支流的完整元数据、消息历史与运行时状态。
func (s *Service) InspectTributary(sessionID, tribID string) (TributaryView, error) {
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return TributaryView{}, err
	}
	tribMu := s.sessionFileMu(tributaryRuntimeKey(sessionID, tribID))
	tribMu.Lock()
	rec, err := loadTributaryRecord(tribDir)
	if err != nil {
		tribMu.Unlock()
		return TributaryView{}, err
	}
	msgs, err := s.loadSessionMessages(tribDir)
	tribMu.Unlock()
	if err != nil {
		return TributaryView{}, err
	}
	rec.MessageCount = len(msgs)
	refreshTributaryAcceptance(tribDir, &rec)
	return TributaryView{
		Tributary:     rec,
		Messages:      msgs,
		RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(sessionID, tribID)),
	}, nil
}

// SendTributaryMessage 在指定支流内直接向 Worker 连续追问或纠偏（复用同一隔离 Worktree 与长会话）。
func (s *Service) SendTributaryMessage(ctx context.Context, req SendTributaryMessageRequest) (SendTributaryMessageResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return SendTributaryMessageResult{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return SendTributaryMessageResult{}, err
	}
	s.sessionFileMu(req.SessionID).Lock()
	mainRec, recErr := loadSessionRecord(sessionDir)
	s.sessionFileMu(req.SessionID).Unlock()
	if recErr != nil {
		return SendTributaryMessageResult{}, recErr
	}
	msg, attSums, err := normalizeAttachmentsForTurn(mainRec.Repo, req.Message, req.Attachments)
	if err != nil {
		return SendTributaryMessageResult{}, err
	}
	if len(msg) > MaxSessionMessageBytes {
		return SendTributaryMessageResult{}, appErr("input", "消息内容超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(msg), MaxSessionMessageBytes), "", false)
	}
	if isCompactCommand(msg) {
		return s.sendTributaryCompactTurn(ctx, sessionDir, tribDir, mainRec, msg, attSums, req)
	}

	tribMu := s.sessionFileMu(tributaryRuntimeKey(req.SessionID, req.TributaryID))
	tribMu.Lock()
	trib, tErr := loadTributaryRecord(tribDir)
	if tErr != nil {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, tErr
	}
	if trib.Status == "running" || s.sessions.Status(tributaryRuntimeKey(req.SessionID, req.TributaryID)).State == executor.SessionBusy {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, appErr("input", "当前支流正在执行", "", "", true)
	}
	if dErr := s.checkDispatchAllowed(tribDir); dErr != nil {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, dErr
	}
	prof, err := s.validateRoleProfile(trib.WorkerProfile, workflow.RoleBuilder)
	if err != nil {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, err
	}

	parentSHA := trib.LatestCommitSHA
	if parentSHA == "" {
		parentSHA = trib.BaseSHA
	}
	wtOutDir := filepath.Join(tribDir, "worktree")
	wsSess, err := s.workspaces.Open(ctx, wtOutDir, parentSHA, trib.TurnCount+1)
	if err != nil {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, appErr("git", "打开支流隔离 Worktree 失败", err.Error(), wtOutDir, false)
	}

	userMsg := SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
		Kind:        "chat",
		Content:     msg,
		Attachments: attSums,
		CreatedAt:   s.now(),
	}
	trib.Status = "running"
	trib.UpdatedAt = s.now()
	appendErr := appendSessionMessage(tribDir, userMsg)
	var saveErr error
	if appendErr == nil {
		trib.MessageCount++
		saveErr = saveTributaryRecord(tribDir, trib)
	}
	tribMu.Unlock()
	if appendErr != nil {
		return SendTributaryMessageResult{}, appendErr
	}
	if saveErr != nil {
		return SendTributaryMessageResult{}, saveErr
	}

	assistantMsg, _, verifyCard, finishPlan, outErr := s.executeTributaryTurn(
		ctx, mainRec, &trib, tribDir, wsSess, parentSHA,
		prof, msg, req.VerifyCommand, req.SkipAutoVerify, req.OnDelta, req.Attachments,
	)
	if finishPlan.skipped {
		return s.finalizeSendTributarySkipped(req, trib, tribDir, tribMu, userMsg, outErr)
	}

	tribMu.Lock()
	current, loadRecErr := loadTributaryRecord(tribDir)
	if loadRecErr != nil {
		tribMu.Unlock()
		return SendTributaryMessageResult{}, loadRecErr
	}
	trib.Absorbed = current.Absorbed
	_ = appendSessionMessage(tribDir, assistantMsg)
	if verifyCard != nil {
		_ = appendSessionMessage(tribDir, SessionMessage{
			ID:           newMessageID(),
			Sender:       "assistant",
			Kind:         "verify_result",
			VerifyResult: verifyCard,
			Status:       "completed",
			CreatedAt:    s.now(),
		})
	}
	allMsgs, loadErr := s.loadSessionMessages(tribDir)
	if loadErr != nil {
		allMsgs = []SessionMessage{userMsg, assistantMsg}
	}
	trib.MessageCount = len(allMsgs)
	trib.TurnCount++
	trib.UpdatedAt = s.now()
	saveTribErr := saveTributaryRecord(tribDir, trib)
	tribMu.Unlock()
	if saveTribErr == nil {
		s.finishTributaryAttempt(ctx, tribDir, &finishPlan.cp, finishPlan.candidateSHA, finishPlan.candidateSource, finishPlan.status)
	}
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)

	view := TributaryView{
		Tributary:     trib,
		Messages:      allMsgs,
		RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(req.SessionID, req.TributaryID)),
	}
	return SendTributaryMessageResult{View: view, User: userMsg, Message: assistantMsg}, outErr
}

// CancelTributaryTurn 取消指定支流当前正在进行的 Worker 轮次。
func (s *Service) CancelTributaryTurn(sessionID, tribID string) bool {
	if !validSessionID(strings.TrimSpace(sessionID)) || !validSessionID(strings.TrimSpace(tribID)) {
		return false
	}
	return s.sessions.Cancel(tributaryRuntimeKey(sessionID, tribID))
}
