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
	workspaces     workspace.Manager
	executors      *executor.Registry
	verifiers      verifier.Verifier
	proc           proc.Runner
	builderFactory BuilderFactory
	now            func() time.Time
	hostname       func() (string, error)
	processAlive   func(pid int) (alive bool, known bool)
	// diffTimeout 限制只读候选 Diff 查询时长，零值回退为 defaultDiffTimeout。
	diffTimeout time.Duration
	// beforeLockRemove 仅用于测试注入解锁删除前的竞态窗口，生产路径为 nil。
	beforeLockRemove func()
	beforeLockUnlink func()
}

// NewService 创建共享应用服务；factory 为 nil 时默认使用内置执行器注册表。
func NewService(factory BuilderFactory) *Service {
	s := NewServiceWithDeps(Dependencies{})
	s.builderFactory = factory
	return s
}

// NewServiceWithDeps 使用显式注入的 Ports 创建应用服务，未提供的字段回退为默认生产实现。
func NewServiceWithDeps(deps Dependencies) *Service {
	runner := deps.Proc
	if runner == nil {
		runner = proc.NewOSRunner()
	}
	ws := deps.Workspaces
	if ws == nil {
		ws = workspace.NewGitManager(runner)
	}
	execReg := deps.Executors
	if execReg == nil {
		execReg = executor.DefaultRegistry(runner)
	}
	ver := deps.Verifiers
	if ver == nil {
		ver = verifier.NewGoTestVerifier(runner)
	}
	return &Service{
		workspaces:   ws,
		executors:    execReg,
		verifiers:    ver,
		proc:         runner,
		now:          func() time.Time { return time.Now().UTC() },
		hostname:     os.Hostname,
		processAlive: isProcessAlive,
		diffTimeout:  defaultDiffTimeout,
	}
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
		task.SchemaVersion = 1
	}
	if strings.TrimSpace(task.Revision) == "" {
		task.Revision = "1"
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

// Inspect 只读载入并校验唯一的 v3（workbench）运行记录。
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
	if head.SchemaVersion != 3 || head.Mode != "workbench" {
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

// InspectRepo 只读探测本地 Git 仓库的当前 HEAD、洁净状态与可编辑普通 Go 文件。
func (s *Service) InspectRepo(ctx context.Context, repo string) (RepoInfo, error) {
	info, err := s.workspaces.InspectRepo(ctx, repo)
	if err != nil {
		return RepoInfo{}, appErr("git", "仓库探测失败", err.Error(), "", false)
	}
	return info, nil
}

// Init 初始化新的 v3 工作台运行目录，停在 intake / confirm_task 等待人工确认。
func (s *Service) Init(ctx context.Context, req InitRequest) (RunView, error) {
	if strings.TrimSpace(req.Repo) == "" || strings.TrimSpace(req.OutDir) == "" {
		return RunView{}, appErr("input", "必须指定源仓库与输出目录", "", "", false)
	}
	repoInfo, err := s.workspaces.InspectRepo(ctx, req.Repo)
	if err != nil {
		return RunView{}, appErr("git", "源仓库不可用", err.Error(), "", false)
	}
	if !repoInfo.HasGoMod {
		return RunView{}, appErr("input", "源仓库根目录缺少 tracked go.mod", repoInfo.Root, "", false)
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
			t.SchemaVersion = 1
		}
		if strings.TrimSpace(t.Revision) == "" {
			t.Revision = "1"
		}
		if strings.TrimSpace(t.BaseSHA) == "" {
			t.BaseSHA = repoInfo.HeadSHA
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
	if s.builderFactory == nil {
		if _, err := s.executors.Get(req.Builder); err != nil {
			return RunView{}, appErr("input", "未知执行器", req.Builder, "", false)
		}
	}
	runID := rand.Text()
	run, err := workflow.NewWorkbench(task, runID, digest, req.Builder)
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

// ConfirmTask 核对 task.json 摘要后将任务从 confirm_task 推进至 build。
func (s *Service) ConfirmTask(_ context.Context, runDir, confirmSHA string) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return RunView{}, err
	}
	unlock, err := s.acquireRunLock(resolvedDir, "app", "confirm_task")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if loaded.snap.StopReason != "" || loaded.snap.Stage != workflow.Intake || loaded.snap.Gate != workflow.GateConfirmTask {
		return RunView{}, appErr("stale_gate", "当前阶段或闸门不支持确认任务，请刷新视图", fmt.Sprintf("stage=%s gate=%s", loaded.snap.Stage, loaded.snap.Gate), "", true)
	}
	if strings.TrimSpace(confirmSHA) != loaded.snap.SpecSHA256 {
		return RunView{}, appErr("stale_gate", "任务确认摘要与磁盘 task.json 不一致", fmt.Sprintf("want=%s got=%s", loaded.snap.SpecSHA256, confirmSHA), "", true)
	}
	if err := loaded.snap.ConfirmTask(); err != nil {
		return RunView{}, appErr("stale_gate", "任务确认状态迁移失败", err.Error(), "", true)
	}
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	return s.inspectUnlocked(loaded)
}

// ReturnTask 在任务确认闸门填写原因并退回停止。
func (s *Service) ReturnTask(_ context.Context, runDir, reason string) (RunView, error) {
	resolvedDir, _, err := resolveRunPaths(runDir)
	if err != nil {
		return RunView{}, err
	}
	unlock, err := s.acquireRunLock(resolvedDir, "app", "return_task")
	if err != nil {
		return RunView{}, err
	}
	defer unlock()

	loaded, err := loadWorkbench(resolvedDir)
	if err != nil {
		return RunView{}, err
	}
	if loaded.snap.StopReason != "" || loaded.snap.Stage != workflow.Intake || loaded.snap.Gate != workflow.GateConfirmTask {
		return RunView{}, appErr("stale_gate", "当前不在任务确认闸门，请刷新后重试", "", "", true)
	}
	if err := loaded.snap.ReturnTask(reason); err != nil {
		return RunView{}, appErr("input", "退回任务失败", err.Error(), "", false)
	}
	loaded.snap.UpdatedAt = s.now()
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), loaded.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	return s.inspectUnlocked(loaded)
}

type stepContext struct {
	runDir        string
	snap          workbenchSnapshot
	task          workflow.Task
	attemptNum    int
	attemptSource string
	parentSHA     string
	feedback      string
	emit          func(kind, message string, stage workflow.Stage, gate workflow.Gate)
}

// ExecuteStep 在 build 阶段执行受控单轮 Builder + Verifier，并在取消时使用独立收尾上下文原子落盘与解锁。
// 失败返回前在解锁后补一次只读 Inspect，让 CLI 与桌面桥接共享同一失败视图策略。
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
		msg := "工作树检查失败，已原地停机"
		if code == "cancelled" {
			msg = "准备或恢复工作树时被取消"
		} else if code == "timeout" {
			msg = "准备或恢复工作树超时"
		}
		return s.finalizeStepFailure(ctx, sc, code, msg, err.Error(), "")
	}

	sc.emit("step_started", fmt.Sprintf("开始执行第 %d 轮（%s）", sc.attemptNum, sc.attemptSource), sc.snap.Stage, sc.snap.Gate)

	key := workflow.Key{RunID: sc.snap.RunID, SpecSHA256: sc.snap.SpecSHA256, Attempt: sc.attemptNum}
	candidate, diagLog, stopCode, err := s.runBuilderAndCommit(ctx, sess, sc, key)
	if err != nil || stopCode != "" {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return s.finalizeStepFailure(ctx, sc, stopCode, stepFailureMessage(stopCode, "本轮执行", "本轮执行失败，已原地停机"), detail, diagLog)
	}
	key.Candidate = candidate

	outcome, stopCode, err := s.runIndependentVerify(ctx, sess, sc, key)
	if err != nil || stopCode != "" {
		detail := ""
		if err != nil {
			detail = err.Error()
		}
		return s.finalizeStepFailure(ctx, sc, stopCode, stepFailureMessage(stopCode, "本轮验收", "本轮验收失败，已原地停机"), detail, diagLog)
	}

	return s.commitStepOutcome(ctx, sc, key, outcome, diagLog)
}

func (s *Service) prepareStepContext(resolvedDir string, loaded loadedWorkbench, req StepRequest, sink EventSink) (*stepContext, error) {
	snap := loaded.snap
	task := loaded.task
	if snap.StopReason != "" || snap.Stage != workflow.Build || (snap.Gate != workflow.GateNone && snap.Gate != workflow.GateReviewRejection) || len(snap.Attempts) >= AttemptLimit {
		return nil, appErr("stale_gate", "当前阶段不允许执行新一轮步骤，请刷新视图", fmt.Sprintf("stage=%s gate=%s stop=%s attempts=%d", snap.Stage, snap.Gate, snap.StopReason, len(snap.Attempts)), "", true)
	}
	if req.Builder != "" && req.Builder != snap.Builder {
		return nil, appErr("input", "运行中途不能切换执行器", fmt.Sprintf("configured=%s requested=%s", snap.Builder, req.Builder), "", false)
	}
	attemptNum := len(snap.Attempts) + 1
	attemptSource := snap.Builder
	parentSHA := task.BaseSHA
	if attemptNum == 1 && task.SeedSHA != "" {
		attemptSource = "seed"
		parentSHA = task.SeedSHA
	} else if attemptNum > 1 {
		parentSHA = snap.Candidate
	}
	feedback := ""
	if attemptNum > 1 {
		var parts []string
		if prev := snap.Attempts[attemptNum-2]; prev.Report != nil && prev.Report.Outcome == "rejected" {
			summary, sumErr := evidence.FailureSummary(resolvedDir, *prev.Report)
			if sumErr != nil {
				return nil, appErr("evidence", "读取上一轮失败摘要失败", sumErr.Error(), resolvedDir, false)
			}
			parts = append(parts, summary)
		}
		if snap.HumanFeedback != "" {
			parts = append(parts, "human_feedback: "+sanitizeFeedback(snap.HumanFeedback))
		}
		feedback = sanitizeFeedback(strings.Join(parts, " | "))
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
		runDir:        resolvedDir,
		snap:          snap,
		task:          task,
		attemptNum:    attemptNum,
		attemptSource: attemptSource,
		parentSHA:     parentSHA,
		feedback:      feedback,
		emit:          emit,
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
	if sc.attemptSource == "seed" {
		if sc.attemptNum != 1 || sc.task.SeedSHA == "" || sess.Parent() != sc.task.SeedSHA {
			return "", "", "git", fmt.Errorf("expected seed candidate for round 1")
		}
		return sess.Parent(), "", "", nil
	}
	if err := sess.CheckSource(ctx); err != nil {
		return "", "", classifyStepErr(ctx, err, "git"), err
	}
	if err := sess.CheckBuilder(ctx, sess.Parent()); err != nil {
		return "", "", classifyStepErr(ctx, err, "git"), err
	}

	var diagPath string
	if s.builderFactory != nil {
		b, err := s.builderFactory(sc.attemptSource)
		if err != nil {
			return "", "", "executor", err
		}
		if b == nil || b.Source() != sc.attemptSource {
			return "", "", "executor", fmt.Errorf("missing or mismatched builder")
		}
		editErr := b.Edit(ctx, sess.BuilderDir(), sc.task, sc.feedback)
		if code := classifyStepErr(ctx, editErr, ""); code != "" {
			if editErr == nil {
				editErr = ctx.Err()
			}
			return "", "", code, editErr
		}
		if editErr != nil {
			return "", "", "executor", editErr
		}
	} else {
		execImpl, err := s.executors.Get(sc.attemptSource)
		if err != nil {
			return "", "", "executor", err
		}
		diagPath = filepath.Join(sc.runDir, fmt.Sprintf("%s-%d.local.log", sc.attemptSource, key.Attempt))
		logFile, err := evidence.CreateExclusive(diagPath)
		if err != nil {
			return "", "", "evidence", err
		}
		outcome, editErr := execImpl.Execute(ctx, executor.Request{
			WorkDir:       sess.BuilderDir(),
			Task:          sc.task,
			Feedback:      sc.feedback,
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
		if outcome.Version != "" {
			if err := evidence.WriteCanonicalJSON(filepath.Join(sc.runDir, fmt.Sprintf("%s-%d.json", sc.attemptSource, key.Attempt)), outcome.Version); err != nil {
				return "", diagPath, "evidence", errors.Join(err, editErr)
			}
		}
		if editErr != nil {
			return "", diagPath, "executor", editErr
		}
	}

	candidate, err := sess.Commit(ctx, sess.Parent())
	if err != nil {
		if errors.Is(err, workspace.ErrNoEdit) {
			return "", diagPath, "executor", err
		}
		return "", diagPath, classifyStepErr(ctx, err, "git"), err
	}
	return candidate, diagPath, "", nil
}

func (s *Service) runIndependentVerify(ctx context.Context, sess workspace.Session, sc *stepContext, key workflow.Key) (verifier.Outcome, string, error) {
	treeDir, err := sess.Checkout(ctx, key)
	if err != nil {
		return verifier.Outcome{}, classifyStepErr(ctx, err, "evidence"), err
	}
	if ctx.Err() != nil {
		return verifier.Outcome{}, classifyStepErr(ctx, ctx.Err(), "cancelled"), ctx.Err()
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
		return verifier.Outcome{}, classifyStepErr(ctx, err, "evidence"), err
	}
	if ctx.Err() != nil {
		return verifier.Outcome{}, classifyStepErr(ctx, ctx.Err(), "cancelled"), ctx.Err()
	}
	checked, hash, err := evidence.ReadResultDetail(sc.runDir, key, sc.task.Package, sc.task.Test)
	if err != nil || checked.Report != outcome.Report {
		return verifier.Outcome{}, "evidence", errors.Join(err, fmt.Errorf("report changed"))
	}
	return verifier.Outcome{Report: checked.Report, ResultHash: hash}, "", nil
}

func (s *Service) commitStepOutcome(ctx context.Context, sc *stepContext, key workflow.Key, outcome verifier.Outcome, diagLog string) (RunView, error) {
	if _, err := sc.snap.BeginWorkbenchAttempt(key.Candidate, sc.attemptSource); err != nil {
		return s.finalizeStepFailure(ctx, sc, "git", "登记候选提交失败", err.Error(), diagLog)
	}
	if err := sc.snap.ApplyWorkbenchReport(outcome.Report); err != nil {
		return s.finalizeStepFailure(ctx, sc, "evidence", "登记验收报告失败", err.Error(), diagLog)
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

	sc.snap.LastError = nil
	if err := writeAtomicJSON(filepath.Join(sc.runDir, "run.json"), sc.snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), sc.runDir, false)
	}
	sc.emit("attempt_finished", fmt.Sprintf("第 %d 轮完成：%s", sc.attemptNum, outcome.Report.Outcome), sc.snap.Stage, sc.snap.Gate)
	return s.inspectUnlocked(loadedWithSnap(sc.runDir, sc.snap, sc.task))
}

func (s *Service) finalizeStepFailure(ctx context.Context, sc *stepContext, stopCode, msg, detail, logPath string) (RunView, error) {
	finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = finalizeCtx // 明确绑定脱离已取消上下文的收尾生命周期。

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
		return "执行已被用户中止"
	case "idle_timeout":
		return phase + "因无输出空闲超时，已原地停机"
	case "ceiling_timeout":
		return phase + "超出绝对运行上限，已原地停机"
	case "timeout":
		return phase + "超时，已原地停机"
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

// stepFailureView 在失败返回前补一次只读 Inspect，让失败封套携带解锁后的最新运行状态，
// 使 CLI 与桌面桥接共享同一策略；只接受工作台记录，不可读或非法记录时保留原视图。
func (s *Service) stepFailureView(runDir string, view RunView, err error) (RunView, error) {
	snap, inspectErr := s.Inspect(runDir)
	if inspectErr != nil || snap.SchemaVersion != 3 || snap.Mode != "workbench" {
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
	if loaded.snap.StopReason != "" || loaded.snap.Stage != workflow.Verify || loaded.snap.Gate != workflow.GateReviewDelivery {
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

// ReturnCandidate 在验收通过或失败复核闸门人工退回候选，并保存受限退回原因供下一轮使用。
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
	case snap.Stage == workflow.Verify && snap.Gate == workflow.GateReviewDelivery:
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

// ReadEvidenceLog 保留旧调用入口并转发到 ReadLog；旧约定要求显式轮次（>=1，0 不再表示最新）。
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
