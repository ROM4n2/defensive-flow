package bridge

import (
	"context"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// AcceptanceResponse 封装支流验收规约/证据视图与结构化错误。
type AcceptanceResponse struct {
	View  *app.AcceptanceView `json:"view,omitempty"`
	Error *app.AppError       `json:"error,omitempty"`
}

// AcceptanceLogResponse 封装单条验收条件的有界日志与证据详情。
type AcceptanceLogResponse struct {
	Log   *app.AcceptanceCriterionLogView `json:"log,omitempty"`
	Error *app.AppError                   `json:"error,omitempty"`
}

func (s *WorkbenchService) emitAcceptanceUpdated(sessionID, tribID string) {
	if tv, err := s.svc.InspectTributary(sessionID, tribID); err == nil {
		s.emitEvent(eventTributaryUpdated, tv)
	}
	if sv, err := s.svc.InspectSession(sessionID); err == nil {
		s.emitEvent(eventSessionUpdated, sv)
	}
}

// InspectAcceptance 读取支流当前或指定历史版本的验收规约与逐条证据。
func (s *WorkbenchService) InspectAcceptance(req app.InspectAcceptanceRequest) AcceptanceResponse {
	start := time.Now()
	view, err := s.svc.InspectAcceptance(req)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("InspectAcceptance", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return AcceptanceResponse{Error: ae}
	}
	s.traceCall("InspectAcceptance", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return AcceptanceResponse{View: &view}
}

// ConfirmAcceptanceSpec 确认并排他落盘新版本只读验收规约。
func (s *WorkbenchService) ConfirmAcceptanceSpec(req app.ConfirmAcceptanceSpecRequest) AcceptanceResponse {
	start := time.Now()
	view, err := s.svc.ConfirmAcceptanceSpec(req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("ConfirmAcceptanceSpec", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return AcceptanceResponse{Error: ae}
	}
	s.emitAcceptanceUpdated(req.SessionID, req.TributaryID)
	s.traceCall("ConfirmAcceptanceSpec", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return AcceptanceResponse{View: &view}
}

// VerifyTributaryAcceptance 在独立只读分离检出上按最新规约逐条验收当前候选。
func (s *WorkbenchService) VerifyTributaryAcceptance(req app.VerifyTributaryAcceptanceRequest) AcceptanceResponse {
	start := time.Now()
	view, err := s.svc.VerifyTributaryAcceptance(context.Background(), req)
	if err != nil {
		ae := toAppError("verify", err)
		s.traceCall("VerifyTributaryAcceptance", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, ae)
		return AcceptanceResponse{Error: ae}
	}
	s.emitAcceptanceUpdated(req.SessionID, req.TributaryID)
	s.traceCall("VerifyTributaryAcceptance", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID}, nil)
	return AcceptanceResponse{View: &view}
}

// ConfirmManualCriterion 人工确认当前候选与当前规约版本下的一条 manual 条件。
func (s *WorkbenchService) ConfirmManualCriterion(req app.ConfirmManualCriterionRequest) AcceptanceResponse {
	start := time.Now()
	view, err := s.svc.ConfirmManualCriterion(req)
	if err != nil {
		ae := toAppError("input", err)
		s.traceCall("ConfirmManualCriterion", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID, "criterion_id": req.CriterionID}, ae)
		return AcceptanceResponse{Error: ae}
	}
	s.emitAcceptanceUpdated(req.SessionID, req.TributaryID)
	s.traceCall("ConfirmManualCriterion", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID, "criterion_id": req.CriterionID}, nil)
	return AcceptanceResponse{View: &view}
}

// ReadAcceptanceCriterionLog 按需读取单条条件的有界 stdout/stderr 与证据引用。
func (s *WorkbenchService) ReadAcceptanceCriterionLog(req app.ReadAcceptanceCriterionLogRequest) AcceptanceLogResponse {
	start := time.Now()
	logView, err := s.svc.ReadAcceptanceCriterionLog(req)
	if err != nil {
		ae := toAppError("evidence", err)
		s.traceCall("ReadAcceptanceCriterionLog", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID, "criterion_id": req.CriterionID}, ae)
		return AcceptanceLogResponse{Error: ae}
	}
	s.traceCall("ReadAcceptanceCriterionLog", start, map[string]string{"session_id": req.SessionID, "tributary_id": req.TributaryID, "criterion_id": req.CriterionID}, nil)
	return AcceptanceLogResponse{Log: &logView}
}
