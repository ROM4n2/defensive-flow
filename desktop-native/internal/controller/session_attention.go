package controller

import (
	"cmp"
	"fmt"
	"slices"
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

// AttentionItem 表示跨会话待处理队列中的单条高信号会话项。
type AttentionItem struct {
	SessionID string
	Title     string
	RepoName  string
	Reason    string
	Count     int
	Priority  int // 数值越大越靠前：权限审批(3) > 待确认/L2(2) > 后台失败(1)
}

// ComputeSessionAttentionGlobal 在现有会话注意力判定基础上补齐后台会话待审批权限与失败告警。
func ComputeSessionAttentionGlobal(
	sessionID string,
	activeSession *app.SessionView,
	snap workflow.SessionSnapshot,
	permsBySession map[string][]workflow.PermissionPrompt,
	bgReasons map[string]string,
	mainSending map[string]bool,
	tribSending map[string]bool,
	streams map[string]LaneStreamState,
) SessionAttention {
	if sessionID == "" {
		return AttentionIdle
	}
	if len(permsBySession[sessionID]) > 0 {
		return AttentionNeedsInput
	}
	if strings.TrimSpace(bgReasons[sessionID]) != "" {
		return AttentionNeedsInput
	}
	return ComputeSessionAttention(sessionID, activeSession, snap, permsBySession[sessionID], mainSending, tribSending, streams)
}

// CollectAttentionItems 聚合全部需人工介入的会话（权限审批 > 待确认/L2 > 后台异常），按优先级与更新时间排序。
func CollectAttentionItems(
	sessions []app.SessionSummary,
	activeSession *app.SessionView,
	snap workflow.SessionSnapshot,
	permsBySession map[string][]workflow.PermissionPrompt,
	bgReasons map[string]string,
) []AttentionItem {
	type rankedItem struct {
		item      AttentionItem
		updatedAt int64
	}
	var ranked []rankedItem
	for _, sess := range sessions {
		permCount := len(permsBySession[sess.ID])
		if sess.Archived && permCount == 0 {
			continue
		}
		priority := 0
		count := 0
		reason := ""
		if permCount > 0 {
			priority = 3
			count = permCount
			reason = fmt.Sprintf("%d 项权限待审批", permCount)
		} else {
			snapActions := 0
			if snap.SessionID == sess.ID {
				snapActions = len(snap.PendingActions)
			}
			l2Count := 0
			if activeSession != nil && activeSession.Session.ID == sess.ID {
				for _, tr := range activeSession.Tributaries {
					if tr.ConfluenceTier == "L2" || tr.Status == "needs_attention" || tr.Status == "error" {
						l2Count++
					}
				}
			}
			switch {
			case snapActions > 0 || l2Count > 0:
				priority = 2
				count = snapActions + l2Count
				reason = fmt.Sprintf("%d 项待确认/异常", count)
			case strings.TrimSpace(bgReasons[sess.ID]) != "":
				priority = 1
				count = 1
				reason = strings.TrimSpace(bgReasons[sess.ID])
			}
		}
		if priority == 0 {
			continue
		}
		title := sess.Title
		if title == "" {
			title = "新对话"
		}
		ranked = append(ranked, rankedItem{
			item: AttentionItem{
				SessionID: sess.ID,
				Title:     title,
				RepoName:  sess.RepoName,
				Reason:    reason,
				Count:     count,
				Priority:  priority,
			},
			updatedAt: sess.UpdatedAt.UnixNano(),
		})
	}
	slices.SortFunc(ranked, func(a, b rankedItem) int {
		if c := cmp.Compare(b.item.Priority, a.item.Priority); c != 0 {
			return c
		}
		if c := cmp.Compare(b.updatedAt, a.updatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.item.SessionID, b.item.SessionID)
	})
	out := make([]AttentionItem, 0, len(ranked))
	for _, r := range ranked {
		out = append(out, r.item)
	}
	return out
}

// FilterArchivedSessions 按模糊检索词过滤已归档会话（Rule 12：复用 FuzzyMatchText）。
func FilterArchivedSessions(sessions []app.SessionSummary, query string) []app.SessionSummary {
	q := strings.TrimSpace(query)
	var out []app.SessionSummary
	for _, sess := range sessions {
		if !sess.Archived {
			continue
		}
		if q == "" || FuzzyMatchText(q, sess.Title+" "+sess.RepoName+" "+sess.ProfileID) {
			out = append(out, sess)
		}
	}
	return out
}

// FilterProjectSessions 根据搜索词与状态筛选（0=全部，1=运行中，2=待处理）过滤项目与会话树（纯函数，自动排除已归档会话）。
func FilterProjectSessions(
	projects []app.ProjectGroup,
	sessions []app.SessionSummary,
	query string,
	filterIdx int,
	attentionFn func(sessionID string) SessionAttention,
) []FilteredProjectGroup {
	q := strings.TrimSpace(query)
	out := make([]FilteredProjectGroup, 0, len(projects))

	for _, g := range projects {
		var repoSessions []app.SessionSummary
		for _, sess := range sessions {
			if sess.Archived {
				continue
			}
			if strings.EqualFold(sess.Repo, g.Repo) {
				repoSessions = append(repoSessions, sess)
			}
		}
		if filterIdx == 0 && q == "" {
			out = append(out, FilteredProjectGroup{Group: g, Sessions: repoSessions})
			continue
		}

		projMatch := q != "" && FuzzyMatchText(q, g.RepoName+" "+g.Repo)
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
			if q == "" || projMatch || FuzzyMatchText(q, sess.Title+" "+sess.ProfileID) {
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
