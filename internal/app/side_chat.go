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

const (
	sideChatRuntimeSuffix      = ":btw"
	maxSideChatContextMessages = 10
	maxSideChatContextBytes    = 800
	maxSideChatQuotes          = 8
	maxSideChatMessageBytes    = MaxSessionMessageBytes
)

// SideChatQuote 描述附着在 BTW 只读旁聊提问中的有界引用片段。
type SideChatQuote struct {
	Label     string `json:"label,omitempty"`
	Path      string `json:"path,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	Snippet   string `json:"snippet"`
}

// SideChatMessage 描述旁聊时间线中的单条消息（仅返回给调用方，绝不写入主会话磁盘文件）。
type SideChatMessage struct {
	ID                   string             `json:"id"`
	Sender               string             `json:"sender"` // "user" | "assistant"
	ProfileID            string             `json:"profile_id,omitempty"`
	Content              string             `json:"content"`
	Thinking             string             `json:"thinking,omitempty"`
	ThinkingMs           int64              `json:"thinking_ms,omitempty"`
	Tools                []SessionToolEvent `json:"tools,omitempty"`
	Quotes               []SideChatQuote    `json:"quotes,omitempty"`
	UnexpectedDirtyFiles []string           `json:"unexpected_dirty_files,omitempty"`
	Status               string             `json:"status,omitempty"` // "completed" | "cancelled" | "error"
	Error                string             `json:"error,omitempty"`
	CreatedAt            time.Time          `json:"created_at"`
}

// SendSideChatMessageRequest 描述向主会话附属 BTW 只读旁聊发送提问的请求。
type SendSideChatMessageRequest struct {
	SessionID       string           `json:"session_id"`
	Message         string           `json:"message"`
	OverrideProfile string           `json:"override_profile,omitempty"`
	Quotes          []SideChatQuote  `json:"quotes,omitempty"`
	OnDelta         SessionDeltaSink `json:"-"`
}

// SendSideChatMessageResult 返回单轮旁聊结果与独立运行时状态。
type SendSideChatMessageResult struct {
	SessionID         string                 `json:"session_id"`
	RuntimeKey        string                 `json:"runtime_key"`
	ProviderSessionID string                 `json:"provider_session_id,omitempty"`
	User              SideChatMessage        `json:"user"`
	Message           SideChatMessage        `json:"message"`
	ContextInjected   bool                   `json:"context_injected"`
	RuntimeStatus     executor.SessionStatus `json:"runtime_status"`
}

func sideChatRuntimeKey(sessionID string) string {
	return strings.TrimSpace(sessionID) + sideChatRuntimeSuffix
}

func sanitizeSideChatQuotes(raw []SideChatQuote) []SideChatQuote {
	if len(raw) == 0 {
		return nil
	}
	limit := min(len(raw), maxSideChatQuotes)
	out := make([]SideChatQuote, 0, limit)
	for _, q := range raw[:limit] {
		snippet := truncateUTF8(sanitizeExportText(strings.TrimSpace(q.Snippet)), maxSideChatContextBytes)
		if snippet == "" && strings.TrimSpace(q.Path) == "" && strings.TrimSpace(q.Label) == "" {
			continue
		}
		out = append(out, SideChatQuote{
			Label:     truncateUTF8(sanitizeExportText(strings.TrimSpace(q.Label)), 120),
			Path:      truncateUTF8(sanitizeExportText(strings.TrimSpace(q.Path)), 200),
			StartLine: q.StartLine,
			EndLine:   q.EndLine,
			Snippet:   snippet,
		})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func formatSideChatQuotes(quotes []SideChatQuote) string {
	if len(quotes) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("用户附着的引用片段（只读参考，已脱敏并截断）：\n")
	for _, q := range quotes {
		header := q.Label
		if q.Path != "" {
			header = q.Path
			if q.StartLine > 0 {
				if q.EndLine > q.StartLine {
					header = fmt.Sprintf("%s:L%d-L%d", q.Path, q.StartLine, q.EndLine)
				} else {
					header = fmt.Sprintf("%s:L%d", q.Path, q.StartLine)
				}
			}
		}
		if header != "" {
			fmt.Fprintf(&b, "- [%s]\n", header)
		} else {
			b.WriteString("- [引用]\n")
		}
		if q.Snippet != "" {
			b.WriteString(q.Snippet)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func buildSideChatPrompt(history []SessionMessage, userMsg string, quotes []SideChatQuote, runtimeTurns int, switchingProfile bool) (prompt string, injected bool) {
	quoteBlock := formatSideChatQuotes(quotes)
	if runtimeTurns > 0 && !switchingProfile {
		if quoteBlock != "" {
			return quoteBlock + "\n用户追问：\n" + userMsg + "\n", false
		}
		return userMsg, false
	}

	var b strings.Builder
	b.WriteString("你是当前项目的 BTW 只读旁聊助手（严格只读问答态）。")
	b.WriteString("请使用简洁、准确的中文 Markdown 回答用户的旁聊追问。")
	b.WriteString("禁止修改文件、禁止执行写操作、禁止派生支流、禁止输出 ```dfs-branch 代码块。")
	b.WriteString("你无权写入主会话或触发任何工具审批。\n")
	if len(history) > 0 {
		start := 0
		if len(history) > maxSideChatContextMessages {
			start = len(history) - maxSideChatContextMessages
		}
		b.WriteString("\n以下是主会话最近对话摘要（只读背景，已脱敏并截断，切勿续写主任务）：\n")
		for _, m := range history[start:] {
			who := "用户"
			if m.Sender == "assistant" {
				who = "协调者"
			}
			excerpt := truncateUTF8(sanitizeExportText(m.Content), maxSideChatContextBytes)
			fmt.Fprintf(&b, "- %s: %s\n", who, excerpt)
		}
	}
	if quoteBlock != "" {
		b.WriteByte('\n')
		b.WriteString(quoteBlock)
	}
	fmt.Fprintf(&b, "\n用户追问：\n%s\n", userMsg)
	return b.String(), true
}

// SendSideChatMessage 在独立 `:btw` 运行时键上执行严格只读旁聊轮次，绝不写入主会话磁盘文件或覆盖控制遥测。
func (s *Service) SendSideChatMessage(ctx context.Context, req SendSideChatMessageRequest) (SendSideChatMessageResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return SendSideChatMessageResult{}, err
	}
	msg := strings.TrimSpace(req.Message)
	quotes := sanitizeSideChatQuotes(req.Quotes)
	if msg == "" && len(quotes) == 0 {
		return SendSideChatMessageResult{}, appErr("input", "旁聊消息不能为空", "", "", false)
	}
	if len(msg) > maxSideChatMessageBytes {
		return SendSideChatMessageResult{}, appErr("input", "旁聊消息内容超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(msg), maxSideChatMessageBytes), "", false)
	}

	// 仅在只读快照阶段持有会话文件锁，执行 Agent 轮次前立即释放，避免阻塞主河道。
	mu := s.sessionFileMu(strings.TrimSpace(req.SessionID))
	mu.Lock()
	rec, recErr := loadSessionRecord(sessionDir)
	var history []SessionMessage
	var histErr error
	if recErr == nil {
		history, histErr = s.loadSessionMessages(sessionDir)
	}
	mu.Unlock()
	if recErr != nil {
		return SendSideChatMessageResult{}, recErr
	}
	if histErr != nil {
		return SendSideChatMessageResult{}, histErr
	}

	profileID := rec.ProfileID
	if override := strings.TrimSpace(req.OverrideProfile); override != "" {
		profileID = override
	}
	if profileID == "" {
		profileID = s.resolveCoordinatorProfileID("")
	}
	prof, err := s.validateRoleProfile(profileID, workflow.RolePlanner)
	if err != nil {
		return SendSideChatMessageResult{}, err
	}

	rtKey := sideChatRuntimeKey(rec.ID)
	rtStatus := s.sessions.Status(rtKey)
	switchingProfile := rtStatus.ProfileID != "" && rtStatus.ProfileID != prof.ID
	if switchingProfile {
		_ = s.sessions.Close(context.WithoutCancel(ctx), rtKey)
		rtStatus = s.sessions.Status(rtKey)
	}

	prompt, injected := buildSideChatPrompt(history, msg, quotes, rtStatus.Turns, switchingProfile)
	userMsg := SideChatMessage{
		ID:        newMessageID(),
		Sender:    "user",
		Content:   msg,
		Quotes:    quotes,
		CreatedAt: s.now(),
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
			LaneID:    "btw",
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

	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, rec.Repo)
	// RoleReviewer 仅作为纵深防御阻断写入与协调者 MCP（已核实 strict_guard.go:221、
	// strict_guard_policy.go:25,69、policy.go:152 及 codex.go:210 不会注入评审专用提示词）。
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey:         rtKey,
		Role:               workflow.RoleReviewer,
		Profile:            prof,
		WorkDir:            rec.Repo,
		Permission:         executor.PermReadOnly,
		Prompt:             prompt,
		OnEvent:            onEvent,
		OnControls:         nil,
		PermissionPrompter: nil,
		ResumeID:           "",
		MCPServers:         nil,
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
			errText = "本轮旁聊执行超时"
			code := classifyStepErr(ctx, invErr, "timeout")
			outErr = appErr(code, errText, invErr.Error(), "", true)
			emitDelta("error", "", errText, errText, "", "", "error")
		case errors.Is(ctx.Err(), context.Canceled):
			status = "cancelled"
			errText = "本轮旁聊已取消"
			emitDelta("done", "", "", "已取消", "", "", "cancelled")
		default:
			status = "error"
			errText = invErr.Error()
			code := classifyStepErr(ctx, invErr, "executor")
			outErr = appErr(code, "旁聊回复失败", invErr.Error(), "", true)
			emitDelta("error", "", "旁聊回复失败", errText, "", "", "error")
		}
	} else {
		emitDelta("done", "", "", "", "", "", "completed")
	}

	assistantMsg := SideChatMessage{
		ID:                   assistantID,
		Sender:               "assistant",
		ProfileID:            prof.ID,
		Content:              truncateHeadTailUTF8(finalText, maxSessionMessageContentBytes),
		Thinking:             truncateHeadTailUTF8(thinkingBuf.String(), maxSessionMessageThinkingBytes),
		ThinkingMs:           thinkingMs,
		Tools:                tools,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               status,
		Error:                truncateHeadTailUTF8(errText, maxSessionErrorBytes),
		CreatedAt:            s.now(),
	}

	return SendSideChatMessageResult{
		SessionID:         rec.ID,
		RuntimeKey:        rtKey,
		ProviderSessionID: res.SessionID,
		User:              userMsg,
		Message:           assistantMsg,
		ContextInjected:   injected,
		RuntimeStatus:     s.sessions.Status(rtKey),
	}, outErr
}

// CancelSideChatTurn 仅取消指定会话对应的 `:btw` 旁聊轮次，绝不影响主河道。
func (s *Service) CancelSideChatTurn(sessionID string) bool {
	id := strings.TrimSpace(sessionID)
	if !validSessionID(id) {
		return false
	}
	return s.sessions.Cancel(sideChatRuntimeKey(id))
}

// ResetSideChat 关闭并清空指定会话对应的 `:btw` 旁聊运行时会话，绝不影响主河道。
func (s *Service) ResetSideChat(ctx context.Context, sessionID string) error {
	id := strings.TrimSpace(sessionID)
	if !validSessionID(id) {
		return appErr("input", "无效的会话标识", sessionID, "", false)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return s.sessions.Close(context.WithoutCancel(ctx), sideChatRuntimeKey(id))
}
