package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

// UXActions 封装日常高频交互动作（@file 文件检索与消息重试）。
type UXActions struct {
	OnMentionFileSearch func(query string)
	OnRetryMessage      func(laneID, prompt string)
}

// UXState 持有 Wave 1 日常交互体验状态（会话主草稿隔离、输入框展开态、贴底跟随、@file 候选与侧栏过滤）。
type UXState struct {
	DraftBySession   *ui.Signal[map[string]string]
	ComposerExpanded *ui.Signal[bool]
	ChatAutoFollow   *ui.Signal[bool]
	MentionFiles     *ui.Signal[[]app.WorkspaceFileEntry]
	MentionFilesRepo *ui.Signal[string]
	SidebarQuery     *ui.Signal[string]
	SidebarFilter    *ui.Signal[int] // 0=全部 1=运行中 2=待处理
}

// NewUXState 创建初始化完备的 UXState。
func NewUXState() *UXState {
	return &UXState{
		DraftBySession:   ui.NewSignalFunc(map[string]string{}, nil),
		ComposerExpanded: ui.NewSignal(false),
		ChatAutoFollow:   ui.NewSignal(true),
		MentionFiles:     ui.NewSignalFunc([]app.WorkspaceFileEntry(nil), nil),
		MentionFilesRepo: ui.NewSignal(""),
		SidebarQuery:     ui.NewSignal(""),
		SidebarFilter:    ui.NewSignal(0),
	}
}

// SaveMainDraft 保存指定会话的主河道草稿（空草稿自动移除键）。
func (u *UIState) SaveMainDraft(sessionID string) {
	if u.UX == nil || sessionID == "" {
		return
	}
	setStringEntry(u.UX.DraftBySession, sessionID, u.DraftMain.Peek())
}

// RestoreMainDraft 恢复指定会话的主河道草稿（空 ID 清空输入框）。
func (u *UIState) RestoreMainDraft(sessionID string) {
	if sessionID == "" || u.UX == nil {
		u.DraftMain.Set("")
		return
	}
	u.DraftMain.Set(u.UX.DraftBySession.Peek()[sessionID])
}

// PruneSessionDraft 删除已移除会话的主河道草稿缓存。
func (u *UIState) PruneSessionDraft(sessionID string) {
	if u.UX == nil || sessionID == "" {
		return
	}
	setStringEntry(u.UX.DraftBySession, sessionID, "")
}

// ScrollChatToBottom 恢复贴底跟随并立即滚到对话流底部。
func (u *UIState) ScrollChatToBottom() {
	if u.UX != nil {
		u.UX.ChatAutoFollow.Set(true)
	}
	u.ChatScroll.ScrollTo(0, u.ChatScroll.MaxY())
}

// ResetMentionFiles 在切换仓库时清空旧仓库的 @file 候选缓存。
func (u *UIState) ResetMentionFiles(repo string) {
	if u.UX == nil {
		return
	}
	u.UX.MentionFiles.Set(nil)
	u.UX.MentionFilesRepo.Set(repo)
}
