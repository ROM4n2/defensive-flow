package app

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
	ProfileID         string    `json:"profile_id"`
	ProviderSessionID string    `json:"provider_session_id,omitempty"`
	WorktreePath      string    `json:"worktree_path,omitempty"`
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
	ID              string              `json:"id"`
	Sender          string              `json:"sender"`         // "user" | "assistant"
	Kind            string              `json:"kind,omitempty"` // "" / "chat" | "worker_dispatch" | "verify_result" | "confluence"
	ProfileID       string              `json:"profile_id,omitempty"`
	Content         string              `json:"content"`
	Thinking        string              `json:"thinking,omitempty"`
	ThinkingMs      int64               `json:"thinking_ms,omitempty"`
	Tools           []SessionToolEvent  `json:"tools,omitempty"`
	WorkerResult    *WorkerDispatchCard `json:"worker_result,omitempty"`
	VerifyResult    *SessionVerifyCard  `json:"verify_result,omitempty"`
	Confluence           *ConfluenceCard            `json:"confluence,omitempty"`
	Compaction           *workflow.CompactionResult `json:"compaction,omitempty"`
	BranchProposals      []BranchProposal           `json:"branch_proposals,omitempty"`
	Attachments          []workflow.AttachmentSummary `json:"attachments,omitempty"`
	UnexpectedDirtyFiles []string                     `json:"unexpected_dirty_files,omitempty"`
	Status               string              `json:"status,omitempty"` // "completed" | "cancelled" | "error"
	Error           string              `json:"error,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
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

func (s *Service) resolveSessionsDir() string {
	if s.sessionsDir != "" {
		return s.sessionsDir
	}
	if env := strings.TrimSpace(os.Getenv("DFS_FLOW_SESSIONS_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("DFS_FLOW_CONFIG_DIR")); env != "" {
		return filepath.Join(env, "sessions")
	}
	if cfgDir, err := os.UserConfigDir(); err == nil && strings.TrimSpace(cfgDir) != "" {
		return filepath.Join(cfgDir, "dfs-flow", "sessions")
	}
	return filepath.Join(os.TempDir(), "dfs-flow", "sessions")
}

func validSessionID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		isLower := r >= 'a' && r <= 'z'
		isUpper := r >= 'A' && r <= 'Z'
		isDigit := r >= '0' && r <= '9'
		if !isLower && !isUpper && !isDigit && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "sess-" + hex.EncodeToString(b[:])
}

func newMessageID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "msg-" + hex.EncodeToString(b[:])
}

func (s *Service) sessionFileMu(sessionID string) *sync.Mutex {
	key := strings.TrimSpace(sessionID)
	mu, _ := s.sessionLocks.LoadOrStore(key, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

func (s *Service) sessionDirPath(sessionID string) (string, error) {
	id := strings.TrimSpace(sessionID)
	if !validSessionID(id) {
		return "", appErr("input", "无效的会话标识", sessionID, "", false)
	}
	return filepath.Join(s.resolveSessionsDir(), id), nil
}

func loadSessionRecord(sessionDir string) (SessionRecord, error) {
	path := filepath.Join(sessionDir, sessionFileName)
	data, err := readRegularFile(path)
	if err != nil {
		return SessionRecord{}, appErr("evidence", "读取会话元数据失败", err.Error(), path, false)
	}
	if err := checkRecordSchemaVersion(data, SessionSchemaVersion, "会话元数据", path); err != nil {
		return SessionRecord{}, err
	}
	var rec SessionRecord
	if err := json.Unmarshal(data, &rec); err != nil {
		return SessionRecord{}, appErr("corrupt_record", "会话元数据 JSON 已损坏", err.Error(), path, false)
	}
	if rec.SchemaVersion == 0 {
		rec.SchemaVersion = SessionSchemaVersion
	}
	if rec.Title == "" {
		rec.Title = defaultSessionTitle
	}
	return rec, nil
}

func saveSessionRecord(sessionDir string, rec SessionRecord) error {
	rec.SchemaVersion = SessionSchemaVersion
	path := filepath.Join(sessionDir, sessionFileName)
	if err := writeAtomicJSON(path, rec); err != nil {
		return appErr("evidence", "保存会话元数据失败", err.Error(), path, false)
	}
	return nil
}

func loadSessionMessages(sessionDir string) ([]SessionMessage, error) {
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []SessionMessage{}, nil
		}
		return nil, appErr("evidence", "读取会话消息失败", err.Error(), path, false)
	}
	defer func() { _ = f.Close() }()

	out := make([]SessionMessage, 0, 16)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var m SessionMessage
		if json.Unmarshal([]byte(line), &m) != nil {
			// 容忍单行损坏 JSONL，避免历史会话整体不可读。
			continue
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		return nil, appErr("evidence", "扫描会话消息失败", err.Error(), path, false)
	}
	return out, nil
}

func appendSessionMessage(sessionDir string, msg SessionMessage) error {
	path := filepath.Join(sessionDir, sessionMessagesFileName)
	data, err := json.Marshal(msg)
	if err != nil {
		return appErr("evidence", "序列化会话消息失败", err.Error(), path, false)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return appErr("evidence", "打开会话消息文件失败", err.Error(), path, false)
	}
	_, writeErr := f.Write(append(data, '\n'))
	syncErr := f.Sync()
	closeErr := f.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return appErr("evidence", "写入会话消息失败", err.Error(), path, false)
	}
	return nil
}

func clipTitleRunes(s string, maxRunes int) string {
	t := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", " "), "\n", " "))
	if utf8.RuneCountInString(t) <= maxRunes {
		return t
	}
	runes := []rune(t)
	return string(runes[:maxRunes]) + "…"
}

func (s *Service) resolveCoordinatorProfileID(override string) string {
	if id := strings.TrimSpace(override); id != "" {
		return id
	}
	return s.resolveDefaultRoles(nil).Planner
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
		SchemaVersion: SessionSchemaVersion,
		ID:            id,
		Repo:          repoInfo.Root,
		RepoName:      filepath.Base(repoInfo.Root),
		Title:         clipTitleRunes(title, 48),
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
	msgs, err := loadSessionMessages(sessionDir)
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

func buildCoordinatorPrompt(rec SessionRecord, history []SessionMessage, userMsg string, runtimeTurns int, switchingProfile bool, mcpAttached bool) string {
	if runtimeTurns > 0 && !switchingProfile {
		return userMsg
	}
	var b strings.Builder
	b.WriteString("你是当前项目的对话式协调者（Coordinator，严格只读讨论与规划态）。请直接、自然地用中文 Markdown 与用户沟通：了解项目现状、分析问题、讨论思路，并在用户需要时给出清晰方案。严禁直接修改文件、提交代码或执行写操作。\n")
	if mcpAttached {
		b.WriteString("严禁直接修改主工作区文件或私自派生隐藏子代理；当用户要求拆分并行任务或同意派发时，请直接调用 MCP 工具 `dispatch_tributary`（该工具仅向宿主提交安全派工提案、不改动主工作区），可用 `list_tributaries` 查看当前支流状态。\n")
	} else {
		b.WriteString("当用户明确要求或同意将任务派发给并行隔离支流（Worktree Worker）实施或调研时，请在回复末尾附加一个或多个 ```dfs-branch 代码块，内容为 JSON 对象（例如：{\"title\":\"简短标题\",\"worker\":\"可选Worker ID\",\"brief\":\"完整、自包含、可直接执行的任务说明\"}）；纯讨论阶段不要输出该代码块。\n")
	}
	if len(history) > 0 {
		start := 0
		if len(history) > 10 {
			start = len(history) - 10
		}
		b.WriteString("\n以下是此前会话摘要（供恢复上下文）：\n")
		for _, m := range history[start:] {
			who := "用户"
			if m.Sender == "assistant" {
				who = "协调者"
			}
			fmt.Fprintf(&b, "- %s: %s\n", who, truncateUTF8(m.Content, 800))
		}
	}
	fmt.Fprintf(&b, "\n用户消息：\n%s\n", userMsg)
	return b.String()
}

// SendSessionMessage 向协调者长会话发送消息并实时流式转发增量事件。
func (s *Service) SendSessionMessage(ctx context.Context, req SendSessionMessageRequest) (SendSessionMessageResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	msg, attSums, err := normalizeAttachmentsForTurn(rec.Repo, req.Message, req.Attachments)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	if len(msg) > MaxSessionMessageBytes {
		return SendSessionMessageResult{}, appErr("input", "消息内容超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(msg), MaxSessionMessageBytes), "", false)
	}
	if isCompactCommand(msg) {
		return s.sendMainCompactTurn(ctx, sessionDir, rec, msg, attSums, req)
	}
	history, err := loadSessionMessages(sessionDir)
	if err != nil {
		return SendSessionMessageResult{}, err
	}
	profileID := rec.ProfileID
	if strings.TrimSpace(req.OverrideProfile) != "" {
		profileID = strings.TrimSpace(req.OverrideProfile)
	}
	if profileID == "" {
		profileID = s.resolveCoordinatorProfileID("")
	}
	prof, err := s.validateRoleProfile(profileID, workflow.RolePlanner)
	if err != nil {
		return SendSessionMessageResult{}, err
	}

	var (
		mcpEP      *coordinatorMCPEndpoint
		mcpServers []executor.MCPServerEndpoint
	)
	if (prof.Protocol == executor.ProtocolACP || prof.Driver == "acp") && s.coordinatorMCPEnabled() {
		if ep, mErr := s.ensureCoordinatorMCP(rec.ID); mErr == nil {
			mcpEP = ep
			mcpEP.beginTurn()
			mcpServers = []executor.MCPServerEndpoint{ep.endpoint()}
		}
	}

	switchingProfile := rec.ProfileID != "" && rec.ProfileID != profileID
	rtStatus := s.sessions.Status(rec.ID)
	prompt := buildCoordinatorPrompt(rec, history, msg, rtStatus.Turns, switchingProfile, mcpEP != nil)
	if refCtx := s.resolveTributaryMentions(rec.ID, msg); refCtx != "" {
		prompt = prompt + "\n\n" + refCtx
	}

	userMsg := SessionMessage{
		ID:          newMessageID(),
		Sender:      "user",
		Content:     msg,
		Attachments: attSums,
		CreatedAt:   s.now(),
	}
	mu := s.sessionFileMu(rec.ID)
	mu.Lock()
	appendErr := appendSessionMessage(sessionDir, userMsg)
	mu.Unlock()
	if appendErr != nil {
		return SendSessionMessageResult{}, appendErr
	}

	assistantID := newMessageID()
	var (
		thinkingBuf   strings.Builder
		textBuf       strings.Builder
		tools         []SessionToolEvent
		thinkingStart time.Time
		thinkingMs    int64
	)

	emitDelta := func(kind, delta, title, summary, detail, path, status string) {
		if req.OnDelta == nil {
			return
		}
		req.OnDelta(SessionDeltaEvent{
			SessionID: rec.ID,
			LaneID:    "main",
			MessageID: assistantID,
			Kind:      kind,
			Delta:     delta,
			Title:     title,
			Summary:   summary,
			Detail:    detail,
			Path:      path,
			Status:    status,
			ProfileID: prof.ID,
			Timestamp: s.now(),
		})
	}

	onEvent := func(ev executor.StreamEvent) {
		switch ev.Kind {
		case executor.StreamThinking:
			if thinkingStart.IsZero() {
				thinkingStart = time.Now()
			}
			chunk := ev.Detail
			if chunk == "" {
				chunk = ev.Summary
			}
			thinkingBuf.WriteString(chunk)
			thinkingMs = time.Since(thinkingStart).Milliseconds()
			emitDelta("thinking", chunk, ev.Title, ev.Summary, "", ev.Path, ev.Status)
		case executor.StreamTextDelta:
			chunk := ev.Detail
			if chunk == "" {
				chunk = ev.Summary
			}
			textBuf.WriteString(chunk)
			emitDelta("text_delta", chunk, ev.Title, ev.Summary, "", ev.Path, ev.Status)
		case executor.StreamToolCall, executor.StreamToolResult, executor.StreamCommandOutput, executor.StreamFileChange, executor.StreamPermissionDenied:
			tools = append(tools, SessionToolEvent{
				Kind:    string(ev.Kind),
				Title:   ev.Title,
				Summary: ev.Summary,
				Detail:  ev.Detail,
				Path:    ev.Path,
				Status:  ev.Status,
			})
			emitDelta(string(ev.Kind), "", ev.Title, ev.Summary, ev.Detail, ev.Path, ev.Status)
		}
	}

	resumeID := rec.ProviderSessionID
	if switchingProfile {
		resumeID = ""
	}
	mainPerm := s.mainRiverPermission()
	var prompter executor.PermissionPrompter
	if mainPerm == executor.PermNativeShell && s.permHub != nil {
		prompter = func(pctx context.Context, p workflow.PermissionPrompt) (workflow.PermissionDecision, error) {
			return s.permHub.Request(pctx, rec.ID, "main", p)
		}
	}
	beforeDirty := snapshotWorkingTree(ctx, s.workspaces, rec.Repo)
	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey:         rec.ID,
		Role:               workflow.RolePlanner,
		Profile:            prof,
		WorkDir:            rec.Repo,
		Permission:         mainPerm,
		Prompt:             prompt,
		Attachments:        workflow.ClonePromptAttachments(req.Attachments),
		OnEvent:            onEvent,
		OnControls:         s.controlsCallback(rec.ID, "main"),
		PermissionPrompter: prompter,
		ResumeID:           resumeID,
		MCPServers:         mcpServers,
	})
	afterDirty := snapshotWorkingTree(context.WithoutCancel(ctx), s.workspaces, rec.Repo)
	unexpectedDirty := diffWorkingTreeSnapshots(beforeDirty, afterDirty)

	finalText := strings.TrimSpace(res.Text)
	if finalText == "" {
		finalText = strings.TrimSpace(textBuf.String())
	}
	status := "completed"
	errText := ""
	var outErr error
	if invErr != nil {
		if ctx.Err() != nil {
			status = "cancelled"
			errText = "本轮已取消"
			emitDelta("done", "", "", "已取消", "", "", "cancelled")
		} else {
			status = "error"
			errText = invErr.Error()
			code := classifyStepErr(ctx, invErr, "executor")
			outErr = appErr(code, "协调者回复失败", invErr.Error(), "", true)
			emitDelta("error", "", "协调者回复失败", errText, "", "", "error")
		}
	} else {
		emitDelta("done", "", "", "", "", "", "completed")
	}

	var mcpProposals []BranchProposal
	if mcpEP != nil {
		mcpProposals = mcpEP.drainProposals()
	}
	cleanText, fenceProposals := ParseBranchProposals(finalText)
	proposals := mergeBranchProposals(mcpProposals, fenceProposals)
	if cleanText == "" && len(proposals) > 0 {
		cleanText = "已生成并行支流派发方案。"
	}
	assistantMsg := SessionMessage{
		ID:                   assistantID,
		Sender:               "assistant",
		ProfileID:            prof.ID,
		Content:              cleanText,
		Thinking:             thinkingBuf.String(),
		ThinkingMs:           thinkingMs,
		Tools:                tools,
		BranchProposals:      proposals,
		UnexpectedDirtyFiles: unexpectedDirty,
		Status:               status,
		Error:                errText,
		CreatedAt:            s.now(),
	}
	// 即使本轮被取消，也使用同步文件写入保存已收到的部分内容；持锁重新读取最新消息避免与并发支流汇流竞争。
	mu.Lock()
	_ = appendSessionMessage(sessionDir, assistantMsg)
	latestMsgs, loadErr := loadSessionMessages(sessionDir)
	if loadErr != nil {
		latestMsgs = append(history, userMsg, assistantMsg)
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	latestRec.ProfileID = prof.ID
	if res.SessionID != "" {
		latestRec.ProviderSessionID = res.SessionID
	} else if switchingProfile {
		latestRec.ProviderSessionID = ""
	}
	if latestRec.Title == "" || latestRec.Title == defaultSessionTitle {
		latestRec.Title = clipTitleRunes(msg, 48)
	}
	latestRec.MessageCount = len(latestMsgs)
	latestRec.UpdatedAt = s.now()
	saveErr := saveSessionRecord(sessionDir, latestRec)
	mu.Unlock()
	if saveErr != nil {
		if outErr == nil {
			return SendSessionMessageResult{}, saveErr
		}
	}

	view := SessionView{
		Session:       latestRec,
		Messages:      latestMsgs,
		Tributaries:   s.listTributarySummaries(latestRec.ID),
		RuntimeStatus: s.sessions.Status(latestRec.ID),
	}
	return SendSessionMessageResult{
		View:    view,
		User:    userMsg,
		Message: assistantMsg,
	}, outErr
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
