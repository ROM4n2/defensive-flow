package views

import (
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

// ControlsActions 封装会话原生控制（模型/思考等级/模式切换、Profile 切换、权限审批与语音听写）意图回调。
type ControlsActions struct {
	OnSetConfigOption     func(configID, value string)
	OnSetMode             func(modeID string)
	OnSelectProfile       func(profileID string)
	OnRespondPermission   func(reqID, optionID string, cancelled bool)
	OnToggleVoice         func()
	OnCancelVoice         func()
	OnToggleFavoriteModel func(modelValue string)
	OnTriggerCompact      func()
	OnStartFreshSession   func()
}

// ControlsState 持有当前活动会话/泳道的原生控制能力快照、待审批权限请求、语音听写与忙碌态。
type ControlsState struct {
	Snapshot              *ui.Signal[workflow.SessionControlsSnapshot]
	PendingPermissions    *ui.Signal[[]workflow.PermissionPrompt]
	PendingPermsBySession *ui.Signal[map[string][]workflow.PermissionPrompt]
	Loading               *ui.Signal[bool]
	Busy               *ui.Signal[bool]
	Error              *ui.Signal[string]
	ContextPopoverOpen *ui.Signal[bool]

	VoiceAvailable     *ui.Signal[bool]
	VoiceProviderLabel *ui.Signal[string]
	VoicePhase         *ui.Signal[string] // "idle" | "recording" | "transcribing"
	VoiceLevel         *ui.Signal[float32]
	VoiceElapsedSec    *ui.Signal[int]
	VoiceError         *ui.Signal[string]

	ModelPickerOpen     *ui.Signal[bool]
	ModelPickerQuery    *ui.Signal[string]
	ModelPickerConfigID *ui.Signal[string]
	FavoriteModels      *ui.Signal[[]string]
}

// NewControlsState 创建初始化完备的 ControlsState。
func NewControlsState() *ControlsState {
	return &ControlsState{
		Snapshot:              ui.NewSignalFunc(workflow.SessionControlsSnapshot{}, nil),
		PendingPermissions:    ui.NewSignalFunc([]workflow.PermissionPrompt{}, nil),
		PendingPermsBySession: ui.NewSignalFunc(map[string][]workflow.PermissionPrompt{}, nil),
		Loading:               ui.NewSignal(false),
		Busy:               ui.NewSignal(false),
		Error:              ui.NewSignal(""),
		ContextPopoverOpen: ui.NewSignal(false),
		VoiceAvailable:     ui.NewSignal(false),
		VoiceProviderLabel: ui.NewSignal(""),
		VoicePhase:         ui.NewSignal("idle"),
		VoiceLevel:         ui.NewSignal[float32](0),
		VoiceElapsedSec:    ui.NewSignal(0),
		VoiceError:         ui.NewSignal(""),
		ModelPickerOpen:     ui.NewSignal(false),
		ModelPickerQuery:    ui.NewSignal(""),
		ModelPickerConfigID: ui.NewSignal(""),
		FavoriteModels:      ui.NewSignalFunc([]string{}, nil),
	}
}

// Reset 在切换会话或泳道时清空旧的原生控制快照、待审批列表与语音听写状态。
func (c *ControlsState) Reset() {
	if c == nil {
		return
	}
	c.Snapshot.Set(workflow.SessionControlsSnapshot{})
	c.PendingPermissions.Set([]workflow.PermissionPrompt{})
	c.Loading.Set(false)
	c.Busy.Set(false)
	c.Error.Set("")
	c.ContextPopoverOpen.Set(false)
	c.VoiceAvailable.Set(false)
	c.VoiceProviderLabel.Set("")
	c.VoicePhase.Set("idle")
	c.VoiceLevel.Set(0)
	c.VoiceElapsedSec.Set(0)
	c.VoiceError.Set("")
}
