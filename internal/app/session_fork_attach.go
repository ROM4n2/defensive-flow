package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// ForkSessionRequest 描述从已有主河道会话分叉新对话的请求。
type ForkSessionRequest struct {
	SessionID     string `json:"session_id"`
	UpToMessageID string `json:"up_to_message_id,omitempty"`
	Title         string `json:"title,omitempty"`
}

// ForkSessionResult 返回新分叉的会话视图、实际采用的分叉模式及回退原因。
type ForkSessionResult struct {
	View           SessionView `json:"view"`
	ForkMode       string      `json:"fork_mode"`
	FallbackReason string      `json:"fallback_reason,omitempty"`
}

// ListRemoteACPSessionsRequest 描述查询仓库下远端 ACP 原生会话列表的请求。
type ListRemoteACPSessionsRequest struct {
	Repo      string `json:"repo"`
	ProfileID string `json:"profile_id,omitempty"`
}

// ListRemoteACPSessionsResult 返回目标 ACP Agent 支持情况及已发现会话列表。
type ListRemoteACPSessionsResult struct {
	ProfileID string                      `json:"profile_id"`
	Supported bool                        `json:"supported"`
	Sessions  []workflow.RemoteACPSession `json:"sessions"`
	Note      string                      `json:"note,omitempty"`
}

// AttachRemoteACPSessionRequest 描述将已有远端 ACP 会话 ID 挂载为本地对话的请求。
type AttachRemoteACPSessionRequest struct {
	Repo            string `json:"repo"`
	ProfileID       string `json:"profile_id,omitempty"`
	RemoteSessionID string `json:"remote_session_id"`
	Title           string `json:"title,omitempty"`
}

// ForkSession 复制指定消息边界（或完整历史）生成独立会话；处于末尾且目标 ACP Agent 支持时优先原生分叉。
func (s *Service) ForkSession(ctx context.Context, req ForkSessionRequest) (ForkSessionResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	srcID := strings.TrimSpace(req.SessionID)
	srcDir, err := s.sessionDirPath(srcID)
	if err != nil {
		return ForkSessionResult{}, err
	}
	mu := s.sessionFileMu(srcID)
	mu.Lock()
	srcRec, recErr := loadSessionRecord(srcDir)
	var srcMsgs []SessionMessage
	if recErr == nil {
		srcMsgs, recErr = loadSessionMessages(srcDir)
	}
	mu.Unlock()
	if recErr != nil {
		return ForkSessionResult{}, recErr
	}

	targetMsgID := strings.TrimSpace(req.UpToMessageID)
	var msgsCopy []SessionMessage
	atLatest := true
	if targetMsgID == "" {
		msgsCopy = make([]SessionMessage, len(srcMsgs))
		copy(msgsCopy, srcMsgs)
	} else {
		foundIdx := -1
		for i, m := range srcMsgs {
			if m.ID == targetMsgID {
				foundIdx = i
				break
			}
		}
		if foundIdx < 0 {
			return ForkSessionResult{}, appErr("input", "未找到指定分叉消息节点", targetMsgID, srcID, false)
		}
		msgsCopy = make([]SessionMessage, foundIdx+1)
		copy(msgsCopy, srcMsgs[:foundIdx+1])
		atLatest = foundIdx == len(srcMsgs)-1
	}

	profileID := s.resolveCoordinatorProfileID(srcRec.ProfileID)
	prof, profErr := s.validateRoleProfile(profileID, workflow.RolePlanner)

	forkMode := workflow.ForkModeSummaryFallback
	newProviderID := ""
	fallbackReason := ""

	providerRef := strings.TrimSpace(srcRec.ProviderSessionID)
	if providerRef == "" {
		providerRef = strings.TrimSpace(s.sessions.Status(srcID).SessionID)
	}
	isACP := profErr == nil && (prof.Protocol == executor.ProtocolACP || prof.Driver == "acp")
	if !atLatest {
		fallbackReason = "历史中间节点分叉采用本地上下文截断复制"
	} else if !isACP {
		fallbackReason = "当前 Agent 非 ACP 协议，采用摘要回退模式"
	} else if providerRef == "" {
		fallbackReason = "源会话尚未建立远端 ACP 会话标识，采用摘要回退模式"
	} else if insp, ok := s.sessions.(executor.ACPSessionInspector); !ok {
		fallbackReason = "当前运行时不支持 ACP 原生分叉接口"
	} else {
		forkReq := executor.SessionTurnRequest{
			SessionKey: srcID,
			Role:       workflow.RolePlanner,
			Profile:    prof,
			WorkDir:    srcRec.Repo,
			Permission: executor.PermNativeShell,
			ResumeID:   providerRef,
			MCPServers: s.resolveSessionExternalMCPs(srcRec.Repo),
		}
		forkedID, ferr := insp.ForkACPSession(ctx, srcID, forkReq)
		if ferr == nil && strings.TrimSpace(forkedID) != "" {
			forkMode = workflow.ForkModeACPNative
			newProviderID = strings.TrimSpace(forkedID)
		} else if errors.Is(ferr, executor.ErrACPForkUnsupported) {
			fallbackReason = "目标 ACP Agent 未声明 session/fork 能力，已回退摘要分叉"
		} else if errors.Is(ferr, executor.ErrACPSessionBusy) {
			fallbackReason = "源会话正在回复中，已回退摘要分叉"
		} else if ferr != nil {
			fallbackReason = "ACP 原生分叉失败，已回退摘要分叉：" + sanitizeExportText(ferr.Error())
		}
	}

	newID := newSessionID()
	newDir := filepath.Join(s.resolveSessionsDir(), newID)
	if err := os.MkdirAll(newDir, 0o700); err != nil {
		return ForkSessionResult{}, appErr("evidence", "创建分叉会话目录失败", err.Error(), newDir, false)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		baseTitle := srcRec.Title
		if baseTitle == "" {
			baseTitle = defaultSessionTitle
		}
		title = clipTitleRunes(baseTitle+" · 分叉", 48)
	} else {
		title = clipTitleRunes(title, 48)
	}
	now := s.now()
	for _, m := range msgsCopy {
		if err := appendSessionMessage(newDir, m); err != nil {
			return ForkSessionResult{}, err
		}
	}
	if forkMode == workflow.ForkModeSummaryFallback && len(msgsCopy) > 0 {
		note := fmt.Sprintf("已从「%s」分叉（%s）：后续发送将自动携带此前对话摘要作为上下文。", srcRec.Title, fallbackReason)
		if fallbackReason == "" {
			note = fmt.Sprintf("已从「%s」分叉（摘要回退模式）：后续发送将自动携带此前对话摘要作为上下文。", srcRec.Title)
		}
		summaryMsg := SessionMessage{
			ID:        newMessageID(),
			Sender:    "assistant",
			Kind:      "chat",
			ProfileID: profileID,
			Content:   note,
			Status:    "completed",
			CreatedAt: now,
		}
		if err := appendSessionMessage(newDir, summaryMsg); err != nil {
			return ForkSessionResult{}, err
		}
		msgsCopy = append(msgsCopy, summaryMsg)
	}
	forkedFrom := targetMsgID
	if forkedFrom == "" && len(srcMsgs) > 0 {
		forkedFrom = srcMsgs[len(srcMsgs)-1].ID
	}
	newRec := SessionRecord{
		SchemaVersion:       SessionSchemaVersion,
		ID:                  newID,
		Repo:                srcRec.Repo,
		RepoName:            srcRec.RepoName,
		Title:               title,
		ProfileID:           profileID,
		ProviderSessionID:   newProviderID,
		ParentSessionID:     srcID,
		ForkedFromMessageID: forkedFrom,
		ForkMode:            forkMode,
		MessageCount:        len(msgsCopy),
		LastStateVersion:    1,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := saveSessionRecord(newDir, newRec); err != nil {
		return ForkSessionResult{}, err
	}
	return ForkSessionResult{
		View: SessionView{
			Session:       newRec,
			Messages:      msgsCopy,
			Tributaries:   []TributarySummary{},
			RuntimeStatus: s.sessions.Status(newID),
		},
		ForkMode:       forkMode,
		FallbackReason: fallbackReason,
	}, nil
}

// ListRemoteACPSessions 查询指定仓库关联的远端 ACP 原生会话列表。
func (s *Service) ListRemoteACPSessions(ctx context.Context, req ListRemoteACPSessionsRequest) (ListRemoteACPSessionsResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(req.Repo) == "" {
		return ListRemoteACPSessionsResult{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return ListRemoteACPSessionsResult{}, appErr("git", "所选目录不是可用的 Git 仓库", err.Error(), req.Repo, false)
	}
	profileID := s.resolveCoordinatorProfileID(req.ProfileID)
	prof, err := s.validateRoleProfile(profileID, workflow.RolePlanner)
	if err != nil {
		return ListRemoteACPSessionsResult{}, err
	}
	if prof.Protocol != executor.ProtocolACP && prof.Driver != "acp" {
		return ListRemoteACPSessionsResult{
			ProfileID: prof.ID,
			Supported: false,
			Sessions:  []workflow.RemoteACPSession{},
			Note:      "当前 Agent 非 ACP 协议，不支持原生会话列表",
		}, nil
	}
	insp, ok := s.sessions.(executor.ACPSessionInspector)
	if !ok {
		return ListRemoteACPSessionsResult{
			ProfileID: prof.ID,
			Supported: false,
			Sessions:  []workflow.RemoteACPSession{},
			Note:      "当前运行时不支持 ACP 会话查询",
		}, nil
	}
	list, err := insp.ListACPSessions(ctx, prof, repoInfo.Root)
	if err != nil {
		if errors.Is(err, executor.ErrACPListUnsupported) {
			return ListRemoteACPSessionsResult{
				ProfileID: prof.ID,
				Supported: false,
				Sessions:  []workflow.RemoteACPSession{},
				Note:      "目标 ACP Agent 未声明 session/list 能力",
			}, nil
		}
		return ListRemoteACPSessionsResult{}, appErr("acp", "查询 ACP 原生会话失败", sanitizeExportText(err.Error()), prof.ID, true)
	}
	if list == nil {
		list = []workflow.RemoteACPSession{}
	}
	return ListRemoteACPSessionsResult{
		ProfileID: prof.ID,
		Supported: true,
		Sessions:  list,
	}, nil
}

// AttachRemoteACPSession 将已有远端 ACP 会话 ID 挂载为本地可继续对话的工作台会话。
func (s *Service) AttachRemoteACPSession(ctx context.Context, req AttachRemoteACPSessionRequest) (SessionView, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if strings.TrimSpace(req.Repo) == "" {
		return SessionView{}, appErr("input", "必须指定项目仓库路径", "", "", false)
	}
	remoteID := strings.TrimSpace(req.RemoteSessionID)
	if remoteID == "" {
		return SessionView{}, appErr("input", "必须指定远端 ACP 会话 ID", "", "", false)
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
		return SessionView{}, appErr("evidence", "创建挂载会话目录失败", err.Error(), sessionDir, false)
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		short := remoteID
		if len(short) > 12 {
			short = short[:12]
		}
		title = "挂载会话 · " + short
	}
	now := s.now()
	noticeMsg := SessionMessage{
		ID:        newMessageID(),
		Sender:    "assistant",
		Kind:      "chat",
		ProfileID: profileID,
		Content:   fmt.Sprintf("已挂载外部会话（Agent: `%s`，SessionID: `%s`）。发送下一条消息时将尝试续接该会话；若远端适配器不支持恢复，将自动回退新建并给出告警提示。不会修改外部全局配置或原会话文件。", profileID, remoteID),
		Status:    "completed",
		CreatedAt: now,
	}
	if err := appendSessionMessage(sessionDir, noticeMsg); err != nil {
		return SessionView{}, err
	}
	rec := SessionRecord{
		SchemaVersion:     SessionSchemaVersion,
		ID:                id,
		Repo:              repoInfo.Root,
		RepoName:          filepath.Base(repoInfo.Root),
		Title:             clipTitleRunes(title, 48),
		ProfileID:         profileID,
		ProviderSessionID: remoteID,
		MessageCount:      1,
		LastStateVersion:  1,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := saveSessionRecord(sessionDir, rec); err != nil {
		return SessionView{}, err
	}
	s.ensureProjectRegistered(repoInfo.Root, s.DetectRepoProfile(repoInfo.Root))
	return SessionView{
		Session:       rec,
		Messages:      []SessionMessage{noticeMsg},
		Tributaries:   []TributarySummary{},
		RuntimeStatus: s.sessions.Status(id),
	}, nil
}
