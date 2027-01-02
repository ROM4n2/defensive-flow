package views

import (
	"strings"
	"sync"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// Actions 封装视图层向控制器或测试替身派发的用户意图回调。
type Actions struct {
	OnAddProject      func()
	OnRefreshProjects func()
	OnSelectProject   func(repo string)
	OnRemoveProject   func(repo string)
	OnRestoreProject  func(repo string)
	OnNewSession      func(repo, openingMessage string)
	OnSelectSession   func(sessionID string)
	OnDeleteSession   func(sessionID string)
	OnOpenTerminal    func(dir string)
	OnSendMain        func(message, overrideProfile string)
	OnCancelMain      func()
	OnRunVerify       func()
	OnStartTributary        func(title, brief, workerProfile string)
	OnStartTributaryFromSHA func(baseSHA, title, brief, workerProfile string)
	OnSelectLane            func(laneID string)
	OnSendTrib        func(tribID, message string)
	OnCancelTrib      func(tribID string)
	OnVerifyTrib      func(tribID string)
	OnAbsorbTrib      func(tribID string)
	OnLaunchProposal  func(messageID, proposalID, workerProfile string)
	OnDismissProposal func(messageID, proposalID string)
	OnConfirmClose    func()
	OnCancelClose     func()
	OnPlaceholder     func(feature string)
	OnAdjustFontScale func(delta int)
	OnResetFontScale  func()
	InspectorActions
	DeliveryActions
	AdminActions
	ControlsActions
	ChatFlowActions
	DFSActions
	ReviewQueueActions
	TerminalActions
	ComposerMediaActions
	NavigationActions
	GitOpsActions
	QuotaActions
	SideChatActions
	OnAskSideChat func(app.SessionMessage)
}

// UIState 集中持有 Wave M1/M2 原生桌面视图的全部响应式信号与滚动/Markdown 状态。
type UIState struct {
	Projects         *ui.Signal[[]app.ProjectGroup]
	ArchivedProjects *ui.Signal[[]app.ProjectGroup]
	Sessions         *ui.Signal[[]app.SessionSummary]
	// SidebarExternalSessions 按项目仓库键缓存已扫描到的外部 CLI 近期会话，供侧栏常驻显示。
	SidebarExternalSessions *ui.Signal[map[string][]app.ExternalSessionItem]
	Agents           *ui.Signal[[]app.AgentAvailability]
	SelectedRepo     *ui.Signal[string]
	ProjectInfo      *ui.Signal[*app.ProjectInfo]
	ActiveSession    *ui.Signal[*app.SessionView]
	TributaryViews   *ui.Signal[map[string]app.TributaryView]
	ActiveLane       *ui.Signal[string]
	LeftCollapsed    *ui.Signal[bool]
	SidebarWidth     *ui.Signal[float32]
	ClosedGroups     *ui.Signal[map[string]bool]
	LoadingProjects  *ui.Signal[bool]
	CreatingSession  *ui.Signal[bool]
	ProjectPrompt    *ui.Signal[string]
	StatusNotice     *ui.Signal[string]
	LastError        *ui.Signal[*app.AppError]
	CloseConfirmOpen *ui.Signal[bool]
	ThemeMode        *ui.Signal[string]
	FontScale        *ui.Signal[float32]

	// Wave M1 M3：会话/泳道隔离发送状态、补全、执行过程栏折叠与提案状态信号。
	DraftMain           *ui.Signal[string]
	DraftTrib           *ui.Signal[string]
	DraftByTrib         *ui.Signal[map[string]string]
	SelectedProfile     *ui.Signal[string]
	WorkerProfile       *ui.Signal[string]
	ShowBranchDrawer    *ui.Signal[bool]
	BranchTitle         *ui.Signal[string]
	BranchBrief         *ui.Signal[string]
	BranchBaseSHA       *ui.Signal[string]
	BranchLaunching     *ui.Signal[bool]
	MainSending         *ui.Signal[map[string]bool]
	OptimisticMain      *ui.Signal[map[string]string]
	TribSending         *ui.Signal[map[string]bool]
	OptimisticTrib      *ui.Signal[map[string]string]
	TribBusy            *ui.Signal[map[string]bool]
	Streams             *ui.Signal[map[string]controller.LaneStreamState]
	CompletionIdx       *ui.Signal[int]
	CompletionDismissed *ui.Signal[bool]
	ProcessBarOpen      *ui.Signal[map[string]bool]
	ProcessBarToolIdx   *ui.Signal[map[string]int]
	ProposalBusy        *ui.Signal[map[string]bool]
	Snapshot            *ui.Signal[workflow.SessionSnapshot]

	proposalSigMu sync.Mutex
	proposalSigs  map[string]*ui.Signal[string]

	MDOptions     markdown.Options
	ChatMDOptions markdown.Options
	ChatScroll    *ui.ScrollState
	Inspector     *InspectorState
	Delivery      *DeliveryState
	Admin         *AdminState
	Controls      *ControlsState
	ChatFlow      *ChatFlowState
	DFS           *DFSState
	ReviewQueue   *ReviewQueueState
	Terminal      *TerminalState
	Media         *ComposerMediaState
	Nav           *NavigationState
	GitOps        *GitOpsState
	Quota         *QuotaState
	SideChat      *SideChatState
	Artifacts     *ArtifactPreviewState
}

// NewUIState 创建初始化完备的 UIState 实例。
func NewUIState() *UIState {
	return &UIState{
		Projects:            ui.NewSignalFunc([]app.ProjectGroup{}, nil),
		ArchivedProjects:    ui.NewSignalFunc([]app.ProjectGroup{}, nil),
		SidebarExternalSessions: ui.NewSignalFunc(map[string][]app.ExternalSessionItem{}, nil),
		Sessions:            ui.NewSignalFunc([]app.SessionSummary{}, nil),
		Agents:              ui.NewSignalFunc([]app.AgentAvailability{}, nil),
		SelectedRepo:        ui.NewSignal(""),
		ProjectInfo:         ui.NewSignalFunc[*app.ProjectInfo](nil, nil),
		ActiveSession:       ui.NewSignalFunc[*app.SessionView](nil, nil),
		TributaryViews:      ui.NewSignalFunc(map[string]app.TributaryView{}, nil),
		ActiveLane:          ui.NewSignal("main"),
		LeftCollapsed:       ui.NewSignal(false),
		SidebarWidth:        ui.NewSignal[float32](264),
		ClosedGroups:        ui.NewSignalFunc(map[string]bool{}, nil),
		LoadingProjects:     ui.NewSignal(false),
		CreatingSession:     ui.NewSignal(false),
		ProjectPrompt:       ui.NewSignal(""),
		StatusNotice:        ui.NewSignal(""),
		LastError:           ui.NewSignalFunc[*app.AppError](nil, nil),
		CloseConfirmOpen:    ui.NewSignal(false),
		ThemeMode:           ui.NewSignal(app.ThemeSystem),
		FontScale:           ui.NewSignal[float32](workflow.DefaultFontScale),
		DraftMain:           ui.NewSignal(""),
		DraftTrib:           ui.NewSignal(""),
		DraftByTrib:         ui.NewSignalFunc(map[string]string{}, nil),
		SelectedProfile:     ui.NewSignal(""),
		WorkerProfile:       ui.NewSignal("codex-cli"),
		ShowBranchDrawer:    ui.NewSignal(false),
		BranchTitle:         ui.NewSignal(""),
		BranchBrief:         ui.NewSignal(""),
		BranchBaseSHA:       ui.NewSignal(""),
		BranchLaunching:     ui.NewSignal(false),
		MainSending:         ui.NewSignalFunc(map[string]bool{}, nil),
		OptimisticMain:      ui.NewSignalFunc(map[string]string{}, nil),
		TribSending:         ui.NewSignalFunc(map[string]bool{}, nil),
		OptimisticTrib:      ui.NewSignalFunc(map[string]string{}, nil),
		TribBusy:            ui.NewSignalFunc(map[string]bool{}, nil),
		Streams:             ui.NewSignalFunc(map[string]controller.LaneStreamState{}, nil),
		CompletionIdx:       ui.NewSignal(0),
		CompletionDismissed: ui.NewSignal(false),
		ProcessBarOpen:      ui.NewSignalFunc(map[string]bool{}, nil),
		ProcessBarToolIdx:   ui.NewSignalFunc(map[string]int{}, nil),
		ProposalBusy:        ui.NewSignalFunc(map[string]bool{}, nil),
		proposalSigs:        make(map[string]*ui.Signal[string]),
		Snapshot: ui.NewSignalFunc(workflow.SessionSnapshot{
			SchemaVersion:  workflow.SnapshotSchemaVersion,
			MainPhase:      workflow.PhaseIdle,
			Tributaries:    []workflow.TributarySnapshot{},
			PendingActions: []workflow.PendingAction{},
		}, nil),
		ChatMDOptions: markdown.Options{PreserveLineBreaks: true},
		ChatScroll:    ui.NewScrollState(),
		Inspector:     NewInspectorState(),
		Delivery:      NewDeliveryState(),
		Admin:         NewAdminState(),
		Controls:      NewControlsState(),
		ChatFlow:      NewChatFlowState(),
		DFS:           NewDFSState(),
		ReviewQueue:   NewReviewQueueState(),
		Terminal:      NewTerminalState(),
		Media:         NewComposerMediaState(),
		Nav:           NewNavigationState(),
		GitOps:        NewGitOpsState(),
		Quota:         NewQuotaState(),
		SideChat:      NewSideChatState(),
		Artifacts:     NewArtifactPreviewState(),
	}
}

func (u *UIState) SetMainSending(sessionID string, busy bool) {
	setBoolEntry(u.MainSending, sessionID, busy)
}

func (u *UIState) SetOptimisticMain(sessionID, msg string) {
	setStringEntry(u.OptimisticMain, sessionID, msg)
}

func (u *UIState) SetTribSending(laneKey string, busy bool) {
	setBoolEntry(u.TribSending, laneKey, busy)
}

func (u *UIState) SetOptimisticTrib(laneKey, msg string) {
	setStringEntry(u.OptimisticTrib, laneKey, msg)
}

func (u *UIState) SetTribBusy(key string, busy bool) {
	setBoolEntry(u.TribBusy, key, busy)
}

func (u *UIState) SetProposalBusy(proposalID string, busy bool) {
	setBoolEntry(u.ProposalBusy, proposalID, busy)
}

func (u *UIState) ToggleGroup(repo string) {
	next := cloneBoolMap(u.ClosedGroups.Peek())
	next[repo] = !next[repo]
	u.ClosedGroups.Set(next)
}

// ToggleProcessBar 按 messageId 独立切换执行过程栏展开状态，绝不受流式 delta 干扰。
func (u *UIState) ToggleProcessBar(messageID string) {
	next := cloneBoolMap(u.ProcessBarOpen.Peek())
	next[messageID] = !next[messageID]
	u.ProcessBarOpen.Set(next)
}

// SelectProcessTool 按 messageId 独立记录选中的工具胶囊索引（-1 表示取消选中）。
func (u *UIState) SelectProcessTool(messageID string, idx int) {
	next := cloneIntMap(u.ProcessBarToolIdx.Peek())
	if cur, ok := next[messageID]; ok && cur == idx {
		next[messageID] = -1
	} else {
		next[messageID] = idx
	}
	u.ProcessBarToolIdx.Set(next)
}

// SetLaneStream 写入单条泳道流式快照；若 Done=true 则按 sessionID/laneKey 精准清除乐观气泡。
func (u *UIState) SetLaneStream(laneKey string, st controller.LaneStreamState) {
	next := cloneStreamMap(u.Streams.Peek())
	if st.Done {
		delete(next, laneKey)
		if sid, lid, ok := strings.Cut(laneKey, ":"); ok && lid == "main" {
			setStringEntry(u.OptimisticMain, sid, "")
		} else if ok {
			setStringEntry(u.OptimisticTrib, laneKey, "")
		}
	} else {
		next[laneKey] = st
	}
	u.Streams.Set(next)
}

// ResetChatScroll 在切换泳道或会话时恢复贴底跟随并滚到对话流底部。
func (u *UIState) ResetChatScroll() { u.ScrollChatToBottom() }

// SwitchLane 保存当前支流草稿并切换至目标泳道（仅在事件处理器中调用）。
func (u *UIState) SwitchLane(nextLane string) {
	prev := u.ActiveLane.Peek()
	if prev != "" && prev != "main" {
		m := cloneStringMap(u.DraftByTrib.Peek())
		m[prev] = u.DraftTrib.Peek()
		u.DraftByTrib.Set(m)
	}
	u.ActiveLane.Set(nextLane)
	if nextLane != "main" {
		u.DraftTrib.Set(u.DraftByTrib.Peek()[nextLane])
	}
	u.CompletionDismissed.Set(false)
	u.CompletionIdx.Set(0)
	u.ResetChatScroll()
}

// ProposalWorkerSignal 返回指定提案卡片稳定的 Worker 选择信号（不在构建期写入）。
func (u *UIState) ProposalWorkerSignal(proposalID, fallback string) *ui.Signal[string] {
	u.proposalSigMu.Lock()
	defer u.proposalSigMu.Unlock()
	if sig, ok := u.proposalSigs[proposalID]; ok {
		return sig
	}
	sig := ui.NewSignal(fallback)
	u.proposalSigs[proposalID] = sig
	return sig
}

// SyncThemeMode 规范化并同步根外观主题模式信号。
func (u *UIState) SyncThemeMode(mode string) {
	if mode != app.ThemeLight && mode != app.ThemeDark {
		mode = app.ThemeSystem
	}
	u.ThemeMode.Set(mode)
}

// SyncSettings 同步工作台偏好设置至管理面板与根主题信号。
func (u *UIState) SyncSettings(ws app.WorkbenchSettings) {
	u.Admin.SyncSettings(ws)
	u.SyncThemeMode(ws.ThemeMode)
	if u.Controls != nil && u.Controls.FavoriteModels != nil {
		favs := make([]string, len(ws.FavoriteModels))
		copy(favs, ws.FavoriteModels)
		u.Controls.FavoriteModels.Set(favs)
	}
	if u.Quota != nil {
		u.Quota.SyncSettings(ws)
	}
}
