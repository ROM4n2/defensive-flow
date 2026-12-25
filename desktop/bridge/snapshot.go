package bridge

import (
	"context"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const eventStateDelta = "state:delta"

// SessionSnapshotResponse 封装会话权威只读快照与结构化错误。
type SessionSnapshotResponse struct {
	Snapshot *workflow.SessionSnapshot `json:"snapshot,omitempty"`
	Error    *app.AppError             `json:"error,omitempty"`
}

// ReconcileTributaryResponse 封装支流检查点核对/恢复/放弃操作结果。
type ReconcileTributaryResponse struct {
	Result *app.ReconcileTributaryResult `json:"result,omitempty"`
	Error  *app.AppError                 `json:"error,omitempty"`
}

func (s *WorkbenchService) ensureStateSubscription(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	if sid == "" {
		return
	}
	s.mu.Lock()
	if s.stateSubs == nil {
		s.stateSubs = make(map[string]func())
	}
	if _, exists := s.stateSubs[sid]; exists {
		s.mu.Unlock()
		return
	}
	ch, unsub := s.svc.SubscribeStateEvents(sid)
	done := make(chan struct{})
	s.stateSubs[sid] = func() {
		unsub()
		close(done)
	}
	s.mu.Unlock()

	go func() {
		for {
			select {
			case <-done:
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				s.emitEvent(eventStateDelta, ev)
			}
		}
	}()
}

func (s *WorkbenchService) stopStateSubscription(sessionID string) {
	sid := strings.TrimSpace(sessionID)
	s.mu.Lock()
	stop := s.stateSubs[sid]
	delete(s.stateSubs, sid)
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *WorkbenchService) stopAllStateSubscriptions() {
	s.mu.Lock()
	stops := make([]func(), 0, len(s.stateSubs))
	for id, fn := range s.stateSubs {
		stops = append(stops, fn)
		delete(s.stateSubs, id)
	}
	s.mu.Unlock()
	for _, fn := range stops {
		fn()
	}
}

// GetSessionSnapshot 返回指定会话的严格只读权威快照，并确保已订阅该会话的 state:delta 事件。
func (s *WorkbenchService) GetSessionSnapshot(sessionID string) SessionSnapshotResponse {
	s.ensureStateSubscription(sessionID)
	snap, err := s.svc.GetSessionSnapshot(context.Background(), sessionID)
	if err != nil {
		return SessionSnapshotResponse{Error: toAppError("evidence", err)}
	}
	return SessionSnapshotResponse{Snapshot: &snap}
}

// ReconcileTributary 核对并按确定性规则幂等恢复支流检查点现场。
func (s *WorkbenchService) ReconcileTributary(sessionID, tribID string) ReconcileTributaryResponse {
	start := time.Now()
	s.ensureStateSubscription(sessionID)
	res, err := s.svc.ReconcileTributaryAttempt(context.Background(), sessionID, tribID)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("ReconcileTributary", start, map[string]string{"session_id": sessionID, "tributary_id": tribID}, ae)
		return ReconcileTributaryResponse{Error: ae}
	}
	if res.View.Tributary.ID != "" {
		s.emitEvent(eventTributaryUpdated, res.View)
	}
	s.traceCall("ReconcileTributary", start, map[string]string{"session_id": sessionID, "tributary_id": tribID}, nil)
	return ReconcileTributaryResponse{Result: &res}
}

// ClaimRecoveredCandidate 人工认领干净但缺少匹配 trailer 的候选提交并强制进入 A1 独立验收。
func (s *WorkbenchService) ClaimRecoveredCandidate(req app.ClaimRecoveredCandidateRequest) ReconcileTributaryResponse {
	start := time.Now()
	s.ensureStateSubscription(req.SessionID)
	res, err := s.svc.ClaimRecoveredCandidate(context.Background(), req)
	if err != nil {
		ae := toAppError("drift", err)
		s.traceCall("ClaimRecoveredCandidate", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return ReconcileTributaryResponse{Error: ae}
	}
	if res.View.Tributary.ID != "" {
		s.emitEvent(eventTributaryUpdated, res.View)
	}
	s.traceCall("ClaimRecoveredCandidate", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return ReconcileTributaryResponse{Result: &res}
}

// AbandonUnconfirmedAttempt 显式放弃待确认/中断尝试（保留现场与日志），解锁新派工。
func (s *WorkbenchService) AbandonUnconfirmedAttempt(req app.AbandonUnconfirmedAttemptRequest) ReconcileTributaryResponse {
	start := time.Now()
	s.ensureStateSubscription(req.SessionID)
	res, err := s.svc.AbandonUnconfirmedAttempt(context.Background(), req)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("AbandonUnconfirmedAttempt", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return ReconcileTributaryResponse{Error: ae}
	}
	if res.View.Tributary.ID != "" {
		s.emitEvent(eventTributaryUpdated, res.View)
	}
	s.traceCall("AbandonUnconfirmedAttempt", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return ReconcileTributaryResponse{Result: &res}
}
