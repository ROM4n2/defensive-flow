package views

import (
	"github.com/egoist/mygo/ui"
)

// WaveBActions 封装 Wave B（轻量 Git 交付、置顶/重命名、输入历史与交互终端入口）的视图意图回调。
type WaveBActions struct {
	OnStageFile               func(path string)
	OnUnstageFile             func(path string)
	OnStageAll                func()
	OnUnstageAll              func()
	OnCommitStaged            func(message string)
	OnTogglePinSession        func(sessionID string, pinned bool)
	OnRenameSession           func(sessionID, title string)
	OnStepInputHistory        func(laneKey string, isUp bool, text string, selStart, selEnd int) (string, bool)
	OnStartInteractiveCommand func(dir, rawCommand string)
}

// WaveBState 持有 Wave B（P1）的响应式视图状态。
type WaveBState struct {
	CommitMessage         *ui.Signal[string]
	GitOpBusy             *ui.Signal[bool]
	ChatSearchOpen        *ui.Signal[bool]
	ChatSearchQuery       *ui.Signal[string]
	ChatSearchMatchIdx    *ui.Signal[int]
	ChatSearchOnlyMatches *ui.Signal[bool]
	RenameDialogOpen      *ui.Signal[bool]
	RenameSessionID       *ui.Signal[string]
	RenameTitle           *ui.Signal[string]
	TermRunOpen           *ui.Signal[bool]
	TermRunCommand        *ui.Signal[string]
	TermRunBusy           *ui.Signal[bool]
}

// NewWaveBState 创建初始化完备的 WaveBState。
func NewWaveBState() *WaveBState {
	return &WaveBState{
		CommitMessage:         ui.NewSignal(""),
		GitOpBusy:             ui.NewSignal(false),
		ChatSearchOpen:        ui.NewSignal(false),
		ChatSearchQuery:       ui.NewSignal(""),
		ChatSearchMatchIdx:    ui.NewSignal(0),
		ChatSearchOnlyMatches: ui.NewSignal(false),
		RenameDialogOpen:      ui.NewSignal(false),
		RenameSessionID:       ui.NewSignal(""),
		RenameTitle:           ui.NewSignal(""),
		TermRunOpen:           ui.NewSignal(false),
		TermRunCommand:        ui.NewSignal(""),
		TermRunBusy:           ui.NewSignal(false),
	}
}
