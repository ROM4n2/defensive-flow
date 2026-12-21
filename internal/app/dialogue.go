package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

const (
	// DialogueSchemaVersion 标识本地角色对话记录文件的 schema 版本。
	DialogueSchemaVersion = 1
	// MaxDialogueMessageBytes 限制单条用户输入消息的最大字节数。
	MaxDialogueMessageBytes = 4096
	// MaxDialogueMessages 限制单个运行目录保留的对话消息条数上限。
	MaxDialogueMessages = 60
	// MaxDialoguePromptTurns 限制拼接进只读提示词的最近历史消息条数。
	MaxDialoguePromptTurns = 12

	dialogueFileName = "dialogue.local.json"
)

type dialogueFile struct {
	SchemaVersion int               `json:"schema_version"`
	Messages      []DialogueMessage `json:"messages,omitempty"`
}

// DialogueMessage 描述运行目录中一条与只读角色（架构师/审查者）的对话或方案修订消息。
type DialogueMessage struct {
	ID           string        `json:"id"`
	Sender       string        `json:"sender"`
	Role         workflow.Role `json:"role"`
	ProfileID    string        `json:"profile_id,omitempty"`
	Kind         string        `json:"kind"`
	Content      string        `json:"content"`
	Artifact     string        `json:"artifact,omitempty"`
	PlanRevision int           `json:"plan_revision,omitempty"`
	CreatedAt    time.Time     `json:"created_at"`
}

// DialogueView 返回指定运行目录的角色对话记录视图。
type DialogueView struct {
	RunDir   string            `json:"run_dir"`
	Messages []DialogueMessage `json:"messages"`
}

// RoleMessageRequest 描述向架构师（Planner）或审查者（Reviewer）发送的一条消息。
// RevisePlan=true 时仅支持 Planner，并在同一受控流程内生成新的 plan/rev-<n>.md。
type RoleMessageRequest struct {
	RunDir          string        `json:"run_dir"`
	Role            workflow.Role `json:"role,omitempty"`
	Message         string        `json:"message"`
	OverrideProfile string        `json:"override_profile,omitempty"`
	RevisePlan      bool          `json:"revise_plan,omitempty"`
	Source          string        `json:"source,omitempty"`
	OnStream        StreamSink    `json:"-"`
}

// RoleMessageResult 返回发送消息后的最新运行视图、完整对话记录与本次回复消息。
type RoleMessageResult struct {
	View     RunView           `json:"view"`
	Messages []DialogueMessage `json:"messages"`
	Reply    DialogueMessage   `json:"reply"`
}

func loadDialogueFile(runDir string) (dialogueFile, error) {
	path := filepath.Join(runDir, dialogueFileName)
	data, err := readRegularFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return dialogueFile{SchemaVersion: DialogueSchemaVersion, Messages: []DialogueMessage{}}, nil
		}
		return dialogueFile{}, appErr("evidence", "读取角色对话记录失败", err.Error(), path, false)
	}
	var df dialogueFile
	if err := json.Unmarshal(data, &df); err != nil {
		return dialogueFile{}, appErr("evidence", "角色对话记录 JSON 已损坏，已拒绝覆盖", err.Error(), path, false)
	}
	if df.SchemaVersion == 0 {
		df.SchemaVersion = DialogueSchemaVersion
	}
	if df.SchemaVersion != DialogueSchemaVersion {
		return dialogueFile{}, appErr("evidence", "不支持的角色对话记录版本", fmt.Sprintf("schema=%d", df.SchemaVersion), path, false)
	}
	if df.Messages == nil {
		df.Messages = []DialogueMessage{}
	}
	return df, nil
}

func saveDialogueFile(runDir string, df dialogueFile) error {
	df.SchemaVersion = DialogueSchemaVersion
	if len(df.Messages) > MaxDialogueMessages {
		df.Messages = df.Messages[len(df.Messages)-MaxDialogueMessages:]
	}
	path := filepath.Join(runDir, dialogueFileName)
	if err := writeAtomicJSON(path, df); err != nil {
		return appErr("evidence", "保存角色对话记录失败", err.Error(), path, false)
	}
	return nil
}

func newDialogueID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ReadDialogue 只读加载指定运行目录的角色对话记录（文件不存在时返回空列表）。
func (s *Service) ReadDialogue(runDir string) (DialogueView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return DialogueView{}, err
	}
	df, err := loadDialogueFile(resolvedDir)
	if err != nil {
		return DialogueView{}, err
	}
	return DialogueView{RunDir: resolvedDir, Messages: df.Messages}, nil
}

// SendRoleMessage 向只读角色（架构师 Planner 或审查者 Reviewer）发送消息；
// 当 RevisePlan=true 时，在受控闸门内同步产出新版 plan/rev-<n>.md 并更新 run.json。
func (s *Service) SendRoleMessage(ctx context.Context, req RoleMessageRequest, sink EventSink) (RoleMessageResult, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RoleMessageResult{}, err
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		return RoleMessageResult{}, appErr("input", "消息内容不能为空", "", "", false)
	}
	if len(msg) > MaxDialogueMessageBytes {
		return RoleMessageResult{}, appErr("input", "消息内容超出长度限制", fmt.Sprintf("bytes=%d max=%d", len(msg), MaxDialogueMessageBytes), "", false)
	}
	role := req.Role
	if role == "" {
		role = workflow.RolePlanner
	}
	switch role {
	case workflow.RolePlanner, workflow.RoleReviewer:
	case workflow.RoleBuilder:
		return RoleMessageResult{}, appErr("input", "代码实现角色（Builder）仅在受控执行步骤中修改工作树，请切换为架构规划或代码审查角色对话", string(role), "", false)
	default:
		return RoleMessageResult{}, appErr("input", "不支持的对话角色", string(role), "", false)
	}
	if req.RevisePlan && role != workflow.RolePlanner {
		return RoleMessageResult{}, appErr("input", "仅架构规划角色（Planner）支持按意见生成新版方案", string(role), "", false)
	}

	sourceTag := strings.TrimSpace(req.Source)
	if sourceTag == "" {
		sourceTag = "app"
	}
	op := "dialogue"
	if req.RevisePlan {
		op = "plan"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, op)
	if err != nil {
		return RoleMessageResult{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RoleMessageResult{}, err
	}
	df, err := loadDialogueFile(resolvedDir)
	if err != nil {
		return RoleMessageResult{}, err
	}
	snap := loaded.snap
	profileID := strings.TrimSpace(req.OverrideProfile)
	if profileID == "" {
		if role == workflow.RolePlanner {
			profileID = snap.Roles.Planner
		} else {
			profileID = snap.Roles.Reviewer
		}
	}
	if profileID == "" {
		return RoleMessageResult{}, appErr("input", "当前任务未配置目标角色 Agent，请先在角色切换中选择", string(role), "", false)
	}
	prof, err := s.validateRoleProfile(profileID, role)
	if err != nil {
		return RoleMessageResult{}, err
	}

	if req.RevisePlan {
		return s.sendPlanRevisionMessage(ctx, resolvedDir, loaded, df, prof, msg, sink, req.OnStream)
	}
	return s.sendReadOnlyChatMessage(ctx, resolvedDir, loaded, df, role, prof, msg, sink, req.OnStream)
}

func (s *Service) sendPlanRevisionMessage(
	ctx context.Context,
	resolvedDir string,
	loaded loadedWorkbench,
	df dialogueFile,
	prof executor.AgentProfile,
	msg string,
	sink EventSink,
	onStream StreamSink,
) (RoleMessageResult, error) {
	snap := loaded.snap
	if snap.StopReason != "" {
		return RoleMessageResult{}, appErr("stale_gate", "运行已停止，无法继续修订方案", snap.StopReason, "", true)
	}
	switch {
	case snap.Stage == workflow.Plan && snap.Gate == workflow.GateConfirmPlan:
		if err := snap.ReturnPlan(sanitizeFeedback(msg)); err != nil {
			return RoleMessageResult{}, appErr("input", "退回当前方案失败", err.Error(), "", false)
		}
	case (snap.Stage == workflow.Intake || snap.Stage == workflow.Plan) && snap.Gate == workflow.GateNone:
	default:
		return RoleMessageResult{}, appErr("stale_gate", "当前阶段不支持修订方案，请先切回普通对话或刷新视图", fmt.Sprintf("stage=%s gate=%s", snap.Stage, snap.Gate), "", true)
	}

	revNum := len(snap.PlanRevisions) + 1
	planDir := filepath.Join(resolvedDir, "plan")
	if err := os.MkdirAll(planDir, 0o700); err != nil {
		return RoleMessageResult{}, appErr("evidence", "创建 plan 目录失败", err.Error(), planDir, false)
	}
	artifactRel := fmt.Sprintf("plan/rev-%d.md", revNum)
	diagPath := filepath.Join(planDir, fmt.Sprintf("rev-%d-%s.local.log", revNum, prof.ID))
	diagFile, err := os.OpenFile(diagPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return RoleMessageResult{}, appErr("evidence", "创建规划诊断日志失败", err.Error(), diagPath, false)
	}

	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "plan_started",
			Message: fmt.Sprintf("开始按意见生成第 %d 版方案（%s）", revNum, prof.ID),
			Stage:   snap.Stage, Gate: snap.Gate, Timestamp: s.now(),
		})
	}
	prompt := buildPlannerPrompt(loaded.task, sanitizeFeedback(msg))
	if snap.Draft {
		prompt = buildDraftPlannerPrompt(loaded.draft, s.DetectRepoProfile(snap.Repo), sanitizeFeedback(msg))
	}
	if hist := formatDialogueHistory(df.Messages, workflow.RolePlanner); hist != "" {
		prompt += "\n近期对话上下文：\n" + hist + "\n"
	}
	res, invErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
		Role:          workflow.RolePlanner,
		Profile:       prof,
		WorkDir:       snap.Repo,
		Permission:    executor.PermReadOnly,
		Prompt:        prompt,
		DiagnosticLog: diagFile,
		OnEvent:       s.makeStreamHandler(resolvedDir, workflow.RolePlanner, prof.ID, onStream),
	})
	_ = errors.Join(diagFile.Sync(), diagFile.Close())
	if invErr != nil {
		code := classifyStepErr(ctx, invErr, "executor")
		aErr := appErr(code, "按意见修订方案失败", invErr.Error(), diagPath, true)
		return RoleMessageResult{}, aErr
	}
	planText := strings.TrimSpace(res.Text)
	if planText == "" {
		return RoleMessageResult{}, appErr("protocol", "架构规划角色返回了空方案", "", diagPath, true)
	}
	if err := os.WriteFile(filepath.Join(resolvedDir, filepath.FromSlash(artifactRel)), []byte(planText+"\n"), 0o600); err != nil {
		return RoleMessageResult{}, appErr("evidence", "写入方案文件失败", err.Error(), artifactRel, false)
	}
	if snap.Draft && loaded.draft != nil {
		s.applyPlannerContractToDraft(resolvedDir, loaded.draft, planText)
		if loaded.draft.Brief != "" {
			snap.Brief = loaded.draft.Brief
		}
		if loaded.draft.Acceptance != "" {
			snap.Acceptance = loaded.draft.Acceptance
		}
	}
	if _, err := snap.RecordPlan(prof.ID, artifactRel); err != nil {
		return RoleMessageResult{}, appErr("stale_gate", "登记新方案修订失败", err.Error(), "", true)
	}
	snap.LastError = nil
	snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); err != nil {
		return RoleMessageResult{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}

	now := s.now()
	userMsg := DialogueMessage{
		ID: newDialogueID(), Sender: "user", Role: workflow.RolePlanner,
		Kind: "plan_revision", Content: msg, PlanRevision: revNum, CreatedAt: now,
	}
	reply := DialogueMessage{
		ID: newDialogueID(), Sender: "agent", Role: workflow.RolePlanner,
		ProfileID: prof.ID, Kind: "plan_revision", Content: summarizePlanText(planText, revNum),
		Artifact: artifactRel, PlanRevision: revNum, CreatedAt: s.now(),
	}
	df.Messages = append(df.Messages, userMsg, reply)
	if err := saveDialogueFile(resolvedDir, df); err != nil {
		return RoleMessageResult{}, err
	}
	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "plan_finished",
			Message: fmt.Sprintf("第 %d 版方案已更新，等待确认", revNum),
			Stage:   snap.Stage, Gate: snap.Gate, Timestamp: s.now(),
		})
	}
	nextLoaded := loadedWithSnap(resolvedDir, snap, loaded.task)
	nextLoaded.draft = loaded.draft
	view, err := s.inspectUnlocked(nextLoaded)
	if err != nil {
		return RoleMessageResult{}, err
	}
	return RoleMessageResult{View: view, Messages: df.Messages, Reply: reply}, nil
}

func (s *Service) sendReadOnlyChatMessage(
	ctx context.Context,
	resolvedDir string,
	loaded loadedWorkbench,
	df dialogueFile,
	role workflow.Role,
	prof executor.AgentProfile,
	msg string,
	sink EventSink,
	onStream StreamSink,
) (RoleMessageResult, error) {
	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "dialogue_started",
			Message: fmt.Sprintf("正在与 %s（%s）只读对话", roleLabelZH(role), prof.ID),
			Stage:   loaded.snap.Stage, Gate: loaded.snap.Gate, Timestamp: s.now(),
		})
	}
	prompt := buildRoleChatPrompt(resolvedDir, loaded, df.Messages, role, msg)
	res, invErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
		Role:       role,
		Profile:    prof,
		WorkDir:    loaded.snap.Repo,
		Permission: executor.PermReadOnly,
		Prompt:     prompt,
		OnEvent:    s.makeStreamHandler(resolvedDir, role, prof.ID, onStream),
	})
	if invErr != nil {
		code := classifyStepErr(ctx, invErr, "executor")
		return RoleMessageResult{}, appErr(code, "只读角色对话失败", invErr.Error(), "", true)
	}
	replyText := strings.TrimSpace(res.Text)
	if replyText == "" {
		return RoleMessageResult{}, appErr("protocol", "目标角色返回了空回复", "", "", true)
	}

	now := s.now()
	userMsg := DialogueMessage{
		ID: newDialogueID(), Sender: "user", Role: role,
		Kind: "chat", Content: msg, CreatedAt: now,
	}
	reply := DialogueMessage{
		ID: newDialogueID(), Sender: "agent", Role: role,
		ProfileID: prof.ID, Kind: "chat", Content: replyText, CreatedAt: s.now(),
	}
	df.Messages = append(df.Messages, userMsg, reply)
	if err := saveDialogueFile(resolvedDir, df); err != nil {
		return RoleMessageResult{}, err
	}
	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "dialogue_finished",
			Message: fmt.Sprintf("%s 已回复", roleLabelZH(role)),
			Stage:   loaded.snap.Stage, Gate: loaded.snap.Gate, Timestamp: s.now(),
		})
	}
	view, err := s.inspectUnlocked(loaded)
	if err != nil {
		return RoleMessageResult{}, err
	}
	return RoleMessageResult{View: view, Messages: df.Messages, Reply: reply}, nil
}

func buildRoleChatPrompt(runDir string, loaded loadedWorkbench, history []DialogueMessage, role workflow.Role, msg string) string {
	var b strings.Builder
	if role == workflow.RolePlanner {
		if len(loaded.snap.PlanRevisions) == 0 {
			b.WriteString("你是架构规划师（Planner，严格只读）。当前处于前期项目探索与需求讨论阶段，尚未生成正式改动方案。严禁修改文件、提交代码或执行写操作。请先按需只读查看仓库文档与源码，用清晰的中文 Markdown 回答用户问题、梳理项目现状、帮助澄清需求与边界；不要在用户未明确要求或需求尚不清晰时强行输出死板的实现计划。\n\n")
		} else {
			b.WriteString("你是架构规划角色（Planner，严格只读）。严禁修改文件、提交代码或执行写操作。请直接、清晰地用中文 Markdown 回答用户关于当前方案与架构的问题。\n\n")
		}
	} else {
		b.WriteString("你是代码审查角色（Reviewer，严格只读）。严禁修改文件、提交代码或执行写操作。请直接、清晰地用中文 Markdown 回答用户关于当前实现、风险与审查结论的问题。\n\n")
	}
	brief := loaded.task.Brief
	acceptance := loaded.task.Acceptance
	scope := loaded.task.Scope
	if loaded.snap.Draft && loaded.draft != nil {
		brief = loaded.draft.Brief
		acceptance = loaded.draft.Acceptance
		scope = loaded.draft.Scope
	}
	if strings.TrimSpace(brief) != "" {
		fmt.Fprintf(&b, "任务简述：%s\n", brief)
	}
	if strings.TrimSpace(acceptance) != "" {
		fmt.Fprintf(&b, "验收标准：%s\n", acceptance)
	}
	fmt.Fprintf(&b, "当前阶段：%s\n", loaded.snap.Stage)
	if len(scope) > 0 {
		fmt.Fprintf(&b, "允许修改范围：%s\n", strings.Join(scope, ", "))
	}
	if len(loaded.snap.PlanRevisions) > 0 {
		latest := loaded.snap.PlanRevisions[len(loaded.snap.PlanRevisions)-1]
		planPath := filepath.Join(runDir, filepath.FromSlash(latest.Artifact))
		if data, err := readRegularFile(planPath); err == nil {
			planText := strings.TrimSpace(string(data))
			if len(planText) > 4000 {
				planText = planText[:4000] + "\n…（已截断）"
			}
			fmt.Fprintf(&b, "\n当前方案（第 %d 版）：\n%s\n", latest.Revision, planText)
		}
	}
	if len(loaded.snap.Attempts) > 0 {
		last := loaded.snap.Attempts[len(loaded.snap.Attempts)-1]
		fmt.Fprintf(&b, "\n最近实现轮次：第 %d 轮（候选 %s，验收通过=%v）\n", last.Key.Attempt, last.Key.Candidate, last.Report != nil && last.Report.Outcome == "accepted")
		if last.Review != nil && strings.TrimSpace(last.Review.Summary) != "" {
			fmt.Fprintf(&b, "最近审查摘要：%s\n", last.Review.Summary)
		}
	}
	if hist := formatDialogueHistory(history, role); hist != "" {
		fmt.Fprintf(&b, "\n近期对话：\n%s\n", hist)
	}
	fmt.Fprintf(&b, "\n用户提问：\n%s\n", msg)
	return b.String()
}

func formatDialogueHistory(messages []DialogueMessage, role workflow.Role) string {
	var filtered []DialogueMessage
	for _, m := range messages {
		if m.Role == role {
			filtered = append(filtered, m)
		}
	}
	if len(filtered) > MaxDialoguePromptTurns {
		filtered = filtered[len(filtered)-MaxDialoguePromptTurns:]
	}
	var b strings.Builder
	for _, m := range filtered {
		who := "用户"
		if m.Sender == "agent" {
			who = string(m.Role)
		}
		text := truncateUTF8(m.Content, 1600)
		fmt.Fprintf(&b, "- %s: %s\n", who, text)
	}
	return strings.TrimSpace(b.String())
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for i := range s {
		if i > maxBytes {
			break
		}
		cut = i
	}
	if cut == 0 {
		return s
	}
	return s[:cut] + "…"
}

func summarizePlanText(planText string, rev int) string {
	lines := strings.Split(planText, "\n")
	var preview []string
	for _, line := range lines {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		preview = append(preview, t)
		if len(preview) >= 3 {
			break
		}
	}
	if len(preview) == 0 {
		return fmt.Sprintf("已生成第 %d 版方案（plan/rev-%d.md）。", rev, rev)
	}
	return fmt.Sprintf("已按意见生成第 %d 版方案（plan/rev-%d.md）：\n%s", rev, rev, strings.Join(preview, "\n"))
}

func roleLabelZH(role workflow.Role) string {
	switch role {
	case workflow.RolePlanner:
		return "架构规划"
	case workflow.RoleReviewer:
		return "代码审查"
	case workflow.RoleBuilder:
		return "代码实现"
	default:
		return string(role)
	}
}
