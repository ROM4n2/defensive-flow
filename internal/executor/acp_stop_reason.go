package executor

import (
	"context"
	"errors"
	"fmt"

	acp "github.com/coder/acp-go-sdk"
)

// ACP 回合结束原因哨兵错误，供上层准确区分拒绝、取消、上限停止与不可验证终态。
var (
	ErrACPRefusal      = errors.New("acp prompt: refused")
	ErrACPCancelled    = errors.New("acp prompt: cancelled")
	ErrACPUnverifiable = errors.New("acp prompt: unverifiable stop reason")
	ErrACPStoppedLimit = errors.New("acp prompt: stopped by limit")

	errACPInvalidStopReason = fmt.Errorf("%w: missing or unknown stop reason", ErrACPUnverifiable)
)

// acpPromptStopError 仅接受协议明确标记正常结束的回合；RPC 成功本身不是执行成功。
func acpPromptStopError(reason acp.StopReason) error {
	switch reason {
	case acp.StopReasonEndTurn:
		return nil
	case acp.StopReasonCancelled:
		return fmt.Errorf("%w: %w", ErrACPCancelled, context.Canceled)
	case acp.StopReasonRefusal:
		return fmt.Errorf("%w: %s", ErrACPRefusal, reason)
	case acp.StopReasonMaxTokens, acp.StopReasonMaxTurnRequests:
		return fmt.Errorf("%w: %s", ErrACPStoppedLimit, reason)
	default:
		return errACPInvalidStopReason
	}
}
