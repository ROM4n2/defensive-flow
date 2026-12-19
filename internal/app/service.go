package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/ROM4n2/defensive-flow/internal/evidence"
	"github.com/ROM4n2/defensive-flow/internal/executor"
	"github.com/ROM4n2/defensive-flow/internal/proc"
	"github.com/ROM4n2/defensive-flow/internal/verifier"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

// Service 封装工作台全部读写用例，CLI 与桌面端共同调用。
type Service struct {
	workspaces       workspace.Manager
	profiles         *executor.ProfileRegistry
	invoker          executor.Invoker
	verifiers        verifier.Verifier
	proc             proc.Runner
	starter          proc.Starter
	now              func() time.Time
	hostname         func() (string, error)
	processAlive     func(pid int) (alive bool, known bool)
	diffTimeout      time.Duration
	beforeLockRemove func()
	beforeLockUnlink func()
}

// NewService 使用默认生产适配器创建共享应用服务。
func NewService() *Service {
	return NewServiceWithDeps(Dependencies{})
}

// NewServiceWithDeps 使用显式注入的 Ports 创建应用服务，未提供的字段回退为默认生产实现。
func NewServiceWithDeps(deps Dependencies) *Service {
	runner := deps.Proc
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	starter := deps.Starter
	if starter == nil {
		starter = proc.NewOSStarter()
	}
	ws := deps.Workspaces
	if ws == nil {
		ws = workspace.NewGitManager(runner)
	}
	profiles := deps.Profiles
	if profiles == nil {
		profiles = executor.DefaultProfileRegistry()
	}
	inv := deps.Invoker
	if inv == nil {
		inv = executor.NewRoleRouter(runner, starter)
	}
	ver := deps.Verifiers
	if ver == nil {
		ver = verifier.NewRouter(runner)
	}
	return &Service{
		workspaces:   ws,
		profiles:     profiles,
		invoker:      inv,
		verifiers:    ver,
		proc:         runner,
		starter:      starter,
		now:          func() time.Time { return time.Now().UTC() },
		hostname:     os.Hostname,
		processAlive: isProcessAlive,
		diffTimeout:  defaultDiffTimeout,
	}
}

// ProbeAgents 只读探测已注册 AgentProfile 在本机 PATH 上的可用性。
func (s *Service) ProbeAgents(ctx context.Context) []AgentAvailability {
	return s.profiles.Probe(ctx)
}

// PreviewSpecFile 只读解析外部 task.json 并返回任务结构与原始字节 SHA-256 摘要。
func (s *Service) PreviewSpecFile(specPath string) (workflow.Task, string, error) {
	if strings.TrimSpace(specPath) == "" {
		return workflow.Task{}, "", appErr("input", "请选择任务文件", "", "", false)
	}
	data, err := readRegularFile(specPath)
	if err != nil {
		return workflow.Task{}, "", appErr("input", "读取任务文件失败", err.Error(), specPath, false)
	}
	digest := evidence.TaskDigest(data)
	task, err := evidence.ParseTask(data, digest)
	if err != nil {
		return workflow.Task{}, "", appErr("input", "任务文件校验失败", err.Error(), specPath, false)
	}
	return task, digest, nil
}

// ComputeTaskDigest 计算表单任务规范化 JSON 的 SHA-256 摘要并校验字段完整性。
func (s *Service) ComputeTaskDigest(task workflow.Task) (string, error) {
	if task.SchemaVersion == 0 {
		task.SchemaVersion = workflow.TaskSchemaVersion
	}
	if strings.TrimSpace(task.Revision) == "" {
		task.Revision = "1"
	}
	if task.Verify.Kind == "" {
		task.Verify.Kind = workflow.VerifyKindCommand
	}
	data, err := json.MarshalIndent(task, "", "  ")
	if err != nil {
		return "", appErr("input", "任务序列化失败", err.Error(), "", false)
	}
	digest := evidence.TaskDigest(data)
	if _, err := evidence.ParseTask(data, digest); err != nil {
		return "", appErr("input", "任务字段不完整或格式无效", err.Error(), "", false)
	}
	return digest, nil
}

// Inspect 只读载入并校验 v4（workbench）运行记录。
func (s *Service) Inspect(runPath string) (RunView, error) {
	runDir, runFile, err := resolveRunPaths(runPath)
	if err != nil {
		return RunView{}, err
	}
	raw, err := readRegularFile(runFile)
	if err != nil {
		return RunView{}, appErr("evidence", "读取运行记录失败", err.Error(), runFile, false)
	}
	var head struct {
		SchemaVersion int    `json:"schema_version"`
		Mode          string `json:"mode"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return RunView{}, appErr("evidence", "运行记录 JSON 解析失败", err.Error(), runFile, false)
	}
	if head.SchemaVersion != workflow.RunSchemaVersion || head.Mode != "workbench" {
		return RunView{}, appErr("input", "不支持的运行记录版本或模式", fmt.Sprintf("schema=%d mode=%s", head.SchemaVersion, head.Mode), runFile, false)
	}
	lock := s.inspectLockFile(runDir)
	loaded, err := loadWorkbench(runDir)
	if err != nil {
		return RunView{}, err
	}
	t := loaded.task
	return buildRunView(runDir, runFile, loaded.snap.Repo, false, loaded.snap.Run, &t, loaded.snap.Hashes, loaded.snap.LastError, loaded.snap.HumanFeedback, loaded.snap.UpdatedAt, lock), nil
}

// InspectRepo 只读探测任意本地 Git 仓库的当前 HEAD、洁净状态与已跟踪常规文件。
func (s *Service) InspectRepo(ctx context.Context, repo string) (RepoInfo, error) {
	info, err := s.workspaces.InspectRepo(ctx, repo)
	if err != nil {
		return RepoInfo{}, appErr("git", "仓库探测失败", err.Error(), "", false)
	}
	return info, nil
}

func (s *Service) validateRoleProfile(id string, role workflow.Role) (executor.AgentProfile, error) {
	prof, err := s.profiles.Get(id)
	if err != nil {
		return executor.AgentProfile{}, appErr("input", fmt.Sprintf("未知 %s AgentProfile", role), id, "", false)
	}
	if !prof.SupportsRole(role) {
		return executor.AgentProfile{}, appErr("input", fmt.Sprintf("AgentProfile 不支持角色 %s", role), id, "", false)
	}
	return prof, nil
}

// Init 初始化新的 schema_version = 4 工作台运行目录，停在 intake（等待 Planner）。
func (s *Service) Init(ctx context.Context, req InitRequest) (RunView, error) {
	if strings.TrimSpace(req.Repo) == "" || strings.TrimSpace(req.OutDir) == "" {
		return RunView{}, appErr("input", "必须指定源仓库与输出目录", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return RunView{}, appErr("git", "源仓库不可用", err.Error(), "", false)
	}

	var taskBytes []byte
	switch {
	case req.SpecPath != "":
		taskBytes, err = readRegularFile(req.SpecPath)
		if err != nil {
			return RunView{}, appErr("input", "读取任务文件失败", err.Error(), req.SpecPath, false)
		}
	case req.Task != nil:
		t := *req.Task
		if t.SchemaVersion == 0 {
			t.SchemaVersion = workflow.TaskSchemaVersion
		}
		if strings.TrimSpace(t.Revision) == "" {
			t.Revision = "1"
		}
		if strings.TrimSpace(t.BaseSHA) == "" {
			t.BaseSHA = repoInfo.HeadSHA
		}
		if t.Verify.Kind == "" {
			t.Verify.Kind = workflow.VerifyKindCommand
		}
		taskBytes, err = json.MarshalIndent(t, "", "  ")
		if err != nil {
			return RunView{}, appErr("input", "序列化任务失败", err.Error(), "", false)
		}
	default:
		return RunView{}, appErr("input", "必须提供任务结构或任务文件路径", "", "", false)
	}

	digest := evidence.TaskDigest(taskBytes)
	task, err := evidence.ParseTask(taskBytes, digest)
	if err != nil {
		return RunView{}, appErr("input", "任务格式校验失败", err.Error(), "", false)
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

	runID := rand.Text()
	run, err := workflow.NewWorkbench(task, runID, digest)
	if err != nil {
		return RunView{}, appErr("input", "初始化工作台状态机失败", err.Error(), "", false)
	}

	outParent, err := canonicalPath(filepath.Dir(req.OutDir))
	if err != nil {
		return RunView{}, appErr("input", "输出目录父路径无效", err.Error(), "", false)
	}
	outDir := filepath.Join(outParent, filepath.Base(req.OutDir))
	if pathsOverlap(repoInfo.Root, outDir) {
		return RunView{}, appErr("input", "输出目录不能与源仓库路径重叠", outDir, "", false)
	}
	if err := os.Mkdir(outDir, 0o700); err != nil {
		return RunView{}, appErr("input", "创建运行输出目录失败（不能覆盖已有目录）", err.Error(), outDir, false)
	}
	if err := writeExclusiveFile(filepath.Join(outDir, "task.json"), taskBytes); err != nil {
		return RunView{}, appErr("input", "写入 task.json 失败", err.Error(), outDir, false)
	}
	snap := workbenchSnapshot{
		Run:       run,
		Repo:      repoInfo.Root,
		UpdatedAt: s.now(),
	}
	if err := writeAtomicJSON(filepath.Join(outDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("input", "写入 run.json 失败", err.Error(), outDir, false)
	}
	return s.Inspect(outDir)
}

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

type stepContext struct {
	runDir           string
	snap             workbenchSnapshot
	task             workflow.Task
	attemptNum       int
	builderProfile   executor.AgentProfile
	reviewerProfile  *executor.AgentProfile
	parentSHA        string
	feedback         string
	planMarkdown     string
	emit             func(kind, message string, stage workflow.Stage, gate workflow.Gate)
}

// ExecuteStep 在 build 阶段执行受控单轮 Builder -> Commit -> Verify -> (可选 Review)。
// 允许通过 OverrideBuilder / OverrideReviewer / SkipReviewer 显式换手。
func (s *Service) ExecuteStep(ctx context.Context, req StepRequest, sink EventSink) (view RunView, err error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := req.Source
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "step")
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
	sc, err := s.prepareStepContext(resolvedDir, loaded, req, sink)
	if err != nil {
		return RunView{}, err
	}

	sess, err := s.prepareStepWorkspace(ctx, sc)
	if err != nil {
		code := classifyStepErr(ctx, err, "git")
		return s.finalizeStepFailure(ctx, sc, code, stepFailureMessage(code, "工作树准备", "工作树检查失败，已原地停机"), err.Error(), "")
	}

	sc.emit("step_started", fmt.Sprintf("开始第 %d 轮（builder=%s）", sc.attemptNum, sc.builderProfile.ID), sc.snap.Stage, sc.snap.Gate)

	key := workflow.Key{RunID: sc.snap.RunID, SpecSHA256: sc.snap.SpecSHA256, Attempt: sc.attemptNum}
	candidate, diagLog, stopCode, err := s.runBuilderAndCommit(ctx, sess, sc, key)
	if err != nil || stopCode != "" {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return s.finalizeStepFailure(ctx, sc, stopCode, stepFailureMessage(stopCode, "Builder 执行", "本轮构建失败，已原地停机"), detail, diagLog)
	}
	key.Candidate = candidate

	treeDir, outcome, stopCode, err := s.runIndependentVerify(ctx, sess, sc, key)
	if err != nil || stopCode != "" {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return s.finalizeStepFailure(ctx, sc, stopCode, stepFailureMessage(stopCode, "独立验收", "本轮验收失败，已原地停机"), detail, diagLog)
	}

	return s.commitStepOutcome(ctx, sc, key, treeDir, outcome, diagLog)
}

func (s *Service) prepareStepContext(resolvedDir string, loaded loadedWorkbench, req StepRequest, sink EventSink) (*stepContext, error) {
	snap := loaded.snap
	task := loaded.task
	if snap.StopReason != "" || snap.Stage != workflow.Build || (snap.Gate != workflow.GateNone && snap.Gate != workflow.GateReviewRejection) || len(snap.Attempts) >= snap.MaxAttempts {
		return nil, appErr("stale_gate", "当前阶段不允许执行新一轮步骤，请刷新视图",
			fmt.Sprintf("stage=%s gate=%s stop=%s attempts=%d/%d", snap.Stage, snap.Gate, snap.StopReason, len(snap.Attempts), snap.MaxAttempts), "", true)
	}
	builderID := snap.Roles.Builder
	if strings.TrimSpace(req.OverrideBuilder) != "" {
		builderID = strings.TrimSpace(req.OverrideBuilder)
	}
	builderProf, err := s.validateRoleProfile(builderID, workflow.RoleBuilder)
	if err != nil {
		return nil, err
	}

	var reviewerProf *executor.AgentProfile
	if !req.SkipReviewer {
		reviewerID := snap.Roles.Reviewer
		if strings.TrimSpace(req.OverrideReviewer) != "" {
			reviewerID = strings.TrimSpace(req.OverrideReviewer)
		}
		if reviewerID != "" {
			rp, err := s.validateRoleProfile(reviewerID, workflow.RoleReviewer)
			if err != nil {
				return nil, err
			}
			reviewerProf = &rp
		}
	}

	attemptNum := len(snap.Attempts) + 1
	parentSHA := task.BaseSHA
	if attemptNum > 1 {
		parentSHA = snap.Candidate
	}
	planMarkdown := ""
	if len(snap.PlanRevisions) > 0 {
		latest := snap.PlanRevisions[len(snap.PlanRevisions)-1]
		if raw, rerr := readRegularFile(filepath.Join(resolvedDir, filepath.FromSlash(latest.Artifact))); rerr == nil {
			planMarkdown = string(raw)
		}
	}

	feedback := ""
	if attemptNum > 1 {
		var parts []string
		prev := snap.Attempts[attemptNum-2]
		if prev.Report != nil && prev.Report.Outcome == "rejected" {
			summary, sumErr := evidence.FailureSummary(resolvedDir, *prev.Report)
			if sumErr != nil {
				return nil, appErr("evidence", "读取上一轮失败摘要失败", sumErr.Error(), resolvedDir, false)
			}
			parts = append(parts, summary)
		}
		if prev.Review != nil && prev.Review.Verdict == "reject" {
			var revParts []string
			revParts = append(revParts, "review_rejected: "+prev.Review.Summary)
			for _, iss := range prev.Review.Issues {
				revParts = append(revParts, fmt.Sprintf("[%s %s] %s", iss.Severity, iss.File, iss.Message))
			}
			parts = append(parts, strings.Join(revParts, "; "))
		}
		if snap.HumanFeedback != "" {
			parts = append(parts, "human_feedback: "+sanitizeFeedback(snap.HumanFeedback))
		}
		feedback = sanitizeFeedback(strings.Join(parts, " | "))
	} else if snap.HumanFeedback != "" {
		feedback = sanitizeFeedback("plan_note: " + snap.HumanFeedback)
	}

	emit := func(kind, message string, stage workflow.Stage, gate workflow.Gate) {
		if sink != nil {
			sink(ProgressEvent{
				RunDir:    resolvedDir,
				Kind:      kind,
				Message:   message,
				Stage:     stage,
				Gate:      gate,
				Attempt:   attemptNum,
				Timestamp: s.now(),
			})
		}
	}
	return &stepContext{
		runDir:          resolvedDir,
		snap:            snap,
		task:            task,
		attemptNum:      attemptNum,
		builderProfile:  builderProf,
		reviewerProfile: reviewerProf,
		parentSHA:       parentSHA,
		feedback:        feedback,
		planMarkdown:    planMarkdown,
		emit:            emit,
	}, nil
}

func (s *Service) prepareStepWorkspace(ctx context.Context, sc *stepContext) (workspace.Session, error) {
	wsPath := filepath.Join(sc.runDir, "workspace.local.json")
	if _, statErr := os.Lstat(wsPath); os.IsNotExist(statErr) {
		return s.workspaces.Prepare(ctx, sc.snap.Repo, sc.runDir, sc.snap.RunID, sc.task)
	}
	return s.workspaces.Open(ctx, sc.runDir, sc.parentSHA, sc.attemptNum)
}

func (s *Service) runBuilderAndCommit(ctx context.Context, sess workspace.Session, sc *stepContext, key workflow.Key) (string, string, string, error) {
	if err := sess.CheckSource(ctx); err != nil {
		return "", "", classifyStepErr(ctx, err, "git"), err
	}
	if err := sess.CheckBuilder(ctx, sess.Parent()); err != nil {
		return "", "", classifyStepErr(ctx, err, "git"), err
	}

	diagPath := filepath.Join(sc.runDir, fmt.Sprintf("%s-%d.local.log", sc.builderProfile.ID, key.Attempt))
	logFile, err := evidence.CreateExclusive(diagPath)
	if err != nil {
		return "", "", "evidence", err
	}
	invRes, editErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
		Role:          workflow.RoleBuilder,
		Profile:       sc.builderProfile,
		WorkDir:       sess.BuilderDir(),
		Permission:    executor.PermWorktreeWrite,
		Prompt:        buildBuilderPrompt(sc.task, sc.planMarkdown, sc.feedback),
		AllowedScope:  sc.task.Scope,
		DiagnosticLog: logFile,
	})
	if closeErr := errors.Join(logFile.Sync(), logFile.Close()); closeErr != nil {
		return "", diagPath, "evidence", errors.Join(closeErr, editErr)
	}
	if code := classifyStepErr(ctx, editErr, ""); code != "" {
		if editErr == nil {
			editErr = ctx.Err()
		}
		return "", diagPath, code, editErr
	}
	if invRes.Version != "" {
		metaPath := filepath.Join(sc.runDir, fmt.Sprintf("%s-%d.json", sc.builderProfile.ID, key.Attempt))
		_ = evidence.WriteCanonicalJSON(metaPath, invRes.Version)
	}
	if editErr != nil {
		return "", diagPath, "executor", editErr
	}

	commitMsg := fmt.Sprintf("dfs: wb %s attempt %d (%s)", sc.snap.RunID, key.Attempt, sc.builderProfile.ID)
	candidate, err := sess.Commit(ctx, sess.Parent(), commitMsg)
	if err != nil {
		switch {
		case errors.Is(err, workspace.ErrNoEdit):
			return "", diagPath, "executor", err
		case errors.Is(err, workspace.ErrScopeViolation):
			return "", diagPath, "scope_violation", err
		default:
			return "", diagPath, classifyStepErr(ctx, err, "git"), err
		}
	}
	return candidate, diagPath, "", nil
}

func (s *Service) runIndependentVerify(ctx context.Context, sess workspace.Session, sc *stepContext, key workflow.Key) (string, verifier.Outcome, string, error) {
	treeDir, err := sess.Checkout(ctx, key)
	if err != nil {
		return "", verifier.Outcome{}, classifyStepErr(ctx, err, "evidence"), err
	}
	if ctx.Err() != nil {
		return "", verifier.Outcome{}, classifyStepErr(ctx, ctx.Err(), "cancelled"), ctx.Err()
	}
	outcome, err := s.verifiers.Verify(ctx, verifier.Request{
		OutDir:      sc.runDir,
		WorktreeDir: treeDir,
		Key:         key,
		Task:        sc.task,
		CheckClean: func(cctx context.Context, dir, headSHA string) error {
			if err := sess.CheckClean(cctx, dir, headSHA); err != nil {
				return err
			}
			return sess.CheckSource(cctx)
		},
	})
	if err != nil {
		return "", verifier.Outcome{}, classifyStepErr(ctx, err, "evidence"), err
	}
	if ctx.Err() != nil {
		return "", verifier.Outcome{}, classifyStepErr(ctx, ctx.Err(), "cancelled"), ctx.Err()
	}
	checked, hash, err := evidence.ReadResultDetailForVerify(sc.runDir, key, sc.task.Verify)
	if err != nil || checked.Report != outcome.Report {
		return "", verifier.Outcome{}, "evidence", errors.Join(err, fmt.Errorf("report changed"))
	}
	return treeDir, verifier.Outcome{Report: checked.Report, ResultHash: hash}, "", nil
}

func (s *Service) commitStepOutcome(ctx context.Context, sc *stepContext, key workflow.Key, treeDir string, outcome verifier.Outcome, diagLog string) (RunView, error) {
	if _, err := sc.snap.BeginAttempt(key.Candidate, sc.builderProfile.ID); err != nil {
		return s.finalizeStepFailure(ctx, sc, "git", "登记候选提交失败", err.Error(), diagLog)
	}
	origReviewer := sc.snap.Roles.Reviewer
	effectiveReviewer := ""
	if sc.reviewerProfile != nil {
		effectiveReviewer = sc.reviewerProfile.ID
	}
	if err := sc.snap.SetReviewer(effectiveReviewer); err != nil {
		return s.finalizeStepFailure(ctx, sc, "input", "设置 Reviewer 失败", err.Error(), diagLog)
	}
	verErr := sc.snap.RecordVerification(outcome.Report)
	// 恢复运行级默认 Reviewer 绑定，使单轮 --skip-reviewer / --reviewer 不永久篡改后续轮次配置。
	if sc.snap.Stage != workflow.Review || origReviewer != "" {
		sc.snap.Roles.Reviewer = origReviewer
	}
	if verErr != nil {
		return s.finalizeStepFailure(ctx, sc, "evidence", "登记验收报告失败", verErr.Error(), diagLog)
	}
	sc.snap.Hashes = append(sc.snap.Hashes, outcome.ResultHash)
	sc.snap.UpdatedAt = s.now()

	if outcome.Report.Outcome == "blocked" {
		aErr := appErr(outcome.Report.Reason, "独立验收器阻断，已原地停机", outcome.Report.Evidence, diagLog, false)
		sc.snap.LastError = aErr
		if err := writeAtomicJSON(filepath.Join(sc.runDir, "run.json"), sc.snap); err != nil {
			return RunView{}, appErr("evidence", "保存阻断快照失败", err.Error(), diagLog, false)
		}
		sc.emit("error", aErr.Message, sc.snap.Stage, sc.snap.Gate)
		view, err := s.Inspect(sc.runDir)
		if err != nil {
			return RunView{}, errors.Join(aErr, err)
		}
		return view, aErr
	}

	// 若验收通过且配置了 Reviewer，则继续调用只读 Reviewer 审查 diff。
	if outcome.Report.Outcome == "accepted" && sc.reviewerProfile != nil {
		sc.emit("review_started", fmt.Sprintf("开始第 %d 轮审查（reviewer=%s）", sc.attemptNum, sc.reviewerProfile.ID), sc.snap.Stage, sc.snap.Gate)
		diffRes, err := s.workspaces.ReadCommitDiff(ctx, sc.snap.Repo, sc.task.BaseSHA, key.Candidate, workspace.DiffOptions{})
		if err != nil {
			code := classifyStepErr(ctx, err, "git")
			return s.finalizeStepFailure(ctx, sc, code, stepFailureMessage(code, "读取 Diff", "读取候选 Diff 失败"), err.Error(), diagLog)
		}
		revDiagPath := filepath.Join(sc.runDir, "attempts", fmt.Sprintf("%d", sc.attemptNum), fmt.Sprintf("review-%s.local.log", sc.reviewerProfile.ID))
		revLog, err := evidence.CreateExclusive(revDiagPath)
		if err != nil {
			return s.finalizeStepFailure(ctx, sc, "evidence", "创建审查诊断日志失败", err.Error(), revDiagPath)
		}
		revRes, revErr := s.invoker.Invoke(ctx, executor.InvokeRequest{
			Role:          workflow.RoleReviewer,
			Profile:       *sc.reviewerProfile,
			WorkDir:       treeDir,
			Permission:    executor.PermReadOnly,
			Prompt:        buildReviewerPrompt(sc.task, key.Candidate, outcome.Report.Evidence, diffRes.Patch),
			DiagnosticLog: revLog,
			BaseSHA:       sc.task.BaseSHA,
			CandidateSHA:  key.Candidate,
		})
		_ = errors.Join(revLog.Sync(), revLog.Close())
		if revErr != nil {
			code := classifyStepErr(ctx, revErr, "executor")
			return s.finalizeStepFailure(ctx, sc, code, stepFailureMessage(code, "Reviewer 执行", "审查执行失败，已原地停机"), revErr.Error(), revDiagPath)
		}
		revReport, parseErr := executor.ParseReviewOutput(revRes.Text, sc.attemptNum, key.Candidate, sc.reviewerProfile.ID)
		if parseErr != nil {
			return s.finalizeStepFailure(ctx, sc, "protocol", "Reviewer 结论 JSON 解析失败（协议故障）", parseErr.Error(), revDiagPath)
		}
		revRel := fmt.Sprintf("attempts/%d/review.json", sc.attemptNum)
		revReport.Artifact = revRel
		if err := evidence.WriteCanonicalJSON(filepath.Join(sc.runDir, filepath.FromSlash(revRel)), revReport); err != nil {
			return s.finalizeStepFailure(ctx, sc, "evidence", "保存审查报告失败", err.Error(), revDiagPath)
		}
		if err := sc.snap.RecordReview(revReport); err != nil {
			return s.finalizeStepFailure(ctx, sc, "evidence", "登记审查报告失败", err.Error(), revDiagPath)
		}
		sc.snap.Roles.Reviewer = origReviewer
	}

	sc.snap.LastError = nil
	sc.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(sc.runDir, "run.json"), sc.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), sc.runDir, false)
	}
	sc.emit("attempt_finished", fmt.Sprintf("第 %d 轮完成：%s", sc.attemptNum, sc.snap.Stage), sc.snap.Stage, sc.snap.Gate)
	return s.inspectUnlocked(loadedWithSnap(sc.runDir, sc.snap, sc.task))
}

func (s *Service) persistLastErrorDetached(ctx context.Context, runDir string, snap *workbenchSnapshot, aErr *AppError) {
	finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = finalizeCtx
	snap.LastError = aErr
	snap.UpdatedAt = s.now()
	_ = writeAtomicJSON(filepath.Join(runDir, "run.json"), *snap)
}

func (s *Service) finalizeStepFailure(ctx context.Context, sc *stepContext, stopCode, msg, detail, logPath string) (RunView, error) {
	finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = finalizeCtx

	if stopCode == "" {
		stopCode = "executor"
	}
	_ = sc.snap.StopWorkbench(stopCode)
	aErr := appErr(stopCode, msg, detail, logPath, false)
	sc.snap.LastError = aErr
	sc.snap.UpdatedAt = s.now()
	if writeErr := writeAtomicJSON(filepath.Join(sc.runDir, "run.json"), sc.snap); writeErr != nil {
		return RunView{}, appErr("evidence", "收尾保存 run.json 失败", errors.Join(aErr, writeErr).Error(), logPath, false)
	}
	sc.emit("error", msg, sc.snap.Stage, sc.snap.Gate)
	view, inspectErr := s.Inspect(sc.runDir)
	if inspectErr != nil {
		return RunView{}, errors.Join(aErr, inspectErr)
	}
	return view, aErr
}

func stepFailureMessage(stopCode, phase, defaultMsg string) string {
	switch stopCode {
	case "cancelled":
		return phase + "已被用户中止"
	case "idle_timeout":
		return phase + "因无输出空闲超时，已原地停机"
	case "ceiling_timeout":
		return phase + "超出绝对运行上限，已原地停机"
	case "timeout":
		return phase + "超时，已原地停机"
	case "scope_violation":
		return phase + "超出允许修改范围（Scope），已原地停机"
	default:
		return defaultMsg
	}
}

func classifyStepErr(ctx context.Context, err error, fallback string) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(ctx.Err(), context.Canceled):
		return "cancelled"
	case errors.Is(err, proc.ErrIdle):
		return "idle_timeout"
	case errors.Is(err, proc.ErrCeiling):
		return "ceiling_timeout"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	default:
		return fallback
	}
}

func (s *Service) stepFailureView(runDir string, view RunView, err error) (RunView, error) {
	snap, inspectErr := s.Inspect(runDir)
	if inspectErr != nil || snap.SchemaVersion != workflow.RunSchemaVersion || snap.Mode != "workbench" {
		return view, err
	}
	return snap, err
}

// ConfirmDelivery 绑定当前候选 SHA，在核对证据后确认交付（不自动合并）。
func (s *Service) ConfirmDelivery(_ context.Context, runDir, candidateSHA string) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return RunView{}, err
	}
	unlock, err := s.acquireRunLock(resolvedDir, "app", "confirm_delivery")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if loaded.snap.StopReason != "" || (loaded.snap.Stage != workflow.Verify && loaded.snap.Stage != workflow.Review) || loaded.snap.Gate != workflow.GateReviewDelivery {
		return RunView{}, appErr("stale_gate", "当前不在交付确认闸门，请刷新视图", "", "", true)
	}
	if strings.TrimSpace(candidateSHA) == "" || candidateSHA != loaded.snap.Candidate {
		return RunView{}, appErr("stale_candidate", "候选 SHA 与当前待交付候选不一致，请刷新视图", fmt.Sprintf("want=%s got=%s", loaded.snap.Candidate, candidateSHA), "", true)
	}
	if err := loaded.snap.ConfirmDelivery(candidateSHA); err != nil {
		return RunView{}, appErr("stale_candidate", "确认交付失败", err.Error(), "", true)
	}
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	return s.inspectUnlocked(loaded)
}

// ReturnCandidate 在交付闸门或失败复核闸门人工退回候选，并保存受限退回原因供下一轮使用。
func (s *Service) ReturnCandidate(_ context.Context, req ReturnRequest) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(req.RunDir)
	if err != nil {
		return RunView{}, err
	}
	sourceTag := req.Source
	if sourceTag == "" {
		sourceTag = "app"
	}
	unlock, err := s.acquireRunLock(resolvedDir, sourceTag, "return_candidate")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	snap := loaded.snap
	if snap.StopReason != "" {
		return RunView{}, appErr("stale_gate", "运行已停止，不能再退回候选", snap.StopReason, "", true)
	}
	if strings.TrimSpace(req.Reason) == "" {
		return RunView{}, appErr("input", "退回候选必须填写非空原因", "", "", false)
	}
	switch {
	case (snap.Stage == workflow.Verify || snap.Stage == workflow.Review) && snap.Gate == workflow.GateReviewDelivery:
		if strings.TrimSpace(req.Candidate) == "" || req.Candidate != snap.Candidate {
			return RunView{}, appErr("stale_candidate", "候选 SHA 与当前待交付候选不一致", fmt.Sprintf("want=%s got=%s", snap.Candidate, req.Candidate), "", true)
		}
	case snap.Stage == workflow.Build && snap.Gate == workflow.GateReviewRejection:
		if req.Candidate != "" && req.Candidate != snap.Candidate {
			return RunView{}, appErr("stale_candidate", "候选 SHA 与当前失败候选不一致", fmt.Sprintf("want=%s got=%s", snap.Candidate, req.Candidate), "", true)
		}
	default:
		return RunView{}, appErr("stale_gate", "当前阶段或闸门不支持退回候选", fmt.Sprintf("stage=%s gate=%s", snap.Stage, snap.Gate), "", true)
	}

	if err := snap.ReturnCandidate(req.Candidate, req.Reason, req.StopAfter); err != nil {
		return RunView{}, appErr("input", "退回候选失败", err.Error(), "", false)
	}
	snap.HumanFeedback = sanitizeFeedback(req.Reason)
	snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	return s.inspectUnlocked(loadedWithSnap(resolvedDir, snap, loaded.task))
}

// ReadEvidenceLog 保留旧调用入口并转发到 ReadLog。
func (s *Service) ReadEvidenceLog(runDir string, attempt int, stream string, offset, limit int64) (LogChunk, error) {
	if attempt < 1 {
		return LogChunk{}, appErr("input", "无效轮次编号", fmt.Sprintf("attempt=%d", attempt), "", false)
	}
	return s.ReadLog(LogRequest{RunDir: runDir, Attempt: attempt, Stream: stream, Offset: offset, Limit: limit})
}

func (s *Service) inspectUnlocked(loaded loadedWorkbench) (RunView, error) {
	t := loaded.task
	return buildRunView(loaded.runDir, filepath.Join(loaded.runDir, "run.json"), loaded.snap.Repo, false, loaded.snap.Run, &t, loaded.snap.Hashes, loaded.snap.LastError, loaded.snap.HumanFeedback, loaded.snap.UpdatedAt, LockInfo{Status: LockUnlocked}), nil
}

func loadedWithSnap(runDir string, snap workbenchSnapshot, task workflow.Task) loadedWorkbench {
	return loadedWorkbench{runDir: runDir, snap: snap, task: task}
}

func sanitizeFeedback(raw string) string {
	var b strings.Builder
	lastSpace := false
	for _, r := range raw {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			if !lastSpace && b.Len() > 0 {
				b.WriteByte(' ')
				lastSpace = true
			}
			continue
		}
		if b.Len()+utf8.RuneLen(r) > MaxFeedbackBytes {
			break
		}
		b.WriteRune(r)
		lastSpace = false
	}
	return strings.TrimSpace(b.String())
}
