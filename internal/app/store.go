package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/trial"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func appErr(code, message, detail, logPath string, retryable bool) *AppError {
	return &AppError{
		Code:            code,
		Message:         message,
		Detail:          detail,
		LogPath:         logPath,
		Retryable:       retryable,
		SuggestedAction: DefaultSuggestedAction(code),
	}
}

func readRegularFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular file: %s", filepath.Base(path))
	}
	return os.ReadFile(path)
}

func decodeCanonical(data []byte, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return err
	}
	rebuilt, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if !bytes.Equal(data, rebuilt) {
		return fmt.Errorf("noncanonical snapshot json")
	}
	return nil
}

func writeAtomicJSON(target string, v any) error {
	payload, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(target)+".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	// Windows 下若只读方正短暂读取 run.json，os.Rename 可能遇到瞬态共享冲突，短退避重试即可。
	var renameErr error
	for attempt := 0; attempt < 5; attempt++ {
		renameErr = os.Rename(tmpPath, target)
		if renameErr == nil {
			cleanup = false
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return renameErr
}

func writeExclusiveFile(target string, data []byte) error {
	f, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	serr := f.Sync()
	cerr := f.Close()
	return errors.Join(werr, serr, cerr)
}

func resolveRunPaths(runPath string) (string, string, error) {
	if strings.TrimSpace(runPath) == "" {
		return "", "", appErr("input", "必须提供运行目录或 run.json 路径", "", "", false)
	}
	abs, err := filepath.Abs(runPath)
	if err != nil {
		return "", "", appErr("input", "无效路径", err.Error(), "", false)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", "", appErr("input", "运行路径不存在", err.Error(), "", false)
	}
	if info.IsDir() {
		runDir, err := canonicalPath(abs)
		if err != nil {
			return "", "", appErr("input", "解析运行目录失败", err.Error(), "", false)
		}
		return runDir, filepath.Join(runDir, "run.json"), nil
	}
	if filepath.Base(abs) != "run.json" {
		return "", "", appErr("input", "仅支持运行目录或 run.json 文件", abs, "", false)
	}
	runDir, err := canonicalPath(filepath.Dir(abs))
	if err != nil {
		return "", "", appErr("input", "解析运行目录失败", err.Error(), "", false)
	}
	return runDir, filepath.Join(runDir, "run.json"), nil
}

func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func pathsOverlap(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}

func loadWorkbench(runDir string) (loadedWorkbench, error) {
	var zero loadedWorkbench
	runFile := filepath.Join(runDir, "run.json")
	data, err := readRegularFile(runFile)
	if err != nil {
		return zero, appErr("evidence", "无法读取 run.json", err.Error(), runFile, false)
	}
	var s workbenchSnapshot
	if err := decodeCanonical(data, &s); err != nil {
		return zero, appErr("evidence", "run.json 格式或规范性校验失败", err.Error(), runFile, false)
	}
	if s.SchemaVersion != 3 || s.Mode != "workbench" {
		return zero, appErr("evidence", "非工作台 v3 运行记录", fmt.Sprintf("schema=%d mode=%s", s.SchemaVersion, s.Mode), runFile, false)
	}
	taskBytes, err := readRegularFile(filepath.Join(runDir, "task.json"))
	if err != nil {
		return zero, appErr("evidence", "无法读取 task.json", err.Error(), filepath.Join(runDir, "task.json"), false)
	}
	task, err := trial.ParseTask(taskBytes, s.SpecSHA256)
	if err != nil {
		return zero, appErr("evidence", "task.json 摘要或字段校验失败", err.Error(), filepath.Join(runDir, "task.json"), false)
	}

	rebuiltRun, err := replayWorkbench(runDir, s, task)
	if err != nil {
		return zero, appErr("evidence", "运行记录与证据重放校验失败", err.Error(), runFile, false)
	}
	rebuiltSnap := workbenchSnapshot{
		Run:           rebuiltRun,
		Repo:          s.Repo,
		Hashes:        s.Hashes,
		LastError:     s.LastError,
		HumanFeedback: s.HumanFeedback,
		UpdatedAt:     s.UpdatedAt,
	}
	rebuiltBytes, err := json.MarshalIndent(rebuiltSnap, "", "  ")
	if err != nil || !bytes.Equal(data, rebuiltBytes) {
		return zero, appErr("evidence", "run.json 快照与重放状态不一致", "", runFile, false)
	}
	s.Run = rebuiltRun
	return loadedWorkbench{runDir: runDir, snap: s, task: task}, nil
}

func replayWorkbench(runDir string, s workbenchSnapshot, task workflow.Task) (workflow.Run, error) {
	r, err := workflow.NewWorkbench(task, s.RunID, s.SpecSHA256, s.Builder)
	if err != nil {
		return workflow.Run{}, err
	}
	if s.Stage == workflow.Intake {
		if len(s.Events) == 1 && s.Events[0].Role == "lead" && s.Events[0].Decision == "returned" {
			if err := r.ReturnTask(s.Events[0].Evidence); err != nil {
				return workflow.Run{}, err
			}
		} else if s.StopReason != "" {
			if err := r.StopWorkbench(s.StopReason); err != nil {
				return workflow.Run{}, err
			}
		}
		return r, nil
	}
	if err := r.ConfirmTask(); err != nil {
		return workflow.Run{}, err
	}
	hashIdx := 0
	for i, a := range s.Attempts {
		k, err := r.BeginWorkbenchAttempt(a.Key.Candidate, a.Source)
		if err != nil || a.Key != k {
			return workflow.Run{}, fmt.Errorf("invalid attempt %d", i+1)
		}
		if a.Report == nil {
			if s.StopReason == "" {
				return workflow.Run{}, fmt.Errorf("unfinished verification")
			}
			continue
		}
		detail, hash, err := trial.ReadEvidenceDetail(runDir, k)
		if err != nil {
			return workflow.Run{}, err
		}
		if detail.Report != *a.Report || hashIdx >= len(s.Hashes) || s.Hashes[hashIdx] != hash {
			return workflow.Run{}, fmt.Errorf("evidence report mismatch")
		}
		if err := r.ApplyWorkbenchReport(detail.Report); err != nil {
			return workflow.Run{}, err
		}
		hashIdx++

		// 若本轮之后记录了人工交付或人工退回事件，则在当前状态上精确重放。
		if len(s.Events) > len(r.Events) {
			nextEv := s.Events[len(r.Events)]
			if nextEv.Role == "human" && nextEv.Decision == "delivered" && s.Stage == workflow.Complete && i == len(s.Attempts)-1 {
				if err := r.ConfirmDelivery(nextEv.Candidate); err != nil {
					return workflow.Run{}, err
				}
			} else if nextEv.Role == "human" && nextEv.Decision == "returned" {
				stopAfter := i == len(s.Attempts)-1 && s.StopReason == "user_returned"
				if err := r.ReturnCandidate(nextEv.Candidate, nextEv.Evidence, stopAfter); err != nil {
					return workflow.Run{}, err
				}
			}
		}
	}
	if hashIdx != len(s.Hashes) {
		return workflow.Run{}, fmt.Errorf("result hash count mismatch")
	}
	if s.StopReason != "" && r.StopReason == "" {
		if err := r.StopWorkbench(s.StopReason); err != nil {
			return workflow.Run{}, err
		}
	}
	return r, nil
}

func stageIndex(stage workflow.Stage) int {
	switch stage {
	case workflow.Intake:
		return 0
	case workflow.Plan:
		return 1
	case workflow.Build:
		return 2
	case workflow.Verify:
		return 3
	case workflow.Complete:
		return 4
	default:
		return 0
	}
}

func computeActions(r workflow.Run, lock LockInfo) ActionState {
	actions := ActionState{
		CanUnlockStale: lock.Held && lock.Status == LockStale,
	}
	if r.SchemaVersion != 3 || r.Mode != "workbench" || r.StopReason != "" || lock.Held {
		return actions
	}
	actions.CanConfirmTask = r.Stage == workflow.Intake && r.Gate == workflow.GateConfirmTask
	actions.CanReturnTask = r.Stage == workflow.Intake && r.Gate == workflow.GateConfirmTask
	actions.CanExecuteStep = r.Stage == workflow.Build && (r.Gate == workflow.GateNone || r.Gate == workflow.GateReviewRejection) && len(r.Attempts) < AttemptLimit
	actions.CanConfirmDelivery = r.Stage == workflow.Verify && r.Gate == workflow.GateReviewDelivery && r.Candidate != ""
	actions.CanReturnCandidate = (r.Stage == workflow.Verify && r.Gate == workflow.GateReviewDelivery) || (r.Stage == workflow.Build && r.Gate == workflow.GateReviewRejection)
	return actions
}

func buildAttemptViews(runDir string, run workflow.Run) []AttemptView {
	views := make([]AttemptView, 0, len(run.Attempts))
	for _, a := range run.Attempts {
		av := AttemptView{
			Attempt:   a.Key.Attempt,
			Source:    a.Source,
			Candidate: a.Key.Candidate,
			Key:       a.Key,
			Report:    a.Report,
		}
		if a.Source == "claude" || a.Source == "codex" {
			diag := filepath.Join(runDir, fmt.Sprintf("%s-%d.local.log", a.Source, a.Key.Attempt))
			if info, err := os.Lstat(diag); err == nil && info.Mode().IsRegular() {
				av.DiagnosticLog = diag
			}
		}
		if a.Report != nil {
			if detail, _, err := trial.ReadEvidenceDetail(runDir, a.Key); err == nil {
				av.Detail = &detail
				switch {
				case len(detail.Failures) > 0:
					av.FailureReason = strings.Join(detail.Failures, ", ")
				case detail.Fault != "":
					av.FailureReason = detail.Fault
				default:
					av.FailureReason = a.Report.Reason
				}
			} else {
				av.FailureReason = a.Report.Reason
			}
		}
		views = append(views, av)
	}
	return views
}

func buildRunView(runDir, runFile, repo string, readOnly bool, run workflow.Run, task *workflow.Task, hashes []string, lastErr *AppError, humanFeedback string, updatedAt time.Time, lock LockInfo) RunView {
	return RunView{
		RunDir:        runDir,
		RunFile:       runFile,
		Repo:          repo,
		ReadOnly:      readOnly,
		SchemaVersion: run.SchemaVersion,
		Mode:          run.Mode,
		Stage:         run.Stage,
		Gate:          run.Gate,
		Builder:       run.Builder,
		RunID:         run.RunID,
		SpecSHA256:    run.SpecSHA256,
		BaseSHA:       run.BaseSHA,
		Candidate:     run.Candidate,
		StopReason:    run.StopReason,
		Task:          task,
		Run:           run,
		Attempts:      buildAttemptViews(runDir, run),
		Events:        run.Events,
		ResultSHA256:  hashes,
		LastError:     lastErr,
		HumanFeedback: humanFeedback,
		UpdatedAt:     updatedAt,
		Lock:          lock,
		Actions:       computeActions(run, lock),
		Progress: ProgressState{
			StageIndex:   stageIndex(run.Stage),
			StageTotal:   5,
			AttemptCount: len(run.Attempts),
			AttemptLimit: AttemptLimit,
		},
	}
}
