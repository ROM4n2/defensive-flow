package app

import (
	"context"
	"errors"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func classifyCompactionOutcome(
	ctxErr, invErr error,
	res executor.InvokeResult,
	drifted bool,
	laneID string,
	driftReason string,
) workflow.CompactionResult {
	out := workflow.CompactionResult{
		LaneID:                      laneID,
		ProviderSessionID:           res.SessionID,
		DeniedWrites:                res.DeniedRequests,
		WorktreeDrifted:             drifted,
		AuthoritativeStatePreserved: !drifted,
	}
	if res.Compaction != nil {
		out.CompactionID = res.Compaction.CompactionID
		out.ProtocolStatus = res.Compaction.Status
		out.Summary = res.Compaction.Summary
	}

	if drifted {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = driftReason
		return out
	}
	if ctxErr != nil || errors.Is(invErr, executor.ErrACPCancelled) || errors.Is(invErr, context.Canceled) || errors.Is(invErr, context.DeadlineExceeded) ||
		(res.Compaction != nil && res.Compaction.Status == workflow.CompactionStatusCancelled) {
		out.Outcome = workflow.CompactionOutcomeCancelled
		out.Reason = "压缩已取消"
		if res.Compaction != nil && res.Compaction.Error != "" {
			out.Reason = res.Compaction.Error
		}
		return out
	}
	if errors.Is(invErr, executor.ErrACPRefusal) || isStrictGuardError(invErr) {
		out.Outcome = workflow.CompactionOutcomeRefused
		out.Reason = invErr.Error()
		return out
	}
	if invErr != nil {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = invErr.Error()
		return out
	}
	if res.Compaction == nil {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "Agent 返回 end_turn 但未上报 compaction_update 终态"
		return out
	}
	if res.Compaction.ClosedByHost {
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "压缩回合结束时仍处于 in_progress，已由宿主兜底关闭"
		return out
	}
	switch res.Compaction.Status {
	case workflow.CompactionStatusCompleted:
		out.Outcome = workflow.CompactionOutcomeCompleted
		return out
	case workflow.CompactionStatusFailed:
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		if res.Compaction.Error != "" {
			out.Reason = res.Compaction.Error
		} else {
			out.Reason = "Agent 上报压缩失败"
		}
		return out
	default:
		out.Outcome = workflow.CompactionOutcomeUnverifiable
		out.Reason = "Agent 上报未知压缩状态: " + res.Compaction.Status
		return out
	}
}

func unsupportedCompactionResult(laneID, reason string) workflow.CompactionResult {
	return workflow.CompactionResult{
		Outcome:                     workflow.CompactionOutcomeUnsupported,
		LaneID:                      laneID,
		Reason:                      reason,
		AuthoritativeStatePreserved: true,
	}
}

func compactionResultError(res workflow.CompactionResult, invErr error) *AppError {
	switch res.Outcome {
	case workflow.CompactionOutcomeCompleted:
		return nil
	case workflow.CompactionOutcomeUnsupported:
		return appErr("unsupported_compaction", "当前执行器不支持原生 /compact", res.Reason, "", false)
	case workflow.CompactionOutcomeRefused:
		return appErr("compaction_refused", "上下文压缩被拒绝", res.Reason, "", false)
	case workflow.CompactionOutcomeCancelled:
		return appErr("cancelled", "上下文压缩已取消", res.Reason, "", false)
	default:
		detail := res.Reason
		if detail == "" && invErr != nil {
			detail = invErr.Error()
		}
		return appErr("compaction_unverifiable", "上下文压缩结果不可验证", detail, "", false)
	}
}

func compactionMessageStatus(o workflow.CompactionOutcome) string {
	switch o {
	case workflow.CompactionOutcomeCompleted:
		return "completed"
	case workflow.CompactionOutcomeCancelled:
		return "cancelled"
	default:
		return "error"
	}
}

func compactionMessageContent(res workflow.CompactionResult) string {
	switch res.Outcome {
	case workflow.CompactionOutcomeCompleted:
		if strings.TrimSpace(res.Summary) != "" {
			return "上下文压缩已完成。\n\n" + res.Summary
		}
		return "上下文压缩已完成。"
	case workflow.CompactionOutcomeUnsupported:
		return "当前执行器不支持原生 /compact：" + res.Reason
	case workflow.CompactionOutcomeRefused:
		return "上下文压缩被拒绝：" + res.Reason
	case workflow.CompactionOutcomeCancelled:
		return "上下文压缩已取消。"
	default:
		return "上下文压缩结果不可验证：" + res.Reason
	}
}

// newCompactionUserMessage 构造压缩回合的用户触发消息，保持主河道与支流的消息结构一致。
func (s *Service) newCompactionUserMessage(msg string, attSums []workflow.AttachmentSummary) SessionMessage {
	return SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
		Kind:        "compaction",
		Content:     msg,
		Attachments: attSums,
		CreatedAt:   s.now(),
	}
}

// newCompactionAssistantMessage 将权威压缩结果映射为时间线消息，统一主河道/支流及失败路径的展示字段。
func (s *Service) newCompactionAssistantMessage(profileID string, res workflow.CompactionResult, errText string, unexpectedDirty []string) SessionMessage {
	return SessionMessage{
		ID:                   newMessageID(),
		Sender:               "assistant",
		Kind:                 "compaction",
		ProfileID:            profileID,
		Content:              compactionMessageContent(res),
		Compaction:           &res,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               compactionMessageStatus(res.Outcome),
		Error:                errText,
		CreatedAt:            s.now(),
	}
}
