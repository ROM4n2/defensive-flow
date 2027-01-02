package app

import (
	"context"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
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
		_ = writeSessionMessages(sessionDir, mainMsgs)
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
	s.emitHook(context.Background(), HookPayload{Event: HookTributaryMerged, SessionID: sessionID, TributaryID: tribID, Repo: mainRec.Repo, CommitSHA: trib.LatestCommitSHA, Meta: map[string]string{"tier": trib.ConfluenceTier}})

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

// syncConfluenceAcceptance 将支流验收摘要同步到主线汇流卡，保持 L0 展示与权威证据一致。
func (s *Service) syncConfluenceAcceptance(sessionID, tribID string, summary AcceptanceSummary) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return
	}
	mainMu := s.sessionFileMu(sessionID)
	mainMu.Lock()
	defer mainMu.Unlock()
	msgs, err := loadSessionMessages(sessionDir)
	if err != nil {
		return
	}
	updated := false
	for i := range msgs {
		if msgs[i].Confluence == nil || msgs[i].Confluence.TributaryID != tribID {
			continue
		}
		card := *msgs[i].Confluence
		card.Acceptance = &summary
		msgs[i].Confluence = &card
		updated = true
	}
	if !updated {
		return
	}
	_ = writeSessionMessages(sessionDir, msgs)
}
