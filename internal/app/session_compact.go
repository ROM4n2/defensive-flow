package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// compactCommandsWait 为冷启动 ACP 会话等待异步 available_commands_update 的有界窗口。
var compactCommandsWait = 2 * time.Second

// CompactSessionLaneRequest 描述显式触发主河道或指定支流原生 /compact 的请求。
type CompactSessionLaneRequest struct {
	SessionID       string `json:"session_id"`
	LaneID          string `json:"lane_id,omitempty"` // "" 或 "main" 表示主河道，否则为支流 ID
	Message         string `json:"message,omitempty"` // 默认 "/compact"
	OverrideProfile string `json:"override_profile,omitempty"`
}

// CompactSessionLaneResult 返回结构化的压缩终态与权威状态保持标志。
type CompactSessionLaneResult struct {
	Compaction workflow.CompactionResult `json:"compaction"`
	Message    *SessionMessage           `json:"message,omitempty"`
}

func isCompactCommand(msg string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(msg))
	return trimmed == "/compact" || strings.HasPrefix(trimmed, "/compact ")
}

func hasSlashCommand(cmds []workflow.SlashCommand, name string) bool {
	want := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "/")
	for _, c := range cmds {
		if strings.TrimPrefix(strings.ToLower(strings.TrimSpace(c.Name)), "/") == want {
			return true
		}
	}
	return false
}

// CompactSessionLane 提供不新建 Attempt、不破坏权威状态的结构化 /compact 入口。
func (s *Service) CompactSessionLane(ctx context.Context, req CompactSessionLaneRequest) (CompactSessionLaneResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "/compact"
	}
	if !isCompactCommand(msg) {
		return CompactSessionLaneResult{}, appErr("input", "压缩指令必须为 /compact", msg, "", false)
	}
	lane := normalizeLaneID(req.LaneID)
	if lane == "main" {
		res, err := s.SendSessionMessage(ctx, SendSessionMessageRequest{
			SessionID:       req.SessionID,
			Message:         msg,
			OverrideProfile: req.OverrideProfile,
		})
		out := CompactSessionLaneResult{
			Compaction: workflow.CompactionResult{
				Outcome:                     workflow.CompactionOutcomeUnsupported,
				LaneID:                      "main",
				AuthoritativeStatePreserved: true,
			},
		}
		if res.Message.Compaction != nil {
			out.Compaction = *res.Message.Compaction
			cp := res.Message
			out.Message = &cp
		} else if err != nil {
			out.Compaction.Reason = err.Error()
		}
		return out, err
	}
	res, err := s.SendTributaryMessage(ctx, SendTributaryMessageRequest{
		SessionID:   req.SessionID,
		TributaryID: lane,
		Message:     msg,
	})
	out := CompactSessionLaneResult{
		Compaction: workflow.CompactionResult{
			Outcome:                     workflow.CompactionOutcomeUnsupported,
			LaneID:                      lane,
			AuthoritativeStatePreserved: true,
		},
	}
	if res.Message.Compaction != nil {
		out.Compaction = *res.Message.Compaction
		cp := res.Message
		out.Message = &cp
	} else if err != nil {
		out.Compaction.Reason = err.Error()
	}
	return out, err
}

func (s *Service) checkCompactSupported(
	ctx context.Context,
	sessionID, laneID, profileOverride string,
	prof executor.AgentProfile,
) (supported bool, reason string, guardErr error) {
	if prof.Protocol != executor.ProtocolACP && prof.Driver != "acp" {
		return false, "当前执行器为 CLI 通道，不支持 ACP 原生 /compact", nil
	}
	lane := normalizeLaneID(laneID)
	snap := s.GetSessionControls(sessionID, lane)
	needWarm := !snap.Connected || (profileOverride != "" && snap.ProfileID != "" && snap.ProfileID != profileOverride)
	var (
		subCh <-chan workflow.SessionControlsSnapshot
		unsub func()
	)
	if needWarm || len(snap.Commands) == 0 {
		subCh, unsub = s.SubscribeSessionControls(sessionID, lane)
		defer unsub()
	}
	if needWarm {
		warmed, err := s.WarmSessionControls(ctx, sessionID, lane, profileOverride)
		if err != nil {
			var ae *AppError
			if errors.As(err, &ae) && (ae.Code == "guard_paused" || ae.Code == "incompatible_schema" || ae.Code == "corrupt_record" || ae.Code == "unsupported_strict_guard" || ae.Code == "guard_init_failed") {
				return false, "", err
			}
			return false, "无法建立 ACP 会话以核验 /compact 能力: " + err.Error(), nil
		}
		snap = warmed
	}
	if snap.Connected && len(snap.Commands) == 0 && subCh != nil {
		// 多数 ACP 实现（如 codex-acp/opencode-acp）在 NewSession 返回后才异步推送 available_commands_update。
		snap = s.GetSessionControls(sessionID, lane)
		if len(snap.Commands) == 0 && compactCommandsWait > 0 {
			timer := time.NewTimer(compactCommandsWait)
			defer timer.Stop()
			for len(snap.Commands) == 0 {
				select {
				case next, ok := <-subCh:
					if !ok {
						timer.Stop()
						goto doneWait
					}
					if profileOverride == "" || next.ProfileID == "" || next.ProfileID == profileOverride {
						snap = next
					}
				case <-timer.C:
					snap = s.GetSessionControls(sessionID, lane)
					goto doneWait
				case <-ctx.Done():
					goto doneWait
				}
			}
		}
	}
doneWait:
	if !hasSlashCommand(snap.Commands, "compact") {
		return false, "当前 ACP 执行器未声明 /compact 能力", nil
	}
	return true, "", nil
}

func classifyCompactionOutcome(
	ctxErr, invErr error,
	res executor.InvokeResult,
	drifted bool,
	laneID string,
	driftReason string,
) workflow.CompactionResult {
	out := workflow.CompactionResult{
		LaneID:                      laneID,
		ProviderSessionID:           res.SessionID,
		DeniedWrites:                res.DeniedRequests,
		WorktreeDrifted:             drifted,
		AuthoritativeStatePreserved: !drifted,
	}
	if res.Compaction != nil {
		out.CompactionID = res.Compaction.CompactionID
		out.ProtocolStatus = res.Compaction.Status
		out.Summary = res.Compaction.Summary
	}

	if drifted {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = driftReason
		return out
	}
	if ctxErr != nil || errors.Is(invErr, executor.ErrACPCancelled) || errors.Is(invErr, context.Canceled) || errors.Is(invErr, context.DeadlineExceeded) ||
		(res.Compaction != nil && res.Compaction.Status == workflow.CompactionStatusCancelled) {
		out.Outcome = workflow.CompactionOutcomeCancelled
		out.Reason = "压缩已取消"
		if res.Compaction != nil && res.Compaction.Error != "" {
			out.Reason = res.Compaction.Error
		}
		return out
	}
	if errors.Is(invErr, executor.ErrACPRefusal) || isStrictGuardError(invErr) {
		out.Outcome = workflow.CompactionOutcomeRefused
		out.Reason = invErr.Error()
		return out
	}
	if invErr != nil {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = invErr.Error()
		return out
	}
	if res.Compaction == nil {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "Agent 返回 end_turn 但未上报 compaction_update 终态"
		return out
	}
	if res.Compaction.ClosedByHost {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "压缩回合结束时仍处于 in_progress，已由宿主兜底关闭"
		return out
	}
	switch res.Compaction.Status {
	case workflow.CompactionStatusCompleted:
		out.Outcome = workflow.CompactionOutcomeCompleted
		return out
	case workflow.CompactionStatusFailed:
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		if res.Compaction.Error != "" {
			out.Reason = res.Compaction.Error
		} else {
			out.Reason = "Agent 上报压缩失败"
		}
		return out
	default:
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "Agent 上报未知压缩状态: " + res.Compaction.Status
		return out
	}
}

func compactionResultError(res workflow.CompactionResult, invErr error) *AppError {
	switch res.Outcome {
	case workflow.CompactionOutcomeCompleted:
		return nil
	case workflow.CompactionOutcomeUnsupported:
		return appErr("unsupported_compaction", "当前执行器不支持原生 /compact", res.Reason, "", false)
	case workflow.CompactionOutcomeRefused:
		return appErr("compaction_refused", "上下文压缩被拒绝", res.Reason, "", false)
	case workflow.CompactionOutcomeCancelled:
		return appErr("cancelled", "上下文压缩已取消", res.Reason, "", false)
	default:
		detail := res.Reason
		if detail == "" && invErr != nil {
			detail = invErr.Error()
		}
		return appErr("compaction_unverifiable", "上下文压缩结果不可验证", detail, "", false)
	}
}

func compactionMessageStatus(o workflow.CompactionOutcome) string {
	switch o {
	case workflow.CompactionOutcomeCompleted:
		return "completed"
	case workflow.CompactionOutcomeCancelled:
		return "cancelled"
	default:
		return "error"
	}
}

func compactionMessageContent(res workflow.CompactionResult) string {
	switch res.Outcome {
	case workflow.CompactionOutcomeCompleted:
		if strings.TrimSpace(res.Summary) != "" {
			return "上下文压缩已完成。\n\n" + res.Summary
		}
		return "上下文压缩已完成。"
	case workflow.CompactionOutcomeUnsupported:
		return "当前执行器不支持原生 /compact：" + res.Reason
	case workflow.CompactionOutcomeRefused:
		return "上下文压缩被拒绝：" + res.Reason
	case workflow.CompactionOutcomeCancelled:
		return "上下文压缩已取消。"
	default:
		return "上下文压缩结果不可验证：" + res.Reason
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
		compRes := workflow.CompactionResult{
			Outcome:                     workflow.CompactionOutcomeUnsupported,
			LaneID:                      "main",
			Reason:                      unsupportedReason,
			AuthoritativeStatePreserved: true,
		}
		outErr := compactionResultError(compRes, nil)
		view, _ := s.InspectSession(rec.ID)
		return SendSessionMessageResult{
			View: view,
			Message: SessionMessage{
				ID:         newMessageID(),
				Sender:     "assistant",
				Kind:       "compaction",
				ProfileID:  prof.ID,
				Content:    compactionMessageContent(compRes),
				Compaction: &compRes,
				Status:     "error",
				Error:      outErr.Error(),
				CreatedAt:  s.now(),
			},
		}, outErr
	}

	userMsg := SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
		Kind:        "compaction",
		Content:     msg,
		Attachments: attSums,
		CreatedAt:   s.now(),
	}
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
	mainPerm := s.mainRiverPermission()
	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, rec.Repo)
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey: rec.ID,
		Role:       workflow.RolePlanner,
		Profile:    prof,
		WorkDir:    rec.Repo,
		Permission: mainPerm,
		Prompt:     msg,
		ResumeID:   resumeID,
		DenyWrites: true,
	})
	afterDirty := snapshotWorkingTree(context.WithoutCancel(ctx), s.workspaces, rec.Repo)
	unexpectedDirty := diffWorkingTreeSnapshots(beforeDirty, afterDirty)
	drifted := len(unexpectedDirty) > 0
	driftReason := ""
	if drifted {
		driftReason = "压缩期间检测到主工作区出现未预期改动: " + strings.Join(unexpectedDirty, ", ")
	}

	compRes := classifyCompactionOutcome(ctx.Err(), invErr, res, drifted, "main", driftReason)
	outErr := compactionResultError(compRes, invErr)
	errText := ""
	if outErr != nil {
		errText = outErr.Error()
	}
	assistantMsg := SessionMessage{
		ID:                   newMessageID(),
		Sender:               "assistant",
		Kind:                 "compaction",
		ProfileID:            prof.ID,
		Content:              compactionMessageContent(compRes),
		Compaction:           &compRes,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               compactionMessageStatus(compRes.Outcome),
		Error:                errText,
		CreatedAt:            s.now(),
	}

	mu.Lock()
	_ = appendSessionMessage(sessionDir, assistantMsg)
	latestMsgs, loadErr := loadSessionMessages(sessionDir)
	if loadErr != nil {
		latestMsgs = []SessionMessage{userMsg, assistantMsg}
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	if res.SessionID != "" {
		latestRec.ProviderSessionID = res.SessionID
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
	if trib.Status == "running" {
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
		compRes := workflow.CompactionResult{
			Outcome:                     workflow.CompactionOutcomeUnsupported,
			LaneID:                      trib.ID,
			Reason:                      unsupportedReason,
			AuthoritativeStatePreserved: true,
		}
		outErr := compactionResultError(compRes, nil)
		view, _ := s.InspectTributary(mainRec.ID, trib.ID)
		return SendTributaryMessageResult{
			View: view,
			Message: SessionMessage{
				ID:         newMessageID(),
				Sender:     "assistant",
				Kind:       "compaction",
				ProfileID:  prof.ID,
				Content:    compactionMessageContent(compRes),
				Compaction: &compRes,
				Status:     "error",
				Error:      outErr.Error(),
				CreatedAt:  s.now(),
			},
		}, outErr
	}

	workDir := strings.TrimSpace(trib.WorktreePath)
	if workDir == "" {
		workDir = mainRec.Repo
	}
	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, workDir)
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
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
	})
	afterDirty := snapshotWorkingTree(context.WithoutCancel(ctx), s.workspaces, workDir)
	unexpectedDirty := diffWorkingTreeSnapshots(beforeDirty, afterDirty)
	drifted := len(unexpectedDirty) > 0
	driftReason := ""
	if drifted {
		driftReason = "压缩期间检测到支流工作树出现带外改动（未提交）: " + strings.Join(unexpectedDirty, ", ")
	}

	compRes := classifyCompactionOutcome(ctx.Err(), invErr, res, drifted, trib.ID, driftReason)
	outErr := compactionResultError(compRes, invErr)
	errText := ""
	if outErr != nil {
		errText = outErr.Error()
	}

	userMsg := SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
		Kind:        "compaction",
		Content:     msg,
		Attachments: attSums,
		CreatedAt:   s.now(),
	}
	assistantMsg := SessionMessage{
		ID:                   newMessageID(),
		Sender:               "assistant",
		Kind:                 "compaction",
		ProfileID:            prof.ID,
		Content:              compactionMessageContent(compRes),
		Compaction:           &compRes,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               compactionMessageStatus(compRes.Outcome),
		Error:                errText,
		CreatedAt:            s.now(),
	}

	// 支流压缩严禁覆写 AttemptID、checkpoint.json、ApprovalBindings、LatestCommitSHA、NoEdit、TurnCount、ConfluenceTier 或 Verify*。
	tribMu.Lock()
	_ = appendSessionMessage(tribDir, userMsg)
	_ = appendSessionMessage(tribDir, assistantMsg)
	current, loadRecErr := loadTributaryRecord(tribDir)
	if loadRecErr == nil {
		trib = current
	}
	allMsgs, loadErr := loadSessionMessages(tribDir)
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
