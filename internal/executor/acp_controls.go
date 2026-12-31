package executor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// SessionControlsRuntime 定义支持会话预连接、原生能力观测与模型/模式动态切换的可选运行时接口。
type SessionControlsRuntime interface {
	EnsureSession(ctx context.Context, req SessionTurnRequest, onControls func(workflow.SessionControlsSnapshot)) (workflow.SessionControlsSnapshot, error)
	SessionControls(sessionKey string) (workflow.SessionControlsSnapshot, bool)
	SetSessionConfigOption(ctx context.Context, sessionKey, configID, value string) (workflow.SessionControlsSnapshot, error)
	SetSessionMode(ctx context.Context, sessionKey, modeID string) (workflow.SessionControlsSnapshot, error)
}

type acpOpenFlight struct {
	done          chan struct{}
	sess          *liveACPSession
	err           error
	ownerCanceled bool
	profileID     string
	workDir       string
	role          workflow.Role
	guardMode     workflow.GuardMode
	permission    PermissionMode
	mcpSig        string
}

func convertAvailableCommands(cmds []acp.AvailableCommand) []workflow.SlashCommand {
	if len(cmds) == 0 {
		return nil
	}
	out := make([]workflow.SlashCommand, 0, len(cmds))
	for _, c := range cmds {
		name := strings.TrimSpace(strings.TrimPrefix(c.Name, "/"))
		if name == "" {
			continue
		}
		hint := ""
		if c.Input != nil && c.Input.Unstructured != nil {
			hint = strings.TrimSpace(c.Input.Unstructured.Hint)
		}
		out = append(out, workflow.SlashCommand{
			Name:        name,
			Description: strings.TrimSpace(c.Description),
			InputHint:   hint,
			Source:      "agent",
		})
	}
	return out
}

func convertConfigOptions(opts []acp.SessionConfigOption) []workflow.SessionConfigOption {
	if len(opts) == 0 {
		return nil
	}
	out := make([]workflow.SessionConfigOption, 0, len(opts))
	for _, opt := range opts {
		if opt.Select == nil {
			continue
		}
		sel := opt.Select
		item := workflow.SessionConfigOption{
			ID:           string(sel.Id),
			Name:         sel.Name,
			CurrentValue: string(sel.CurrentValue),
		}
		if sel.Category != nil {
			item.Category = string(*sel.Category)
		}
		if sel.Description != nil {
			item.Description = *sel.Description
		}
		if sel.Options.Ungrouped != nil {
			for _, o := range *sel.Options.Ungrouped {
				desc := ""
				if o.Description != nil {
					desc = *o.Description
				}
				item.Options = append(item.Options, workflow.ConfigOptionChoice{
					Value:       string(o.Value),
					Name:        o.Name,
					Description: desc,
				})
			}
		} else if sel.Options.Grouped != nil {
			for _, g := range *sel.Options.Grouped {
				for _, o := range g.Options {
					desc := ""
					if o.Description != nil {
						desc = *o.Description
					}
					item.Options = append(item.Options, workflow.ConfigOptionChoice{
						Value:       string(o.Value),
						Name:        o.Name,
						Description: desc,
						Group:       g.Name,
					})
				}
			}
		}
		out = append(out, item)
	}
	return out
}

func convertLegacyModes(modes *acp.SessionModeState) (string, []workflow.ConfigOptionChoice) {
	if modes == nil {
		return "", nil
	}
	choices := make([]workflow.ConfigOptionChoice, 0, len(modes.AvailableModes))
	for _, m := range modes.AvailableModes {
		desc := ""
		if m.Description != nil {
			desc = *m.Description
		}
		choices = append(choices, workflow.ConfigOptionChoice{
			Value:       string(m.Id),
			Name:        m.Name,
			Description: desc,
		})
	}
	return string(modes.CurrentModeId), choices
}

func syncModeConfigOption(snap *workflow.SessionControlsSnapshot, modeID string) {
	snap.CurrentMode = modeID
	for i := range snap.ConfigOptions {
		if snap.ConfigOptions[i].ID == "mode" || snap.ConfigOptions[i].Category == "mode" {
			snap.ConfigOptions[i].CurrentValue = modeID
		}
	}
}

func findModeConfigOption(opts []workflow.SessionConfigOption) (string, bool) {
	for _, opt := range opts {
		if opt.ID == "mode" || opt.Category == "mode" {
			return opt.ID, true
		}
	}
	return "", false
}

func (c *acpClient) initControls(sessionKey, profileID string, onControls func(workflow.SessionControlsSnapshot)) {
	c.controlsMu.Lock()
	c.controls = workflow.SessionControlsSnapshot{
		SessionKey: sessionKey,
		ProfileID:  profileID,
		Connected:  false,
	}
	if onControls != nil {
		c.onControls = onControls
	}
	c.controlsMu.Unlock()
}

func (c *acpClient) setControlsHandler(onControls func(workflow.SessionControlsSnapshot)) {
	if onControls == nil {
		return
	}
	c.controlsMu.Lock()
	c.onControls = onControls
	c.controlsMu.Unlock()
}

func (c *acpClient) seedControlsFromSetup(setup acpSessionSetupResult, containmentMode string, audioSupported, imageSupported bool) {
	var (
		snap workflow.SessionControlsSnapshot
		cb   func(workflow.SessionControlsSnapshot)
	)
	c.controlsMu.Lock()
	c.controls.Connected = true
	c.controls.AudioInputSupported = audioSupported
	c.controls.ImageInputSupported = imageSupported
	if c.controls.Telemetry == nil {
		c.controls.Telemetry = &workflow.TurnTelemetry{Protocol: "acp"}
	} else if c.controls.Telemetry.Protocol == "" {
		c.controls.Telemetry.Protocol = "acp"
	}
	if len(setup.configOptions) > 0 {
		c.controls.ConfigOptions = convertConfigOptions(setup.configOptions)
	}
	if cur, modes := convertLegacyModes(setup.modes); len(modes) > 0 || cur != "" {
		c.controls.CurrentMode = cur
		c.controls.AvailableModes = modes
	}
	if containmentMode != "" && containmentMode != "tool-policy" && containmentMode != "acp-policy" && containmentMode != "worktree-write" {
		syncModeConfigOption(&c.controls, containmentMode)
	}
	c.controls.UpdatedAt = time.Now().UTC()
	snap = workflow.CloneSessionControls(c.controls)
	cb = c.onControls
	c.controlsMu.Unlock()
	if cb != nil {
		cb(snap)
	}
}

func (c *acpClient) handleControlsUpdate(upd acp.SessionUpdate) {
	changed := false
	var (
		snap workflow.SessionControlsSnapshot
		cb   func(workflow.SessionControlsSnapshot)
	)
	c.controlsMu.Lock()
	if u := upd.AvailableCommandsUpdate; u != nil {
		c.controls.Commands = convertAvailableCommands(u.AvailableCommands)
		changed = true
	}
	if u := upd.ConfigOptionUpdate; u != nil {
		c.controls.ConfigOptions = convertConfigOptions(u.ConfigOptions)
		changed = true
	}
	if u := upd.CurrentModeUpdate; u != nil {
		syncModeConfigOption(&c.controls, string(u.CurrentModeId))
		changed = true
	}
	if u := upd.UsageUpdate; u != nil {
		now := time.Now().UTC()
		c.controls.Usage = &workflow.ContextWindowUsage{
			Used:      u.Used,
			Size:      u.Size,
			UpdatedAt: now,
		}
		changed = true
	}
	if changed {
		c.controls.UpdatedAt = time.Now().UTC()
		snap = workflow.CloneSessionControls(c.controls)
		cb = c.onControls
	}
	c.controlsMu.Unlock()
	if changed && cb != nil {
		cb(snap)
	}
}

func activeModelValue(opts []workflow.SessionConfigOption) string {
	for _, opt := range opts {
		if opt.Category == "model" || opt.ID == "model" {
			return strings.TrimSpace(opt.CurrentValue)
		}
	}
	return ""
}

func (c *acpClient) recordTurnTelemetry(elapsedMs int64, turns int, usage *acp.Usage) {
	now := time.Now().UTC()
	var (
		snap workflow.SessionControlsSnapshot
		cb   func(workflow.SessionControlsSnapshot)
	)
	c.controlsMu.Lock()
	if c.controls.Telemetry == nil {
		c.controls.Telemetry = &workflow.TurnTelemetry{}
	}
	tel := c.controls.Telemetry
	isDup := turns > 0 && tel.LastTurnSeq == turns
	tel.Protocol = "acp"
	tel.Turns = turns
	tel.Model = activeModelValue(c.controls.ConfigOptions)
	if isDup {
		tel.UpdatedAt = now
		c.controls.UpdatedAt = now
		snap = workflow.CloneSessionControls(c.controls)
		cb = c.onControls
		c.controlsMu.Unlock()
		if cb != nil {
			cb(snap)
		}
		return
	}
	tel.LastTurnSeq = turns
	if elapsedMs > 0 {
		tel.LastDurationMs = elapsedMs
		tel.CumulativeDurationMs += elapsedMs
	}
	if usage != nil {
		tel.Source = "acp_prompt_response"
		tel.InputTokens = usage.InputTokens
		tel.OutputTokens = usage.OutputTokens
		tel.TotalTokens = usage.TotalTokens
		if usage.CachedReadTokens != nil {
			tel.CachedReadTokens = *usage.CachedReadTokens
			tel.CacheReported = true
			tel.CumulativeCachedReadTokens += *usage.CachedReadTokens
		} else {
			tel.CachedReadTokens = 0
			tel.CacheReported = false
		}
		if usage.ThoughtTokens != nil {
			tel.ThoughtTokens = *usage.ThoughtTokens
			tel.CumulativeThoughtTokens += *usage.ThoughtTokens
		} else {
			tel.ThoughtTokens = 0
		}
		tel.CumulativeInputTokens += usage.InputTokens
		tel.CumulativeOutputTokens += usage.OutputTokens
		tel.CumulativeTotalTokens += usage.TotalTokens
		tel.UsageTurns++
	} else {
		tel.Source = "acp_timing_only"
		tel.InputTokens = 0
		tel.OutputTokens = 0
		tel.TotalTokens = 0
		tel.CachedReadTokens = 0
		tel.ThoughtTokens = 0
		tel.CacheReported = false
	}
	tel.UpdatedAt = now
	c.controls.UpdatedAt = now
	snap = workflow.CloneSessionControls(c.controls)
	cb = c.onControls
	c.controlsMu.Unlock()
	if cb != nil {
		cb(snap)
	}
}

func (c *acpClient) applyConfigOptionUpdate(configID, value string, respOpts []acp.SessionConfigOption) (workflow.SessionControlsSnapshot, func(workflow.SessionControlsSnapshot)) {
	c.controlsMu.Lock()
	if len(respOpts) > 0 {
		c.controls.ConfigOptions = convertConfigOptions(respOpts)
	} else {
		for i := range c.controls.ConfigOptions {
			if c.controls.ConfigOptions[i].ID == configID {
				c.controls.ConfigOptions[i].CurrentValue = value
			}
		}
	}
	if configID == "mode" {
		c.controls.CurrentMode = value
	} else {
		for _, opt := range c.controls.ConfigOptions {
			if opt.ID == configID && opt.Category == "mode" {
				c.controls.CurrentMode = value
			}
		}
	}
	c.controls.UpdatedAt = time.Now().UTC()
	snap := workflow.CloneSessionControls(c.controls)
	cb := c.onControls
	c.controlsMu.Unlock()
	return snap, cb
}

func (c *acpClient) applyModeUpdate(modeID string) (workflow.SessionControlsSnapshot, func(workflow.SessionControlsSnapshot)) {
	c.controlsMu.Lock()
	syncModeConfigOption(&c.controls, modeID)
	c.controls.UpdatedAt = time.Now().UTC()
	snap := workflow.CloneSessionControls(c.controls)
	cb := c.onControls
	c.controlsMu.Unlock()
	return snap, cb
}

func (c *acpClient) controlsSnapshot() workflow.SessionControlsSnapshot {
	c.controlsMu.Lock()
	defer c.controlsMu.Unlock()
	return workflow.CloneSessionControls(c.controls)
}

func (p *SessionPool) EnsureSession(ctx context.Context, req SessionTurnRequest, onControls func(workflow.SessionControlsSnapshot)) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(req.SessionKey)
	if key == "" {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("executor: empty session key")
	}
	if req.Profile.Protocol != ProtocolACP && req.Profile.Driver != "acp" {
		return workflow.SessionControlsSnapshot{
			SessionKey: key,
			ProfileID:  req.Profile.ID,
			Connected:  false,
			UpdatedAt:  time.Now().UTC(),
		}, nil
	}
	absWork, err := filepath.Abs(req.WorkDir)
	if err != nil {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("acp resolve workdir: %w", err)
	}
	perm := req.effectivePermission()
	if err := PreflightStrictGuard(InvokeRequest{
		Role:         req.Role,
		Profile:      req.Profile,
		WorkDir:      absWork,
		Permission:   perm,
		AllowedScope: req.AllowedScope,
		Guard:        req.Guard,
	}); err != nil {
		return workflow.SessionControlsSnapshot{}, err
	}
	if onControls != nil {
		req.OnControls = onControls
	}
	sess, err := p.acquireACPSession(ctx, key, absWork, perm, req)
	if err != nil {
		return workflow.SessionControlsSnapshot{}, err
	}
	if onControls != nil {
		sess.client.setControlsHandler(onControls)
	}
	return sess.client.controlsSnapshot(), nil
}

func (p *SessionPool) SessionControls(sessionKey string) (workflow.SessionControlsSnapshot, bool) {
	p.mu.Lock()
	sess := p.acp[strings.TrimSpace(sessionKey)]
	p.mu.Unlock()
	if sess == nil || sess.isDead() {
		return workflow.SessionControlsSnapshot{}, false
	}
	return sess.client.controlsSnapshot(), true
}

func (p *SessionPool) SetSessionConfigOption(ctx context.Context, sessionKey, configID, value string) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	p.mu.Unlock()
	if sess == nil || sess.isDead() {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("ACP 会话未连接")
	}
	if !sess.turnMu.TryLock() {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("会话正在执行中，请等本轮完成后再切换配置")
	}
	defer sess.turnMu.Unlock()

	resp, err := sess.conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{
		ValueId: &acp.SetSessionConfigOptionValueId{
			SessionId: sess.sessionID,
			ConfigId:  acp.SessionConfigId(configID),
			Value:     acp.SessionConfigValueId(value),
		},
	})
	if err != nil {
		return sess.client.controlsSnapshot(), fmt.Errorf("切换配置 %s=%s 失败: %w", configID, value, err)
	}
	snap, cb := sess.client.applyConfigOptionUpdate(configID, value, resp.ConfigOptions)
	if cb != nil {
		cb(snap)
	}
	return snap, nil
}

func (p *SessionPool) SetSessionMode(ctx context.Context, sessionKey, modeID string) (workflow.SessionControlsSnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	key := strings.TrimSpace(sessionKey)
	p.mu.Lock()
	sess := p.acp[key]
	p.mu.Unlock()
	if sess == nil || sess.isDead() {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("ACP 会话未连接")
	}
	cur := sess.client.controlsSnapshot()
	if cfgID, ok := findModeConfigOption(cur.ConfigOptions); ok {
		return p.SetSessionConfigOption(ctx, key, cfgID, modeID)
	}
	if !sess.turnMu.TryLock() {
		return workflow.SessionControlsSnapshot{}, fmt.Errorf("会话正在执行中，请等本轮完成后再切换模式")
	}
	defer sess.turnMu.Unlock()

	if _, err := sess.conn.SetSessionMode(ctx, acp.SetSessionModeRequest{
		SessionId: sess.sessionID,
		ModeId:    acp.SessionModeId(modeID),
	}); err != nil {
		return sess.client.controlsSnapshot(), fmt.Errorf("切换模式 %s 失败: %w", modeID, err)
	}
	snap, cb := sess.client.applyModeUpdate(modeID)
	if cb != nil {
		cb(snap)
	}
	return snap, nil
}

var _ SessionControlsRuntime = (*SessionPool)(nil)
