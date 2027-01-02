package views

import (
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// TerminalPane 抽象单个内置终端标签页实例，确保 views 包无头单测零 DLL/网络依赖。
type TerminalPane interface {
	Render()
	SelectedText() string
	ClearScreen()
	Close() error
}

// TerminalTab 描述底部终端抽屉中的一个会话标签。
type TerminalTab struct {
	ID           string
	Label        string
	Dir          string
	Exited       bool
	ExitCode     int
	HasSelection bool
	Interactive  *workflow.InteractiveTerminalSnapshot
	Pane         TerminalPane
}

// TerminalActions 封装内置终端抽屉的用户意图回调。
type TerminalActions struct {
	OnToggleTerminalDrawer    func()
	OnSetTerminalDock         func(dock string)
	OnOpenEmbeddedTerminal    func(dir, label string)
	OnSelectTerminalTab       func(tabID string)
	OnCloseTerminalTab        func(tabID string)
	OnClearTerminal           func(tabID string)
	OnQuoteTerminalSelection  func(tabID string)
	OnTakeOverInteractive     func(termID string)
	OnHandBackInteractive     func(termID string)
	OnCancelInteractive       func(termID string)
	OnStartInteractiveCommand func(dir, rawCommand string)
}

// TerminalState 集中持有内置终端抽屉/右侧停靠位与受控交互命令栏状态信号。
type TerminalState struct {
	Collapsed      *ui.Signal[bool]
	DockMode       *ui.Signal[string]
	Height         *ui.Signal[float32]
	Tabs           *ui.Signal[[]TerminalTab]
	ActiveTabID    *ui.Signal[string]
	Error          *ui.Signal[string]
	TermRunOpen    *ui.Signal[bool]
	TermRunCommand *ui.Signal[string]
	TermRunBusy    *ui.Signal[bool]
}

// NewTerminalState 创建默认折叠且停靠底部的内置终端状态。
func NewTerminalState() *TerminalState {
	return &TerminalState{
		Collapsed:      ui.NewSignal(true),
		DockMode:       ui.NewSignal(workflow.TerminalDockBottom),
		Height:         ui.NewSignal[float32](260),
		Tabs:           ui.NewSignalFunc([]TerminalTab{}, nil),
		ActiveTabID:    ui.NewSignal(""),
		Error:          ui.NewSignal(""),
		TermRunOpen:    ui.NewSignal(false),
		TermRunCommand: ui.NewSignal(""),
		TermRunBusy:    ui.NewSignal(false),
	}
}

// ActiveTab 返回当前激活的终端标签（无选中或列表为空时回落至首个标签）。
func (t *TerminalState) ActiveTab() (TerminalTab, bool) {
	if t == nil {
		return TerminalTab{}, false
	}
	tabs := t.Tabs.Peek()
	if len(tabs) == 0 {
		return TerminalTab{}, false
	}
	activeID := t.ActiveTabID.Peek()
	for _, tab := range tabs {
		if tab.ID == activeID {
			return tab, true
		}
	}
	return tabs[0], true
}

// ActiveTabRead 读取响应式信号并返回当前激活的终端标签。
func (t *TerminalState) ActiveTabRead() (TerminalTab, bool) {
	if t == nil {
		return TerminalTab{}, false
	}
	tabs := t.Tabs.Get()
	if len(tabs) == 0 {
		return TerminalTab{}, false
	}
	activeID := t.ActiveTabID.Get()
	for _, tab := range tabs {
		if tab.ID == activeID {
			return tab, true
		}
	}
	return tabs[0], true
}
