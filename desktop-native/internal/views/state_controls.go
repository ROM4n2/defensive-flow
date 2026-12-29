package views

import (
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// ControlsActions 封装会话原生控制（模型/思考等级/模式切换、Profile 切换与权限审批）意图回调。
type ControlsActions struct {
	OnSetConfigOption   func(configID, value string)
	OnSetMode           func(modeID string)
	OnSelectProfile     func(profileID string)
	OnRespondPermission func(reqID, optionID string, cancelled bool)
}

// ControlsState 持有当前活动会话/泳道的原生控制能力快照、待审批权限请求与忙碌态。
type ControlsState struct {
	Snapshot           *ui.Signal[workflow.SessionControlsSnapshot]
	PendingPermissions *ui.Signal[[]workflow.PermissionPrompt]
	Loading            *ui.Signal[bool]
	Busy               *ui.Signal[bool]
	Error              *ui.Signal[string]
}

// NewControlsState 创建初始化完备的 ControlsState。
func NewControlsState() *ControlsState {
	return &ControlsState{
		Snapshot:           ui.NewSignalFunc(workflow.SessionControlsSnapshot{}, nil),
		PendingPermissions: ui.NewSignalFunc([]workflow.PermissionPrompt{}, nil),
		Loading:            ui.NewSignal(false),
		Busy:               ui.NewSignal(false),
		Error:              ui.NewSignal(""),
	}
}

// Reset 在切换会话或泳道时清空旧的原生控制快照与待审批列表。
func (c *ControlsState) Reset() {
	if c == nil {
		return
	}
	c.Snapshot.Set(workflow.SessionControlsSnapshot{})
	c.PendingPermissions.Set([]workflow.PermissionPrompt{})
	c.Loading.Set(false)
	c.Busy.Set(false)
	c.Error.Set("")
}
