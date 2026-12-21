package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

const (
	maxVerifyOutputBytes = 16 * 1024
	defaultVerifyTimeout = 5 * time.Minute
)

// WorkerDispatcher 是面向未来 MCP/Tool 自动派工预留的统一插槽接口（见 ADR-0010 2A）。
type WorkerDispatcher interface {
	DispatchWorker(ctx context.Context, req DispatchWorkerRequest) (DispatchWorkerResult, error)
}

// WorkerDispatchCard 记录一次 Worker 在隔离 Git Worktree 中执行后的结构化结果卡片。
type WorkerDispatchCard struct {
	ProfileID   string                   `json:"profile_id"`
	Brief       string                   `json:"brief"`
	WorktreeDir string                   `json:"worktree_dir,omitempty"`
	BaseSHA     string                   `json:"base_sha,omitempty"`
	CommitSHA   string                   `json:"commit_sha,omitempty"`
	Files       []workspace.DiffFileStat `json:"files,omitempty"`
	Patch       string                   `json:"patch,omitempty"`
	Truncated   bool                     `json:"truncated,omitempty"`
	NoEdit      bool                     `json:"no_edit,omitempty"`
	DurationMs  int64                    `json:"duration_ms"`
	Error       string                   `json:"error,omitempty"`
}

// SessionVerifyCard 记录在会话隔离 Worktree 中按需触发的可选验证结果（不阻塞对话）。
type SessionVerifyCard struct {
	Command     []string `json:"command"`
	WorktreeDir string   `json:"worktree_dir"`
	CommitSHA   string   `json:"commit_sha,omitempty"`
	Passed      bool     `json:"passed"`
	ExitCode    int      `json:"exit_code"`
	Output      string   `json:"output,omitempty"`
	DurationMs  int64    `json:"duration_ms"`
}

// DispatchWorkerRequest 描述一次显式轻量派工到隔离 Worktree 的请求。
type DispatchWorkerRequest struct {
	SessionID     string           `json:"session_id"`
	Brief         string           `json:"brief"`
	WorkerProfile string           `json:"worker_profile,omitempty"`
	OnDelta       SessionDeltaSink `json:"-"`
}

// DispatchWorkerResult 返回派工执行后的最新会话视图、消息与结果卡片。
type DispatchWorkerResult struct {
	View    SessionView        `json:"view"`
	Message SessionMessage     `json:"message"`
	Card    WorkerDispatchCard `json:"card"`
}

// RunSessionVerifyRequest 描述在会话隔离 Worktree 上按需运行验证命令的请求。
type RunSessionVerifyRequest struct {
	SessionID string   `json:"session_id"`
	Command   []string `json:"command,omitempty"`
}

// RunSessionVerifyResult 返回可选验证执行后的最新会话视图、消息与结果卡片。
type RunSessionVerifyResult struct {
	View    SessionView       `json:"view"`
	Message SessionMessage    `json:"message"`
	Card    SessionVerifyCard `json:"card"`
}

func buildWorkerDispatchPrompt(brief string) string {
	var b strings.Builder
	b.WriteString("请在当前隔离 Git Worktree 中完成以下任务。\n")
	b.WriteString("说明：请直接编辑代码完成任务，不要执行 git commit（由宿主统一提交），不要修改无关文件，不要改动外部全局配置。\n\n")
	fmt.Fprintf(&b, "任务说明：\n%s\n", strings.TrimSpace(brief))
	return b.String()
}

// DispatchWorker 在会话绑定的隔离 Git Worktree 中显式派发一次 Worker 实施，
// 将真实 Diff / commit 摘要作为结果卡片回流到会话时间线（零 Hook/Skill 上下文污染）。
func (s *Service) DispatchWorker(ctx context.Context, req DispatchWorkerRequest) (DispatchWorkerResult, error) {
	start := time.Now()
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return DispatchWorkerResult{}, err
	}
	brief := strings.TrimSpace(req.Brief)
	if brief == "" {
		return DispatchWorkerResult{}, appErr("input", "派工任务说明不能为空", "", "", false)
	}
	if len(brief) > MaxSessionMessageBytes {
		return DispatchWorkerResult{}, appErr("input", "派工任务说明超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(brief), MaxSessionMessageBytes), "", false)
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return DispatchWorkerResult{}, err
	}
	history, err := loadSessionMessages(sessionDir)
	if err != nil {
		return DispatchWorkerResult{}, err
	}

	workerID := strings.TrimSpace(req.WorkerProfile)
	if workerID == "" {
		workerID = s.resolveDefaultRoles(nil).Builder
	}
	prof, err := s.validateRoleProfile(workerID, workflow.RoleBuilder)
	if err != nil {
		return DispatchWorkerResult{}, err
	}

	var (
		wsSess    workspace.Session
		parentSHA string
	)
	wtOutDir := filepath.Join(sessionDir, "worktree")
	if rec.WorktreePath == "" {
		repoInfo, ierr := s.workspaces.InspectRepo(ctx, rec.Repo)
		if ierr != nil {
			return DispatchWorkerResult{}, appErr("git", "源仓库不可用", ierr.Error(), rec.Repo, false)
		}
		if err := os.MkdirAll(wtOutDir, 0o700); err != nil {
			return DispatchWorkerResult{}, appErr("git", "创建 Worktree 元数据目录失败", err.Error(), wtOutDir, false)
		}
		task := workflow.Task{
			BaseSHA:    repoInfo.HeadSHA,
			Brief:      clipTitleRunes(brief, 120),
			Acceptance: "optional",
		}
		if err := writeAtomicJSON(filepath.Join(wtOutDir, "task.json"), task); err != nil {
			return DispatchWorkerResult{}, appErr("git", "写入 Worktree 任务快照失败", err.Error(), wtOutDir, false)
		}
		wsSess, err = s.workspaces.Prepare(workspace.WithAllowDirtySource(ctx), rec.Repo, wtOutDir, rec.ID, task)
		if err != nil {
			return DispatchWorkerResult{}, appErr("git", "创建隔离 Worktree 失败", err.Error(), rec.Repo, false)
		}
		rec.BaseSHA = repoInfo.HeadSHA
		rec.WorktreePath = wsSess.BuilderDir()
		rec.WorktreeBranch = "dfs-flow/" + rec.ID
		parentSHA = repoInfo.HeadSHA
	} else {
		parentSHA = rec.LatestCommitSHA
		if parentSHA == "" {
			parentSHA = rec.BaseSHA
		}
		wsSess, err = s.workspaces.Open(ctx, wtOutDir, parentSHA, rec.DispatchCount+1)
		if err != nil {
			return DispatchWorkerResult{}, appErr("git", "打开会话隔离 Worktree 失败", err.Error(), wtOutDir, false)
		}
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

	res, invErr := s.sessions.Prompt(ctx, executor.SessionTurnRequest{
		SessionKey: rec.ID + ":worker:" + prof.ID,
		Role:       workflow.RoleBuilder,
		Profile:    prof,
		WorkDir:    wsSess.BuilderDir(),
		Permission: executor.PermWorktreeWrite,
		Prompt:     buildWorkerDispatchPrompt(brief),
		OnEvent:    onEvent,
	})

	card := WorkerDispatchCard{
		ProfileID:   prof.ID,
		Brief:       brief,
		WorktreeDir: wsSess.BuilderDir(),
		BaseSHA:     rec.BaseSHA,
	}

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
			errText = "派工已取消"
			emitDelta("done", "", "", "已取消", "", "", "cancelled")
		} else {
			status = "error"
			errText = invErr.Error()
			card.Error = errText
			code := classifyStepErr(ctx, invErr, "executor")
			outErr = appErr(code, "Worker 派工执行失败", invErr.Error(), "", true)
			emitDelta("error", "", "Worker 执行失败", errText, "", "", "error")
		}
	} else {
		commitCtx, cancelCommit := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		commitSHA, cErr := wsSess.Commit(commitCtx, parentSHA, "dfs-flow: "+clipTitleRunes(brief, 72))
		cancelCommit()
		switch {
		case errors.Is(cErr, workspace.ErrNoEdit):
			card.NoEdit = true
		case cErr != nil:
			card.Error = cErr.Error()
		default:
			rec.LatestCommitSHA = commitSHA
			card.CommitSHA = commitSHA
			diffCtx, cancelDiff := context.WithTimeout(context.WithoutCancel(ctx), s.diffTimeout)
			diffRes, dErr := s.workspaces.ReadCommitDiff(diffCtx, rec.Repo, rec.BaseSHA, commitSHA, workspace.DiffOptions{})
			cancelDiff()
			if dErr == nil {
				card.Files = diffRes.Files
				card.Patch = diffRes.Patch
				card.Truncated = diffRes.Truncated
			}
		}
		emitDelta("done", "", "", "", "", "", "completed")
	}
	card.DurationMs = time.Since(start).Milliseconds()

	msg := SessionMessage{
		ID:           assistantID,
		Sender:       "assistant",
		Kind:         "worker_dispatch",
		ProfileID:    prof.ID,
		Content:      finalText,
		Thinking:     thinkingBuf.String(),
		ThinkingMs:   thinkingMs,
		Tools:        tools,
		WorkerResult: &card,
		Status:       status,
		Error:        errText,
		CreatedAt:    s.now(),
	}
	mu := s.sessionFileMu(rec.ID)
	mu.Lock()
	_ = appendSessionMessage(sessionDir, msg)
	allMsgs, loadErr := loadSessionMessages(sessionDir)
	if loadErr != nil {
		allMsgs = append(history, msg)
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	if rec.WorktreePath != "" {
		latestRec.WorktreePath = rec.WorktreePath
		latestRec.WorktreeBranch = rec.WorktreeBranch
		latestRec.BaseSHA = rec.BaseSHA
	}
	if card.CommitSHA != "" {
		latestRec.LatestCommitSHA = card.CommitSHA
	}
	latestRec.DispatchCount++
	latestRec.MessageCount = len(allMsgs)
	latestRec.UpdatedAt = s.now()
	saveErr := saveSessionRecord(sessionDir, latestRec)
	mu.Unlock()
	if saveErr != nil && outErr == nil {
		return DispatchWorkerResult{}, saveErr
	}
	view := SessionView{
		Session:       latestRec,
		Messages:      allMsgs,
		Tributaries:   s.listTributarySummaries(latestRec.ID),
		RuntimeStatus: s.sessions.Status(latestRec.ID),
	}
	return DispatchWorkerResult{View: view, Message: msg, Card: card}, outErr
}

// RunSessionVerify 在会话绑定的隔离 Worktree 中按需运行测试/验证命令（不阻塞对话）。
func (s *Service) RunSessionVerify(ctx context.Context, req RunSessionVerifyRequest) (RunSessionVerifyResult, error) {
	sessionDir, err := s.sessionDirPath(req.SessionID)
	if err != nil {
		return RunSessionVerifyResult{}, err
	}
	rec, err := loadSessionRecord(sessionDir)
	if err != nil {
		return RunSessionVerifyResult{}, err
	}
	if strings.TrimSpace(rec.WorktreePath) == "" {
		return RunSessionVerifyResult{}, appErr("input", "当前会话尚未创建隔离 Worktree，请先派工给 Worker", "", "", false)
	}
	history, err := loadSessionMessages(sessionDir)
	if err != nil {
		return RunSessionVerifyResult{}, err
	}
	cmd := req.Command
	if len(cmd) == 0 {
		cmd = s.DetectRepoProfile(rec.Repo).SuggestedVerify
	}
	if len(cmd) == 0 || strings.TrimSpace(cmd[0]) == "" {
		return RunSessionVerifyResult{}, appErr("input", "未探测到默认验证命令，请显式指定命令", "", rec.Repo, false)
	}

	start := time.Now()
	var outBuf bytes.Buffer
	res, runErr := s.proc.Run(ctx, proc.Spec{
		Path:           cmd[0],
		Args:           cmd[1:],
		Dir:            rec.WorktreePath,
		Stdout:         &outBuf,
		Stderr:         &outBuf,
		CeilingTimeout: defaultVerifyTimeout,
		GracePeriod:    2 * time.Second,
	})
	output := outBuf.String()
	if len(output) > maxVerifyOutputBytes {
		output = output[:maxVerifyOutputBytes] + "\n…（已截断）"
	}
	passed := runErr == nil && res.ExitCode == 0
	card := SessionVerifyCard{
		Command:     cmd,
		WorktreeDir: rec.WorktreePath,
		CommitSHA:   rec.LatestCommitSHA,
		Passed:      passed,
		ExitCode:    res.ExitCode,
		Output:      strings.TrimSpace(output),
		DurationMs:  time.Since(start).Milliseconds(),
	}
	if runErr != nil && card.Output == "" {
		card.Output = runErr.Error()
	}

	msg := SessionMessage{
		ID:           newMessageID(),
		Sender:       "assistant",
		Kind:         "verify_result",
		VerifyResult: &card,
		Status:       "completed",
		CreatedAt:    s.now(),
	}
	mu := s.sessionFileMu(rec.ID)
	mu.Lock()
	appendErr := appendSessionMessage(sessionDir, msg)
	if appendErr != nil {
		mu.Unlock()
		return RunSessionVerifyResult{}, appendErr
	}
	allMsgs, loadErr := loadSessionMessages(sessionDir)
	if loadErr != nil {
		allMsgs = append(history, msg)
	}
	latestRec, recErr := loadSessionRecord(sessionDir)
	if recErr != nil {
		latestRec = rec
	}
	latestRec.MessageCount = len(allMsgs)
	latestRec.UpdatedAt = s.now()
	saveErr := saveSessionRecord(sessionDir, latestRec)
	mu.Unlock()
	if saveErr != nil {
		return RunSessionVerifyResult{}, saveErr
	}
	view := SessionView{
		Session:       latestRec,
		Messages:      allMsgs,
		Tributaries:   s.listTributarySummaries(latestRec.ID),
		RuntimeStatus: s.sessions.Status(latestRec.ID),
	}
	return RunSessionVerifyResult{View: view, Message: msg, Card: card}, nil
}
