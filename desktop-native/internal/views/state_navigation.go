package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// NavigationActions 封装会话/泳道导航历史、MRU 切换、元信息维护、侧栏目录拖入、脱敏导出、跨会话搜索与分叉/挂载动作。
type NavigationActions struct {
	OnNavBack               func()
	OnNavForward            func()
	OnCycleSession          func(delta int)
	OnTogglePinSession      func(sessionID string, pinned bool)
	OnToggleArchiveSession  func(sessionID string, archived bool)
	OnJumpNextAttention     func()
	OnRenameSession         func(sessionID, title string)
	OnDropProjectDirs       func(paths []string)
	OnExportSessionMarkdown func(sessionID, laneID, format string, saveToFile bool)
	OnOpenSessionSearch     func()
	OnSearchSessions        func(query string, repoOnly bool)
	OnJumpSearchHit         func(hit app.SessionSearchHit)
	OnForkSession           func(sessionID, upToMessageID string)
	OnOpenACPSessions       func()
	OnRefreshACPSessions    func()
	OnAttachACPSession      func(remoteSessionID, title string)
	OnRefreshExternalSessions func(repo string)
	OnAttachExternalSession   func(repo, profileID, remoteSessionID, title string)
}

// NavigationState 持有导航历史可回退态、快捷键速查表、重命名/删除确认弹窗、侧栏拖放高亮、导出、搜索与 ACP 会话挂载状态。
type NavigationState struct {
	CanNavBack             *ui.Signal[bool]
	CanNavForward          *ui.Signal[bool]
	ShortcutsOpen          *ui.Signal[bool]
	OutlinePopoverOpen     *ui.Signal[bool]
	RenameDialogOpen       *ui.Signal[bool]
	RenameSessionID        *ui.Signal[string]
	RenameTitle            *ui.Signal[string]
	DeleteDialogOpen       *ui.Signal[bool]
	DeleteSessionID        *ui.Signal[string]
	DeleteSessionTitle     *ui.Signal[string]
	SidebarDropHover       *ui.Signal[bool]
	ExportBusy             *ui.Signal[bool]
	SessionSearchOpen      *ui.Signal[bool]
	SessionSearchQuery     *ui.Signal[string]
	SessionSearchRepoOnly  *ui.Signal[bool]
	SessionSearchBusy      *ui.Signal[bool]
	SessionSearchHits      *ui.Signal[[]app.SessionSearchHit]
	SessionSearchSelected  *ui.Signal[int]
	SessionSearchError     *ui.Signal[string]
	SessionSearchScanned   *ui.Signal[int]
	ACPSessionsOpen        *ui.Signal[bool]
	ACPSessionsBusy        *ui.Signal[bool]
	ACPSessionsProfileID   *ui.Signal[string]
	ACPSessionsList        *ui.Signal[[]workflow.RemoteACPSession]
	ACPSessionsSupported   *ui.Signal[bool]
	ACPSessionsNote        *ui.Signal[string]
	ACPSessionsError       *ui.Signal[string]
	ACPSessionsManualID    *ui.Signal[string]
	ExternalSessions        *ui.Signal[[]app.ExternalSessionItem]
	ExternalSessionsLoading *ui.Signal[bool]
}

// NewNavigationState 创建初始化完备的 NavigationState。
func NewNavigationState() *NavigationState {
	return &NavigationState{
		CanNavBack:            ui.NewSignal(false),
		CanNavForward:         ui.NewSignal(false),
		ShortcutsOpen:         ui.NewSignal(false),
		OutlinePopoverOpen:    ui.NewSignal(false),
		RenameDialogOpen:      ui.NewSignal(false),
		RenameSessionID:       ui.NewSignal(""),
		RenameTitle:           ui.NewSignal(""),
		DeleteDialogOpen:      ui.NewSignal(false),
		DeleteSessionID:       ui.NewSignal(""),
		DeleteSessionTitle:    ui.NewSignal(""),
		SidebarDropHover:      ui.NewSignal(false),
		ExportBusy:            ui.NewSignal(false),
		SessionSearchOpen:     ui.NewSignal(false),
		SessionSearchQuery:    ui.NewSignal(""),
		SessionSearchRepoOnly: ui.NewSignal(false),
		SessionSearchBusy:     ui.NewSignal(false),
		SessionSearchHits:     ui.NewSignalFunc([]app.SessionSearchHit(nil), nil),
		SessionSearchSelected: ui.NewSignal(0),
		SessionSearchError:    ui.NewSignal(""),
		SessionSearchScanned:  ui.NewSignal(0),
		ACPSessionsOpen:       ui.NewSignal(false),
		ACPSessionsBusy:       ui.NewSignal(false),
		ACPSessionsProfileID:  ui.NewSignal(""),
		ACPSessionsList:       ui.NewSignalFunc([]workflow.RemoteACPSession(nil), nil),
		ACPSessionsSupported:  ui.NewSignal(true),
		ACPSessionsNote:       ui.NewSignal(""),
		ACPSessionsError:      ui.NewSignal(""),
		ACPSessionsManualID:   ui.NewSignal(""),
		ExternalSessions:        ui.NewSignalFunc([]app.ExternalSessionItem(nil), nil),
		ExternalSessionsLoading: ui.NewSignal(false),
	}
}

// OpenDeleteSessionConfirm 打开不可逆删除对话二次确认框。
func (n *NavigationState) OpenDeleteSessionConfirm(sessionID, title string) {
	if n == nil || sessionID == "" {
		return
	}
	if title == "" {
		title = "新对话"
	}
	n.DeleteSessionID.Set(sessionID)
	n.DeleteSessionTitle.Set(title)
	n.DeleteDialogOpen.Set(true)
}
