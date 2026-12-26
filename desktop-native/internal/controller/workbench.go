package controller

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Backend 收窄桌面控制器依赖的 L2 app.Service 端口，严禁穿透 L1 叶子包。
type Backend interface {
	ListProjects(ctx context.Context, repoFilter string) (app.ListProjectsResult, error)
	AddProject(ctx context.Context, repoPath string) (app.ProjectInfo, error)
	RemoveProject(repoPath string) (app.WorkbenchSettings, error)
	InspectProject(ctx context.Context, repoPath string) (app.ProjectInfo, error)
	GetSettings() (app.WorkbenchSettings, error)
	ProbeAgents(ctx context.Context) []app.AgentAvailability
	CreateSession(ctx context.Context, req app.CreateSessionRequest) (app.SessionView, error)
	ListSessions(repoFilter string) (app.ListSessionsResult, error)
	InspectSession(sessionID string) (app.SessionView, error)
	SendSessionMessage(ctx context.Context, req app.SendSessionMessageRequest) (app.SendSessionMessageResult, error)
	CancelSessionTurn(sessionID string) bool
	DeleteSession(ctx context.Context, sessionID string) error
	CloseSessions(ctx context.Context)
	StartTributary(ctx context.Context, req app.StartTributaryRequest) (app.StartTributaryResult, error)
	InspectTributary(sessionID, tribID string) (app.TributaryView, error)
	SendTributaryMessage(ctx context.Context, req app.SendTributaryMessageRequest) (app.SendTributaryMessageResult, error)
	CancelTributaryTurn(sessionID, tribID string) bool
	RunTributaryVerify(ctx context.Context, req app.RunTributaryVerifyRequest) (app.RunTributaryVerifyResult, error)
	AbsorbTributaryToMain(sessionID, tribID string) (app.AbsorbTributaryResult, error)
	UpdateBranchProposalStatus(sessionID, messageID, proposalID, status, tribID string) (app.SessionView, error)
	GetSessionSnapshot(ctx context.Context, sessionID string) (workflow.SessionSnapshot, error)
	SubscribeStateEvents(sessionID string) (<-chan workflow.StateDeltaEvent, func())
	OpenWorktreeTerminal(ctx context.Context, req app.OpenTerminalRequest) (app.TerminalLaunchResult, error)
}

// LaneStreamState 聚合单条泳道（主河道或具体支流）当前流式轮次的瞬态输出。
type LaneStreamState struct {
	SessionID string
	LaneID    string
	MessageID string
	ProfileID string
	Text      string
	Thinking  string
	Tools     []app.SessionToolEvent
	Done      bool
	Error     string
}

// ControllerCallbacks 定义控制器向视图层投递状态的回调，所有更新均经 Post 执行。
type ControllerCallbacks struct {
	Post               func(func())
	OnProjects         func(app.ListProjectsResult)
	OnSessions         func([]app.SessionSummary)
	OnAgents           func([]app.AgentAvailability)
	OnSessionUpdated   func(app.SessionView)
	OnTributaryUpdated func(app.TributaryView)
	OnLaneStream       func(laneKey string, state LaneStreamState)
	OnSnapshot         func(workflow.SessionSnapshot)
	OnError            func(*app.AppError)
	OnNotice           func(string)
	PickDirectory      func(title string) (string, error)
}

// WorkbenchController 是零 UI 依赖的无头桌面控制器，统一编排会话、支流与权威快照同步。
type WorkbenchController struct {
	svc            Backend
	steps          *StepTracker
	cb             ControllerCallbacks
	mu             sync.Mutex
	closed         bool
	ctx            context.Context
	cancel         context.CancelFunc
	stopCh         chan struct{}
	closeOnce      sync.Once
	wg             sync.WaitGroup
	stateSubs        map[string]func()
	snapshots        map[string]workflow.SessionSnapshot
	resyncInFlight   map[string]bool
	proposalInFlight map[string]bool
	streams          map[string]*LaneStreamState
}

// NewWorkbenchController 创建并初始化无头桌面控制器。
func NewWorkbenchController(svc Backend, cb ControllerCallbacks) *WorkbenchController {
	if cb.Post == nil {
		cb.Post = func(fn func()) { fn() }
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &WorkbenchController{
		svc:              svc,
		steps:            NewStepTrackerWithContext(ctx),
		cb:               cb,
		ctx:              ctx,
		cancel:           cancel,
		stopCh:           make(chan struct{}),
		stateSubs:        make(map[string]func()),
		snapshots:        make(map[string]workflow.SessionSnapshot),
		resyncInFlight:   make(map[string]bool),
		proposalInFlight: make(map[string]bool),
		streams:          make(map[string]*LaneStreamState),
	}
}

func (c *WorkbenchController) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// HasActiveSteps 返回是否存在运行中的主河道或支流步骤。
func (c *WorkbenchController) HasActiveSteps() bool { return c.steps.HasActiveSteps() }

// CancelAllAndWait 取消所有运行中步骤并在超时内等待收尾完成。
func (c *WorkbenchController) CancelAllAndWait(timeout time.Duration) bool {
	return c.steps.CancelAllAndWait(timeout)
}

// SetPost 更新主线程投递回调（供窗口挂载 UI 上下文后绑定）。
func (c *WorkbenchController) SetPost(post func(func())) {
	if post == nil {
		return
	}
	c.mu.Lock()
	c.cb.Post = post
	c.mu.Unlock()
}

// Close 幂等停止全部订阅与后台任务并回收活跃长驻会话子进程。
func (c *WorkbenchController) Close() {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		stops := c.stopAllStateSubscriptions()
		close(c.stopCh)
		c.cancel()
		c.steps.CancelAll()
		for _, fn := range stops {
			fn()
		}
		c.wg.Wait()
		c.svc.CloseSessions(context.Background())
	})
}

// RefreshProjects 刷新项目列表与工作台设置。
func (c *WorkbenchController) RefreshProjects(repoFilter string) (app.ListProjectsResult, error) {
	res, err := c.svc.ListProjects(c.ctx, repoFilter)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return app.ListProjectsResult{}, ae
	}
	c.post(func() {
		if c.cb.OnProjects != nil {
			c.cb.OnProjects(res)
		}
	})
	return res, nil
}

// AddProject 经原生目录选择或指定路径添加本地 Git 仓库。
func (c *WorkbenchController) AddProject(repoPath string) (app.ProjectInfo, error) {
	p := strings.TrimSpace(repoPath)
	if p == "" && c.cb.PickDirectory != nil {
		picked, err := c.cb.PickDirectory("选择本地 Git 仓库")
		if err != nil {
			ae := toAppError("input", err)
			c.emitErr(ae)
			return app.ProjectInfo{}, ae
		}
		p = strings.TrimSpace(picked)
	}
	if p == "" {
		return app.ProjectInfo{}, nil
	}
	info, err := c.svc.AddProject(c.ctx, p)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.ProjectInfo{}, ae
	}
	_, _ = c.RefreshProjects("")
	return info, nil
}

// RemoveProject 仅将项目从注册表移出，不删除本地仓库或会话文件。
func (c *WorkbenchController) RemoveProject(repoPath string) error {
	if _, err := c.svc.RemoveProject(repoPath); err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return ae
	}
	_, _ = c.RefreshProjects("")
	return nil
}

// InspectProject 只读探测项目仓库信息。
func (c *WorkbenchController) InspectProject(repoPath string) (app.ProjectInfo, error) {
	info, err := c.svc.InspectProject(c.ctx, repoPath)
	if err != nil {
		ae := toAppError("git", err)
		c.emitErr(ae)
		return app.ProjectInfo{}, ae
	}
	return info, nil
}

// RefreshSessions 刷新会话摘要列表。
func (c *WorkbenchController) RefreshSessions(repoFilter string) ([]app.SessionSummary, error) {
	res, err := c.svc.ListSessions(repoFilter)
	if err != nil {
		ae := toAppError("evidence", err)
		c.emitErr(ae)
		return nil, ae
	}
	c.post(func() {
		if c.cb.OnSessions != nil {
			c.cb.OnSessions(res.Sessions)
		}
	})
	return res.Sessions, nil
}

// ProbeAgents 探测本机可用 AgentProfile 并推送到回调。
func (c *WorkbenchController) ProbeAgents() []app.AgentAvailability {
	agents := c.svc.ProbeAgents(c.ctx)
	c.post(func() {
		if c.cb.OnAgents != nil {
			c.cb.OnAgents(agents)
		}
	})
	return agents
}

// OpenTerminal 在指定仓库或 Worktree 目录中打开外部终端。
func (c *WorkbenchController) OpenTerminal(dir string) error {
	_, err := c.svc.OpenWorktreeTerminal(c.ctx, app.OpenTerminalRequest{Repo: dir})
	if err != nil {
		ae := toAppError("input", err)
		c.emitErr(ae)
		return ae
	}
	c.emitNotice("已在外部终端打开目录")
	return nil
}

func toAppError(fallbackCode string, err error) *app.AppError {
	if err == nil {
		return nil
	}
	var ae *app.AppError
	if errors.As(err, &ae) && ae != nil {
		return app.NormalizeAppError(ae)
	}
	return app.NormalizeAppError(&app.AppError{Code: fallbackCode, Message: err.Error()})
}
