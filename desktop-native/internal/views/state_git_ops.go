package views

import "github.com/egoist/mygo/ui"

// GitOpsActions 封装轻量工作区 Git 暂存/取消暂存/提交动作。
type GitOpsActions struct {
	OnStageFile    func(path string)
	OnUnstageFile  func(path string)
	OnStageAll     func()
	OnUnstageAll   func()
	OnCommitStaged func(message string)
}

// GitOpsState 持有工作区提交说明与 Git 操作忙碌状态。
type GitOpsState struct {
	CommitMessage *ui.Signal[string]
	GitOpBusy     *ui.Signal[bool]
}

// NewGitOpsState 创建初始化完备的 GitOpsState。
func NewGitOpsState() *GitOpsState {
	return &GitOpsState{
		CommitMessage: ui.NewSignal(""),
		GitOpBusy:     ui.NewSignal(false),
	}
}
