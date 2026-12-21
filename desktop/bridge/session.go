package bridge

import (
	"context"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

const (
	eventSessionDelta   = "session:delta"
	eventSessionUpdated = "session:updated"
)

// SessionResponse 封装单个协调者会话视图与结构化错误。
type SessionResponse struct {
	Session *app.SessionView `json:"session,omitempty"`
	Error   *app.AppError    `json:"error,omitempty"`
}

// SessionsListResponse 封装协调者会话摘要列表。
type SessionsListResponse struct {
	Result *app.ListSessionsResult `json:"result,omitempty"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// SendSessionMessageResponse 封装单轮协调者回复结果与最新会话视图。
type SendSessionMessageResponse struct {
	Result *app.SendSessionMessageResult `json:"result,omitempty"`
	Error  *app.AppError                 `json:"error,omitempty"`
}

// CreateSession 在指定项目下新建长驻协调者会话。
func (s *WorkbenchService) CreateSession(req app.CreateSessionRequest) SessionResponse {
	start := time.Now()
	view, err := s.svc.CreateSession(context.Background(), req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("CreateSession", start, map[string]string{"repo": req.Repo}, ae)
		return SessionResponse{Error: ae}
	}
	s.traceCall("CreateSession", start, map[string]string{"session_id": view.Session.ID, "repo": view.Session.Repo}, nil)
	s.emitEvent(eventSessionUpdated, view)
	return SessionResponse{Session: &view}
}

// ListSessions 列出全部或指定项目的协调者会话摘要。
func (s *WorkbenchService) ListSessions(repoFilter string) SessionsListResponse {
	res, err := s.svc.ListSessions(repoFilter)
	if err != nil {
		return SessionsListResponse{Error: toAppError("evidence", err)}
	}
	return SessionsListResponse{Result: &res}
}

// InspectSession 返回指定会话的完整消息历史与运行时状态。
func (s *WorkbenchService) InspectSession(sessionID string) SessionResponse {
	view, err := s.svc.InspectSession(sessionID)
	if err != nil {
		return SessionResponse{Error: toAppError("evidence", err)}
	}
	return SessionResponse{Session: &view}
}

// SendSessionMessage 向协调者长会话发送消息，并通过 session:delta 实时推送增量事件。
func (s *WorkbenchService) SendSessionMessage(req app.SendSessionMessageRequest) SendSessionMessageResponse {
	start := time.Now()
	key := "session:" + strings.TrimSpace(req.SessionID) + ":main"
	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := &app.AppError{Code: "run_locked", Message: "当前会话正在回复中，请稍候或先中止本轮", Retryable: true}
		return SendSessionMessageResponse{Error: ae}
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

	req.OnDelta = func(ev app.SessionDeltaEvent) {
		s.emitEvent(eventSessionDelta, ev)
	}
	res, err := s.svc.SendSessionMessage(ctx, req)
	if res.View.Session.ID != "" {
		s.emitEvent(eventSessionUpdated, res.View)
	}
	if err != nil {
		ae := toAppError("executor", err)
		s.traceCall("SendSessionMessage", start, map[string]string{"session_id": req.SessionID}, ae)
		var out *app.SendSessionMessageResult
		if res.View.Session.ID != "" {
			out = &res
		}
		return SendSessionMessageResponse{Result: out, Error: ae}
	}
	s.traceCall("SendSessionMessage", start, map[string]string{"session_id": req.SessionID}, nil)
	if len(res.Message.BranchProposals) > 0 {
		if settings, serr := s.svc.GetSettings(); serr == nil && settings.BranchDispatchMode == app.BranchDispatchAuto {
			sid := req.SessionID
			mid := res.Message.ID
			for _, p := range res.Message.BranchProposals {
				go func(prop app.BranchProposal) {
					_ = s.LaunchBranchProposal(LaunchBranchProposalRequest{
						SessionID:     sid,
						MessageID:     mid,
						ProposalID:    prop.ID,
						WorkerProfile: prop.WorkerProfile,
					})
				}(p)
			}
		}
	}
	return SendSessionMessageResponse{Result: &res}
}

// CancelSessionTurn 取消指定会话主河道当前正在进行的流式回复。
func (s *WorkbenchService) CancelSessionTurn(sessionID string) CancelResponse {
	key := "session:" + strings.TrimSpace(sessionID) + ":main"
	s.mu.Lock()
	entry := s.active[key]
	s.mu.Unlock()
	if entry != nil {
		entry.cancel(context.Canceled)
	}
	cancelled := s.svc.CancelSessionTurn(sessionID) || entry != nil
	return CancelResponse{Cancelled: cancelled}
}

// DeleteSession 关闭会话运行时并删除其本地目录。
func (s *WorkbenchService) DeleteSession(sessionID string) CancelResponse {
	_ = s.CancelSessionTurn(sessionID)
	if err := s.svc.DeleteSession(context.Background(), sessionID); err != nil {
		return CancelResponse{Cancelled: false}
	}
	return CancelResponse{Cancelled: true}
}

// CloseSessions 在应用退出时回收全部活跃长驻会话子进程。
func (s *WorkbenchService) CloseSessions() {
	s.svc.CloseSessions(context.Background())
}

// DispatchWorkerResponse 封装 Worker 隔离派工结果与最新会话视图。
type DispatchWorkerResponse struct {
	Result *app.DispatchWorkerResult `json:"result,omitempty"`
	Error  *app.AppError             `json:"error,omitempty"`
}

// RunSessionVerifyResponse 封装可选验证结果与最新会话视图。
type RunSessionVerifyResponse struct {
	Result *app.RunSessionVerifyResult `json:"result,omitempty"`
	Error  *app.AppError               `json:"error,omitempty"`
}

// DispatchWorker 显式派发任务到会话隔离 Worktree 执行，并流式推送增量事件与结果卡片。
func (s *WorkbenchService) DispatchWorker(req app.DispatchWorkerRequest) DispatchWorkerResponse {
	start := time.Now()
	key := "session:" + strings.TrimSpace(req.SessionID) + ":legacy_worker"
	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := &app.AppError{Code: "run_locked", Message: "当前会话正在执行中，请稍候或先中止", Retryable: true}
		return DispatchWorkerResponse{Error: ae}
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

	req.OnDelta = func(ev app.SessionDeltaEvent) {
		s.emitEvent(eventSessionDelta, ev)
	}
	res, err := s.svc.DispatchWorker(ctx, req)
	if res.View.Session.ID != "" {
		s.emitEvent(eventSessionUpdated, res.View)
	}
	if err != nil {
		ae := toAppError("executor", err)
		s.traceCall("DispatchWorker", start, map[string]string{"session_id": req.SessionID, "worker": req.WorkerProfile}, ae)
		var out *app.DispatchWorkerResult
		if res.View.Session.ID != "" {
			out = &res
		}
		return DispatchWorkerResponse{Result: out, Error: ae}
	}
	s.traceCall("DispatchWorker", start, map[string]string{"session_id": req.SessionID, "worker": req.WorkerProfile}, nil)
	return DispatchWorkerResponse{Result: &res}
}

// RunSessionVerify 在会话隔离 Worktree 上按需运行测试或验证命令。
func (s *WorkbenchService) RunSessionVerify(req app.RunSessionVerifyRequest) RunSessionVerifyResponse {
	start := time.Now()
	res, err := s.svc.RunSessionVerify(context.Background(), req)
	if err != nil {
		ae := toAppError("verify", err)
		s.traceCall("RunSessionVerify", start, map[string]string{"session_id": req.SessionID}, ae)
		return RunSessionVerifyResponse{Error: ae}
	}
	s.emitEvent(eventSessionUpdated, res.View)
	s.traceCall("RunSessionVerify", start, map[string]string{"session_id": req.SessionID}, nil)
	return RunSessionVerifyResponse{Result: &res}
}
