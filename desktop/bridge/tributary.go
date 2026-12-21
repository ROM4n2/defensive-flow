package bridge

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

const eventTributaryUpdated = "tributary:updated"

// TributaryResponse 封装单条支流的完整视图与结构化错误。
type TributaryResponse struct {
	Tributary *app.TributaryView `json:"tributary,omitempty"`
	Error     *app.AppError      `json:"error,omitempty"`
}

// StartTributaryResponse 封装新建并行支流及其首轮执行/汇流结果。
type StartTributaryResponse struct {
	Result *app.StartTributaryResult `json:"result,omitempty"`
	Error  *app.AppError             `json:"error,omitempty"`
}

// SendTributaryMessageResponse 封装支流内直接追问一轮后的完整视图。
type SendTributaryMessageResponse struct {
	Result *app.SendTributaryMessageResult `json:"result,omitempty"`
	Error  *app.AppError                   `json:"error,omitempty"`
}

// RunTributaryVerifyResponse 封装支流按需验证结果与最新视图。
type RunTributaryVerifyResponse struct {
	Result *app.RunTributaryVerifyResult `json:"result,omitempty"`
	Error  *app.AppError                 `json:"error,omitempty"`
}

// AbsorbTributaryResponse 封装支流显式汇入主线后的主河道与支流视图。
type AbsorbTributaryResponse struct {
	Result *app.AbsorbTributaryResult `json:"result,omitempty"`
	Error  *app.AppError              `json:"error,omitempty"`
}

// StartTributary 开启一条与主河道和其它支流完全非阻塞并行运行的独立支流。
func (s *WorkbenchService) StartTributary(req app.StartTributaryRequest) StartTributaryResponse {
	start := time.Now()
	sid := strings.TrimSpace(req.SessionID)
	// 先用临时启动键登记取消句柄，待 OnStarted 拿到 tribID 后原子重键为统一取消键 session:<id>:trib:<tribID>。
	activeKey := fmt.Sprintf("session:%s:trib_launch:%d", sid, start.UnixNano())
	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	s.active[activeKey] = entry
	s.mu.Unlock()
	defer func() {
		cancel(nil)
		s.mu.Lock()
		delete(s.active, activeKey)
		s.mu.Unlock()
		close(entry.done)
	}()

	req.OnStarted = func(tv app.TributaryView, mv app.SessionView) {
		if tv.Tributary.ID != "" {
			nextKey := "session:" + sid + ":trib:" + tv.Tributary.ID
			s.mu.Lock()
			delete(s.active, activeKey)
			activeKey = nextKey
			s.active[activeKey] = entry
			s.mu.Unlock()
			s.emitEvent(eventTributaryUpdated, tv)
		}
		if mv.Session.ID != "" {
			s.emitEvent(eventSessionUpdated, mv)
		}
	}
	req.OnDelta = func(ev app.SessionDeltaEvent) {
		s.emitEvent(eventSessionDelta, ev)
	}
	res, err := s.svc.StartTributary(ctx, req)
	if res.View.Tributary.ID != "" {
		s.emitEvent(eventTributaryUpdated, res.View)
	}
	if res.MainView.Session.ID != "" {
		s.emitEvent(eventSessionUpdated, res.MainView)
	}
	if err != nil {
		ae := toAppError("executor", err)
		s.traceCall("StartTributary", start, map[string]string{"session_id": req.SessionID, "worker": req.WorkerProfile}, ae)
		var out *app.StartTributaryResult
		if res.View.Tributary.ID != "" || res.MainView.Session.ID != "" {
			out = &res
		}
		return StartTributaryResponse{Result: out, Error: ae}
	}
	s.traceCall("StartTributary", start, map[string]string{"session_id": req.SessionID, "tributary_id": res.View.Tributary.ID}, nil)
	return StartTributaryResponse{Result: &res}
}

// InspectTributary 返回指定支流的完整元数据与独立消息历史。
func (s *WorkbenchService) InspectTributary(sessionID, tribID string) TributaryResponse {
	view, err := s.svc.InspectTributary(sessionID, tribID)
	if err != nil {
		return TributaryResponse{Error: toAppError("evidence", err)}
	}
	return TributaryResponse{Tributary: &view}
}

// SendTributaryMessage 在指定支流内直接向 Worker 连续追问或纠偏，不阻塞主河道与其它支流。
func (s *WorkbenchService) SendTributaryMessage(req app.SendTributaryMessageRequest) SendTributaryMessageResponse {
	start := time.Now()
	key := "session:" + strings.TrimSpace(req.SessionID) + ":trib:" + strings.TrimSpace(req.TributaryID)
	ctx, cancel := context.WithCancelCause(context.Background())
	entry := &activeStep{cancel: cancel, done: make(chan struct{})}
	s.mu.Lock()
	if _, busy := s.active[key]; busy {
		s.mu.Unlock()
		cancel(nil)
		ae := &app.AppError{Code: "run_locked", Message: "当前支流正在执行中，请稍候或先中止", Retryable: true}
		return SendTributaryMessageResponse{Error: ae}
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
	res, err := s.svc.SendTributaryMessage(ctx, req)
	if res.View.Tributary.ID != "" {
		s.emitEvent(eventTributaryUpdated, res.View)
	}
	if err != nil {
		ae := toAppError("executor", err)
		s.traceCall("SendTributaryMessage", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		var out *app.SendTributaryMessageResult
		if res.View.Tributary.ID != "" {
			out = &res
		}
		return SendTributaryMessageResponse{Result: out, Error: ae}
	}
	s.traceCall("SendTributaryMessage", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return SendTributaryMessageResponse{Result: &res}
}

// CancelTributaryTurn 取消指定支流当前正在执行的 Worker 轮次。
func (s *WorkbenchService) CancelTributaryTurn(sessionID, tribID string) CancelResponse {
	key := "session:" + strings.TrimSpace(sessionID) + ":trib:" + strings.TrimSpace(tribID)
	s.mu.Lock()
	entry := s.active[key]
	s.mu.Unlock()
	if entry != nil {
		entry.cancel(context.Canceled)
	}
	cancelled := s.svc.CancelTributaryTurn(sessionID, tribID) || entry != nil
	return CancelResponse{Cancelled: cancelled}
}

// RunTributaryVerify 在指定支流的隔离 Worktree 上按需运行测试或验证命令。
func (s *WorkbenchService) RunTributaryVerify(req app.RunTributaryVerifyRequest) RunTributaryVerifyResponse {
	start := time.Now()
	res, err := s.svc.RunTributaryVerify(context.Background(), req)
	if err != nil {
		ae := toAppError("verify", err)
		s.traceCall("RunTributaryVerify", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return RunTributaryVerifyResponse{Error: ae}
	}
	s.emitEvent(eventTributaryUpdated, res.View)
	s.traceCall("RunTributaryVerify", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return RunTributaryVerifyResponse{Result: &res}
}

// AbsorbTributaryToMain 将支流结论显式汇入主线并返回精简上下文摘要。
func (s *WorkbenchService) AbsorbTributaryToMain(sessionID, tribID string) AbsorbTributaryResponse {
	start := time.Now()
	res, err := s.svc.AbsorbTributaryToMain(sessionID, tribID)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("AbsorbTributaryToMain", start, map[string]string{"session_id": sessionID, "tributary_id": tribID}, ae)
		return AbsorbTributaryResponse{Error: ae}
	}
	s.emitEvent(eventTributaryUpdated, res.View)
	s.emitEvent(eventSessionUpdated, res.MainView)
	s.traceCall("AbsorbTributaryToMain", start, map[string]string{"session_id": sessionID, "tributary_id": tribID}, nil)
	return AbsorbTributaryResponse{Result: &res}
}
