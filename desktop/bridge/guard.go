package bridge

import (
	"context"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

// GuardStateResponse 封装支流守卫权威状态与结构化错误。
type GuardStateResponse struct {
	Guard *app.GuardStateView `json:"guard,omitempty"`
	Error *app.AppError       `json:"error,omitempty"`
}

// RunTributaryReviewResponse 封装强制只读 Reviewer 评审结果与结构化错误。
type RunTributaryReviewResponse struct {
	Result *app.RunTributaryReviewResult `json:"result,omitempty"`
	Error  *app.AppError                 `json:"error,omitempty"`
}

// InspectGuardState 返回只读的支流守卫状态、生效撤权表与最近脱敏裁决记录。
func (s *WorkbenchService) InspectGuardState(sessionID, tribID string) GuardStateResponse {
	view, err := s.svc.InspectGuardState(sessionID, tribID)
	if err != nil {
		return GuardStateResponse{Error: toAppError("evidence", err)}
	}
	return GuardStateResponse{Guard: &view}
}

// ResolveGuardApproval 提交对单条 pending guard_approval 的人工决议。
func (s *WorkbenchService) ResolveGuardApproval(req app.ResolveGuardApprovalRequest) GuardStateResponse {
	s.ensureStateSubscription(req.SessionID)
	view, err := s.svc.ResolveGuardApproval(context.Background(), req)
	if err != nil {
		return GuardStateResponse{Error: toAppError("permission_denied", err)}
	}
	return GuardStateResponse{Guard: &view}
}

// RevokeCapability 持久化撤销支流指定能力并同步作废检查点旧审批。
func (s *WorkbenchService) RevokeCapability(req app.RevokeCapabilityRequest) GuardStateResponse {
	s.ensureStateSubscription(req.SessionID)
	view, err := s.svc.RevokeCapability(context.Background(), req)
	if err != nil {
		return GuardStateResponse{Error: toAppError("evidence", err)}
	}
	return GuardStateResponse{Guard: &view}
}

// RunTributaryReview 触发独立干净 detached checkout 上的强制只读 Reviewer。
func (s *WorkbenchService) RunTributaryReview(req app.RunTributaryReviewRequest) RunTributaryReviewResponse {
	s.ensureStateSubscription(req.SessionID)
	res, err := s.svc.RunTributaryReview(context.Background(), req)
	if err != nil {
		return RunTributaryReviewResponse{Error: toAppError("unsupported_strict_guard", err)}
	}
	return RunTributaryReviewResponse{Result: &res}
}
