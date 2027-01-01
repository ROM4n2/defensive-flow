package workflow

import (
	"slices"
	"strings"
	"time"
)

// SlashCommand 描述斜杠补全中的一条命令（工作台内置或 Agent 原生推送）。
type SlashCommand struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	InputHint   string `json:"input_hint,omitempty"`
	Source      string `json:"source"`
}

// HasSlashCommand 判断命令列表是否声明了指定斜杠命令；名称忽略大小写、首尾空白与前导 "/"。
func HasSlashCommand(cmds []SlashCommand, name string) bool {
	want := normalizeSlashCommandName(name)
	return slices.ContainsFunc(cmds, func(c SlashCommand) bool {
		return normalizeSlashCommandName(c.Name) == want
	})
}

func normalizeSlashCommandName(name string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(name)), "/")
}

// ConfigOptionChoice 描述单个配置选项或模式的可选值。
type ConfigOptionChoice struct {
	Value       string `json:"value"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Group       string `json:"group,omitempty"`
}

// SessionConfigOption 描述 Agent 声明的一个会话级可选配置项（如 model/thought_level/mode）。
type SessionConfigOption struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Category     string               `json:"category,omitempty"`
	Description  string               `json:"description,omitempty"`
	CurrentValue string               `json:"current_value,omitempty"`
	Options      []ConfigOptionChoice `json:"options,omitempty"`
}

// ContextWindowUsage 记录会话当前上下文窗口占用（来自最新 usage_update，不累加整轮请求）。
type ContextWindowUsage struct {
	Used      int64     `json:"used"`
	Size      int64     `json:"size"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// TurnTelemetry 记录协议层上报的轮次耗时与 Token 遥测（与 ContextWindowUsage 严格分离，不累加至窗口占用）。
type TurnTelemetry struct {
	LastDurationMs             int64     `json:"last_duration_ms,omitempty"`
	InputTokens                int64     `json:"input_tokens,omitempty"`
	OutputTokens               int64     `json:"output_tokens,omitempty"`
	CachedReadTokens           int64     `json:"cached_read_tokens,omitempty"`
	ThoughtTokens              int64     `json:"thought_tokens,omitempty"`
	TotalTokens                int64     `json:"total_tokens,omitempty"`
	Turns                      int       `json:"turns,omitempty"`
	Protocol                   string    `json:"protocol,omitempty"`
	Model                      string    `json:"model,omitempty"`
	Source                     string    `json:"source,omitempty"`
	CacheReported              bool      `json:"cache_reported,omitempty"`
	LastTurnSeq                int       `json:"last_turn_seq,omitempty"`
	CumulativeInputTokens      int64     `json:"cumulative_input_tokens,omitempty"`
	CumulativeOutputTokens     int64     `json:"cumulative_output_tokens,omitempty"`
	CumulativeCachedReadTokens int64     `json:"cumulative_cached_read_tokens,omitempty"`
	CumulativeThoughtTokens    int64     `json:"cumulative_thought_tokens,omitempty"`
	CumulativeTotalTokens      int64     `json:"cumulative_total_tokens,omitempty"`
	CumulativeDurationMs       int64     `json:"cumulative_duration_ms,omitempty"`
	UsageTurns                 int       `json:"usage_turns,omitempty"`
	UpdatedAt                  time.Time `json:"updated_at,omitzero"`
}

// SessionControlsSnapshot 描述单个会话/泳道实时观测到的原生控制能力快照。
type SessionControlsSnapshot struct {
	SessionKey          string                `json:"session_key,omitempty"`
	LaneID              string                `json:"lane_id,omitempty"`
	ProfileID           string                `json:"profile_id,omitempty"`
	Connected           bool                  `json:"connected"`
	AudioInputSupported bool                  `json:"audio_input_supported,omitempty"`
	ImageInputSupported bool                  `json:"image_input_supported,omitempty"`
	Commands            []SlashCommand        `json:"commands,omitempty"`
	ConfigOptions       []SessionConfigOption `json:"config_options,omitempty"`
	CurrentMode         string                `json:"current_mode,omitempty"`
	AvailableModes      []ConfigOptionChoice  `json:"available_modes,omitempty"`
	Usage               *ContextWindowUsage   `json:"usage,omitempty"`
	Telemetry           *TurnTelemetry        `json:"telemetry,omitempty"`
	UpdatedAt           time.Time             `json:"updated_at,omitzero"`
}

// CloneSessionControls 返回 SessionControlsSnapshot 的深拷贝，避免并发共享切片或指针。
func CloneSessionControls(in SessionControlsSnapshot) SessionControlsSnapshot {
	out := in
	out.Commands = slices.Clone(in.Commands)
	if len(in.ConfigOptions) > 0 {
		out.ConfigOptions = make([]SessionConfigOption, len(in.ConfigOptions))
		for i, opt := range in.ConfigOptions {
			cp := opt
			cp.Options = slices.Clone(opt.Options)
			out.ConfigOptions[i] = cp
		}
	} else if in.ConfigOptions != nil {
		out.ConfigOptions = []SessionConfigOption{}
	}
	out.AvailableModes = slices.Clone(in.AvailableModes)
	if in.Usage != nil {
		u := *in.Usage
		out.Usage = &u
	}
	if in.Telemetry != nil {
		tel := *in.Telemetry
		out.Telemetry = &tel
	}
	return out
}
