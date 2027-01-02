package views

import (
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

const skipReviewerOption = "（跳过审查）"

// AdminActions 封装 Wave M3 Agents 管理、设置、诊断日志、命令面板与 panic 边界意图回调。
type AdminActions struct {
	OnOpenAgents        func()
	OnBackToWorkbench   func()
	OnRefreshAgents     func()
	OnSaveDefaultRoles  func(workflow.RoleBindings)
	OnSaveCustomAgent             func(app.AgentProfile)
	OnDeleteCustomAgent           func(id string)
	OnDeleteCustomAgentWithFallback func(id, fallbackID string)
	OnTestAgent                   func(profileID string)
	OnOpenSettings                func()
	OnSaveSettings                func(app.UpdateSettingsRequest)
	OnRefreshDiagLog              func()
	OnCopyDiagLog       func(rawTail string)
	OnExportDiagLog     func()
	OnOpenPalette       func()
	OnRunPaletteCommand func(commandID string)
	OnToggleTheme       func()
	OnRenderPanic       func(message, stack string)
	SpeechSettingsActions
}

// AdminState 持有 Wave M3 管理视图、设置弹窗、诊断日志、命令面板与错误边界状态信号。
type AdminState struct {
	ActiveView           *ui.Signal[string]
	AgentsCatalog        *ui.Signal[*app.AgentsCatalogResult]
	AgentsBusy           *ui.Signal[bool]
	RolePlanner          *ui.Signal[string]
	RoleBuilder          *ui.Signal[string]
	RoleReviewer         *ui.Signal[string]
	FormID               *ui.Signal[string]
	FormLabel            *ui.Signal[string]
	FormProtocol         *ui.Signal[string]
	FormDriver           *ui.Signal[string]
	FormCommand          *ui.Signal[string]
	FormArgs             *ui.Signal[string]
	FormRolePlanner      *ui.Signal[bool]
	FormRoleBuilder      *ui.Signal[bool]
	FormRoleReviewer     *ui.Signal[bool]
	PendingDeleteAgentID  *ui.Signal[string]
	DeleteConfirmOpen     *ui.Signal[bool]
	ShowUninstalledAgents *ui.Signal[bool]

	SettingsOpen           *ui.Signal[bool]
	Settings               *ui.Signal[*app.WorkbenchSettings]
	SettingsDispatchMode   *ui.Signal[int]
	SettingsThemeMode      *ui.Signal[int]
	SettingsMainReadOnly   *ui.Signal[bool]
	SettingsCoordinatorMCP *ui.Signal[bool]
	SettingsSidebarExternal *ui.Signal[bool]
	SettingsExternalMCPs   *ui.Signal[[]workflow.ExternalMCPServer]
	MCPFormName            *ui.Signal[string]
	MCPFormTransport       *ui.Signal[int]
	MCPFormCommand         *ui.Signal[string]
	MCPFormArgs            *ui.Signal[string]
	MCPFormURL             *ui.Signal[string]
	MCPFormRepoScope       *ui.Signal[string]
	MCPFormError           *ui.Signal[string]
	SettingsSaving         *ui.Signal[bool]
	Speech                 *SpeechSettingsState
	Extensions             *ui.Signal[app.ExtensionCatalog]
	DiagLog              *ui.Signal[*app.DiagLogView]
	DiagLoading          *ui.Signal[bool]
	DiagNotice           *ui.Signal[string]
	DiagError            *ui.Signal[string]

	PaletteOpen        *ui.Signal[bool]
	PaletteQuery       *ui.Signal[string]
	PaletteSelectedIdx *ui.Signal[int]

	PanicActive  *ui.Signal[bool]
	PanicMessage *ui.Signal[string]
	PanicStack   *ui.Signal[string]
	PanicSeq     *ui.Signal[int]
}

// NewAdminState 创建初始化完备的管理与浮层状态。
func NewAdminState() *AdminState {
	return &AdminState{
		ActiveView:           ui.NewSignal("workbench"),
		AgentsCatalog:        ui.NewSignalFunc[*app.AgentsCatalogResult](nil, nil),
		AgentsBusy:           ui.NewSignal(false),
		RolePlanner:          ui.NewSignal("claude-cli"),
		RoleBuilder:          ui.NewSignal("codex-cli"),
		RoleReviewer:         ui.NewSignal("claude-cli"),
		FormID:               ui.NewSignal(""),
		FormLabel:            ui.NewSignal(""),
		FormProtocol:         ui.NewSignal("acp"),
		FormDriver:           ui.NewSignal("acp"),
		FormCommand:          ui.NewSignal(""),
		FormArgs:             ui.NewSignal(""),
		FormRolePlanner:      ui.NewSignal(true),
		FormRoleBuilder:      ui.NewSignal(true),
		FormRoleReviewer:     ui.NewSignal(true),
		PendingDeleteAgentID:  ui.NewSignal(""),
		DeleteConfirmOpen:     ui.NewSignal(false),
		ShowUninstalledAgents: ui.NewSignal(false),
		SettingsOpen:           ui.NewSignal(false),
		Settings:               ui.NewSignalFunc[*app.WorkbenchSettings](nil, nil),
		SettingsDispatchMode:   ui.NewSignal(0),
		SettingsThemeMode:      ui.NewSignal(0),
		SettingsMainReadOnly:   ui.NewSignal(false),
		SettingsCoordinatorMCP: ui.NewSignal(false),
		SettingsSidebarExternal: ui.NewSignal(false),
		SettingsExternalMCPs:   ui.NewSignalFunc([]workflow.ExternalMCPServer(nil), nil),
		MCPFormName:            ui.NewSignal(""),
		MCPFormTransport:       ui.NewSignal(0),
		MCPFormCommand:         ui.NewSignal(""),
		MCPFormArgs:            ui.NewSignal(""),
		MCPFormURL:             ui.NewSignal(""),
		MCPFormRepoScope:       ui.NewSignal(""),
		MCPFormError:           ui.NewSignal(""),
		SettingsSaving:         ui.NewSignal(false),
		Speech:                 NewSpeechSettingsState(),
		Extensions:             ui.NewSignalFunc(app.ExtensionCatalog{}, nil),
		DiagLog:              ui.NewSignalFunc[*app.DiagLogView](nil, nil),
		DiagLoading:          ui.NewSignal(false),
		DiagNotice:           ui.NewSignal(""),
		DiagError:            ui.NewSignal(""),
		PaletteOpen:          ui.NewSignal(false),
		PaletteQuery:         ui.NewSignal(""),
		PaletteSelectedIdx:   ui.NewSignal(0),
		PanicActive:          ui.NewSignal(false),
		PanicMessage:         ui.NewSignal(""),
		PanicStack:           ui.NewSignal(""),
		PanicSeq:             ui.NewSignal(0),
	}
}

// SyncAgentsCatalog 更新 Agent 目录快照并同步默认角色选择信号。
func (a *AdminState) SyncAgentsCatalog(cat app.AgentsCatalogResult) {
	cp := cat
	a.AgentsCatalog.Set(&cp)
	if cat.DefaultRoles.Planner != "" {
		a.RolePlanner.Set(cat.DefaultRoles.Planner)
	}
	if cat.DefaultRoles.Builder != "" {
		a.RoleBuilder.Set(cat.DefaultRoles.Builder)
	}
	if cat.DefaultRoles.Reviewer == "" {
		a.RoleReviewer.Set(skipReviewerOption)
	} else {
		a.RoleReviewer.Set(cat.DefaultRoles.Reviewer)
	}
}

// ResetAgentForm 清空自定义 Agent 新增表单。
func (a *AdminState) ResetAgentForm() {
	a.FormID.Set("")
	a.FormLabel.Set("")
	a.FormCommand.Set("")
	a.FormArgs.Set("")
}

// SyncSettings 同步工作台偏好设置与派发模式、主题模式分段控件索引。
func (a *AdminState) SyncSettings(ws app.WorkbenchSettings) {
	cp := ws
	a.Settings.Set(&cp)
	if ws.BranchDispatchMode == app.BranchDispatchConfirm {
		a.SettingsDispatchMode.Set(1)
	} else {
		a.SettingsDispatchMode.Set(0)
	}
	switch ws.ThemeMode {
	case app.ThemeLight:
		a.SettingsThemeMode.Set(1)
	case app.ThemeDark:
		a.SettingsThemeMode.Set(2)
	default:
		a.SettingsThemeMode.Set(0)
	}
	a.SettingsMainReadOnly.Set(ws.ExperimentalMainReadOnly)
	a.SettingsCoordinatorMCP.Set(ws.CoordinatorMCPEnabled)
	a.SettingsSidebarExternal.Set(ws.SidebarExternalSessions)
	a.SettingsExternalMCPs.Set(workflow.CloneExternalMCPServers(ws.ExternalMCPServers))
	a.Speech.SyncFromConfig(ws.Speech)
}
