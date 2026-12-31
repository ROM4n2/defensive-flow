package workflow

const (
	// ForkModeACPNative 表示通过 ACP 原生 session/fork 分叉会话上下文。
	ForkModeACPNative = "acp_native"
	// ForkModeSummaryFallback 表示通过本地历史复制与摘要恢复语义分叉会话。
	ForkModeSummaryFallback = "summary_fallback"
)

// RemoteACPSession 描述通过 ACP session/list 查询到的远端已有会话元数据。
type RemoteACPSession struct {
	SessionID string `json:"session_id"`
	Cwd       string `json:"cwd,omitempty"`
	Title     string `json:"title,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}
