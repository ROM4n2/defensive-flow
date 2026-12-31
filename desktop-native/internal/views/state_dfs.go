package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/egoist/mygo/ui"
)

// DFSActions 封装可选 dfs-cli 工具链联动意图回调。
type DFSActions struct {
	OnRefreshDFSStatus  func()
	OnRunDFSCommand     func(action string)
	OnPreviewDFSToml    func()
	OnWriteDFSToml      func(content string, overwrite bool)
	OnCopyDFSMarkdown   func(md string)
	OnCopyDFSIssueDraft func(draft string)
	OnCopyDFSAdvisory   func(content string)
}

// DFSState 持有当前仓库的 dfs-cli 回执观测、诊断与 .dfs.toml 预览状态。
type DFSState struct {
	ModalOpen         *ui.Signal[bool]
	Repo              *ui.Signal[string]
	Status            *ui.Signal[*app.DFSRepoStatus]
	Loading           *ui.Signal[bool]
	RunningAction     *ui.Signal[string] // "" | "run" | "check-ci"
	LastResult        *ui.Signal[*app.DFSCommandResult]
	Error             *ui.Signal[string]
	TomlPreviewOpen   *ui.Signal[bool]
	TomlDraft          *ui.Signal[string]
	TomlNotice         *ui.Signal[string]
	TomlAdvisory       *ui.Signal[string]
	TomlAdvisoryNotice *ui.Signal[string]
	TomlAlreadyExists  *ui.Signal[bool]
	TomlLoading       *ui.Signal[bool]
	TomlSaving        *ui.Signal[bool]
}

// NewDFSState 创建初始化完备的 DFSState。
func NewDFSState() *DFSState {
	return &DFSState{
		ModalOpen:         ui.NewSignal(false),
		Repo:              ui.NewSignal(""),
		Status:            ui.NewSignalFunc[*app.DFSRepoStatus](nil, nil),
		Loading:           ui.NewSignal(false),
		RunningAction:     ui.NewSignal(""),
		LastResult:        ui.NewSignalFunc[*app.DFSCommandResult](nil, nil),
		Error:             ui.NewSignal(""),
		TomlPreviewOpen:   ui.NewSignal(false),
		TomlDraft:          ui.NewSignal(""),
		TomlNotice:         ui.NewSignal(""),
		TomlAdvisory:       ui.NewSignal(""),
		TomlAdvisoryNotice: ui.NewSignal(""),
		TomlAlreadyExists:  ui.NewSignal(false),
		TomlLoading:       ui.NewSignal(false),
		TomlSaving:        ui.NewSignal(false),
	}
}

// ResetForRepo 在切换仓库时清空旧仓库的回执与 .dfs.toml 预览状态。
func (d *DFSState) ResetForRepo(repo string) {
	if d == nil {
		return
	}
	d.Repo.Set(repo)
	d.Status.Set(nil)
	d.Loading.Set(false)
	d.RunningAction.Set("")
	d.LastResult.Set(nil)
	d.Error.Set("")
	d.TomlPreviewOpen.Set(false)
	d.TomlDraft.Set("")
	d.TomlNotice.Set("")
	d.TomlAdvisory.Set("")
	d.TomlAdvisoryNotice.Set("")
	d.TomlAlreadyExists.Set(false)
	d.TomlLoading.Set(false)
	d.TomlSaving.Set(false)
}
