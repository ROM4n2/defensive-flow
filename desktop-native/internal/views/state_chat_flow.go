package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

// ChatFlowActions 封装对话流交互动作（@file 文件检索、消息重试与输入历史步进）。
type ChatFlowActions struct {
	OnMentionFileSearch func(query string)
	OnRetryMessage      func(laneID, prompt string)
	OnStepInputHistory  func(laneKey string, isUp bool, text string, selStart, selEnd int) (string, bool)
}

// ChatFlowState 持有会话主草稿隔离、输入框展开态、贴底跟随、@file 候选、侧栏过滤与聊天内搜索状态。
type ChatFlowState struct {
	DraftBySession        *ui.Signal[map[string]string]
	ComposerExpanded      *ui.Signal[bool]
	ChatAutoFollow        *ui.Signal[bool]
	MentionFiles          *ui.Signal[[]app.WorkspaceFileEntry]
	MentionFilesRepo      *ui.Signal[string]
	SidebarQuery          *ui.Signal[string]
	SidebarFilter         *ui.Signal[int] // 0=全部 1=运行中 2=待处理
	BackgroundAttention   *ui.Signal[map[string]string]
	ArchivedSessionsOpen  *ui.Signal[bool]
	ChatSearchOpen        *ui.Signal[bool]
	ChatSearchQuery       *ui.Signal[string]
	ChatSearchMatchIdx    *ui.Signal[int]
	ChatSearchOnlyMatches *ui.Signal[bool]
	CompactionSummaryOpen *ui.Signal[map[string]bool]
}

// NewChatFlowState 创建初始化完备的 ChatFlowState。
func NewChatFlowState() *ChatFlowState {
	return &ChatFlowState{
		DraftBySession:        ui.NewSignalFunc(map[string]string{}, nil),
		ComposerExpanded:      ui.NewSignal(false),
		ChatAutoFollow:        ui.NewSignal(true),
		MentionFiles:          ui.NewSignalFunc([]app.WorkspaceFileEntry(nil), nil),
		MentionFilesRepo:      ui.NewSignal(""),
		SidebarQuery:          ui.NewSignal(""),
		SidebarFilter:         ui.NewSignal(0),
		BackgroundAttention:   ui.NewSignalFunc(map[string]string{}, nil),
		ArchivedSessionsOpen:  ui.NewSignal(false),
		ChatSearchOpen:        ui.NewSignal(false),
		ChatSearchQuery:       ui.NewSignal(""),
		ChatSearchMatchIdx:    ui.NewSignal(0),
		ChatSearchOnlyMatches: ui.NewSignal(false),
		CompactionSummaryOpen: ui.NewSignalFunc(map[string]bool{}, nil),
	}
}

// SaveMainDraft 保存指定会话的主河道草稿（空草稿自动移除键）。
func (u *UIState) SaveMainDraft(sessionID string) {
	if u.ChatFlow == nil || sessionID == "" {
		return
	}
	setStringEntry(u.ChatFlow.DraftBySession, sessionID, u.DraftMain.Peek())
}

// RestoreMainDraft 恢复指定会话的主河道草稿（空 ID 清空输入框）。
func (u *UIState) RestoreMainDraft(sessionID string) {
	if sessionID == "" || u.ChatFlow == nil {
		u.DraftMain.Set("")
		return
	}
	u.DraftMain.Set(u.ChatFlow.DraftBySession.Peek()[sessionID])
}

// PruneSessionDraft 删除已移除会话的主河道草稿缓存。
func (u *UIState) PruneSessionDraft(sessionID string) {
	if u.ChatFlow == nil || sessionID == "" {
		return
	}
	setStringEntry(u.ChatFlow.DraftBySession, sessionID, "")
}

// ScrollChatToBottom 恢复贴底跟随并立即滚到对话流底部。
func (u *UIState) ScrollChatToBottom() {
	if u.ChatFlow != nil {
		u.ChatFlow.ChatAutoFollow.Set(true)
	}
	u.ChatScroll.ScrollTo(0, u.ChatScroll.MaxY())
}

// ResetMentionFiles 在切换仓库时清空旧仓库的 @file 候选缓存。
func (u *UIState) ResetMentionFiles(repo string) {
	if u.ChatFlow == nil {
		return
	}
	u.ChatFlow.MentionFiles.Set(nil)
	u.ChatFlow.MentionFilesRepo.Set(repo)
}

// ToggleCompactionSummary 按 messageID 切换上下文压缩摘要的展开态，避免刷新冲掉折叠状态。
func (u *UIState) ToggleCompactionSummary(messageID string) {
	if u.ChatFlow == nil || messageID == "" {
		return
	}
	next := cloneBoolMap(u.ChatFlow.CompactionSummaryOpen.Peek())
	next[messageID] = !next[messageID]
	u.ChatFlow.CompactionSummaryOpen.Set(next)
}

// SetBackgroundAttention 更新指定会话的后台待处理原因（空字符串表示清除）。
func (u *UIState) SetBackgroundAttention(sessionID, reason string) {
	if u == nil || u.ChatFlow == nil || sessionID == "" {
		return
	}
	setStringEntry(u.ChatFlow.BackgroundAttention, sessionID, reason)
}
