package views

import (
	"maps"
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/markdown"
)

// SideChatActions 封装 BTW 只读旁聊标签页的用户意图回调。
type SideChatActions struct {
	OnSendSide    func(sessionID, message string, quotes []controller.EvidenceQuote, overrideProfile string)
	OnCancelSide  func(sessionID string)
	OnResetSide   func(sessionID string)
	OnBringBack   func(msg app.SideChatMessage)
	OnOpenSideTab func()
	OnCopySideText func(text, label string)
}

// SideChatState 持有完全独立于主河道/支流的 BTW 只读旁聊信号（绝不共享 DraftMain/DraftTrib/CompletionIdx）。
type SideChatState struct {
	DraftSide      *ui.Signal[string]
	SideSending    *ui.Signal[map[string]bool]
	SideStream     *ui.Signal[map[string]controller.LaneStreamState]
	SideQuotes     *ui.Signal[map[string][]controller.EvidenceQuote]
	SideMessages   *ui.Signal[map[string][]app.SideChatMessage]
	SideOptimistic *ui.Signal[map[string]string]
	SideError      *ui.Signal[map[string]string]
	SideProfile    *ui.Signal[string]
	SideMDOptions  markdown.Options
	SideScroll     *ui.ScrollState

	quotePopoverMu sync.Mutex
	quotePopovers  map[string]*ui.Signal[bool]
}

// NewSideChatState 创建初始化完备的独立旁聊状态容器。
func NewSideChatState() *SideChatState {
	return &SideChatState{
		DraftSide:      ui.NewSignal(""),
		SideSending:    ui.NewSignalFunc(map[string]bool{}, nil),
		SideStream:     ui.NewSignalFunc(map[string]controller.LaneStreamState{}, nil),
		SideQuotes:     ui.NewSignalFunc(map[string][]controller.EvidenceQuote{}, nil),
		SideMessages:   ui.NewSignalFunc(map[string][]app.SideChatMessage{}, nil),
		SideOptimistic: ui.NewSignalFunc(map[string]string{}, nil),
		SideError:      ui.NewSignalFunc(map[string]string{}, nil),
		SideProfile:    ui.NewSignal(""),
		SideMDOptions:  markdown.Options{PreserveLineBreaks: true},
		SideScroll:     ui.NewScrollState(),
		quotePopovers:  make(map[string]*ui.Signal[bool]),
	}
}

// SetSending 更新指定会话的旁聊忙碌标志。
func (st *SideChatState) SetSending(sessionID string, busy bool) {
	setBoolEntry(st.SideSending, sessionID, busy)
}

// SetOptimistic 更新指定会话的旁聊乐观发送气泡。
func (st *SideChatState) SetOptimistic(sessionID, msg string) {
	setStringEntry(st.SideOptimistic, sessionID, msg)
}

// SetError 更新指定会话的旁聊错误提示。
func (st *SideChatState) SetError(sessionID, errText string) {
	setStringEntry(st.SideError, sessionID, errText)
}

// SetStream 更新指定会话的旁聊流式快照；Done 时自动清理活跃流与乐观气泡。
func (st *SideChatState) SetStream(sessionID string, ls controller.LaneStreamState) {
	next := cloneStreamMap(st.SideStream.Peek())
	if ls.Done {
		delete(next, sessionID)
		setStringEntry(st.SideOptimistic, sessionID, "")
	} else {
		next[sessionID] = ls
	}
	st.SideStream.Set(next)
}

// AppendMessages 向指定会话的旁聊内存时间线追加消息。
func (st *SideChatState) AppendMessages(sessionID string, msgs ...app.SideChatMessage) {
	if sessionID == "" || len(msgs) == 0 {
		return
	}
	prev := st.SideMessages.Peek()
	next := make(map[string][]app.SideChatMessage, len(prev)+1)
	maps.Copy(next, prev)
	cur := make([]app.SideChatMessage, len(prev[sessionID]), len(prev[sessionID])+len(msgs))
	copy(cur, prev[sessionID])
	cur = append(cur, msgs...)
	next[sessionID] = cur
	st.SideMessages.Set(next)
}

// AddQuote 向指定会话的旁聊待发引用列表追加引用（按 ID 去重）。
func (st *SideChatState) AddQuote(sessionID string, q controller.EvidenceQuote) {
	if sessionID == "" {
		return
	}
	prev := st.SideQuotes.Peek()
	next := make(map[string][]controller.EvidenceQuote, len(prev)+1)
	maps.Copy(next, prev)
	cur := prev[sessionID]
	for _, existing := range cur {
		if q.ID != "" && existing.ID == q.ID {
			return
		}
	}
	cp := make([]controller.EvidenceQuote, len(cur), len(cur)+1)
	copy(cp, cur)
	cp = append(cp, q)
	next[sessionID] = cp
	st.SideQuotes.Set(next)
}

// RemoveQuote 从指定会话的旁聊引用列表移除单条引用。
func (st *SideChatState) RemoveQuote(sessionID, quoteID string) {
	prev := st.SideQuotes.Peek()
	cur := prev[sessionID]
	if len(cur) == 0 {
		return
	}
	var filtered []controller.EvidenceQuote
	for _, q := range cur {
		if q.ID != quoteID {
			filtered = append(filtered, q)
		}
	}
	next := make(map[string][]controller.EvidenceQuote, len(prev))
	maps.Copy(next, prev)
	if len(filtered) == 0 {
		delete(next, sessionID)
	} else {
		next[sessionID] = filtered
	}
	st.SideQuotes.Set(next)
}

// ClearQuotes 清空指定会话的旁聊待发引用。
func (st *SideChatState) ClearQuotes(sessionID string) {
	prev := st.SideQuotes.Peek()
	if len(prev[sessionID]) == 0 {
		return
	}
	next := make(map[string][]controller.EvidenceQuote, len(prev))
	maps.Copy(next, prev)
	delete(next, sessionID)
	st.SideQuotes.Set(next)
}

// ResetSession 清空指定会话的旁聊内存历史、流式态、引用与错误。
func (st *SideChatState) ResetSession(sessionID string) {
	if sessionID == "" {
		return
	}
	msgs := make(map[string][]app.SideChatMessage, len(st.SideMessages.Peek()))
	maps.Copy(msgs, st.SideMessages.Peek())
	delete(msgs, sessionID)
	st.SideMessages.Set(msgs)

	streams := cloneStreamMap(st.SideStream.Peek())
	delete(streams, sessionID)
	st.SideStream.Set(streams)

	st.SetSending(sessionID, false)
	st.SetOptimistic(sessionID, "")
	st.SetError(sessionID, "")
	st.ClearQuotes(sessionID)
}

// QuotePopoverSignal 返回引用胶囊悬停/点击预览 Popover 的稳定布尔信号（不在构建期写入 map 信号）。
func (st *SideChatState) QuotePopoverSignal(key string) *ui.Signal[bool] {
	st.quotePopoverMu.Lock()
	defer st.quotePopoverMu.Unlock()
	if sig, ok := st.quotePopovers[key]; ok {
		return sig
	}
	sig := ui.NewSignal(false)
	st.quotePopovers[key] = sig
	return sig
}

// HandleSlashCommand 供 composer.go 用 2–3 行拦截 `/btw` 与 `/side` 带参指令。
func (st *SideChatState) HandleSlashCommand(sessionID, draft string, actions SideChatActions) (handled bool, nextDraft string) {
	question, ok := controller.ParseSideChatSlashCommand(draft)
	if !ok {
		return false, draft
	}
	if actions.OnOpenSideTab != nil {
		actions.OnOpenSideTab()
	}
	if question == "" {
		return true, ""
	}
	if actions.OnSendSide == nil || sessionID == "" {
		return true, draft
	}
	quotes := st.SideQuotes.Peek()[sessionID]
	st.ClearQuotes(sessionID)
	actions.OnSendSide(sessionID, question, quotes, st.SideProfile.Peek())
	return true, ""
}

type cachedArtifactEditor struct {
	state   *editor.State
	content string
}

// ArtifactPreviewState 持有轻量化右侧产物预览面板状态与只读 editor.View 缓存。
type ArtifactPreviewState struct {
	Items            *ui.Signal[[]controller.PreviewArtifact]
	ActiveID         *ui.Signal[string]
	PreviewMDOptions markdown.Options

	editorMu sync.Mutex
	editors  map[string]cachedArtifactEditor
}

// NewArtifactPreviewState 创建初始化完备的产物预览状态容器。
func NewArtifactPreviewState() *ArtifactPreviewState {
	return &ArtifactPreviewState{
		Items:            ui.NewSignalFunc([]controller.PreviewArtifact{}, nil),
		ActiveID:         ui.NewSignal(""),
		PreviewMDOptions: markdown.Options{PreserveLineBreaks: true},
		editors:          make(map[string]cachedArtifactEditor),
	}
}

// OpenArtifact 添加或更新产物并切换到该产物预览。
func (a *ArtifactPreviewState) OpenArtifact(item controller.PreviewArtifact) {
	if item.ID == "" {
		return
	}
	prev := a.Items.Peek()
	next := make([]controller.PreviewArtifact, 0, len(prev)+1)
	replaced := false
	for _, existing := range prev {
		if existing.ID == item.ID {
			next = append(next, item)
			replaced = true
		} else {
			next = append(next, existing)
		}
	}
	if !replaced {
		next = append(next, item)
	}
	a.Items.Set(next)
	a.ActiveID.Set(item.ID)
}

// ActiveArtifact 返回当前选中的产物；若未选中则回退至首项。
func (a *ArtifactPreviewState) ActiveArtifact() (controller.PreviewArtifact, bool) {
	items := a.Items.Get()
	if len(items) == 0 {
		return controller.PreviewArtifact{}, false
	}
	activeID := a.ActiveID.Get()
	for _, item := range items {
		if item.ID == activeID {
			return item, true
		}
	}
	return items[0], true
}

// Clear 清空预览产物列表与只读编辑器缓存。
func (a *ArtifactPreviewState) Clear() {
	a.Items.Set([]controller.PreviewArtifact{})
	a.ActiveID.Set("")
	a.editorMu.Lock()
	a.editors = make(map[string]cachedArtifactEditor)
	a.editorMu.Unlock()
}

// EditorFor 返回缓存的严格只读 editor.State（绝不执行 HTML/SVG/JS）。
func (a *ArtifactPreviewState) EditorFor(item controller.PreviewArtifact) *editor.State {
	a.editorMu.Lock()
	defer a.editorMu.Unlock()
	if cached, ok := a.editors[item.ID]; ok && cached.content == item.Content {
		return cached.state
	}
	ed := &editor.State{
		Buffer:      editor.NewBuffer(item.Content),
		ReadOnly:    true,
		LineNumbers: editor.LineNumbersOn,
		NoFolding:   true,
	}
	a.editors[item.ID] = cachedArtifactEditor{state: ed, content: item.Content}
	return ed
}

// QuoteFromArtifact 构造从当前预览产物引用到旁聊的证据片段。
func QuoteFromArtifact(item controller.PreviewArtifact) controller.EvidenceQuote {
	snippet, truncated := controller.TruncateQuoteSnippet(item.Content)
	label := strings.TrimSpace(item.Title)
	if label == "" {
		label = "产物源码"
	}
	return controller.EvidenceQuote{
		ID:        "artifact:" + item.ID,
		Source:    controller.QuoteSourceSideChat,
		Label:     label,
		Snippet:   snippet,
		Truncated: truncated,
	}
}
