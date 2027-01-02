package views

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// LatestAssistantReplyText 返回当前活跃泳道最新一条非空助手回复正文（优先历史尾部，其次流式缓冲）。
func LatestAssistantReplyText(st *UIState) string {
	if st == nil {
		return ""
	}
	sv := st.ActiveSession.Peek()
	if sv == nil {
		return ""
	}
	lane := normalizeLane(st.ActiveLane.Peek())
	var msgs []app.SessionMessage
	if lane == "main" {
		msgs = sv.Messages
	} else if tv, ok := st.TributaryViews.Peek()[lane]; ok {
		msgs = tv.Messages
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Sender != "user" && strings.TrimSpace(msgs[i].Content) != "" {
			return msgs[i].Content
		}
	}
	if ls, ok := st.Streams.Peek()[sv.Session.ID+":"+lane]; ok && strings.TrimSpace(ls.Text) != "" {
		return ls.Text
	}
	return ""
}

func firstPendingPermissionForSession(st *UIState, sessionID string) (workflow.PermissionPrompt, bool) {
	if st == nil || sessionID == "" {
		return workflow.PermissionPrompt{}, false
	}
	for _, p := range st.Controls.PendingPermissions.Peek() {
		if p.SessionKey == "" || p.SessionKey == sessionID {
			return p, true
		}
	}
	return workflow.PermissionPrompt{}, false
}

func preferredAllowOptionID(p workflow.PermissionPrompt) string {
	for _, opt := range p.Options {
		if opt.Kind == "allow_once" {
			return opt.ID
		}
	}
	for _, opt := range p.Options {
		if opt.Kind != "reject_once" && opt.Kind != "reject_always" {
			return opt.ID
		}
	}
	return ""
}
