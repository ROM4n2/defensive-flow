package workflow

import (
	"slices"
	"time"
)

// PermissionOption 描述 ACP RequestPermission 提供的单条用户审批选项。
type PermissionOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

// PermissionPrompt 描述待用户在原生桌面审批的单次工具权限请求。
type PermissionPrompt struct {
	RequestID  string             `json:"request_id"`
	SessionKey string             `json:"session_key,omitempty"`
	LaneID     string             `json:"lane_id,omitempty"`
	ProfileID  string             `json:"profile_id,omitempty"`
	ToolCallID string             `json:"tool_call_id,omitempty"`
	Title      string             `json:"title,omitempty"`
	Kind       string             `json:"kind,omitempty"`
	Paths      []string           `json:"paths,omitempty"`
	Detail     string             `json:"detail,omitempty"`
	Options    []PermissionOption `json:"options,omitempty"`
	CreatedAt  time.Time          `json:"created_at,omitzero"`
}

// PermissionDecision 描述用户对单次权限审批请求的决策结果。
type PermissionDecision struct {
	RequestID string `json:"request_id"`
	OptionID  string `json:"option_id,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// ClonePermissionPrompt 返回 PermissionPrompt 的深拷贝，避免并发共享切片。
func ClonePermissionPrompt(in PermissionPrompt) PermissionPrompt {
	out := in
	out.Paths = slices.Clone(in.Paths)
	out.Options = slices.Clone(in.Options)
	return out
}

// ClonePermissionPrompts 返回 PermissionPrompt 切片的深拷贝。
func ClonePermissionPrompts(in []PermissionPrompt) []PermissionPrompt {
	if len(in) == 0 {
		return nil
	}
	out := make([]PermissionPrompt, len(in))
	for i, p := range in {
		out[i] = ClonePermissionPrompt(p)
	}
	return out
}
