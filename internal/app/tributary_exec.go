package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func (s *Service) appendConfluenceToMain(sessionID, sessionDir string, msg SessionMessage) (SessionView, error) {
	mu := s.sessionFileMu(sessionID)
	mu.Lock()
	defer mu.Unlock()
	if err := appendSessionMessage(sessionDir, msg); err != nil {
		return SessionView{}, err
	}
	allMsgs, err := loadSessionMessages(sessionDir)
	if err != nil {
		return SessionView{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return SessionView{}, err
	}
	rec.MessageCount = len(allMsgs)
	rec.UpdatedAt = s.now()
	if err := saveSessionRecord(sessionDir, rec); err != nil {
		return SessionView{}, err
	}
	return SessionView{
		Session:       rec,
		Messages:      allMsgs,
		Tributaries:   s.listTributarySummaries(sessionID),
		RuntimeStatus: s.sessions.Status(sessionID),
	}, nil
}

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

	tribID := newTributaryID()
	tribDir := filepath.Join(sessionDir, tributariesDirName, tribID)
	wtOutDir := filepath.Join(tribDir, "worktree")
	if err := os.MkdirAll(wtOutDir, 0o700); err != nil {
		return StartTributaryResult{}, appErr("git", "创建支流 Worktree 目录失败", err.Error(), wtOutDir, false)
	}
	task := workflow.Task{
		BaseSHA:    repoInfo.HeadSHA,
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
		BaseSHA:        repoInfo.HeadSHA,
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
		ctx, mainRec, &trib, tribDir, wsSess, repoInfo.HeadSHA,
		prof, buildTributaryWorkerPrompt(brief), req.VerifyCommand, req.SkipAutoVerify, req.OnDelta, nil,
	)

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
	allTribMsgs, loadErr := loadSessionMessages(tribDir)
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

type attemptFinishPlan struct {
	cp              workflow.AttemptCheckpoint
	candidateSHA    string
	candidateSource workflow.CandidateSource
	status          workflow.AttemptStatus
}

func (s *Service) executeTributaryTurn(
	ctx context.Context,
	mainRec SessionRecord,
	trib *TributaryRecord,
	tribDir string,
	wsSess workspace.Session,
	parentSHA string,
	prof executor.AgentProfile,
	prompt string,
	verifyCmd []string,
	skipAutoVerify bool,
	onDelta SessionDeltaSink,
	attachments []workflow.PromptAttachment,
) (SessionMessage, WorkerDispatchCard, *SessionVerifyCard, attemptFinishPlan, error) {
	assistantID := newMessageID()
	var (
		thinkingBuf   strings.Builder
		textBuf       strings.Builder
		tools         []SessionToolEvent
		thinkingStart time.Time
		thinkingMs    int64
	)
	emitDelta := func(kind, delta, title, summary, detail, path, status string) {
		if onDelta == nil {
			return
		}
		onDelta(SessionDeltaEvent{
			SessionID: mainRec.ID,
			LaneID:    trib.ID,
			MessageID: assistantID,
			Kind:      kind,
			Delta:     delta,
			Title:     title,
			Summary:   summary,
			Detail:    detail,
			Path:      path,
			Status:    status,
			ProfileID: prof.ID,
			Timestamp: s.now(),
		})
	}
	onEvent := func(ev executor.StreamEvent) {
		switch ev.Kind {
		case executor.StreamThinking:
			if thinkingStart.IsZero() {
				thinkingStart = time.Now()
			}
			chunk := ev.Detail
			if chunk == "" {
				chunk = ev.Summary
			}
			thinkingBuf.WriteString(chunk)
			thinkingMs = time.Since(thinkingStart).Milliseconds()
			emitDelta("thinking", chunk, ev.Title, ev.Summary, "", ev.Path, ev.Status)
		case executor.StreamTextDelta:
			chunk := ev.Detail
			if chunk == "" {
				chunk = ev.Summary
			}
			textBuf.WriteString(chunk)
			emitDelta("text_delta", chunk, ev.Title, ev.Summary, "", ev.Path, ev.Status)
		case executor.StreamToolCall, executor.StreamToolResult, executor.StreamCommandOutput, executor.StreamFileChange, executor.StreamPermissionDenied:
			tools = append(tools, SessionToolEvent{
				Kind:    string(ev.Kind),
				Title:   ev.Title,
				Summary: ev.Summary,
				Detail:  ev.Detail,
				Path:    ev.Path,
				Status:  ev.Status,
			})
			emitDelta(string(ev.Kind), "", ev.Title, ev.Summary, ev.Detail, ev.Path, ev.Status)
		}
	}

	cp, guardCfg, allowedScope, cpErr := s.beginTributaryTurnGuarded(ctx, tribDir, mainRec, trib, wsSess, parentSHA)
	if cpErr != nil {
		return SessionMessage{}, WorkerDispatchCard{}, nil, attemptFinishPlan{}, cpErr
	}
	s.publishSessionDelta(mainRec.ID, trib.ID, workflow.StateDeltaTributaryChanged)

	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey:   tributaryRuntimeKey(mainRec.ID, trib.ID),
		TributaryID:  trib.ID,
		AttemptID:    cp.AttemptID,
		Role:         workflow.RoleBuilder,
		Profile:      prof,
		WorkDir:      wsSess.BuilderDir(),
		Permission:   executor.PermWorktreeWrite,
		AllowedScope: allowedScope,
		Guard:        guardCfg,
		Prompt:       prompt,
		Attachments: workflow.ClonePromptAttachments(attachments),
		OnEvent:     onEvent,
		OnControls:  s.controlsCallback(mainRec.ID, trib.ID),
		OnLifecycle: func(ev workflow.LifecycleEvent) {
			s.RecordTributaryLifecycle(mainRec.ID, trib.ID, ev)
		},
	})

	card := WorkerDispatchCard{
		ProfileID:   prof.ID,
		Brief:       trib.Brief,
		WorktreeDir: wsSess.BuilderDir(),
		BaseSHA:     trib.BaseSHA,
	}

	finalText := strings.TrimSpace(res.Text)
	if finalText == "" {
		finalText = strings.TrimSpace(textBuf.String())
	}
	status := "completed"
	errText := ""
	var outErr error
	var verifyCard *SessionVerifyCard

	finalAttemptStatus := workflow.AttemptStatusCompleted
	var finalCandSrc workflow.CandidateSource
	if invErr != nil {
		if ctx.Err() != nil {
			status = "cancelled"
			errText = "支流任务已取消"
			trib.Status = "cancelled"
			finalAttemptStatus = workflow.AttemptStatusCancelled
			emitDelta("done", "", "", "已取消", "", "", "cancelled")
		} else {
			status = "error"
			errText = invErr.Error()
			card.Error = errText
			trib.Status = "error"
			finalAttemptStatus = workflow.AttemptStatusFailed
			outErr = s.mapTributaryExecErr(ctx, invErr)
			emitDelta("error", "", "支流 Worker 执行失败", errText, "", "", "error")
		}
	} else {
		commitMsg := workspace.FormatCommitMessageWithTrailers(
			"dfs-flow("+trib.ID+"): "+clipTitleRunes(trib.Title, 64),
			[]workspace.CommitTrailer{
				{Key: workspace.TrailerTributaryID, Value: trib.ID},
				{Key: workspace.TrailerAttemptID, Value: cp.AttemptID},
			},
		)
		commitCtx, cancelCommit := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		commitSHA, cErr := wsSess.Commit(commitCtx, parentSHA, commitMsg)
		cancelCommit()
		switch {
		case errors.Is(cErr, workspace.ErrNoEdit):
			card.NoEdit = true
			trib.NoEdit = true
		case cErr != nil:
			card.Error = cErr.Error()
			errText = cErr.Error()
			finalAttemptStatus = workflow.AttemptStatusFailed
		default:
			trib.NoEdit = false
			finalCandSrc = workflow.CandidateSourceFlowCommit
			if commitSHA != trib.LatestCommitSHA {
				clearTributaryVerification(trib)
			}
			trib.LatestCommitSHA = commitSHA
			card.CommitSHA = commitSHA
			diffCtx, cancelDiff := context.WithTimeout(context.WithoutCancel(ctx), s.diffTimeout)
			diffRes, dErr := s.workspaces.ReadCommitDiff(diffCtx, mainRec.Repo, trib.BaseSHA, commitSHA, workspace.DiffOptions{})
			cancelDiff()
			if dErr == nil {
				card.Files = diffRes.Files
				card.Patch = diffRes.Patch
				card.Truncated = diffRes.Truncated
				trib.ChangedFilesCount = len(diffRes.Files)
			}
		}
		if sugg := extractSystemicSuggestion(finalText); sugg != "" {
			trib.SystemicSuggestion = sugg
		}
		if !skipAutoVerify && !card.NoEdit && errText == "" {
			vCard := s.autoVerifyTributaryTurn(ctx, mainRec, trib, tribDir, verifyCmd)
			if vCard != nil {
				verifyCard = vCard
				applyTributaryVerification(trib, vCard)
			}
		}
		trib.Summary = truncateUTF8(finalText, 400)
		tier, reason := classifyTributaryTier(*trib, verifyCard, errText)
		trib.ConfluenceTier = tier
		trib.TierReason = reason
		if tier == TierL1 || tier == TierL2 {
			trib.Status = "needs_attention"
		} else {
			trib.Status = "completed"
		}
		emitDelta("done", "", "", "", "", "", "completed")
	}

	if invErr != nil {
		trib.Summary = truncateUTF8(finalText, 400)
		tier, reason := classifyTributaryTier(*trib, verifyCard, errText)
		trib.ConfluenceTier = tier
		trib.TierReason = reason
	}

	finishPlan := attemptFinishPlan{
		cp:              cp,
		candidateSHA:    card.CommitSHA,
		candidateSource: finalCandSrc,
		status:          finalAttemptStatus,
	}
	refreshTributaryAcceptance(tribDir, trib)
	msg := SessionMessage{
		ID:           assistantID,
		Sender:       "assistant",
		Kind:         "worker_dispatch",
		ProfileID:    prof.ID,
		Content:      finalText,
		Thinking:     thinkingBuf.String(),
		ThinkingMs:   thinkingMs,
		Tools:        tools,
		WorkerResult: &card,
		Status:       status,
		Error:        errText,
		CreatedAt:    s.now(),
	}
	return msg, card, verifyCard, finishPlan, outErr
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
	msgs, err := loadSessionMessages(tribDir)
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
	if trib.Status == "running" {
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
	allMsgs, loadErr := loadSessionMessages(tribDir)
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

// RunTributaryVerify 在独立候选 Worktree 中按需运行测试/验证命令并更新分级状态。
func (s *Service) RunTributaryVerify(ctx context.Context, req RunTributaryVerifyRequest) (RunTributaryVerifyResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return RunTributaryVerifyResult{}, err
	}
	tribDir, err := s.tributaryDirPath(req.SessionID, req.TributaryID)
	if err != nil {
		return RunTributaryVerifyResult{}, err
	}
	s.sessionFileMu(req.SessionID).Lock()
	mainRec, recErr := loadSessionRecord(sessionDir)
	s.sessionFileMu(req.SessionID).Unlock()
	if recErr != nil {
		return RunTributaryVerifyResult{}, recErr
	}

	key := tributaryRuntimeKey(req.SessionID, req.TributaryID)
	// 同一支流不同时启动两次手动验证；不占用元数据锁，允许 Worker 继续推进。
	verifyMu := s.sessionFileMu(key + ":verify")
	if !verifyMu.TryLock() {
		return RunTributaryVerifyResult{}, appErr("input", "当前支流已在验证中", "", "", true)
	}
	defer verifyMu.Unlock()
	tribMu := s.sessionFileMu(key)
	tribMu.Lock()
	trib, tErr := loadTributaryRecord(tribDir)
	tribMu.Unlock()
	if tErr != nil {
		return RunTributaryVerifyResult{}, tErr
	}
	if strings.TrimSpace(trib.WorktreePath) == "" {
		return RunTributaryVerifyResult{}, appErr("input", "当前支流尚未绑定隔离 Worktree", "", "", false)
	}
	if trib.Status == "running" || trib.LatestCommitSHA == "" {
		return RunTributaryVerifyResult{}, appErr("input", "当前支流尚无可验证的已提交候选", "", "", true)
	}

	vCard, _ := s.runTributaryVerifyCommand(ctx, mainRec.Repo, trib.LatestCommitSHA, req.Command)
	if vCard == nil {
		return RunTributaryVerifyResult{}, appErr("input", "未探测到默认验证命令，请显式指定命令", "", mainRec.Repo, false)
	}

	tribMu.Lock()
	// 验证期间 Worker 可能已开始下一轮；旧结果只能追加为历史，不得覆盖当前记录。
	current, err := loadTributaryRecord(tribDir)
	if err != nil {
		tribMu.Unlock()
		return RunTributaryVerifyResult{}, err
	}
	vCard.Stale = current.LatestCommitSHA != trib.LatestCommitSHA ||
		current.TurnCount != trib.TurnCount || current.Status == "running" ||
		vCard.CommitSHA != current.LatestCommitSHA
	trib = current
	msg := SessionMessage{
		ID:           newMessageID(),
		Sender:       "assistant",
		Kind:         "verify_result",
		VerifyResult: vCard,
		Status:       "completed",
		CreatedAt:    s.now(),
	}
	if !vCard.Stale {
		applyTributaryVerification(&trib, vCard)
		tier, reason := classifyTributaryTier(trib, vCard, "")
		trib.ConfluenceTier = tier
		trib.TierReason = reason
		if tier == TierL1 || tier == TierL2 {
			trib.Status = "needs_attention"
		} else {
			trib.Status = "completed"
		}
	}
	if err := appendSessionMessage(tribDir, msg); err != nil {
		tribMu.Unlock()
		return RunTributaryVerifyResult{}, err
	}
	allMsgs, err := loadSessionMessages(tribDir)
	if err != nil {
		tribMu.Unlock()
		return RunTributaryVerifyResult{}, err
	}
	trib.MessageCount = len(allMsgs)
	trib.UpdatedAt = s.now()
	if err := saveTributaryRecord(tribDir, trib); err != nil {
		tribMu.Unlock()
		return RunTributaryVerifyResult{}, err
	}
	tribMu.Unlock()
	s.publishSessionDelta(req.SessionID, req.TributaryID, workflow.StateDeltaTributaryChanged)
	view := TributaryView{
		Tributary:     trib,
		Messages:      allMsgs,
		RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(req.SessionID, req.TributaryID)),
	}
	return RunTributaryVerifyResult{View: view, Message: msg, Card: *vCard}, nil
}

// AbsorbTributaryToMain 将支流结论显式标记为已汇入主线，并返回供协调者吸收的精简摘要。
func (s *Service) AbsorbTributaryToMain(sessionID, tribID string) (AbsorbTributaryResult, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return AbsorbTributaryResult{}, err
	}
	tribDir, err := s.tributaryDirPath(sessionID, tribID)
	if err != nil {
		return AbsorbTributaryResult{}, err
	}

	// 验收进行中（包括清理阶段）即使存在旧的通过表也不得汇流。
	// 先取得与验收及人工确认共享的锁，再读取权威状态。
	release, _, lockErr := s.acquireAcceptanceVerifyLock(context.Background(), sessionID, tribID, tribDir, "try")
	if lockErr != nil {
		return AbsorbTributaryResult{}, lockErr
	}
	defer release()

	tribMu := s.sessionFileMu(tributaryRuntimeKey(sessionID, tribID))
	tribMu.Lock()
	trib, err := loadTributaryRecord(tribDir)
	if err != nil {
		tribMu.Unlock()
		return AbsorbTributaryResult{}, err
	}
	if gateErr := enforceAbsorbAcceptanceGate(tribDir, &trib); gateErr != nil {
		tribMu.Unlock()
		return AbsorbTributaryResult{}, gateErr
	}
	trib.Absorbed = true
	trib.UpdatedAt = s.now()
	if err := saveTributaryRecord(tribDir, trib); err != nil {
		tribMu.Unlock()
		return AbsorbTributaryResult{}, err
	}
	tribMsgs, _ := loadSessionMessages(tribDir)
	tribMu.Unlock()

	summary := formatTributaryConfluenceSummary(trib)
	mainMu := s.sessionFileMu(sessionID)
	mainMu.Lock()
	mainMsgs, _ := loadSessionMessages(sessionDir)
	updated := false
	for i := range mainMsgs {
		if mainMsgs[i].Confluence != nil && mainMsgs[i].Confluence.TributaryID == trib.ID && !mainMsgs[i].Confluence.Absorbed {
			mainMsgs[i].Confluence.Absorbed = true
			updated = true
		}
	}
	if updated {
		var buf bytes.Buffer
		for _, m := range mainMsgs {
			if b, mErr := json.Marshal(m); mErr == nil {
				buf.Write(b)
				buf.WriteByte('\n')
			}
		}
		_ = os.WriteFile(filepath.Join(sessionDir, sessionMessagesFileName), buf.Bytes(), 0o600)
	}
	mainRec, err := loadSessionRecord(sessionDir)
	if err == nil {
		mainRec.MessageCount = len(mainMsgs)
		mainRec.UpdatedAt = s.now()
		_ = saveSessionRecord(sessionDir, mainRec)
	}
	mainMu.Unlock()
	if err != nil {
		return AbsorbTributaryResult{}, err
	}
	s.publishSessionDelta(sessionID, tribID, workflow.StateDeltaTributaryChanged)

	return AbsorbTributaryResult{
		MainView: SessionView{
			Session:       mainRec,
			Messages:      mainMsgs,
			Tributaries:   s.listTributarySummaries(sessionID),
			RuntimeStatus: s.sessions.Status(sessionID),
		},
		View: TributaryView{
			Tributary:     trib,
			Messages:      tribMsgs,
			RuntimeStatus: s.sessions.Status(tributaryRuntimeKey(sessionID, tribID)),
		},
		Summary: summary,
	}, nil
}
