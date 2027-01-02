package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// QuotaActions 封装本地订阅额度胶囊、明细浮层与刷新操作回调。
type QuotaActions struct {
	OnRefreshQuotas     func(force bool)
	OnOpenQuotaSettings func()
}

// QuotaState 集中持有本地订阅额度胶囊与设置草稿的响应式信号。
// 当前以独立结构体暴露，供集成阶段零冲突挂载到 UIState。
type QuotaState struct {
	Overview           *ui.Signal[workflow.QuotaOverview]
	Loading            *ui.Signal[bool]
	PopoverOpen        *ui.Signal[bool]
	Hidden             *ui.Signal[bool]
	CLIProbeEnabled    *ui.Signal[bool]
	SettingsShowQuotas *ui.Signal[bool]
	SettingsCLIProbe   *ui.Signal[bool]
	Error              *ui.Signal[string]
}

// NewQuotaState 创建默认配置的本地订阅额度状态（默认显示胶囊、默认关闭 CLI 探针）。
func NewQuotaState() *QuotaState {
	return &QuotaState{
		Overview:           ui.NewSignalFunc(workflow.QuotaOverview{}, nil),
		Loading:            ui.NewSignal(false),
		PopoverOpen:        ui.NewSignal(false),
		Hidden:             ui.NewSignal(false),
		CLIProbeEnabled:    ui.NewSignal(false),
		SettingsShowQuotas: ui.NewSignal(true),
		SettingsCLIProbe:   ui.NewSignal(false),
		Error:              ui.NewSignal(""),
	}
}

// SyncSettings 将持久化工作台偏好同步到额度展示与设置草稿信号。
func (q *QuotaState) SyncSettings(ws app.WorkbenchSettings) {
	if q == nil {
		return
	}
	q.Hidden.Set(ws.HideSubscriptionQuotas)
	q.CLIProbeEnabled.Set(ws.EnableCLIQuotaProbe)
	q.SettingsShowQuotas.Set(!ws.HideSubscriptionQuotas)
	q.SettingsCLIProbe.Set(ws.EnableCLIQuotaProbe)
	if ws.HideSubscriptionQuotas {
		q.PopoverOpen.Set(false)
	}
}

// ResetDraftFromPersisted 在设置弹窗打开或取消时将草稿开关还原为持久化配置。
func (q *QuotaState) ResetDraftFromPersisted(ws *app.WorkbenchSettings) {
	if q == nil {
		return
	}
	if ws == nil {
		q.SettingsShowQuotas.Set(true)
		q.SettingsCLIProbe.Set(false)
		return
	}
	q.SettingsShowQuotas.Set(!ws.HideSubscriptionQuotas)
	q.SettingsCLIProbe.Set(ws.EnableCLIQuotaProbe)
}

// ApplySettingsPatch 将设置弹窗内的额度开关草稿写入 UpdateSettingsRequest。
func (q *QuotaState) ApplySettingsPatch(req *app.UpdateSettingsRequest) {
	if q == nil || req == nil {
		return
	}
	hide := !q.SettingsShowQuotas.Peek()
	probe := q.SettingsCLIProbe.Peek()
	req.HideSubscriptionQuotas = &hide
	req.EnableCLIQuotaProbe = &probe
}
