package views

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/desktop-native/internal/controller"
	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

var (
	jadeColor   = s.RGB(18, 128, 96)
	jadeBgSoft  = s.RGBA(18, 128, 96, 0.12)
	amberBgSoft = s.RGBA(217, 119, 6, 0.14)
	dangerSoft  = s.RGBA(220, 38, 38, 0.12)
)

// Actions 封装视图层向控制器或测试替身派发的用户意图回调。
type Actions struct {
	OnAddProject      func()
	OnRefreshProjects func()
	OnSelectProject   func(repo string)
	OnRemoveProject   func(repo string)
	OnNewSession      func(repo, openingMessage string)
	OnSelectSession   func(sessionID string)
	OnDeleteSession   func(sessionID string)
	OnOpenTerminal    func(dir string)
	OnSendMain        func(message, overrideProfile string)
	OnCancelMain      func()
	OnRunVerify       func()
	OnStartTributary  func(title, brief, workerProfile string)
	OnSelectLane      func(laneID string)
	OnSendTrib        func(tribID, message string)
	OnCancelTrib      func(tribID string)
	OnVerifyTrib      func(tribID string)
	OnAbsorbTrib      func(tribID string)
	OnLaunchProposal  func(messageID, proposalID, workerProfile string)
	OnDismissProposal func(messageID, proposalID string)
	OnConfirmClose    func()
	OnCancelClose     func()
	OnPlaceholder     func(feature string)
	InspectorActions
	DeliveryActions
	AdminActions
}

// UIState 集中持有 Wave M1/M2 原生桌面视图的全部响应式信号与滚动/Markdown 状态。
type UIState struct {
	Projects         *ui.Signal[[]app.ProjectGroup]
	Sessions         *ui.Signal[[]app.SessionSummary]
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

	// Wave M1 M3：会话/泳道隔离发送状态、补全、执行过程栏折叠与提案状态信号。
	DraftMain           *ui.Signal[string]
	DraftTrib           *ui.Signal[string]
	DraftByTrib         *ui.Signal[map[string]string]
	SelectedProfile     *ui.Signal[string]
	WorkerProfile       *ui.Signal[string]
	ShowBranchDrawer    *ui.Signal[bool]
	BranchTitle         *ui.Signal[string]
	BranchBrief         *ui.Signal[string]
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

	MDOptions  markdown.Options
	ChatScroll *ui.ScrollState
	Inspector  *InspectorState
	Delivery   *DeliveryState
	Admin      *AdminState
}

// NewUIState 创建初始化完备的 UIState 实例。
func NewUIState() *UIState {
	return &UIState{
		Projects:            ui.NewSignalFunc([]app.ProjectGroup{}, nil),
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
		DraftMain:           ui.NewSignal(""),
		DraftTrib:           ui.NewSignal(""),
		DraftByTrib:         ui.NewSignalFunc(map[string]string{}, nil),
		SelectedProfile:     ui.NewSignal(""),
		WorkerProfile:       ui.NewSignal("codex-cli"),
		ShowBranchDrawer:    ui.NewSignal(false),
		BranchTitle:         ui.NewSignal(""),
		BranchBrief:         ui.NewSignal(""),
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
		ChatScroll: ui.NewScrollState(),
		Inspector:  NewInspectorState(),
		Delivery:   NewDeliveryState(),
		Admin:      NewAdminState(),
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

// ResetChatScroll 在切换泳道或会话时将对话滚动容器复位到顶部。
func (u *UIState) ResetChatScroll() { u.ChatScroll.ScrollTo(0, 0) }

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

func setBoolEntry(sig *ui.Signal[map[string]bool], key string, val bool) {
	next := cloneBoolMap(sig.Peek())
	if val {
		next[key] = true
	} else {
		delete(next, key)
	}
	sig.Set(next)
}

func setStringEntry(sig *ui.Signal[map[string]string], key, val string) {
	next := cloneStringMap(sig.Peek())
	if val != "" {
		next[key] = val
	} else {
		delete(next, key)
	}
	sig.Set(next)
}

func cloneBoolMap(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in)+1)
	maps.Copy(out, in)
	return out
}

func cloneStreamMap(in map[string]controller.LaneStreamState) map[string]controller.LaneStreamState {
	out := make(map[string]controller.LaneStreamState, len(in)+1)
	maps.Copy(out, in)
	return out
}

func shortRelativeTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	diff := time.Since(t)
	if diff < time.Minute {
		return "刚刚"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm", int(diff/time.Minute))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh", int(diff/time.Hour))
	}
	return fmt.Sprintf("%dd", int(diff/(24*time.Hour)))
}

func baseRepoName(repo string) string {
	cleaned := strings.TrimRight(strings.ReplaceAll(repo, "\\", "/"), "/")
	if idx := strings.LastIndexByte(cleaned, '/'); idx >= 0 && idx+1 < len(cleaned) {
		return cleaned[idx+1:]
	}
	return repo
}
