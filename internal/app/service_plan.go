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

// RunPlan 调用只读 Planner 生成或修订方案，落盘 plan/rev-<n>.md 并停在 plan / confirm_plan 闸门。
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
		Prompt:        buildPlannerPrompt(loaded.task, prevFeedback),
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
	return s.inspectUnlocked(loadedWithSnap(resolvedDir, snap, loaded.task))
}

// ConfirmPlan 人工拍板最新方案修订并推进 plan -> build。
func (s *Service) ConfirmPlan(_ context.Context, req ConfirmPlanRequest) (RunView, error) {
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
	return s.inspectUnlocked(loaded)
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
