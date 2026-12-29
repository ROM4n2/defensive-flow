package executor

import (
	"context"
	"errors"
	"fmt"
	acp "github.com/coder/acp-go-sdk"
)

var errACPInvalidStopReason = errors.New("acp prompt: missing or unknown stop reason")

// acpPromptStopError 仅接受协议明确标记正常结束的回合；RPC 成功本身不是执行成功。
func acpPromptStopError(reason acp.StopReason) error {
	switch reason {
	case acp.StopReasonEndTurn:
		return nil
	case acp.StopReasonCancelled:
		return fmt.Errorf("acp prompt: cancelled: %w", context.Canceled)
	case acp.StopReasonMaxTokens, acp.StopReasonMaxTurnRequests, acp.StopReasonRefusal:
		return fmt.Errorf("acp prompt: stopped with %s", reason)
	default:
		return errACPInvalidStopReason
	}
}
