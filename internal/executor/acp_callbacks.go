package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func (c *acpClient) RequestPermission(ctx context.Context, params acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	if req.DenyWrites {
		if blocked, reason := isCompactionWriteOrExecBlocked(params.ToolCall); blocked {
			c.flushPending()
			c.deniedRequests.Add(1)
			if g != nil {
				allLocs := allToolLocations(params.ToolCall)
				firstLoc := ""
				if len(allLocs) > 0 {
					firstLoc = allLocs[0]
				}
				g.RecordExternalDeny(GuardOperation{
					Operation:        "tool_call",
					TargetPath:       firstLoc,
					ToolCall:         &params.ToolCall,
					Write:            isWriteToolCall(params.ToolCall),
					IsCoordinatorMCP: hasCoordinatorMCPTitle(params.ToolCall),
				}, reason)
			}
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied permission during compaction (%s): %s\n", params.ToolCall.ToolCallId, reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "压缩轮已拒绝操作",
				Summary: clipSummary(reason, 220),
				Status:  "denied",
			})
			if id, ok := pickPermissionOption(params.Options, acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
				return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
			}
			return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
		}
	}
	if g == nil && req.Permission == PermNativeShell {
		if resp, handled, hErr := c.handleInteractivePermission(ctx, req, params); handled {
			return resp, hErr
		}
	}
	var (
		allow  bool
		reason string
	)
	if g != nil {
		allLocs := allToolLocations(params.ToolCall)
		var firstLoc string
		var extraLocs []string
		if len(allLocs) > 0 {
			firstLoc = allLocs[0]
			extraLocs = allLocs[1:]
		}
		var extraOps []string
		if canon := canonicalToolOperation(params.ToolCall); canon != "" {
			extraOps = []string{canon}
		}
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:        "tool_call",
			ExtraOperations:  extraOps,
			TargetPath:       firstLoc,
			ExtraTargetPaths: extraLocs,
			ToolCall:         &params.ToolCall,
			Write:            isWriteToolCall(params.ToolCall),
			IsCoordinatorMCP: hasCoordinatorMCPTitle(params.ToolCall),
		})
		allow = eval.Decision == workflow.GuardDecisionAllow
		reason = eval.Reason
	} else {
		allow, reason = evaluatePermission(req, params.ToolCall)
	}
	if allow {
		// 严格模式严禁选择 AllowAlways，防止外部 Agent 缓存授权绕过后续撤权。
		preferred := []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce}
		if g == nil {
			preferred = append(preferred, acp.PermissionOptionKindAllowAlways)
		}
		if id, ok := pickPermissionOption(params.Options, preferred...); ok {
			return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
		}
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
	}
	c.flushPending()
	c.deniedRequests.Add(1)
	c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied permission (%s): %s\n", params.ToolCall.ToolCallId, reason)))
	c.emitEvent(StreamEvent{
		Kind:    StreamPermissionDenied,
		Title:   "权限已拒绝",
		Summary: clipSummary(reason, 220),
		Status:  "denied",
	})
	if id, ok := pickPermissionOption(params.Options, acp.PermissionOptionKindRejectOnce, acp.PermissionOptionKindRejectAlways); ok {
		return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeSelected(id)}, nil
	}
	return acp.RequestPermissionResponse{Outcome: acp.NewRequestPermissionOutcomeCancelled()}, nil
}

func allToolLocations(tc acp.ToolCallUpdate) []string {
	locs, ok := tc.Locations.Value()
	if !ok || len(locs) == 0 {
		return nil
	}
	out := make([]string, 0, len(locs))
	for _, loc := range locs {
		out = append(out, loc.Path)
	}
	return out
}

func canonicalToolOperation(tc acp.ToolCallUpdate) string {
	kind, ok := tc.Kind.Value()
	if !ok {
		return ""
	}
	switch kind {
	case acp.ToolKindEdit, acp.ToolKindDelete, acp.ToolKindMove:
		return "write_file"
	case acp.ToolKindRead, acp.ToolKindSearch:
		return "read_file"
	case acp.ToolKindExecute:
		return "execute"
	default:
		return ""
	}
}

func isWriteToolCall(tc acp.ToolCallUpdate) bool {
	kind, ok := tc.Kind.Value()
	if !ok {
		return false
	}
	return kind == acp.ToolKindEdit || kind == acp.ToolKindDelete || kind == acp.ToolKindMove
}

func pickPermissionOption(opts []acp.PermissionOption, preferred ...acp.PermissionOptionKind) (acp.PermissionOptionId, bool) {
	for _, want := range preferred {
		for _, opt := range opts {
			if opt.Kind == want {
				return opt.OptionId, true
			}
		}
	}
	return "", false
}

func (c *acpClient) ReadTextFile(ctx context.Context, params acp.ReadTextFileRequest) (acp.ReadTextFileResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	var (
		extraRoots  []string
		askApproved bool
	)
	if g != nil {
		extraRoots = g.cfg.ExtraReadRoots
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:  "read_file",
			TargetPath: params.Path,
		})
		if eval.Decision != workflow.GuardDecisionAllow {
			c.flushPending()
			c.deniedRequests.Add(1)
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied read_text_file %s: %s\n", params.Path, eval.Reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "权限已拒绝",
				Summary: clipSummary(eval.Reason, 220),
				Status:  "denied",
			})
			return acp.ReadTextFileResponse{}, fmt.Errorf("read denied: %w", eval.Err)
		}
		askApproved = eval.ApprovalRef != ""
	}
	var (
		safePath string
		err      error
	)
	if askApproved {
		safePath, err = checkAskApprovedReadSafety(req.WorkDir, params.Path)
	} else {
		safePath, err = isReadPathAllowed(req.WorkDir, extraRoots, params.Path)
	}
	if err != nil {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied read_text_file %s: %v\n", params.Path, err)))
		return acp.ReadTextFileResponse{}, fmt.Errorf("read denied: %w", err)
	}
	data, err := os.ReadFile(safePath)
	if err != nil {
		return acp.ReadTextFileResponse{}, err
	}
	content := string(data)
	if params.Line != nil || params.Limit != nil {
		lines := strings.Split(content, "\n")
		start := 0
		if params.Line != nil && *params.Line > 1 {
			start = int(*params.Line - 1)
		}
		if start >= len(lines) {
			return acp.ReadTextFileResponse{Content: ""}, nil
		}
		end := len(lines)
		if params.Limit != nil && *params.Limit >= 0 && start+int(*params.Limit) < end {
			end = start + int(*params.Limit)
		}
		content = strings.Join(lines[start:end], "\n")
	}
	return acp.ReadTextFileResponse{Content: content}, nil
}

func (c *acpClient) WriteTextFile(ctx context.Context, params acp.WriteTextFileRequest) (acp.WriteTextFileResponse, error) {
	c.proc.TouchActivity()
	req := c.currentReq()
	g := c.currentGuard()
	if req.DenyWrites {
		reason := "compaction turn forbids write_file"
		c.flushPending()
		c.deniedRequests.Add(1)
		if g != nil {
			g.RecordExternalDeny(GuardOperation{
				Operation:  "write_file",
				TargetPath: params.Path,
				Write:      true,
			}, reason)
		}
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %s\n", params.Path, reason)))
		c.emitEvent(StreamEvent{
			Kind:    StreamPermissionDenied,
			Title:   "压缩轮已拒绝写入",
			Summary: clipSummary(reason, 220),
			Status:  "denied",
		})
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w: %s", ErrPermissionDenied, reason)
	}
	askApproved := false
	if g != nil {
		eval := g.Evaluate(ctx, req, GuardOperation{
			Operation:  "write_file",
			TargetPath: params.Path,
			Write:      true,
		})
		if eval.Decision != workflow.GuardDecisionAllow {
			c.flushPending()
			c.deniedRequests.Add(1)
			c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %s\n", params.Path, eval.Reason)))
			c.emitEvent(StreamEvent{
				Kind:    StreamPermissionDenied,
				Title:   "权限已拒绝",
				Summary: clipSummary(eval.Reason, 220),
				Status:  "denied",
			})
			return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w", eval.Err)
		}
		askApproved = eval.ApprovalRef != ""
	} else if perm := req.effectivePermission(); perm != PermWorktreeWrite && perm != PermNativeShell {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file in %s mode: %s\n", perm, params.Path)))
		return acp.WriteTextFileResponse{}, errors.New("write denied: read-only role")
	}
	// 仅在人工 Ask 显式放行例外路径时跳过 AllowedScope 纵深校验；常规路径与所有情况均校验 worktree 逃逸、.git 与 symlink。
	scope := req.AllowedScope
	if askApproved {
		scope = nil
	}
	safePath, err := isPathAllowed(req.WorkDir, scope, params.Path, true)
	if err != nil {
		c.flushPending()
		c.deniedRequests.Add(1)
		c.writeDiagSafe([]byte(fmt.Sprintf("[dfs-flow] denied write_text_file %s: %v\n", params.Path, err)))
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: %w", err)
	}
	if info, lerr := os.Lstat(safePath); lerr == nil && info.Mode()&os.ModeSymlink != 0 {
		c.deniedRequests.Add(1)
		return acp.WriteTextFileResponse{}, fmt.Errorf("write denied: symlink target refused: %s", params.Path)
	}
	if err := os.MkdirAll(filepath.Dir(safePath), 0o700); err != nil {
		return acp.WriteTextFileResponse{}, err
	}
	if err := os.WriteFile(safePath, []byte(params.Content), 0o600); err != nil {
		return acp.WriteTextFileResponse{}, err
	}
	return acp.WriteTextFileResponse{}, nil
}

func (c *acpClient) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

func (c *acpClient) CreateElicitation(ctx context.Context, _ acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	c.deniedRequests.Add(1)
	if g := c.currentGuard(); g != nil {
		_ = g.Evaluate(ctx, c.currentReq(), GuardOperation{Operation: "create_elicitation"})
	}
	return acp.CreateElicitationResponse{}, errors.New("elicitation capability disabled by dfs-flow")
}

func (c *acpClient) CreateTerminal(ctx context.Context, _ acp.CreateTerminalRequest) (acp.CreateTerminalResponse, error) {
	c.deniedRequests.Add(1)
	if g := c.currentGuard(); g != nil {
		_ = g.Evaluate(ctx, c.currentReq(), GuardOperation{Operation: "create_terminal"})
	}
	return acp.CreateTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) KillTerminal(context.Context, acp.KillTerminalRequest) (acp.KillTerminalResponse, error) {
	return acp.KillTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) TerminalOutput(context.Context, acp.TerminalOutputRequest) (acp.TerminalOutputResponse, error) {
	return acp.TerminalOutputResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (acp.ReleaseTerminalResponse, error) {
	return acp.ReleaseTerminalResponse{}, errors.New("terminal capability disabled by dfs-flow")
}

func (c *acpClient) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (acp.WaitForTerminalExitResponse, error) {
	return acp.WaitForTerminalExitResponse{}, errors.New("terminal capability disabled by dfs-flow")
}
