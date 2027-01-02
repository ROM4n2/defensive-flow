package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (s *Service) resolveCoordinatorProfileID(override string) string {
	if id := strings.TrimSpace(override); id != "" {
		return id
	}
	return s.resolveDefaultRoles(nil).Planner
}

func buildCoordinatorPrompt(rec SessionRecord, history []SessionMessage, userMsg string, runtimeTurns int, switchingProfile bool, mcpAttached bool) string {
	if runtimeTurns > 0 && !switchingProfile {
		return userMsg
	}
	var b strings.Builder
	b.WriteString("你是当前项目的对话式协调者（Coordinator，严格只读讨论与规划态）。请直接、自然地用中文 Markdown 与用户沟通：了解项目现状、分析问题、讨论思路，并在用户需要时给出清晰方案。严禁直接修改文件、提交代码或执行写操作。\n")
	if mcpAttached {
		b.WriteString("严禁直接修改主工作区文件或私自派生隐藏子代理；当用户要求拆分并行任务或同意派发时，请直接调用 MCP 工具 `dispatch_tributary`（该工具仅向宿主提交安全派工提案、不改动主工作区），可用 `list_tributaries` 查看当前支流状态。\n")
	} else {
		b.WriteString("当用户明确要求或同意将任务派发给并行隔离支流（Worktree Worker）实施或调研时，请在回复末尾附加一个或多个 ```dfs-branch 代码块，内容为 JSON 对象（例如：{\"title\":\"简短标题\",\"worker\":\"可选Worker ID\",\"brief\":\"完整、自包含、可直接执行的任务说明\"}）；纯讨论阶段不要输出该代码块。\n")
	}
	if len(history) > 0 {
		start := 0
		if len(history) > 10 {
			start = len(history) - 10
		}
		b.WriteString("\n以下是此前会话摘要（供恢复上下文）：\n")
		for _, m := range history[start:] {
			who := "用户"
			if m.Sender == "assistant" {
				who = "协调者"
			}
			fmt.Fprintf(&b, "- %s: %s\n", who, truncateUTF8(m.Content, 800))
		}
	}
	fmt.Fprintf(&b, "\n用户消息：\n%s\n", userMsg)
	return b.String()
}

// SendSessionMessage 向协调者长会话发送消息并实时流式转发增量事件。
func (s *Service) SendSessionMessage(ctx context.Context, req SendSessionMessageRequest) (SendSessionMessageResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	msg, attSums, err := normalizeAttachmentsForTurn(rec.Repo, req.Message, req.Attachments)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	if len(msg) > MaxSessionMessageBytes {
		return SendSessionMessageResult{}, appErr("input", "消息内容超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(msg), MaxSessionMessageBytes), "", false)
	}
	if isCompactCommand(msg) {
		return s.sendMainCompactTurn(ctx, sessionDir, rec, msg, attSums, req)
	}
	history, err := s.loadSessionMessages(sessionDir)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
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

	var (
		mcpEP      *coordinatorMCPEndpoint
		mcpServers []executor.MCPServerEndpoint
	)
	if prof.Protocol == executor.ProtocolACP || prof.Driver == "acp" {
		if s.coordinatorMCPEnabled() {
			if ep, mErr := s.ensureCoordinatorMCP(rec.ID); mErr == nil {
				mcpEP = ep
				mcpEP.beginTurn()
				mcpServers = append(mcpServers, ep.endpoint())
			} else {
				s.RecordDiagEvent(DiagLogEntry{
					Source:  "mcp",
					Level:   "warn",
					Op:      "ensure_coordinator_mcp",
					OK:      false,
					Code:    "mcp_unavailable",
					Message: "启动协调者临时 MCP 端点失败，已降级为代码块提案模式",
					Detail:  mErr.Error(),
					Meta:    map[string]string{"session_id": rec.ID},
				})
			}
		}
		mcpServers = append(mcpServers, s.resolveSessionExternalMCPs(rec.Repo)...)
	}

	switchingProfile := rec.ProfileID != "" && rec.ProfileID != profileID
	rtStatus := s.sessions.Status(rec.ID)
	prompt := buildCoordinatorPrompt(rec, history, msg, rtStatus.Turns, switchingProfile, mcpEP != nil)
	if refCtx := s.resolveTributaryMentions(rec.ID, msg); refCtx != "" {
		prompt = prompt + "\n\n" + refCtx
	}

	userMsg := SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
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

	assistantID := newMessageID()
	var (
		thinkingBuf   strings.Builder
		textBuf       strings.Builder
		tools         []SessionToolEvent
		toolsOmitted  int
		thinkingStart time.Time
		thinkingMs    int64
	)

	emitDelta := func(kind, delta, title, summary, detail, path, status string) {
		if req.OnDelta == nil {
			return
		}
		req.OnDelta(SessionDeltaEvent{
			SessionID: rec.ID,
			LaneID:    "main",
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
			tools = appendBoundedToolEvent(tools, &toolsOmitted, SessionToolEvent{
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

	resumeID := rec.ProviderSessionID
	if switchingProfile {
		resumeID = ""
	}
	mainPerm := s.mainRiverPermission()
	var prompter executor.PermissionPrompter
	if mainPerm == executor.PermNativeShell && s.permHub != nil {
		prompter = func(pctx context.Context, p workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
			return s.permHub.Request(pctx, rec.ID, "main", p)
		}
	}
	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, rec.Repo)
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey:         rec.ID,
		Role:               workflow.RolePlanner,
		Profile:            prof,
		WorkDir:            rec.Repo,
		Permission:         mainPerm,
		Prompt:             prompt,
		Attachments:        workflow.ClonePromptAttachments(req.Attachments),
		OnEvent:            onEvent,
		OnControls:         s.controlsCallback(rec.ID, "main"),
		PermissionPrompter: prompter,
		ResumeID:           resumeID,
		MCPServers:         mcpServers,
	})
	afterDirty := snapshotWorkingTree(context.WithoutCancel(ctx), s.workspaces, rec.Repo)
	unexpectedDirty := diffWorkingTreeSnapshots(beforeDirty, afterDirty)

	finalText := strings.TrimSpace(res.Text)
	if finalText == "" {
		finalText = strings.TrimSpace(textBuf.String())
	}
	status := "completed"
	errText := ""
	var outErr error
	if invErr != nil {
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			status = "error"
			errText = "协调者执行超时"
			code := classifyStepErr(ctx, invErr, "timeout")
			outErr = appErr(code, errText, invErr.Error(), "", true)
			emitDelta("error", "", errText, errText, "", "", "error")
		case errors.Is(ctx.Err(), context.Canceled):
			status = "cancelled"
			errText = "本轮已取消"
			emitDelta("done", "", "", "已取消", "", "", "cancelled")
		default:
			status = "error"
			errText = invErr.Error()
			code := classifyStepErr(ctx, invErr, "executor")
			outErr = appErr(code, "协调者回复失败", invErr.Error(), "", true)
			emitDelta("error", "", "协调者回复失败", errText, "", "", "error")
		}
	} else {
		emitDelta("done", "", "", "", "", "", "completed")
	}

	var mcpProposals []BranchProposal
	if mcpEP != nil {
		mcpProposals = mcpEP.drainProposals()
	}
	cleanText, fenceProposals := ParseBranchProposals(finalText)
	proposals := mergeBranchProposals(mcpProposals, fenceProposals)
	if cleanText == "" && len(proposals) > 0 {
		cleanText = "已生成并行支流派发方案。"
	}
	assistantMsg := boundSessionMessageForStorage(SessionMessage{
		ID:                   assistantID,
		Sender:               "assistant",
		ProfileID:            prof.ID,
		Content:              cleanText,
		Thinking:             thinkingBuf.String(),
		ThinkingMs:           thinkingMs,
		Tools:                tools,
		BranchProposals:      proposals,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               status,
		Error:                errText,
		CreatedAt:            s.now(),
	})
	// 即使本轮被取消，也使用同步文件写入保存已收到的部分内容；持锁重新读取最新消息避免与并发支流汇流竞争。
	mu.Lock()
	_ = appendSessionMessage(sessionDir, assistantMsg)
	latestMsgs, loadErr := s.loadSessionMessages(sessionDir)
	if loadErr != nil {
		latestMsgs = append(history, userMsg, assistantMsg)
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	latestRec.ProfileID = prof.ID
	if res.SessionID != "" {
		latestRec.ProviderSessionID = res.SessionID
	} else if switchingProfile {
		latestRec.ProviderSessionID = ""
	}
	if latestRec.Title == "" || latestRec.Title == defaultSessionTitle {
		latestRec.Title = clipTitleRunes(msg, 48)
	}
	latestRec.MessageCount = len(latestMsgs)
	latestRec.UpdatedAt = s.now()
	saveErr := saveSessionRecord(sessionDir, latestRec)
	mu.Unlock()
	if saveErr != nil {
		if outErr == nil {
			return SendSessionMessageResult{}, saveErr
		}
	}

	view := SessionView{
		Session:       latestRec,
		Messages:      latestMsgs,
		Tributaries:   s.listTributarySummaries(latestRec.ID),
		RuntimeStatus: s.sessions.Status(latestRec.ID),
	}
	return SendSessionMessageResult{
		View:    view,
		User:    userMsg,
		Message: assistantMsg,
	}, outErr
}
