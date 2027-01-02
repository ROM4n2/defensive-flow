package app

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// SessionSchemaVersion 标识 Project -> Session -> Workspace 会话记录 schema 版本。
	SessionSchemaVersion = 1
	// MaxSessionMessageBytes 限制单条协调者对话输入消息的最大字节数。
	MaxSessionMessageBytes = 32768

	sessionFileName         = "session.json"
	sessionMessagesFileName = "messages.local.jsonl"
	defaultSessionTitle     = "新对话"
)

// SessionRecord 描述持久化在 <sessionsDir>/<id>/session.json 中的会话元数据。
type SessionRecord struct {
	SchemaVersion     int       `json:"schema_version"`
	ID                string    `json:"id"`
	Repo              string    `json:"repo"`
	RepoName          string    `json:"repo_name"`
	Title             string    `json:"title"`
	Pinned            bool      `json:"pinned,omitempty"`
	Archived          bool      `json:"archived,omitempty"`
	ProfileID           string    `json:"profile_id"`
	ProviderSessionID   string    `json:"provider_session_id,omitempty"`
	ParentSessionID     string    `json:"parent_session_id,omitempty"`
	ForkedFromMessageID string    `json:"forked_from_message_id,omitempty"`
	ForkMode            string    `json:"fork_mode,omitempty"`
	WorktreePath        string    `json:"worktree_path,omitempty"`
	WorktreeBranch    string    `json:"worktree_branch,omitempty"`
	BaseSHA           string    `json:"base_sha,omitempty"`
	LatestCommitSHA   string    `json:"latest_commit_sha,omitempty"`
	DispatchCount     int       `json:"dispatch_count,omitempty"`
	MessageCount      int       `json:"message_count"`
	LastStateVersion  uint64    `json:"last_state_version,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// SessionToolEvent 描述单条协调者回复中内联展示的精简工具调用胶囊。
type SessionToolEvent struct {
	Kind    string `json:"kind"`
	Title   string `json:"title,omitempty"`
	Summary string `json:"summary,omitempty"`
	Detail  string `json:"detail,omitempty"`
	Path    string `json:"path,omitempty"`
	Status  string `json:"status,omitempty"`
}

// SessionMessage 描述会话时间线中的一条持久化消息。
type SessionMessage struct {
	ID                   string                       `json:"id"`
	Sender               string                       `json:"sender"`         // "user" | "assistant"
	Kind                 string                       `json:"kind,omitempty"` // "" / "chat" | "worker_dispatch" | "verify_result" | "confluence"
	ProfileID            string                       `json:"profile_id,omitempty"`
	Content              string                       `json:"content"`
	Thinking             string                       `json:"thinking,omitempty"`
	ThinkingMs           int64                        `json:"thinking_ms,omitempty"`
	Tools                []SessionToolEvent           `json:"tools,omitempty"`
	WorkerResult         *WorkerDispatchCard          `json:"worker_result,omitempty"`
	VerifyResult         *SessionVerifyCard           `json:"verify_result,omitempty"`
	Confluence           *ConfluenceCard              `json:"confluence,omitempty"`
	Compaction           *workflow.CompactionResult   `json:"compaction,omitempty"`
	BranchProposals      []BranchProposal             `json:"branch_proposals,omitempty"`
	Attachments          []workflow.AttachmentSummary `json:"attachments,omitempty"`
	UnexpectedDirtyFiles []string                     `json:"unexpected_dirty_files,omitempty"`
	Status               string                       `json:"status,omitempty"` // "completed" | "cancelled" | "error"
	Error                string                       `json:"error,omitempty"`
	CreatedAt            time.Time                    `json:"created_at"`
}

// SessionDeltaEvent 描述实时流式推送给前端气泡的单条增量事件。
type SessionDeltaEvent struct {
	SessionID string    `json:"session_id"`
	LaneID    string    `json:"lane_id,omitempty"` // "main" 或具体 tributary ID
	MessageID string    `json:"message_id"`
	Kind      string    `json:"kind"` // "thinking" | "text_delta" | "tool_call" | "tool_result" | "done" | "error"
	Delta     string    `json:"delta,omitempty"`
	Title     string    `json:"title,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Path      string    `json:"path,omitempty"`
	Status    string    `json:"status,omitempty"`
	ProfileID string    `json:"profile_id,omitempty"`
	Timestamp time.Time `json:"timestamp"`
}

// SessionDeltaSink 接收会话回复过程中的流式增量事件，可为 nil。
type SessionDeltaSink func(SessionDeltaEvent)

// SessionSummary 用于侧边栏与项目页列表展示的会话摘要。
type SessionSummary struct {
	ID             string    `json:"id"`
	Repo           string    `json:"repo"`
	RepoName       string    `json:"repo_name"`
	Title          string    `json:"title"`
	Pinned         bool      `json:"pinned,omitempty"`
	Archived       bool      `json:"archived,omitempty"`
	ProfileID      string    `json:"profile_id"`
	WorktreeBranch string    `json:"worktree_branch,omitempty"`
	MessageCount   int       `json:"message_count"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SessionView 返回单个会话的完整视图（元数据、消息历史、活跃支流摘要与实时运行时状态）。
type SessionView struct {
	Session       SessionRecord          `json:"session"`
	Messages      []SessionMessage       `json:"messages"`
	Tributaries   []TributarySummary     `json:"tributaries,omitempty"`
	RuntimeStatus executor.SessionStatus `json:"runtime_status"`
}

// CreateSessionRequest 描述在指定项目下创建新协调者会话的请求。
type CreateSessionRequest struct {
	Repo      string `json:"repo"`
	Title     string `json:"title,omitempty"`
	ProfileID string `json:"profile_id,omitempty"`
}

// ListSessionsResult 返回按更新时间倒序排列的会话摘要列表。
type ListSessionsResult struct {
	Sessions []SessionSummary `json:"sessions"`
}

// SendSessionMessageRequest 描述向协调者会话发送一条自然语言消息的请求。
type SendSessionMessageRequest struct {
	SessionID       string                      `json:"session_id"`
	Message         string                      `json:"message"`
	Attachments     []workflow.PromptAttachment `json:"attachments,omitempty"`
	OverrideProfile string                      `json:"override_profile,omitempty"`
	OnDelta         SessionDeltaSink            `json:"-"`
}

// SendSessionMessageResult 返回本轮完成后的会话视图与消息。
type SendSessionMessageResult struct {
	View    SessionView    `json:"view"`
	User    SessionMessage `json:"user"`
	Message SessionMessage `json:"message"`
}

// CreateSession 在指定项目仓库下创建新的长驻协调者会话。
func (s *Service) CreateSession(ctx context.Context, req CreateSessionRequest) (SessionView, error) {
	if strings.TrimSpace(req.Repo) == "" {
		return SessionView{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return SessionView{}, appErr("git", "所选目录不是可用的 Git 仓库", err.Error(), req.Repo, false)
	}
	profileID := s.resolveCoordinatorProfileID(req.ProfileID)
	if _, err := s.validateRoleProfile(profileID, workflow.RolePlanner); err != nil {
		return SessionView{}, err
	}

	id := newSessionID()
	sessionDir := filepath.Join(s.resolveSessionsDir(), id)
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		return SessionView{}, appErr("evidence", "创建会话目录失败", err.Error(), sessionDir, false)
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = defaultSessionTitle
	}
	now := s.now()
	rec := SessionRecord{
		SchemaVersion:    SessionSchemaVersion,
		ID:               id,
		Repo:             repoInfo.Root,
		RepoName:         filepath.Base(repoInfo.Root),
		Title:            clipTitleRunes(title, 48),
		ProfileID:        profileID,
		MessageCount:     0,
		LastStateVersion: 1,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := saveSessionRecord(sessionDir, rec); err != nil {
		return SessionView{}, err
	}
	profile := s.DetectRepoProfile(repoInfo.Root)
	s.ensureProjectRegistered(repoInfo.Root, profile)
	s.emitHook(ctx, HookPayload{Event: HookSessionCreated, SessionID: rec.ID, Repo: rec.Repo, Meta: map[string]string{"profile_id": rec.ProfileID}})

	return SessionView{
		Session:       rec,
		Messages:      []SessionMessage{},
		Tributaries:   []TributarySummary{},
		RuntimeStatus: s.sessions.Status(id),
	}, nil
}

// ListSessions 列出本地全部或指定仓库的协调者会话摘要（按更新时间倒序）。
func (s *Service) ListSessions(repoFilter string) (ListSessionsResult, error) {
	root := s.resolveSessionsDir()
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ListSessionsResult{Sessions: []SessionSummary{}}, nil
		}
		return ListSessionsResult{}, appErr("evidence", "读取会话目录失败", err.Error(), root, false)
	}
	filterKey := ""
	if strings.TrimSpace(repoFilter) != "" {
		filterKey = normalizeCatalogPath(repoFilter)
	}

	out := make([]SessionSummary, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || !validSessionID(entry.Name()) {
			continue
		}
		rec, err := loadSessionRecord(filepath.Join(root, entry.Name()))
		if err != nil {
			continue
		}
		if filterKey != "" && normalizeCatalogPath(rec.Repo) != filterKey {
			continue
		}
		out = append(out, SessionSummary{
			ID:             rec.ID,
			Repo:           rec.Repo,
			RepoName:       rec.RepoName,
			Title:          rec.Title,
			Pinned:         rec.Pinned,
			Archived:       rec.Archived,
			ProfileID:      rec.ProfileID,
			WorktreeBranch: rec.WorktreeBranch,
			MessageCount:   rec.MessageCount,
			UpdatedAt:      rec.UpdatedAt,
		})
	}
	slices.SortFunc(out, func(a, b SessionSummary) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if !a.UpdatedAt.Equal(b.UpdatedAt) {
			if a.UpdatedAt.After(b.UpdatedAt) {
				return -1
			}
			return 1
		}
		return cmp.Compare(b.ID, a.ID)
	})
	return ListSessionsResult{Sessions: out}, nil
}

// InspectSession 读取单个会话的完整元数据、消息历史与实时运行时状态。
func (s *Service) InspectSession(sessionID string) (SessionView, error) {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return SessionView{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return SessionView{}, err
	}
	msgs, err := s.loadSessionMessages(sessionDir)
	if err != nil {
		return SessionView{}, err
	}
	// 绝对进度语义：消息总数始终由真实持久化记录派生。
	rec.MessageCount = len(msgs)
	return SessionView{
		Session:       rec,
		Messages:      msgs,
		Tributaries:   s.listTributarySummaries(rec.ID),
		RuntimeStatus: s.sessions.Status(rec.ID),
	}, nil
}

// CancelSessionTurn 取消指定会话当前正在进行的回复轮次。
func (s *Service) CancelSessionTurn(sessionID string) bool {
	if !validSessionID(strings.TrimSpace(sessionID)) {
		return false
	}
	return s.sessions.Cancel(sessionID)
}

// DeleteSession 关闭会话关联的长驻运行时并删除磁盘上的会话目录。
func (s *Service) DeleteSession(ctx context.Context, sessionID string) error {
	sessionDir, err := s.sessionDirPath(sessionID)
	if err != nil {
		return err
	}
	_ = s.sessions.Close(context.WithoutCancel(ctx), strings.TrimSpace(sessionID))
	s.closeCoordinatorMCP(ctx, sessionID)
	if err := os.RemoveAll(sessionDir); err != nil {
		return appErr("evidence", "删除会话目录失败", err.Error(), sessionDir, false)
	}
	return nil
}

// CloseSessions 在应用退出时优雅回收所有活跃长驻会话子进程与临时 MCP 端点。
func (s *Service) CloseSessions(ctx context.Context) {
	if s.interactiveTerms != nil {
		s.interactiveTerms.CloseAll()
	}
	s.closeAllCoordinatorMCPs(ctx)
	s.sessions.CloseAll(context.WithoutCancel(ctx))
}
