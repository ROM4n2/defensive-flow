package controller

import (
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// SessionAttention 表示侧栏会话的实时注意力等级（对标 Alma：Needs Input / Working / Idle）。
type SessionAttention string

const (
	// AttentionIdle 表示会话当前空闲，侧栏不展示额外徽章。
	AttentionIdle SessionAttention = ""
	// AttentionWorking 表示会话或支流正在执行/流式输出中。
	AttentionWorking SessionAttention = "working"
	// AttentionNeedsInput 表示会话有待审批权限、待确认动作或 L2 阻断/异常支流。
	AttentionNeedsInput SessionAttention = "needs_input"
)

// FilteredProjectGroup 表示经过搜索词与注意力筛选后的项目分组及其可见会话列表。
type FilteredProjectGroup struct {
	Group    app.ProjectGroup
	Sessions []app.SessionSummary
}

// ComputeSessionAttention 计算指定会话的实时注意力等级（纯函数）。
func ComputeSessionAttention(
	sessionID string,
	activeSession *app.SessionView,
	snap workflow.SessionSnapshot,
	pendingPerms []workflow.PermissionPrompt,
	mainSending map[string]bool,
	tribSending map[string]bool,
	streams map[string]LaneStreamState,
) SessionAttention {
	if sessionID == "" {
		return AttentionIdle
	}
	isActive := activeSession != nil && activeSession.Session.ID == sessionID

	// NeedsInput 优先级高于 Working。
	if isActive && len(pendingPerms) > 0 {
		return AttentionNeedsInput
	}
	if snap.SessionID == sessionID && len(snap.PendingActions) > 0 {
		return AttentionNeedsInput
	}
	if isActive {
		for _, tr := range activeSession.Tributaries {
			if tr.ConfluenceTier == "L2" || tr.Status == "needs_attention" || tr.Status == "error" {
				return AttentionNeedsInput
			}
		}
	}

	prefix := sessionID + ":"
	if mainSending[sessionID] {
		return AttentionWorking
	}
	for k, v := range tribSending {
		if v && strings.HasPrefix(k, prefix) {
			return AttentionWorking
		}
	}
	for k, st := range streams {
		if !st.Done && strings.HasPrefix(k, prefix) {
			return AttentionWorking
		}
	}
	if isActive {
		for _, tr := range activeSession.Tributaries {
			if tr.Status == "running" {
				return AttentionWorking
			}
		}
	}
	return AttentionIdle
}

// FilterProjectSessions 根据搜索词与状态筛选（0=全部，1=运行中，2=待处理）过滤项目与会话树（纯函数）。
func FilterProjectSessions(
	projects []app.ProjectGroup,
	sessions []app.SessionSummary,
	query string,
	filterIdx int,
	attentionFn func(sessionID string) SessionAttention,
) []FilteredProjectGroup {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]FilteredProjectGroup, 0, len(projects))

	for _, g := range projects {
		var repoSessions []app.SessionSummary
		for _, sess := range sessions {
			if strings.EqualFold(sess.Repo, g.Repo) {
				repoSessions = append(repoSessions, sess)
			}
		}
		if filterIdx == 0 && q == "" {
			out = append(out, FilteredProjectGroup{Group: g, Sessions: repoSessions})
			continue
		}

		projMatch := q != "" && (strings.Contains(strings.ToLower(g.RepoName), q) || strings.Contains(strings.ToLower(g.Repo), q))
		var matched []app.SessionSummary
		for _, sess := range repoSessions {
			if filterIdx != 0 {
				var att SessionAttention
				if attentionFn != nil {
					att = attentionFn(sess.ID)
				}
				if filterIdx == 1 && att != AttentionWorking {
					continue
				}
				if filterIdx == 2 && att != AttentionNeedsInput {
					continue
				}
			}
			if q == "" || projMatch ||
				strings.Contains(strings.ToLower(sess.Title), q) ||
				strings.Contains(strings.ToLower(sess.ProfileID), q) {
				matched = append(matched, sess)
			}
		}
		if filterIdx != 0 {
			if len(matched) > 0 {
				out = append(out, FilteredProjectGroup{Group: g, Sessions: matched})
			}
			continue
		}
		if projMatch {
			out = append(out, FilteredProjectGroup{Group: g, Sessions: repoSessions})
		} else if len(matched) > 0 {
			out = append(out, FilteredProjectGroup{Group: g, Sessions: matched})
		}
	}
	return out
}
