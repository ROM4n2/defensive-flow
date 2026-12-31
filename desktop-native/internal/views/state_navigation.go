package views

import "github.com/egoist/mygo/ui"

// NavigationActions 封装会话/泳道导航历史、MRU 切换、元信息维护、侧栏目录拖入与脱敏导出动作。
type NavigationActions struct {
	OnNavBack               func()
	OnNavForward            func()
	OnCycleSession          func(delta int)
	OnTogglePinSession      func(sessionID string, pinned bool)
	OnRenameSession         func(sessionID, title string)
	OnDropProjectDirs       func(paths []string)
	OnExportSessionMarkdown func(sessionID, laneID, format string, saveToFile bool)
}

// NavigationState 持有导航历史可回退态、快捷键速查表、重命名/删除确认弹窗、侧栏拖放高亮与导出忙碌态。
type NavigationState struct {
	CanNavBack         *ui.Signal[bool]
	CanNavForward      *ui.Signal[bool]
	ShortcutsOpen      *ui.Signal[bool]
	RenameDialogOpen   *ui.Signal[bool]
	RenameSessionID    *ui.Signal[string]
	RenameTitle        *ui.Signal[string]
	DeleteDialogOpen   *ui.Signal[bool]
	DeleteSessionID    *ui.Signal[string]
	DeleteSessionTitle *ui.Signal[string]
	SidebarDropHover   *ui.Signal[bool]
	ExportBusy         *ui.Signal[bool]
}

// NewNavigationState 创建初始化完备的 NavigationState。
func NewNavigationState() *NavigationState {
	return &NavigationState{
		CanNavBack:         ui.NewSignal(false),
		CanNavForward:      ui.NewSignal(false),
		ShortcutsOpen:      ui.NewSignal(false),
		RenameDialogOpen:   ui.NewSignal(false),
		RenameSessionID:    ui.NewSignal(""),
		RenameTitle:        ui.NewSignal(""),
		DeleteDialogOpen:   ui.NewSignal(false),
		DeleteSessionID:    ui.NewSignal(""),
		DeleteSessionTitle: ui.NewSignal(""),
		SidebarDropHover:   ui.NewSignal(false),
		ExportBusy:         ui.NewSignal(false),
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
