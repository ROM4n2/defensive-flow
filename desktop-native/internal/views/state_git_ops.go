package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

// GitOpsActions 封装工作区 Git 暂存/提交、分支切换/新建、暂存栈与 Worktree 生命周期动作。
type GitOpsActions struct {
	OnStageFile      func(path string)
	OnUnstageFile    func(path string)
	OnApplyDiffHunk  func(path, patch, mode string)
	OnRefreshPR      func()
	OnOpenPRURL      func(url string)
	OnCopyPRDraft    func()
	OnStageAll       func()
	OnUnstageAll     func()
	OnCommitStaged   func(message string)
	OnLoadBranches   func()
	OnSwitchBranch   func(branch string)
	OnCreateBranch   func(name string)
	OnLoadStashes    func()
	OnPushStash      func(message string, includeUntracked bool)
	OnApplyStash     func(ref string)
	OnPopStash       func(ref string)
	OnDropStash      func(ref string)
	OnOpenWorktrees  func()
	OnRefreshWT      func()
	OnRemoveWorktree func(path string, force, deleteBranch bool)
	OnPruneWorktrees func()
}

// GitOpsState 持有工作区提交、分支选择器、暂存栈与 Worktree 管理弹窗的响应式状态。
type GitOpsState struct {
	CommitMessage             *ui.Signal[string]
	GitOpBusy                 *ui.Signal[bool]
	BranchPopoverOpen         *ui.Signal[bool]
	Branches                  *ui.Signal[[]app.BranchEntry]
	BranchQuery               *ui.Signal[string]
	BranchBusy                *ui.Signal[bool]
	StashPopoverOpen          *ui.Signal[bool]
	Stashes                   *ui.Signal[[]app.StashEntry]
	StashMessage              *ui.Signal[string]
	StashIncludeUntracked     *ui.Signal[bool]
	StashDropDialogOpen       *ui.Signal[bool]
	PendingDropStashRef       *ui.Signal[string]
	WorktreeModalOpen         *ui.Signal[bool]
	Worktrees                 *ui.Signal[[]app.ManagedWorktree]
	WorktreeBusy              *ui.Signal[bool]
	WorktreeRemoveDialogOpen  *ui.Signal[bool]
	PendingRemoveWorktree     *ui.Signal[*app.ManagedWorktree]
	PendingRemoveDeleteBranch *ui.Signal[bool]
	ViewedDiffHashes          *ui.Signal[map[string]string]
	PRPopoverOpen             *ui.Signal[bool]
	PRStatus                  *ui.Signal[*app.RepoPRStatus]
	PRLoading                 *ui.Signal[bool]
}

// NewGitOpsState 创建初始化完备的 GitOpsState。
func NewGitOpsState() *GitOpsState {
	return &GitOpsState{
		CommitMessage:             ui.NewSignal(""),
		GitOpBusy:                 ui.NewSignal(false),
		BranchPopoverOpen:         ui.NewSignal(false),
		Branches:                  ui.NewSignalFunc([]app.BranchEntry(nil), nil),
		BranchQuery:               ui.NewSignal(""),
		BranchBusy:                ui.NewSignal(false),
		StashPopoverOpen:          ui.NewSignal(false),
		Stashes:                   ui.NewSignalFunc([]app.StashEntry(nil), nil),
		StashMessage:              ui.NewSignal(""),
		StashIncludeUntracked:     ui.NewSignal(true),
		StashDropDialogOpen:       ui.NewSignal(false),
		PendingDropStashRef:       ui.NewSignal(""),
		WorktreeModalOpen:         ui.NewSignal(false),
		Worktrees:                 ui.NewSignalFunc([]app.ManagedWorktree(nil), nil),
		WorktreeBusy:              ui.NewSignal(false),
		WorktreeRemoveDialogOpen:  ui.NewSignal(false),
		PendingRemoveWorktree:     ui.NewSignalFunc[*app.ManagedWorktree](nil, nil),
		PendingRemoveDeleteBranch: ui.NewSignal(false),
		ViewedDiffHashes:          ui.NewSignalFunc(map[string]string{}, nil),
		PRPopoverOpen:             ui.NewSignal(false),
		PRStatus:                  ui.NewSignalFunc[*app.RepoPRStatus](nil, nil),
		PRLoading:                 ui.NewSignal(false),
	}
}
