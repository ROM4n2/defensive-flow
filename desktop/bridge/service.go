package bridge

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// RepoResponse 封装本地 Git 仓库只读探测结果。
type RepoResponse struct {
	Repo  *app.RepoInfo `json:"repo,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// AgentsResponse 封装本机可用 AgentProfile 探测结果。
type AgentsResponse struct {
	Agents []app.AgentAvailability `json:"agents"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// DiffResponse 封装提交对比只读变更视图与结构化错误。
type DiffResponse struct {
	Diff  *app.DiffView `json:"diff,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// PathResponse 封装原生目录选择对话框结果。
type PathResponse struct {
	Path  string        `json:"path,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// CancelResponse 返回中止操作的结果。
type CancelResponse struct {
	Cancelled bool `json:"cancelled"`
}

// ProjectsResponse 封装合并后的项目列表与当前工作台设置。
type ProjectsResponse struct {
	Result *app.ListProjectsResult `json:"result,omitempty"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// SettingsResponse 封装工作台偏好设置。
type SettingsResponse struct {
	Settings *app.WorkbenchSettings `json:"settings,omitempty"`
	Error    *app.AppError          `json:"error,omitempty"`
}

type activeStep struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// WorkbenchService 是 Wails v3 桌面薄适配层，所有编排与协议规则均委托给 internal/app.Service。
type WorkbenchService struct {
	svc       *app.Service
	mu        sync.Mutex
	active    map[string]*activeStep
	stateSubs map[string]func()
	emit      func(eventName string, data any)
	pickDir  func(title string) (string, error)
	pickFile func(title, filterName, filterPattern string) (string, error)
}

// NewWorkbenchService 创建面向 Wails 绑定与无头单测的桌面服务实例。
func NewWorkbenchService(svc *app.Service) *WorkbenchService {
	if svc == nil {
		svc = app.NewService()
	}
	return &WorkbenchService{
		svc:       svc,
		active:    make(map[string]*activeStep),
		stateSubs: make(map[string]func()),
	}
}

// SetEmitter 绑定 Wails 事件总线或测试替身。
func (s *WorkbenchService) SetEmitter(fn func(eventName string, data any)) {
	s.mu.Lock()
	s.emit = fn
	s.mu.Unlock()
}

// SetPickers 绑定原生目录/文件选择器或测试替身。
func (s *WorkbenchService) SetPickers(
	dirFn func(title string) (string, error),
	fileFn func(title, filterName, filterPattern string) (string, error),
) {
	s.mu.Lock()
	s.pickDir = dirFn
	s.pickFile = fileFn
	s.mu.Unlock()
}

func (s *WorkbenchService) emitEvent(name string, payload any) {
	s.mu.Lock()
	fn := s.emit
	s.mu.Unlock()
	if fn != nil {
		fn(name, payload)
	}
}

// ProbeAgents 探测本机已注册 AgentProfile 的可用性。
func (s *WorkbenchService) ProbeAgents() AgentsResponse {
	return AgentsResponse{Agents: s.svc.ProbeAgents(context.Background())}
}

// ListProjects 合并已注册项目与本地会话关联仓库，返回按最近活动排序的项目列表。
func (s *WorkbenchService) ListProjects(repoFilter string) ProjectsResponse {
	start := time.Now()
	res, err := s.svc.ListProjects(context.Background(), repoFilter)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("ListProjects", start, map[string]string{"repo": repoFilter}, ae)
		return ProjectsResponse{Error: ae}
	}
	s.traceCall("ListProjects", start, map[string]string{"repo": repoFilter}, nil)
	return ProjectsResponse{Result: &res}
}

// GetSettings 读取工作台偏好设置。
func (s *WorkbenchService) GetSettings() SettingsResponse {
	settings, err := s.svc.GetSettings()
	if err != nil {
		return SettingsResponse{Error: toAppError("evidence", err)}
	}
	return SettingsResponse{Settings: &settings}
}

// UpdateSettings 更新工作台偏好设置。
func (s *WorkbenchService) UpdateSettings(req app.UpdateSettingsRequest) SettingsResponse {
	start := time.Now()
	settings, err := s.svc.UpdateSettings(req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("UpdateSettings", start, nil, ae)
		return SettingsResponse{Error: ae}
	}
	s.traceCall("UpdateSettings", start, nil, nil)
	return SettingsResponse{Settings: &settings}
}

// InspectRepo 只读探测任意本地 Git 仓库的 HEAD、洁净度与已跟踪常规文件。
func (s *WorkbenchService) InspectRepo(repo string) RepoResponse {
	start := time.Now()
	info, err := s.svc.InspectRepo(context.Background(), repo)
	if err != nil {
		ae := toAppError("git", err)
		s.traceCall("InspectRepo", start, map[string]string{"repo": repo}, ae)
		return RepoResponse{Error: ae}
	}
	s.traceCall("InspectRepo", start, map[string]string{"repo": info.Root}, nil)
	return RepoResponse{Repo: &info}
}

// HasActiveSteps 返回当前桌面实例是否存在正在执行的会话或支流步骤。
func (s *WorkbenchService) HasActiveSteps() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active) > 0
}

// CancelAllAndWait 取消所有活动步骤并在给定超时内等待收尾完成。
func (s *WorkbenchService) CancelAllAndWait(timeout time.Duration) bool {
	s.mu.Lock()
	entries := make([]*activeStep, 0, len(s.active))
	for _, entry := range s.active {
		entries = append(entries, entry)
	}
	s.mu.Unlock()

	for _, entry := range entries {
		entry.cancel(context.Canceled)
	}
	if len(entries) == 0 {
		return true
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for _, entry := range entries {
		select {
		case <-entry.done:
		case <-timer.C:
			return false
		}
	}
	return true
}

// PickDirectory 调起原生目录选择对话框。
func (s *WorkbenchService) PickDirectory(title string) PathResponse {
	start := time.Now()
	s.mu.Lock()
	fn := s.pickDir
	s.mu.Unlock()
	if fn == nil {
		ae := newBridgeError("input", "当前环境不支持原生目录选择器", "", false)
		s.traceCall("PickDirectory", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	if strings.TrimSpace(title) == "" {
		title = "选择目录"
	}
	path, err := fn(title)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("PickDirectory", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	s.traceCall("PickDirectory", start, map[string]string{"title": title, "picked": path}, nil)
	return PathResponse{Path: path}
}

// PickFile 调起原生文件选择对话框。
func (s *WorkbenchService) PickFile(title, filterName, filterPattern string) PathResponse {
	start := time.Now()
	s.mu.Lock()
	fn := s.pickFile
	s.mu.Unlock()
	if fn == nil {
		ae := newBridgeError("input", "当前环境不支持原生文件选择器", "", false)
		s.traceCall("PickFile", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	if strings.TrimSpace(title) == "" {
		title = "选择文件"
	}
	if strings.TrimSpace(filterName) == "" {
		filterName = "JSON 文件"
	}
	if strings.TrimSpace(filterPattern) == "" {
		filterPattern = "*.json"
	}
	path, err := fn(title, filterName, filterPattern)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("PickFile", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	s.traceCall("PickFile", start, map[string]string{"title": title, "picked": path}, nil)
	return PathResponse{Path: path}
}

func newBridgeError(code, message, detail string, retryable bool) *app.AppError {
	return app.NormalizeAppError(&app.AppError{
		Code:      code,
		Message:   message,
		Detail:    detail,
		Retryable: retryable,
	})
}

func toAppError(fallbackCode string, err error) *app.AppError {
	if err == nil {
		return nil
	}
	var ae *app.AppError
	if errors.As(err, &ae) && ae != nil {
		return app.NormalizeAppError(ae)
	}
	return newBridgeError(fallbackCode, err.Error(), "", false)
}
