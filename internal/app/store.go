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

	"github.com/ROM4n2/defensive-flow/internal/evidence"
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
	if s.SchemaVersion != workflow.RunSchemaVersion || s.Mode != "workbench" {
		return zero, appErr("evidence", "非工作台 v4 运行记录", fmt.Sprintf("schema=%d mode=%s", s.SchemaVersion, s.Mode), runFile, false)
	}
	if s.Draft {
		draft, err := loadDraftFile(runDir)
		if err != nil {
			return zero, err
		}
		rebuiltRun, err := replayDraftWorkbench(s)
		if err != nil {
			return zero, appErr("evidence", "草稿运行记录重放校验失败", err.Error(), runFile, false)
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
			return zero, appErr("evidence", "草稿 run.json 快照与重放状态不一致", "", runFile, false)
		}
		s.Run = rebuiltRun
		return loadedWorkbench{runDir: runDir, snap: s, draft: draft}, nil
	}
	taskBytes, err := readRegularFile(filepath.Join(runDir, "task.json"))
	if err != nil {
		return zero, appErr("evidence", "无法读取 task.json", err.Error(), filepath.Join(runDir, "task.json"), false)
	}
	task, err := evidence.ParseTask(taskBytes, s.SpecSHA256)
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
	r, err := workflow.NewWorkbench(task, s.RunID, s.SpecSHA256)
	if err != nil {
		return workflow.Run{}, err
	}
	planIdx := 0
	attIdx := 0
	hashIdx := 0

	for i, ev := range s.Events {
		switch {
		case ev.Role == string(workflow.RolePlanner) && ev.Decision == "planned":
			if planIdx >= len(s.PlanRevisions) {
				return workflow.Run{}, fmt.Errorf("missing plan revision for event %d", i)
			}
			rev := s.PlanRevisions[planIdx]
			if rev.Artifact != ev.Evidence {
				return workflow.Run{}, fmt.Errorf("plan revision artifact mismatch at %d", i)
			}
			if _, err := r.RecordPlan(rev.PlannerProfile, rev.Artifact); err != nil {
				return workflow.Run{}, err
			}
			planIdx++
		case ev.Role == "human" && ev.Decision == "plan_confirmed":
			if err := r.ConfirmPlan(ev.Evidence); err != nil {
				return workflow.Run{}, err
			}
		case ev.Role == "human" && ev.Decision == "plan_returned":
			if err := r.ReturnPlan(ev.Evidence); err != nil {
				return workflow.Run{}, err
			}
		case ev.Role == string(workflow.RoleBuilder) && ev.Decision == "submitted":
			if attIdx >= len(s.Attempts) {
				return workflow.Run{}, fmt.Errorf("missing attempt for event %d", i)
			}
			att := s.Attempts[attIdx]
			k, err := r.BeginAttempt(ev.Candidate, att.BuilderProfile)
			if err != nil || att.Key != k || att.BuilderProfile != ev.Evidence {
				return workflow.Run{}, fmt.Errorf("invalid attempt %d: %w", attIdx+1, err)
			}
			// blocked 验收报告不生成 verifier 事件，直接在此处重放。
			if att.Report != nil && att.Report.Outcome == "blocked" {
				detail, hash, err := evidence.ReadDetail(runDir, k)
				if err != nil || detail.Report != *att.Report || hashIdx >= len(s.Hashes) || s.Hashes[hashIdx] != hash {
					return workflow.Run{}, fmt.Errorf("blocked verification evidence mismatch at attempt %d", attIdx+1)
				}
				if err := r.RecordVerification(detail.Report); err != nil {
					return workflow.Run{}, err
				}
				hashIdx++
				attIdx++
			}
		case ev.Role == "verifier" && (ev.Decision == "accepted" || ev.Decision == "rejected"):
			if attIdx >= len(s.Attempts) {
				return workflow.Run{}, fmt.Errorf("missing attempt for verifier event %d", i)
			}
			att := s.Attempts[attIdx]
			if att.Report == nil {
				return workflow.Run{}, fmt.Errorf("missing verification report for attempt %d", attIdx+1)
			}
			detail, hash, err := evidence.ReadDetail(runDir, att.Key)
			if err != nil {
				return workflow.Run{}, err
			}
			if detail.Report != *att.Report || hashIdx >= len(s.Hashes) || s.Hashes[hashIdx] != hash {
				return workflow.Run{}, fmt.Errorf("evidence report mismatch at attempt %d", attIdx+1)
			}
			// 根据后续事件或最终阶段精确恢复本轮生效的 Reviewer（支持动态覆盖或跳过）。
			if ev.Decision == "accepted" {
				hasNextReview := i+1 < len(s.Events) && s.Events[i+1].Role == string(workflow.RoleReviewer)
				switch {
				case hasNextReview && att.Review != nil:
					if err := r.SetReviewer(att.Review.ReviewerProfile); err != nil {
						return workflow.Run{}, err
					}
				case i+1 == len(s.Events) && s.Stage == workflow.Review:
					if err := r.SetReviewer(s.Roles.Reviewer); err != nil {
						return workflow.Run{}, err
					}
				default:
					if err := r.SetReviewer(""); err != nil {
						return workflow.Run{}, err
					}
				}
			}
			if err := r.RecordVerification(detail.Report); err != nil {
				return workflow.Run{}, err
			}
			hashIdx++
			// 若本轮被拒、跳过审查直接结束、或未进入 review 事件，则前进 attempt 游标。
			if ev.Decision == "rejected" || !(i+1 < len(s.Events) && s.Events[i+1].Role == string(workflow.RoleReviewer)) {
				attIdx++
			}
		case ev.Role == string(workflow.RoleReviewer) && (ev.Decision == "approved" || ev.Decision == "rejected"):
			if attIdx >= len(s.Attempts) {
				return workflow.Run{}, fmt.Errorf("missing attempt for reviewer event %d", i)
			}
			att := s.Attempts[attIdx]
			if att.Review == nil {
				return workflow.Run{}, fmt.Errorf("missing review report for attempt %d", attIdx+1)
			}
			if err := r.RecordReview(*att.Review); err != nil {
				return workflow.Run{}, err
			}
			attIdx++
		case ev.Role == "human" && ev.Decision == "delivered":
			if err := r.ConfirmDelivery(ev.Candidate); err != nil {
				return workflow.Run{}, err
			}
		case ev.Role == "human" && ev.Decision == "returned":
			stopAfter := i == len(s.Events)-1 && s.StopReason == "user_returned"
			if err := r.ReturnCandidate(ev.Candidate, ev.Evidence, stopAfter); err != nil {
				return workflow.Run{}, err
			}
		default:
			return workflow.Run{}, fmt.Errorf("unknown replay event %d: role=%q decision=%q", i, ev.Role, ev.Decision)
		}
	}

	if planIdx != len(s.PlanRevisions) || attIdx != len(s.Attempts) || hashIdx != len(s.Hashes) {
		return workflow.Run{}, fmt.Errorf("snapshot counts mismatch after replay (plans=%d/%d attempts=%d/%d hashes=%d/%d)",
			planIdx, len(s.PlanRevisions), attIdx, len(s.Attempts), hashIdx, len(s.Hashes))
	}
	// 恢复快照记录的 Roles（含动态 SetReviewer）。
	r.Roles = s.Roles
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
	case workflow.Review:
		return 4
	case workflow.Complete:
		return 5
	default:
		return 0
	}
}

func replayDraftWorkbench(s workbenchSnapshot) (workflow.Run, error) {
	r, err := workflow.NewDraftWorkbench(s.RunID, s.BaseSHA, s.Brief, s.Roles, s.MaxAttempts)
	if err != nil {
		return workflow.Run{}, err
	}
	r.Acceptance = s.Acceptance
	planIdx := 0
	for i, ev := range s.Events {
		switch {
		case ev.Role == string(workflow.RolePlanner) && ev.Decision == "planned":
			if planIdx >= len(s.PlanRevisions) {
				return workflow.Run{}, fmt.Errorf("missing plan revision for event %d", i)
			}
			rev := s.PlanRevisions[planIdx]
			if rev.Artifact != ev.Evidence {
				return workflow.Run{}, fmt.Errorf("plan revision artifact mismatch at %d", i)
			}
			if _, err := r.RecordPlan(rev.PlannerProfile, rev.Artifact); err != nil {
				return workflow.Run{}, err
			}
			planIdx++
		case ev.Role == "human" && ev.Decision == "plan_returned":
			if err := r.ReturnPlan(ev.Evidence); err != nil {
				return workflow.Run{}, err
			}
		default:
			return workflow.Run{}, fmt.Errorf("unexpected draft replay event %d: role=%q decision=%q", i, ev.Role, ev.Decision)
		}
	}
	if planIdx != len(s.PlanRevisions) {
		return workflow.Run{}, fmt.Errorf("draft plan revision count mismatch (%d/%d)", planIdx, len(s.PlanRevisions))
	}
	if s.StopReason != "" && r.StopReason == "" {
		if err := r.StopWorkbench(s.StopReason); err != nil {
			return workflow.Run{}, err
		}
	}
	return r, nil
}

func computeActions(r workflow.Run, lock LockInfo) ActionState {
	actions := ActionState{
		CanUnlockStale: lock.Held && lock.Status == LockStale,
	}
	if r.SchemaVersion != workflow.RunSchemaVersion || r.Mode != "workbench" || r.StopReason != "" || lock.Held {
		return actions
	}
	actions.CanEditDraft = r.Draft && (r.Stage == workflow.Intake || r.Stage == workflow.Plan)
	actions.CanRunPlan = (r.Stage == workflow.Intake || r.Stage == workflow.Plan) && r.Gate == workflow.GateNone
	actions.CanConfirmPlan = r.Stage == workflow.Plan && r.Gate == workflow.GateConfirmPlan
	actions.CanReturnPlan = r.Stage == workflow.Plan && r.Gate == workflow.GateConfirmPlan
	actions.CanExecuteStep = !r.Draft && r.Stage == workflow.Build && (r.Gate == workflow.GateNone || r.Gate == workflow.GateReviewRejection) && len(r.Attempts) < r.MaxAttempts
	actions.CanConfirmDelivery = !r.Draft && (r.Stage == workflow.Verify || r.Stage == workflow.Review) && r.Gate == workflow.GateReviewDelivery && r.Candidate != ""
	actions.CanReturnCandidate = !r.Draft && (((r.Stage == workflow.Verify || r.Stage == workflow.Review) && r.Gate == workflow.GateReviewDelivery) || (r.Stage == workflow.Build && r.Gate == workflow.GateReviewRejection))
	return actions
}

func buildAttemptViews(runDir string, run workflow.Run) []AttemptView {
	views := make([]AttemptView, 0, len(run.Attempts))
	for _, a := range run.Attempts {
		av := AttemptView{
			Attempt:        a.Key.Attempt,
			BuilderProfile: a.BuilderProfile,
			Candidate:      a.Key.Candidate,
			Key:            a.Key,
			Report:         a.Report,
			Review:         a.Review,
		}
		if a.BuilderProfile != "" {
			diag := filepath.Join(runDir, fmt.Sprintf("%s-%d.local.log", a.BuilderProfile, a.Key.Attempt))
			if info, err := os.Lstat(diag); err == nil && info.Mode().IsRegular() {
				av.DiagnosticLog = diag
			}
		}
		if a.Report != nil {
			if detail, _, err := evidence.ReadDetail(runDir, a.Key); err == nil {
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

func buildRunView(runDir, runFile, repo string, readOnly bool, run workflow.Run, task *workflow.Task, draft *TaskDraft, hashes []string, lastErr *AppError, humanFeedback string, updatedAt time.Time, lock LockInfo) RunView {
	return RunView{
		RunDir:         runDir,
		RunFile:        runFile,
		Repo:           repo,
		ReadOnly:       readOnly,
		SchemaVersion:  run.SchemaVersion,
		Mode:           run.Mode,
		Stage:          run.Stage,
		Gate:           run.Gate,
		Roles:          run.Roles,
		RunID:          run.RunID,
		SpecSHA256:     run.SpecSHA256,
		BaseSHA:        run.BaseSHA,
		Candidate:      run.Candidate,
		StopReason:     run.StopReason,
		ContractFrozen: !run.Draft,
		Draft:          draft,
		Task:           task,
		Run:            run,
		PlanRevisions: run.PlanRevisions,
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
			StageTotal:   6,
			PlanRevision: len(run.PlanRevisions),
			AttemptCount: len(run.Attempts),
			AttemptLimit: run.MaxAttempts,
		},
	}
}
