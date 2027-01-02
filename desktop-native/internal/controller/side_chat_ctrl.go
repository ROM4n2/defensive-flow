package controller

import (
	"context"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// SideChatBackend 收窄 BTW 只读旁聊所需的 L2 app.Service 端口（独立于 ports.go）。
type SideChatBackend interface {
	SendSideChatMessage(ctx context.Context, req app.SendSideChatMessageRequest) (app.SendSideChatMessageResult, error)
	CancelSideChatTurn(sessionID string) bool
	ResetSideChat(ctx context.Context, sessionID string) error
}

var _ SideChatBackend = (*app.Service)(nil)

// SideChatController 封装 BTW 旁聊的异步流式分发、取消、重置与回填引用构造。
type SideChatController struct {
	backend SideChatBackend
	mu      sync.RWMutex
	post    func(func())
	ctx     context.Context
	cancel  context.CancelFunc
}

// NewSideChatController 创建只读旁聊控制器。
func NewSideChatController(backend SideChatBackend, post func(func())) *SideChatController {
	ctx, cancel := context.WithCancel(context.Background())
	return &SideChatController{
		backend: backend,
		post:    post,
		ctx:     ctx,
		cancel:  cancel,
	}
}

// SetPost 更新用于切回 UI 线程的投递函数。
func (c *SideChatController) SetPost(post func(func())) {
	c.mu.Lock()
	c.post = post
	c.mu.Unlock()
}

func (c *SideChatController) dispatch(fn func()) {
	if fn == nil {
		return
	}
	c.mu.RLock()
	post := c.post
	c.mu.RUnlock()
	if post != nil {
		post(fn)
		return
	}
	fn()
}

// Close 取消控制器持有的根上下文，供窗口退出时回收进行中的旁聊请求。
func (c *SideChatController) Close() {
	if c == nil || c.cancel == nil {
		return
	}
	c.cancel()
}

// Send 执行单轮 BTW 只读旁聊请求，并将增量事件安全聚合成 LaneStreamState 投递到 UI 线程。
func (c *SideChatController) Send(req app.SendSideChatMessageRequest, onDelta func(LaneStreamState)) (app.SendSideChatMessageResult, error) {
	var (
		mu    sync.Mutex
		state = LaneStreamState{
			SessionID: req.SessionID,
			LaneID:    "btw",
		}
	)
	origOnDelta := req.OnDelta
	req.OnDelta = func(ev app.SessionDeltaEvent) {
		if origOnDelta != nil {
			origOnDelta(ev)
		}
		mu.Lock()
		state.SessionID = ev.SessionID
		state.LaneID = "btw"
		if ev.MessageID != "" {
			state.MessageID = ev.MessageID
		}
		if ev.ProfileID != "" {
			state.ProfileID = ev.ProfileID
		}
		switch ev.Kind {
		case "thinking":
			state.Thinking += ev.Delta
		case "text_delta":
			state.Text += ev.Delta
		case "tool_call", "tool_result", "command_output", "file_change", "permission_denied":
			state.Tools = append(state.Tools, app.SessionToolEvent{
				Kind:    ev.Kind,
				Title:   ev.Title,
				Summary: ev.Summary,
				Detail:  ev.Detail,
				Path:    ev.Path,
				Status:  ev.Status,
			})
		case "error":
			state.Done = true
			state.Error = ev.Summary
		case "done":
			state.Done = true
		}
		snap := state
		if len(state.Tools) > 0 {
			snap.Tools = make([]app.SessionToolEvent, len(state.Tools))
			copy(snap.Tools, state.Tools)
		}
		mu.Unlock()
		if onDelta != nil {
			c.dispatch(func() { onDelta(snap) })
		}
	}

	res, err := c.backend.SendSideChatMessage(c.ctx, req)
	if onDelta != nil {
		mu.Lock()
		if !state.Done {
			state.Done = true
			if err != nil {
				state.Error = err.Error()
			}
			snap := state
			mu.Unlock()
			c.dispatch(func() { onDelta(snap) })
		} else {
			mu.Unlock()
		}
	}
	return res, err
}

// Cancel 取消指定会话的旁聊当前轮次，不影响主河道。
func (c *SideChatController) Cancel(sessionID string) bool {
	if c == nil || c.backend == nil {
		return false
	}
	return c.backend.CancelSideChatTurn(sessionID)
}

// Reset 关闭并清理指定会话的旁聊运行时上下文，不影响主河道。
func (c *SideChatController) Reset(ctx context.Context, sessionID string) error {
	if c == nil || c.backend == nil {
		return nil
	}
	if ctx == nil {
		ctx = c.ctx
	}
	return c.backend.ResetSideChat(ctx, sessionID)
}

// EvidenceQuotesToSideChat 将前端 EvidenceQuote 切片转换为后端有界 SideChatQuote 切片。
func EvidenceQuotesToSideChat(quotes []EvidenceQuote) []app.SideChatQuote {
	if len(quotes) == 0 {
		return nil
	}
	out := make([]app.SideChatQuote, 0, len(quotes))
	for _, q := range quotes {
		snippet, _ := TruncateQuoteSnippet(q.Snippet)
		label := strings.TrimSpace(q.Label)
		if label == "" && q.Path != "" {
			label = q.Path
		}
		out = append(out, app.SideChatQuote{
			Label:     label,
			Path:      strings.TrimSpace(q.Path),
			StartLine: q.StartLine,
			EndLine:   q.EndLine,
			Snippet:   snippet,
		})
	}
	return out
}

// BuildSideChatBringBackQuote 将完成的旁聊回复封装为只读引用证据。
func BuildSideChatBringBackQuote(msg app.SideChatMessage) EvidenceQuote {
	snippet, truncated := TruncateQuoteSnippet(msg.Content)
	label := "旁聊回复"
	if strings.TrimSpace(msg.ProfileID) != "" {
		label = "旁聊 · " + strings.TrimSpace(msg.ProfileID)
	}
	return EvidenceQuote{
		ID:        "side_chat:" + msg.ID,
		Source:    QuoteSourceSideChat,
		Label:     label,
		Snippet:   snippet,
		Truncated: truncated,
	}
}

// ApplyBringBackToMainDraft 将完成的旁聊回复安全追加至主输入框草稿（绝不覆盖已有文本，绝不自动发送）。
func ApplyBringBackToMainDraft(mainDraft string, msg app.SideChatMessage) string {
	if strings.TrimSpace(msg.Content) == "" {
		return mainDraft
	}
	return AppendQuoteToDraft(mainDraft, BuildSideChatBringBackQuote(msg))
}
