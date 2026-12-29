package executor

import (
	"context"
	"fmt"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// PermissionPrompter 将 ACP RequestPermission 转交给宿主 UI 进行交互式人工审批。
type PermissionPrompter func(ctx context.Context, prompt workflow.PermissionPrompt) (workflow.PermissionDecision, error)

const permissionKeepaliveInterval = 25 * time.Second

func (c *acpClient) buildPermissionPrompt(req InvokeRequest, params acp.RequestPermissionRequest) workflow.PermissionPrompt {
	title := ""
	if v, ok := params.ToolCall.Title.Value(); ok {
		title = strings.TrimSpace(v)
	}
	kind := ""
	if v, ok := params.ToolCall.Kind.Value(); ok {
		kind = string(v)
	}
	paths := allToolLocations(params.ToolCall)
	var rawIn, rawOut []byte
	if v, ok := params.ToolCall.RawInput.Value(); ok {
		rawIn = v
	}
	if v, ok := params.ToolCall.RawOutput.Value(); ok {
		rawOut = v
	}
	var contents []acp.ToolCallContent
	if v, ok := params.ToolCall.Content.Value(); ok {
		contents = v
	}
	firstPath := ""
	if len(paths) > 0 {
		firstPath = paths[0]
	}
	detail := formatToolDetail(rawIn, rawOut, contents, firstPath)
	if red := c.currentRedactor(); red != nil {
		detail = red.Redact(detail)
	}
	opts := make([]workflow.PermissionOption, 0, len(params.Options))
	for _, opt := range params.Options {
		opts = append(opts, workflow.PermissionOption{
			ID:   string(opt.OptionId),
			Name: opt.Name,
			Kind: string(opt.Kind),
		})
	}
	return workflow.PermissionPrompt{
		SessionKey: req.SessionID,
		ProfileID:  req.Profile.ID,
		ToolCallID: string(params.ToolCall.ToolCallId),
		Title:      title,
		Kind:       kind,
		Paths:      paths,
		Detail:     detail,
		Options:    opts,
		CreatedAt:  time.Now().UTC(),
	}
}

func (c *acpClient) handleInteractivePermission(ctx context.Context, req InvokeRequest, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, bool, error) {
	if req.Permission != PermNativeShell || req.PermissionPrompter == nil {
		return acp.RequestPermissionResponse{}, false, nil
	}
	prompt := c.buildPermissionPrompt(req, params)

	// 等待人工审批期间定期续命空闲计时器，避免阅读审批卡片时子进程被误回收。
	stopKeepalive := make(chan struct{})
	go func() {
		ticker := time.NewTicker(permissionKeepaliveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stopKeepalive:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				if c.proc != nil {
					c.proc.TouchActivity()
				}
			}
		}
	}()
	defer close(stopKeepalive)
	dec, err := req.PermissionPrompter(ctx, prompt)

	if ctx.Err() != nil || err != nil || dec.Cancelled || strings.TrimSpace(dec.OptionID) == "" {
		c.flushPending()
		c.deniedRequests.Add(1)
		reason := "用户取消授权"
		if err != nil {
			reason = err.Error()
		}
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] cancelled permission (%s): %s\n", params.ToolCall.ToolCallId, reason)))
		c.emitEvent(StreamEvent{
			Kind:    StreamPermissionDenied,
			Title:   "权限已取消",
			Summary: clipSummary(reason, 220),
			Status:  "cancelled",
		})
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, true, nil
	}

	var matched *acp.PermissionOption
	for i := range params.Options {
		if string(params.Options[i].OptionId) == dec.OptionID {
			matched = &params.Options[i]
			break
		}
	}
	if matched == nil {
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, true, nil
	}
	if matched.Kind == acp.PermissionOptionKindRejectOnce || matched.Kind == acp.PermissionOptionKindRejectAlways {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] user rejected permission (%s): %s\n", params.ToolCall.ToolCallId, matched.Name)))
		c.emitEvent(StreamEvent{
			Kind:    StreamPermissionDenied,
			Title:   "权限已拒绝",
			Summary: clipSummary(matched.Name, 220),
			Status:  "denied",
		})
	}
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(matched.OptionId)}, true, nil
}
