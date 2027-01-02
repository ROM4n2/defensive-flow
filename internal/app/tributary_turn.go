package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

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
		Attachments:  workflow.ClonePromptAttachments(attachments),
		OnEvent:      onEvent,
		OnControls:   s.controlsCallback(mainRec.ID, trib.ID),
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
	s.emitHook(ctx, HookPayload{Event: HookTributaryCompleted, SessionID: mainRec.ID, TributaryID: trib.ID, Repo: mainRec.Repo, CommitSHA: card.CommitSHA, Meta: map[string]string{"status": status, "tier": trib.ConfluenceTier}})
	return msg, card, verifyCard, finishPlan, outErr
}
