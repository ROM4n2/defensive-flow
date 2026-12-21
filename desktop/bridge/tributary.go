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
	return s.startTributaryWithHook(req, nil)
}

func (s *WorkbenchService) startTributaryWithHook(
	req app.StartTributaryRequest,
	afterStarted func(app.TributaryView),
) StartTributaryResponse {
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
			if afterStarted != nil {
				afterStarted(tv)
			}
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

// LaunchBranchProposalRequest 描述从协调者消息内的支流提案一键或自动拉起支流的请求。
type LaunchBranchProposalRequest struct {
	SessionID     string `json:"session_id"`
	MessageID     string `json:"message_id"`
	ProposalID    string `json:"proposal_id"`
	WorkerProfile string `json:"worker_profile,omitempty"`
}

// DismissBranchProposalRequest 描述忽略协调者消息内某条拟派支流提案的请求。
type DismissBranchProposalRequest struct {
	SessionID  string `json:"session_id"`
	MessageID  string `json:"message_id"`
	ProposalID string `json:"proposal_id"`
}

// LaunchBranchProposal 根据协调者消息内的 BranchProposal 启动一条独立并行支流并回写提案状态。
func (s *WorkbenchService) LaunchBranchProposal(req LaunchBranchProposalRequest) StartTributaryResponse {
	view, err := s.svc.InspectSession(req.SessionID)
	if err != nil {
		return StartTributaryResponse{Error: toAppError("evidence", err)}
	}
	var prop *app.BranchProposal
	for i := range view.Messages {
		if view.Messages[i].ID != req.MessageID {
			continue
		}
		for j := range view.Messages[i].BranchProposals {
			if view.Messages[i].BranchProposals[j].ID == req.ProposalID {
				p := view.Messages[i].BranchProposals[j]
				prop = &p
				break
			}
		}
		break
	}
	if prop == nil {
		return StartTributaryResponse{Error: &app.AppError{Code: "input", Message: "未找到对应的并行支流提案", Retryable: false}}
	}
	if prop.Status == app.ProposalStatusLaunched && prop.TributaryID != "" {
		if tv, ierr := s.svc.InspectTributary(req.SessionID, prop.TributaryID); ierr == nil {
			return StartTributaryResponse{Result: &app.StartTributaryResult{View: tv, MainView: view}}
		}
	}
	worker := strings.TrimSpace(req.WorkerProfile)
	if worker == "" {
		worker = prop.WorkerProfile
	}
	return s.startTributaryWithHook(app.StartTributaryRequest{
		SessionID:     req.SessionID,
		Title:         prop.Title,
		Brief:         prop.Brief,
		WorkerProfile: worker,
	}, func(tv app.TributaryView) {
		if updated, uerr := s.svc.UpdateBranchProposalStatus(req.SessionID, req.MessageID, req.ProposalID, app.ProposalStatusLaunched, tv.Tributary.ID); uerr == nil {
			s.emitEvent(eventSessionUpdated, updated)
		}
	})
}

// DismissBranchProposal 将协调者消息内的某条拟派支流提案标记为已忽略。
func (s *WorkbenchService) DismissBranchProposal(req DismissBranchProposalRequest) SessionResponse {
	updated, err := s.svc.UpdateBranchProposalStatus(req.SessionID, req.MessageID, req.ProposalID, app.ProposalStatusDismissed, "")
	if err != nil {
		return SessionResponse{Error: toAppError("input", err)}
	}
	s.emitEvent(eventSessionUpdated, updated)
	return SessionResponse{Session: &updated}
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
