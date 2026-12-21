package bridge

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	eventWorkbenchProgress = "workbench:progress"
	eventWorkbenchUpdated  = "workbench:updated"
	eventWorkbenchStream   = "workbench:stream"
)

// RunResponse 为桌面前端提供强类型运行视图与结构化错误，避免错误路径丢失最新快照。
type RunResponse struct {
	View  *app.RunView  `json:"view,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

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

// SpecPreviewResponse 封装 task.json 预读结果与原始字节 SHA-256。
type SpecPreviewResponse struct {
	Task       *workflow.Task `json:"task,omitempty"`
	SpecSHA256 string         `json:"spec_sha256,omitempty"`
	Error      *app.AppError  `json:"error,omitempty"`
}

// DigestResponse 返回表单任务规范序列化后的 SHA-256 预览。
type DigestResponse struct {
	SpecSHA256 string        `json:"spec_sha256,omitempty"`
	Error      *app.AppError `json:"error,omitempty"`
}

// LogResponse 封装分块证据日志读取结果。
type LogResponse struct {
	Chunk *app.LogChunk `json:"chunk,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// DiffResponse 封装候选提交只读变更视图与结构化错误。
type DiffResponse struct {
	Diff  *app.DiffView `json:"diff,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// UnlockResponse 封装残留锁清理结果与最新运行视图。
type UnlockResponse struct {
	Unlock *app.UnlockResult `json:"unlock,omitempty"`
	Error  *app.AppError     `json:"error,omitempty"`
}

// PathResponse 封装原生文件/目录对话框选择结果。
type PathResponse struct {
	Path  string        `json:"path,omitempty"`
	Error *app.AppError `json:"error,omitempty"`
}

// CancelResponse 返回中止当前运行目录步骤的结果。
type CancelResponse struct {
	Cancelled bool `json:"cancelled"`
}

// RunsResponse 封装运行目录双轨聚合列表、仓库分组与目录偏好。
type RunsResponse struct {
	Result *app.ListRunsResult `json:"result,omitempty"`
	Error  *app.AppError       `json:"error,omitempty"`
}

// SettingsResponse 封装工作台目录偏好与生效默认根目录。
type SettingsResponse struct {
	Settings *app.WorkbenchSettings `json:"settings,omitempty"`
	Error    *app.AppError          `json:"error,omitempty"`
}

// SuggestRunDirResponse 封装为指定仓库生成的建议运行输出目录。
type SuggestRunDirResponse struct {
	Suggestion *app.SuggestRunDirResult `json:"suggestion,omitempty"`
	Error      *app.AppError            `json:"error,omitempty"`
}

type activeStep struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
}

// WorkbenchService 是 Wails v3 桌面薄适配层，所有状态机与证据逻辑均委托给 internal/app.Service。
type WorkbenchService struct {
	svc      *app.Service
	mu       sync.Mutex
	active   map[string]*activeStep
	emit     func(eventName string, data any)
	pickDir  func(title string) (string, error)
	pickFile func(title, filterName, filterPattern string) (string, error)
}

// NewWorkbenchService 创建面向 Wails 绑定与无头单测的桌面服务实例。
func NewWorkbenchService(svc *app.Service) *WorkbenchService {
	if svc == nil {
		svc = app.NewService()
	}
	return &WorkbenchService{
		svc:    svc,
		active: make(map[string]*activeStep),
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

// Inspect 只读加载并校验 v4（workbench）运行目录或 run.json。
func (s *WorkbenchService) Inspect(runPath string) RunResponse {
	start := time.Now()
	view, err := s.svc.Inspect(runPath)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("Inspect", start, map[string]string{"run_dir": runPath}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("Inspect", start, map[string]string{"run_dir": view.RunDir}, nil)
	return RunResponse{View: &view}
}

// ListRuns 合并本地最近运行索引与浅层扫描结果，返回轻量摘要与仓库分组。
func (s *WorkbenchService) ListRuns(req app.ListRunsRequest) RunsResponse {
	start := time.Now()
	res, err := s.svc.ListRuns(context.Background(), req)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("ListRuns", start, map[string]string{"repo": req.Repo}, ae)
		return RunsResponse{Error: ae}
	}
	s.traceCall("ListRuns", start, map[string]string{"repo": req.Repo}, nil)
	return RunsResponse{Result: &res}
}

// ForgetRun 仅将运行目录从最近索引移除，不删除磁盘上的运行目录或证据文件。
func (s *WorkbenchService) ForgetRun(runDir string) SettingsResponse {
	start := time.Now()
	settings, err := s.svc.ForgetRun(runDir)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("ForgetRun", start, map[string]string{"run_dir": runDir}, ae)
		return SettingsResponse{Error: ae}
	}
	s.traceCall("ForgetRun", start, map[string]string{"run_dir": runDir}, nil)
	return SettingsResponse{Settings: &settings}
}

// GetSettings 读取工作台目录偏好与生效默认输出目录。
func (s *WorkbenchService) GetSettings() SettingsResponse {
	settings, err := s.svc.GetSettings()
	if err != nil {
		return SettingsResponse{Error: toAppError("evidence", err)}
	}
	return SettingsResponse{Settings: &settings}
}

// UpdateSettings 更新默认输出目录与额外扫描根目录。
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

// SuggestRunDir 为指定 Git 仓库生成不重叠、尚不存在的建议运行目录。
func (s *WorkbenchService) SuggestRunDir(req app.SuggestRunDirRequest) SuggestRunDirResponse {
	start := time.Now()
	suggestion, err := s.svc.SuggestRunDir(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("SuggestRunDir", start, map[string]string{"repo": req.Repo, "parent_dir": req.ParentDir}, ae)
		return SuggestRunDirResponse{Error: ae}
	}
	s.traceCall("SuggestRunDir", start, map[string]string{"repo": req.Repo, "run_dir": suggestion.RunDir}, nil)
	return SuggestRunDirResponse{Suggestion: &suggestion}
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

// PreviewSpecFile 只读解析外部 task.json 并返回原始字节 SHA-256 摘要，方便人工核对。
func (s *WorkbenchService) PreviewSpecFile(specPath string) SpecPreviewResponse {
	task, digest, err := s.svc.PreviewSpecFile(specPath)
	if err != nil {
		return SpecPreviewResponse{Error: toAppError("input", err)}
	}
	return SpecPreviewResponse{Task: &task, SpecSHA256: digest}
}

// ComputeTaskDigest 计算表单任务规范化 JSON 的 SHA-256 摘要供初始化前预览。
func (s *WorkbenchService) ComputeTaskDigest(task workflow.Task) DigestResponse {
	digest, err := s.svc.ComputeTaskDigest(task)
	if err != nil {
		return DigestResponse{Error: toAppError("input", err)}
	}
	return DigestResponse{SpecSHA256: digest}
}

// Init 初始化新的 v4 工作台运行目录。
func (s *WorkbenchService) Init(req app.InitRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	meta := map[string]string{"repo": req.Repo, "out_dir": req.OutDir, "parent_dir": req.ParentDir}
	view, err := s.svc.Init(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("Init", start, meta, ae)
		return RunResponse{Error: ae}
	}
	meta["run_dir"] = view.RunDir
	s.traceCall("Init", start, meta, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// RunPlan 触发只读 Planner 生成或修订方案。
func (s *WorkbenchService) RunPlan(req app.PlanRequest) RunResponse {
	start := time.Now()
	key, err := normalizeRunKey(req.RunDir)
	if err != nil {
		ae := newBridgeError("input", "运行目录路径无效", err.Error(), false)
		s.traceCall("RunPlan", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	req.Source = "desktop"

	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := newBridgeError("run_locked", "当前桌面窗口已有运行中的步骤，请等待完成或先中止", key, true)
		s.traceCall("RunPlan", start, map[string]string{"run_dir": key}, ae)
		return RunResponse{Error: ae}
	}
	s.active[key] = entry
	s.mu.Unlock()
	defer func() {
		cancel(nil)
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
		close(entry.done)
	}()

	req.OnStream = func(ev app.StreamEvent) {
		s.emitEvent(eventWorkbenchStream, ev)
	}
	view, planErr := s.svc.RunPlan(ctx, req, func(ev app.ProgressEvent) {
		s.emitEvent(eventWorkbenchProgress, ev)
	})
	if planErr != nil {
		var viewPtr *app.RunView
		if view.RunDir != "" {
			v := view
			viewPtr = &v
			s.emitEvent(eventWorkbenchUpdated, view)
		}
		ae := toAppError("executor", planErr)
		s.traceCall("RunPlan", start, map[string]string{"run_dir": key}, ae)
		return RunResponse{View: viewPtr, Error: ae}
	}
	s.traceCall("RunPlan", start, map[string]string{"run_dir": key}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ConfirmPlan 人工拍板最新方案修订并推进至 build。
func (s *WorkbenchService) ConfirmPlan(req app.ConfirmPlanRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	view, err := s.svc.ConfirmPlan(context.Background(), req)
	if err != nil {
		ae := toAppError("stale_gate", err)
		s.traceCall("ConfirmPlan", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("ConfirmPlan", start, map[string]string{"run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ReturnPlan 人工打回最新方案修订并附意见。
func (s *WorkbenchService) ReturnPlan(req app.ReturnPlanRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	view, err := s.svc.ReturnPlan(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("ReturnPlan", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("ReturnPlan", start, map[string]string{"run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ExecuteStep 触发受控单轮执行，防同目录重入并实时推送进度事件。
func (s *WorkbenchService) ExecuteStep(req app.StepRequest) RunResponse {
	start := time.Now()
	key, err := normalizeRunKey(req.RunDir)
	if err != nil {
		ae := newBridgeError("input", "运行目录路径无效", err.Error(), false)
		s.traceCall("ExecuteStep", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	req.Source = "desktop"

	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}

	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := newBridgeError("run_locked", "当前桌面窗口已有运行中的步骤，请等待完成或先中止", key, true)
		s.traceCall("ExecuteStep", start, map[string]string{"run_dir": key}, ae)
		return RunResponse{Error: ae}
	}
	s.active[key] = entry
	s.mu.Unlock()

	defer func() {
		cancel(nil)
		s.mu.Lock()
		delete(s.active, key)
		s.mu.Unlock()
		close(entry.done)
	}()

	req.OnStream = func(ev app.StreamEvent) {
		s.emitEvent(eventWorkbenchStream, ev)
	}
	view, stepErr := s.svc.ExecuteStep(ctx, req, func(ev app.ProgressEvent) {
		s.emitEvent(eventWorkbenchProgress, ev)
	})
	if stepErr != nil {
		var viewPtr *app.RunView
		if view.RunDir != "" {
			v := view
			viewPtr = &v
			s.emitEvent(eventWorkbenchUpdated, view)
		}
		ae := toAppError("executor", stepErr)
		s.traceCall("ExecuteStep", start, map[string]string{"run_dir": key}, ae)
		return RunResponse{View: viewPtr, Error: ae}
	}
	s.traceCall("ExecuteStep", start, map[string]string{"run_dir": key}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// CancelStep 取消指定运行目录正在执行的受控步骤。
func (s *WorkbenchService) CancelStep(runDir string) CancelResponse {
	key, err := normalizeRunKey(runDir)
	if err != nil {
		return CancelResponse{Cancelled: false}
	}
	s.mu.Lock()
	entry, ok := s.active[key]
	s.mu.Unlock()
	if !ok {
		return CancelResponse{Cancelled: false}
	}
	entry.cancel(context.Canceled)
	return CancelResponse{Cancelled: true}
}

// HasActiveSteps 返回当前桌面实例是否存在正在执行的步骤。
func (s *WorkbenchService) HasActiveSteps() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active) > 0
}

// CancelAllAndWait 取消所有活动步骤并在给定超时内等待收尾写盘与解锁完成。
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

// ConfirmDelivery 绑定候选 SHA 确认交付（不自动合并）。
func (s *WorkbenchService) ConfirmDelivery(runDir, candidateSHA string) RunResponse {
	start := time.Now()
	view, err := s.svc.ConfirmDelivery(context.Background(), runDir, candidateSHA)
	if err != nil {
		ae := toAppError("stale_candidate", err)
		s.traceCall("ConfirmDelivery", start, map[string]string{"run_dir": runDir}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("ConfirmDelivery", start, map[string]string{"run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ReturnCandidate 在验收或失败复核闸门人工退回候选。
func (s *WorkbenchService) ReturnCandidate(req app.ReturnRequest) RunResponse {
	start := time.Now()
	req.Source = "desktop"
	view, err := s.svc.ReturnCandidate(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("ReturnCandidate", start, map[string]string{"run_dir": req.RunDir}, ae)
		return RunResponse{Error: ae}
	}
	s.traceCall("ReturnCandidate", start, map[string]string{"run_dir": view.RunDir}, nil)
	s.emitEvent(eventWorkbenchUpdated, view)
	return RunResponse{View: &view}
}

// ReadEvidenceLog 分块读取指定轮次的 stdout 或 stderr 证据日志。
func (s *WorkbenchService) ReadEvidenceLog(runDir string, attempt int, stream string, offset, limit int64) LogResponse {
	chunk, err := s.svc.ReadEvidenceLog(runDir, attempt, stream, offset, limit)
	if err != nil {
		return LogResponse{Error: toAppError("evidence", err)}
	}
	return LogResponse{Chunk: &chunk}
}

// ReadLog 分块或尾部读取证据日志与诊断日志，支持 Attempt=0 取最新实录轮次。
func (s *WorkbenchService) ReadLog(req app.LogRequest) LogResponse {
	chunk, err := s.svc.ReadLog(req)
	if err != nil {
		return LogResponse{Error: toAppError("evidence", err)}
	}
	return LogResponse{Chunk: &chunk}
}

// ReadPlanArtifact 只读读取指定方案修订（revision=0 取最新）的正文内容。
func (s *WorkbenchService) ReadPlanArtifact(runDir string, revision int) LogResponse {
	chunk, err := s.svc.ReadPlanArtifact(runDir, revision)
	if err != nil {
		return LogResponse{Error: toAppError("evidence", err)}
	}
	return LogResponse{Chunk: &chunk}
}

// ReadCandidateDiff 只读返回已登记候选提交的 diff 视图。
func (s *WorkbenchService) ReadCandidateDiff(req app.DiffRequest) DiffResponse {
	diff, err := s.svc.ReadCandidateDiff(context.Background(), req)
	if err != nil {
		return DiffResponse{Error: toAppError("git", err)}
	}
	return DiffResponse{Diff: &diff}
}

// Unlock 安全清理运行目录残留锁，实际解锁成功时推送最新运行快照。
func (s *WorkbenchService) Unlock(req app.UnlockRequest) UnlockResponse {
	start := time.Now()
	req.Source = "desktop"
	result, err := s.svc.Unlock(context.Background(), req)
	if err != nil {
		ae := toAppError("lock_active", err)
		s.traceCall("Unlock", start, map[string]string{"run_dir": req.RunDir}, ae)
		return UnlockResponse{Error: ae}
	}
	s.traceCall("Unlock", start, map[string]string{"run_dir": result.RunDir}, nil)
	if result.Unlocked {
		s.emitEvent(eventWorkbenchUpdated, result.CurrentView)
	}
	return UnlockResponse{Unlock: &result}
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

// PickSpecFile 调起原生 task.json 文件选择对话框。
func (s *WorkbenchService) PickSpecFile(title string) PathResponse {
	start := time.Now()
	s.mu.Lock()
	fn := s.pickFile
	s.mu.Unlock()
	if fn == nil {
		ae := newBridgeError("input", "当前环境不支持原生文件选择器", "", false)
		s.traceCall("PickSpecFile", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	if strings.TrimSpace(title) == "" {
		title = "选择任务文件（task.json）"
	}
	path, err := fn(title, "JSON 文件", "*.json")
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("PickSpecFile", start, map[string]string{"title": title}, ae)
		return PathResponse{Error: ae}
	}
	s.traceCall("PickSpecFile", start, map[string]string{"title": title, "picked": path}, nil)
	return PathResponse{Path: path}
}

func normalizeRunKey(runPath string) (string, error) {
	trimmed := strings.TrimSpace(runPath)
	if trimmed == "" {
		return "", errors.New("empty run path")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	if filepath.Base(abs) == "run.json" {
		abs = filepath.Dir(abs)
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	return filepath.Clean(abs), nil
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
