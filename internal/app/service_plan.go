package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// RunPlan 调用只读 Planner 生成或修订方案，落盘 plan/rev-<n>.md 并停在 plan / confirm_plan 闸门。
// 草稿态下会同时提取方案末尾可选的 ```dfs-contract 块以预填 draft.json（缺失或解析失败不阻断规划）。
func (s *Service) RunPlan(ctx context.Context, req PlanRequest, sink EventSink) (view RunView, err error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := req.Source
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "plan")
	if err != nil {
		return s.stepFailureView(resolvedDir, RunView{}, err)
	}
	defer func() {
		unlock()
		if err != nil {
			view, err = s.stepFailureView(resolvedDir, view, err)
		}
	}()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	snap := loaded.snap
	if snap.StopReason != "" || (snap.Stage != workflow.Intake && snap.Stage != workflow.Plan) || snap.Gate != workflow.GateNone {
		return RunView{}, appErr("stale_gate", "当前阶段或闸门不支持执行规划，请刷新视图", fmt.Sprintf("stage=%s gate=%s", snap.Stage, snap.Gate), "", true)
	}
	plannerID := snap.Roles.Planner
	if strings.TrimSpace(req.OverridePlanner) != "" {
		plannerID = strings.TrimSpace(req.OverridePlanner)
	}
	prof, err := s.validateRoleProfile(plannerID, workflow.RolePlanner)
	if err != nil {
		return RunView{}, err
	}

	revNum := len(snap.PlanRevisions) + 1
	planDir := filepath.Join(resolvedDir, "plan")
	if err := os.MkdirAll(planDir, 0o700); err != nil {
		return RunView{}, appErr("evidence", "创建 plan 目录失败", err.Error(), planDir, false)
	}
	artifactRel := fmt.Sprintf("plan/rev-%d.md", revNum)
	diagPath := filepath.Join(planDir, fmt.Sprintf("rev-%d-%s.local.log", revNum, plannerID))
	diagFile, err := os.OpenFile(diagPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return RunView{}, appErr("evidence", "创建规划诊断日志失败", err.Error(), diagPath, false)
	}

	prevFeedback := ""
	if len(snap.PlanRevisions) > 0 {
		prevFeedback = snap.PlanRevisions[len(snap.PlanRevisions)-1].Feedback
	}
	prompt := buildPlannerPrompt(loaded.task, prevFeedback)
	if snap.Draft {
		repoProfile := s.DetectRepoProfile(snap.Repo)
		prompt = buildDraftPlannerPrompt(loaded.draft, repoProfile, prevFeedback)
		if df, derr := loadDialogueFile(resolvedDir); derr == nil {
			if hist := formatDialogueHistory(df.Messages, workflow.RolePlanner); hist != "" {
				prompt += "\n近期对话上下文：\n" + hist + "\n"
			}
		}
	}
	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "plan_started",
			Message: fmt.Sprintf("开始第 %d 版规划（%s）", revNum, plannerID),
			Stage:   snap.Stage, Gate: snap.Gate, Timestamp: s.now(),
		})
	}

	res, invErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
		Role:          workflow.RolePlanner,
		Profile:       prof,
		WorkDir:       snap.Repo,
		Permission:    executor.PermReadOnly,
		Prompt:        prompt,
		DiagnosticLog: diagFile,
		OnEvent:       s.makeStreamHandler(resolvedDir, workflow.RolePlanner, prof.ID, req.OnStream),
	})
	_ = errors.Join(diagFile.Sync(), diagFile.Close())
	if invErr != nil {
		code := classifyStepErr(ctx, invErr, "executor")
		aErr := appErr(code, "Planner 执行失败", invErr.Error(), diagPath, true)
		s.persistLastErrorDetached(ctx, resolvedDir, &snap, aErr)
		return RunView{}, aErr
	}
	planText := strings.TrimSpace(res.Text)
	if planText == "" {
		aErr := appErr("protocol", "Planner 返回空方案文本", "", diagPath, true)
		s.persistLastErrorDetached(ctx, resolvedDir, &snap, aErr)
		return RunView{}, aErr
	}
	if err := os.WriteFile(filepath.Join(resolvedDir, filepath.FromSlash(artifactRel)), []byte(planText+"\n"), 0o600); err != nil {
		return RunView{}, appErr("evidence", "写入方案文件失败", err.Error(), artifactRel, false)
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
	if _, err := snap.RecordPlan(plannerID, artifactRel); err != nil {
		return RunView{}, appErr("stale_gate", "登记方案修订失败", err.Error(), "", true)
	}
	snap.LastError = nil
	snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	if sink != nil {
		sink(ProgressEvent{
			RunDir: resolvedDir, Kind: "plan_finished",
			Message: fmt.Sprintf("第 %d 版方案已就绪，等待确认", revNum),
			Stage:   snap.Stage, Gate: snap.Gate, Timestamp: s.now(),
		})
	}
	nextLoaded := loadedWithSnap(resolvedDir, snap, loaded.task)
	nextLoaded.draft = loaded.draft
	return s.inspectUnlocked(nextLoaded)
}

// ConfirmPlan 人工拍板最新方案修订并推进 plan -> build；草稿态下原子冻结 task.json 与 spec_sha256。
func (s *Service) ConfirmPlan(ctx context.Context, req ConfirmPlanRequest) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := req.Source
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "confirm_plan")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if loaded.snap.StopReason != "" || loaded.snap.Stage != workflow.Plan || loaded.snap.Gate != workflow.GateConfirmPlan {
		return RunView{}, appErr("stale_gate", "当前不在方案确认闸门，请刷新视图", fmt.Sprintf("stage=%s gate=%s", loaded.snap.Stage, loaded.snap.Gate), "", true)
	}

	if loaded.snap.Draft {
		return s.freezeDraftAndConfirmPlan(ctx, resolvedDir, &loaded, req)
	}

	if err := loaded.snap.ConfirmPlan(req.Note); err != nil {
		return RunView{}, appErr("stale_gate", "确认方案失败", err.Error(), "", true)
	}
	if strings.TrimSpace(req.Note) != "" {
		loaded.snap.HumanFeedback = sanitizeFeedback(req.Note)
	}
	loaded.snap.LastError = nil
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	s.emitHook(ctx, HookPayload{
		Event:  HookPlanConfirmed,
		RunDir: resolvedDir,
		Repo:   loaded.snap.Repo,
		Stage:  loaded.snap.Stage,
	})
	return s.inspectUnlocked(loaded)
}

func (s *Service) freezeDraftAndConfirmPlan(ctx context.Context, resolvedDir string, loaded *loadedWorkbench, req ConfirmPlanRequest) (RunView, error) {
	if loaded.draft == nil {
		return RunView{}, appErr("evidence", "草稿运行缺少 draft.json", "", resolvedDir, false)
	}
	d := *loaded.draft
	if strings.TrimSpace(req.Brief) != "" {
		d.Brief = strings.TrimSpace(req.Brief)
	}
	if strings.TrimSpace(req.Acceptance) != "" {
		d.Acceptance = strings.TrimSpace(req.Acceptance)
	}
	if req.Scope != nil {
		d.Scope = req.Scope
	}
	if req.Verify != nil {
		d.Verify = *req.Verify
	}
	if req.Roles != nil {
		d.Roles = *req.Roles
	}
	if req.MaxAttempts > 0 {
		d.MaxAttempts = req.MaxAttempts
	}
	if d.Verify.Kind == "" {
		d.Verify.Kind = workflow.VerifyKindCommand
	}
	if d.MaxAttempts == 0 {
		d.MaxAttempts = workflow.DefaultMaxAttempts
	}

	task := workflow.Task{
		SchemaVersion: workflow.TaskSchemaVersion,
		Revision:      "1",
		Brief:         d.Brief,
		Acceptance:    d.Acceptance,
		BaseSHA:       d.BaseSHA,
		Scope:         d.Scope,
		Verify:        d.Verify,
		Roles:         d.Roles,
		MaxAttempts:   d.MaxAttempts,
	}
	if _, err := s.validateRoleProfile(task.Roles.Planner, workflow.RolePlanner); err != nil {
		return RunView{}, err
	}
	if _, err := s.validateRoleProfile(task.Roles.Builder, workflow.RoleBuilder); err != nil {
		return RunView{}, err
	}
	if task.Roles.Reviewer != "" {
		if _, err := s.validateRoleProfile(task.Roles.Reviewer, workflow.RoleReviewer); err != nil {
			return RunView{}, err
		}
	}
	taskBytes, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return RunView{}, appErr("input", "契约序列化失败", err.Error(), "", false)
	}
	digest := evidence.TaskDigest(taskBytes)
	parsedTask, err := evidence.ParseTask(taskBytes, digest)
	if err != nil {
		return RunView{}, appErr("input", "请补全需求摘要、验收标准与验证命令后再确认方案", err.Error(), "", false)
	}
	if err := loaded.snap.FreezeAndConfirmPlan(parsedTask, digest, req.Note); err != nil {
		return RunView{}, appErr("stale_gate", "冻结契约并确认方案失败", err.Error(), "", true)
	}
	if err := writeExclusiveFile(filepath.Join(resolvedDir, "task.json"), taskBytes); err != nil {
		return RunView{}, appErr("evidence", "写入不可变 task.json 失败", err.Error(), resolvedDir, false)
	}
	if strings.TrimSpace(req.Note) != "" {
		loaded.snap.HumanFeedback = sanitizeFeedback(req.Note)
	}
	loaded.snap.LastError = nil
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	loaded.task = parsedTask
	loaded.draft = nil
	s.emitHook(ctx, HookPayload{
		Event:  HookPlanConfirmed,
		RunDir: resolvedDir,
		Repo:   loaded.snap.Repo,
		Stage:  loaded.snap.Stage,
		Meta:   map[string]string{"spec_sha256": digest},
	})
	return s.inspectUnlocked(*loaded)
}

// ReturnPlan 人工打回最新方案并附意见，停回 plan / none 待重新规划。
func (s *Service) ReturnPlan(_ context.Context, req ReturnPlanRequest) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := req.Source
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "return_plan")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if loaded.snap.StopReason != "" || loaded.snap.Stage != workflow.Plan || loaded.snap.Gate != workflow.GateConfirmPlan {
		return RunView{}, appErr("stale_gate", "当前不在方案确认闸门，请刷新视图", "", "", true)
	}
	if err := loaded.snap.ReturnPlan(req.Reason); err != nil {
		return RunView{}, appErr("input", "打回方案失败", err.Error(), "", false)
	}
	loaded.snap.LastError = nil
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	return s.inspectUnlocked(loaded)
}
