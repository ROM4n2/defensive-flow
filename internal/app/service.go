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

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

// Service 封装工作台全部读写用例，CLI 与桌面端共同调用。
type Service struct {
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

// NewService 创建共享应用服务；factory 为 nil 时默认使用真实 Claude/Codex 执行器。
func NewService(factory BuilderFactory) *Service {
	if factory == nil {
		factory = DefaultBuilderFactory
	}
	return &Service{
		builderFactory: factory,
		now:            func() time.Time { return time.Now().UTC() },
		hostname:       os.Hostname,
		processAlive:   isProcessAlive,
		diffTimeout:    defaultDiffTimeout,
	}
}

// DefaultBuilderFactory 返回正式执行器实现。
func DefaultBuilderFactory(source string) (trial.Builder, error) {
	switch source {
	case "claude":
		return &trial.Claude{}, nil
	case "codex":
		return &trial.Codex{}, nil
	default:
		return nil, appErr("executor", "未知执行器来源", source, "", false)
	}
}

// Inspect 只读载入并校验 v1（simulation）、v2（trial）或 v3（workbench）运行记录。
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
	lock := s.inspectLockFile(runDir)

	switch {
	case head.SchemaVersion == 3 && head.Mode == "workbench":
		loaded, err := loadWorkbench(runDir)
		if err != nil {
			return RunView{}, err
		}
		t := loaded.task
		return buildRunView(runDir, runFile, loaded.snap.Repo, false, loaded.snap.Run, &t, loaded.snap.Hashes, loaded.snap.LastError, loaded.snap.HumanFeedback, loaded.snap.UpdatedAt, lock), nil
	case head.SchemaVersion == 2 && head.Mode == "trial":
		run, err := trial.Load(runFile)
		if err != nil {
			return RunView{}, appErr("evidence", "试点记录完整性校验失败", err.Error(), runFile, false)
		}
		var taskPtr *workflow.Task
		if taskBytes, err := readRegularFile(filepath.Join(runDir, "task.json")); err == nil {
			if t, err := trial.ParseTask(taskBytes, run.SpecSHA256); err == nil {
				taskPtr = &t
			}
		}
		var rawSnap struct {
			Hashes []string `json:"result_sha256"`
		}
		_ = json.Unmarshal(raw, &rawSnap)
		var ws struct {
			Source string `json:"Source"`
		}
		if wsBytes, err := readRegularFile(filepath.Join(runDir, "workspace.local.json")); err == nil {
			_ = json.Unmarshal(wsBytes, &ws)
		}
		return buildRunView(runDir, runFile, ws.Source, true, run, taskPtr, rawSnap.Hashes, nil, "", time.Time{}, lock), nil
	case head.SchemaVersion == 1 && head.Mode == "simulation":
		var run workflow.Run
		if err := json.Unmarshal(raw, &run); err != nil {
			return RunView{}, appErr("evidence", "模拟记录解析失败", err.Error(), runFile, false)
		}
		return buildRunView(runDir, runFile, "", true, run, nil, nil, nil, "", time.Time{}, lock), nil
	default:
		return RunView{}, appErr("input", "不支持的运行记录版本或模式", fmt.Sprintf("schema=%d mode=%s", head.SchemaVersion, head.Mode), runFile, false)
	}
}

// InspectRepo 只读探测本地 Git 仓库的当前 HEAD、洁净状态与可编辑普通 Go 文件。
func (s *Service) InspectRepo(ctx context.Context, repo string) (RepoInfo, error) {
	info, err := trial.InspectRepoHead(ctx, repo)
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
	repoInfo, err := trial.InspectRepoHead(ctx, req.Repo)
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

	digest := trial.TaskDigest(taskBytes)
	task, err := trial.ParseTask(taskBytes, digest)
	if err != nil {
		return RunView{}, appErr("input", "任务格式校验失败", err.Error(), "", false)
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
	snap := loaded.snap
	task := loaded.task
	if snap.StopReason != "" || snap.Stage != workflow.Build || (snap.Gate != workflow.GateNone && snap.Gate != workflow.GateReviewRejection) || len(snap.Attempts) >= AttemptLimit {
		return RunView{}, appErr("stale_gate", "当前阶段不允许执行新一轮步骤，请刷新视图", fmt.Sprintf("stage=%s gate=%s stop=%s attempts=%d", snap.Stage, snap.Gate, snap.StopReason, len(snap.Attempts)), "", true)
	}
	if req.Builder != "" && req.Builder != snap.Builder {
		return RunView{}, appErr("input", "运行中途不能切换执行器", fmt.Sprintf("configured=%s requested=%s", snap.Builder, req.Builder), "", false)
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
			summary, sumErr := trial.FailureSummary(resolvedDir, *prev.Report)
			if sumErr != nil {
				return RunView{}, appErr("evidence", "读取上一轮失败摘要失败", sumErr.Error(), resolvedDir, false)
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

	finalizeFailure := func(stopCode, msg, detail, logPath string) (RunView, error) {
		finalizeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = finalizeCtx // 明确绑定脱离已取消上下文的收尾生命周期。

		if stopCode == "" {
			stopCode = "executor"
		}
		_ = snap.StopWorkbench(stopCode)
		aErr := appErr(stopCode, msg, detail, logPath, false)
		snap.LastError = aErr
		snap.UpdatedAt = s.now()
		if writeErr := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); writeErr != nil {
			return RunView{}, appErr("evidence", "收尾保存 run.json 失败", errors.Join(aErr, writeErr).Error(), logPath, false)
		}
		emit("error", msg, snap.Stage, snap.Gate)
		view, inspectErr := s.Inspect(resolvedDir)
		if inspectErr != nil {
			return RunView{}, errors.Join(aErr, inspectErr)
		}
		return view, aErr
	}

	var ws *trial.Workspace
	wsPath := filepath.Join(resolvedDir, "workspace.local.json")
	if _, statErr := os.Lstat(wsPath); os.IsNotExist(statErr) {
		ws, err = trial.PrepareExistingOut(ctx, snap.Repo, resolvedDir, snap.RunID, task)
	} else {
		ws, err = trial.OpenWorkspace(ctx, resolvedDir, parentSHA, attemptNum)
	}
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			return finalizeFailure("cancelled", "准备或恢复工作树时被取消", err.Error(), "")
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return finalizeFailure("timeout", "准备或恢复工作树超时", err.Error(), "")
		default:
			return finalizeFailure("git", "工作树检查失败，已原地停机", err.Error(), "")
		}
	}

	var b trial.Builder
	if attemptSource != "seed" {
		b, err = s.builderFactory(attemptSource)
		if err != nil {
			return finalizeFailure("executor", "无法构造执行器", err.Error(), "")
		}
	}

	emit("step_started", fmt.Sprintf("开始执行第 %d 轮（%s）", attemptNum, attemptSource), snap.Stage, snap.Gate)
	key := workflow.Key{RunID: snap.RunID, SpecSHA256: snap.SpecSHA256, Attempt: attemptNum}
	if attemptSource == "seed" {
		key.Candidate = task.SeedSHA
	}

	execRes, execErr := ws.ExecuteAttempt(ctx, b, key, attemptSource, feedback)
	if errors.Is(execErr, context.Canceled) || execRes.StopReason == "cancelled" {
		detail := ""
		if execErr != nil {
			detail = execErr.Error()
		}
		return finalizeFailure("cancelled", "执行已被用户中止", detail, execRes.DiagnosticLog)
	}
	if execErr != nil {
		code := execRes.StopReason
		if code == "" {
			code = "executor"
		}
		return finalizeFailure(code, "本轮执行失败，已原地停机", execErr.Error(), execRes.DiagnosticLog)
	}

	if _, err := snap.BeginWorkbenchAttempt(execRes.Candidate, attemptSource); err != nil {
		return finalizeFailure("git", "登记候选提交失败", err.Error(), execRes.DiagnosticLog)
	}
	if err := snap.ApplyWorkbenchReport(execRes.Report); err != nil {
		return finalizeFailure("evidence", "登记验收报告失败", err.Error(), execRes.DiagnosticLog)
	}
	snap.Hashes = append(snap.Hashes, execRes.ResultHash)
	snap.UpdatedAt = s.now()

	if execRes.Report.Outcome == "blocked" {
		aErr := appErr(execRes.Report.Reason, "独立验收器阻断，已原地停机", execRes.Report.Evidence, execRes.DiagnosticLog, false)
		snap.LastError = aErr
		if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); err != nil {
			return RunView{}, appErr("evidence", "保存阻断快照失败", err.Error(), execRes.DiagnosticLog, false)
		}
		emit("error", aErr.Message, snap.Stage, snap.Gate)
		view, err := s.Inspect(resolvedDir)
		if err != nil {
			return RunView{}, errors.Join(aErr, err)
		}
		return view, aErr
	}

	snap.LastError = nil
	if err := writeAtomicJSON(filepath.Join(resolvedDir, "run.json"), snap); err != nil {
		return RunView{}, appErr("evidence", "保存 run.json 失败", err.Error(), resolvedDir, false)
	}
	emit("attempt_finished", fmt.Sprintf("第 %d 轮完成：%s", attemptNum, execRes.Report.Outcome), snap.Stage, snap.Gate)
	return s.inspectUnlocked(loadedWithSnap(resolvedDir, snap, task))
}

// stepFailureView 在失败返回前补一次只读 Inspect，让失败封套携带解锁后的最新运行状态，
// 使 CLI 与桌面桥接共享同一策略；只接受工作台记录，不可读或 v1/v2 记录时保留原视图，避免跨版本泄漏。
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
