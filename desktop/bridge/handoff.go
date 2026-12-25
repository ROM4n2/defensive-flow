package bridge

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ExportHandoffResponse 封装导出交接信封结果与结构化错误。
type ExportHandoffResponse struct {
	Result *app.ExportHandoffResult `json:"result,omitempty"`
	Error  *app.AppError            `json:"error,omitempty"`
}

// PreviewHandoffResponse 封装只读交接预览结果与结构化错误。
type PreviewHandoffResponse struct {
	Result *app.PreviewHandoffResult `json:"result,omitempty"`
	Error  *app.AppError             `json:"error,omitempty"`
}

// AcceptHandoffResponse 封装确认接续结果与结构化错误。
type AcceptHandoffResponse struct {
	Result *app.AcceptHandoffResult `json:"result,omitempty"`
	Error  *app.AppError            `json:"error,omitempty"`
}

// ListHandoffsResponse 封装交接信封列表与账本及结构化错误。
type ListHandoffsResponse struct {
	Result *app.ListHandoffsResult `json:"result,omitempty"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// HandoffLedgerResponse 封装撤销交接后的账本与结构化错误。
type HandoffLedgerResponse struct {
	Ledger *workflow.HandoffLedger `json:"ledger,omitempty"`
	Error  *app.AppError           `json:"error,omitempty"`
}

// ExportHandoff 从指定支流导出脱敏交接信封。
func (s *WorkbenchService) ExportHandoff(req app.ExportHandoffRequest) ExportHandoffResponse {
	res, err := s.svc.ExportHandoffEnvelope(context.Background(), req)
	if err != nil {
		return ExportHandoffResponse{Error: toAppError("internal", err)}
	}
	return ExportHandoffResponse{Result: &res}
}

// PreviewHandoff 严格只读预览并核验交接信封。
func (s *WorkbenchService) PreviewHandoff(req app.PreviewHandoffRequest) PreviewHandoffResponse {
	res, err := s.svc.PreviewHandoffEnvelope(context.Background(), req)
	if err != nil {
		return PreviewHandoffResponse{Error: toAppError("internal", err)}
	}
	return PreviewHandoffResponse{Result: &res}
}

// AcceptHandoff 在显式确认绑定后以新尝试接续交接信封。
func (s *WorkbenchService) AcceptHandoff(req app.AcceptHandoffRequest) AcceptHandoffResponse {
	s.ensureStateSubscription(req.SessionID)
	res, err := s.svc.AcceptHandoffEnvelope(context.Background(), req)
	if err != nil {
		return AcceptHandoffResponse{Result: &res, Error: toAppError("internal", err)}
	}
	return AcceptHandoffResponse{Result: &res}
}

// ListHandoffs 只读返回支流交接信封列表与接纳账本。
func (s *WorkbenchService) ListHandoffs(sessionID, tribID string) ListHandoffsResponse {
	res, err := s.svc.ListHandoffEnvelopes(sessionID, tribID)
	if err != nil {
		return ListHandoffsResponse{Error: toAppError("internal", err)}
	}
	return ListHandoffsResponse{Result: &res}
}

// RevokeHandoff 撤销一条已接纳的交接绑定。
func (s *WorkbenchService) RevokeHandoff(req app.RevokeHandoffRequest) HandoffLedgerResponse {
	s.ensureStateSubscription(req.SessionID)
	ledger, err := s.svc.RevokeHandoffAcceptance(context.Background(), req)
	if err != nil {
		return HandoffLedgerResponse{Error: toAppError("internal", err)}
	}
	return HandoffLedgerResponse{Ledger: &ledger}
}
