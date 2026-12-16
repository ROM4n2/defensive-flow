package workflow

import (
	"fmt"
	"slices"
	"strings"
)

// Gate 表示工作台等待人工决策的原生闸门，与固定五阶段正交。
type Gate string

const (
	GateNone            Gate = ""
	GateConfirmTask     Gate = "confirm_task"
	GateReviewDelivery  Gate = "review_delivery"
	GateReviewRejection Gate = "review_rejection"
)

// NewWorkbench 创建 schema_version=3 的工作台运行，初始停在 intake/confirm_task 闸门。
func NewWorkbench(task Task, runID, digest, builder string) (Run, error) {
	if err := validateTask(task, runID, digest); err != nil {
		return Run{}, err
	}
	if builder != "claude" && builder != "codex" {
		return Run{}, fmt.Errorf("unknown builder: %q", builder)
	}
	return Run{
		SchemaVersion: 3,
		Mode:          "workbench",
		Stage:         Intake,
		Gate:          GateConfirmTask,
		Builder:       builder,
		Brief:         task.Brief,
		Acceptance:    task.Acceptance,
		RunID:         runID,
		SpecSHA256:    digest,
		BaseSHA:       task.BaseSHA,
		task:          task,
	}, nil
}

// 必须经过 NewWorkbench 绑定已校验的 task，纯反序列化快照只供只读查看。
func (r *Run) activeWorkbench() error {
	if r.Mode != "workbench" || r.SchemaVersion != 3 || r.task.SchemaVersion != 1 || r.StopReason != "" || r.Stage == Complete {
		return fmt.Errorf("an active workbench run is required")
	}
	return nil
}

// ConfirmTask 确认任务并连续推进 intake -> plan -> build，同时清空等待闸门。
func (r *Run) ConfirmTask() error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != Intake || r.Gate != GateConfirmTask {
		return fmt.Errorf("stage %q / gate %q cannot confirm task", r.Stage, r.Gate)
	}
	if strings.TrimSpace(r.Brief) == "" || strings.TrimSpace(r.Acceptance) == "" || strings.TrimSpace(r.task.ADR) == "" || strings.TrimSpace(r.task.Plan) == "" {
		return fmt.Errorf("task brief, acceptance, ADR and plan are required")
	}
	if err := r.advance(Intake, Plan, Event{Role: "lead", Decision: "confirmed"}); err != nil {
		return err
	}
	if err := r.advance(Plan, Build, Event{Role: "architect", Decision: "planned"}); err != nil {
		return err
	}
	r.ADR, r.Plan = r.task.ADR, r.task.Plan
	r.Gate = GateNone
	return nil
}

// ReturnTask 在任务确认闸门拒绝任务并停止运行。
func (r *Run) ReturnTask(reason string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != Intake || r.Gate != GateConfirmTask {
		return fmt.Errorf("stage %q / gate %q cannot return task", r.Stage, r.Gate)
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return fmt.Errorf("return reason is required")
	}
	r.Gate = GateNone
	r.StopReason = "user_returned"
	r.Events = append(slices.Clip(r.Events), Event{Role: "lead", Decision: "returned", Evidence: trimmed})
	return nil
}

// BeginWorkbenchAttempt 提交新候选并推进 build -> verify。
func (r *Run) BeginWorkbenchAttempt(sha, source string) (Key, error) {
	if err := r.activeWorkbench(); err != nil {
		return Key{}, err
	}
	if r.Stage != Build || (r.Gate != GateNone && r.Gate != GateReviewRejection) {
		return Key{}, fmt.Errorf("stage %q / gate %q cannot begin attempt", r.Stage, r.Gate)
	}
	n := len(r.Attempts) + 1
	if n > attemptLimit || !validHex(sha, 40) || sha == r.BaseSHA {
		return Key{}, fmt.Errorf("invalid candidate or attempt limit reached")
	}
	for _, attempt := range r.Attempts {
		if attempt.Key.Candidate == sha {
			return Key{}, fmt.Errorf("candidate %q was already submitted", sha)
		}
	}
	if n == 1 && r.task.SeedSHA != "" {
		if source != "seed" || sha != r.task.SeedSHA {
			return Key{}, fmt.Errorf("expected confirmed seed")
		}
	} else if source != r.Builder || (source != "codex" && source != "claude") {
		return Key{}, fmt.Errorf("builder source %q does not match configured builder %q", source, r.Builder)
	} else if n > 1 && r.Attempts[0].Source != "seed" && r.Attempts[0].Source != source {
		return Key{}, fmt.Errorf("cannot switch builders during a workbench run")
	}
	if err := r.submit(sha); err != nil {
		return Key{}, err
	}
	r.Gate = GateNone
	key := Key{RunID: r.RunID, SpecSHA256: r.SpecSHA256, Attempt: n, Candidate: sha}
	r.Attempts = append(slices.Clip(r.Attempts), Attempt{Key: key, Source: source})
	return key, nil
}

// ApplyWorkbenchReport 登记独立验收结果，通过时停在 verify(review_delivery) 等待人类交付确认。
func (r *Run) ApplyWorkbenchReport(report Report) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	n := len(r.Attempts)
	if r.Stage != Verify || n == 0 {
		return fmt.Errorf("no pending attempt")
	}
	pending := r.Attempts[n-1]
	if pending.Report != nil || pending.Key != report.Key || report.Key != (Key{r.RunID, r.SpecSHA256, n, r.Candidate}) {
		return fmt.Errorf("report does not match pending attempt")
	}
	if report.Evidence != fmt.Sprintf("attempts/%d/result.json", n) {
		return fmt.Errorf("invalid evidence reference")
	}
	switch report.Outcome {
	case "blocked":
		if !isFailureStopReason(report.Reason) {
			return fmt.Errorf("invalid blocked stop reason: %q", report.Reason)
		}
		r.StopReason = report.Reason
		r.Gate = GateNone
	case "accepted":
		if report.Reason != "" {
			return fmt.Errorf("invalid verdict reason")
		}
		r.Gate = GateReviewDelivery
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      "verifier",
			Decision:  "accepted",
			Candidate: report.Key.Candidate,
			Evidence:  report.Evidence,
		})
	case "rejected":
		if report.Reason != "test_failed" {
			return fmt.Errorf("invalid verdict reason")
		}
		if err := r.verdict(report.Key.Candidate, false, report.Evidence); err != nil {
			return err
		}
		if n == attemptLimit {
			r.StopReason = "attempt_limit"
			r.Gate = GateNone
		} else {
			r.Gate = GateReviewRejection
		}
	default:
		return fmt.Errorf("unknown outcome")
	}
	// 复制切片后再写入报告，防止副本试算污染原快照底层数组。
	r.Attempts = slices.Clone(r.Attempts)
	r.Attempts[n-1].Report = &report
	return nil
}

// ConfirmDelivery 校验当前候选 SHA 后将工作台推进至 complete。
func (r *Run) ConfirmDelivery(candidate string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != Verify || r.Gate != GateReviewDelivery {
		return fmt.Errorf("stage %q / gate %q cannot confirm delivery", r.Stage, r.Gate)
	}
	if candidate == "" || candidate != r.Candidate {
		return fmt.Errorf("delivery candidate %q does not match current candidate %q", candidate, r.Candidate)
	}
	n := len(r.Attempts)
	if n == 0 || r.Attempts[n-1].Report == nil || r.Attempts[n-1].Report.Outcome != "accepted" || r.Attempts[n-1].Key.Candidate != candidate {
		return fmt.Errorf("latest attempt has not passed verification for %q", candidate)
	}
	r.Stage = Complete
	r.Gate = GateNone
	r.Events = append(slices.Clip(r.Events), Event{
		Role:      "human",
		Decision:  "delivered",
		Candidate: candidate,
		Evidence:  r.Attempts[n-1].Report.Evidence,
	})
	return nil
}

// ReturnCandidate 在验收或失败复核闸门人工退回候选；首轮可继续下一轮，达上限或指定停止则停机。
func (r *Run) ReturnCandidate(candidate, reason string, stopAfter bool) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return fmt.Errorf("return reason is required")
	}
	switch {
	case r.Stage == Verify && r.Gate == GateReviewDelivery:
		if candidate == "" || candidate != r.Candidate {
			return fmt.Errorf("return candidate %q does not match current candidate %q", candidate, r.Candidate)
		}
		r.Stage = Build
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      "human",
			Decision:  "returned",
			Candidate: candidate,
			Evidence:  trimmed,
		})
		if stopAfter || len(r.Attempts) >= attemptLimit {
			r.Gate = GateNone
			r.StopReason = "user_returned"
		} else {
			r.Gate = GateReviewRejection
		}
		return nil
	case r.Stage == Build && r.Gate == GateReviewRejection:
		if !stopAfter {
			return fmt.Errorf("return from review_rejection requires stopAfter=true")
		}
		if candidate != "" && candidate != r.Candidate {
			return fmt.Errorf("return candidate %q does not match current candidate %q", candidate, r.Candidate)
		}
		if candidate == "" || candidate != r.Candidate {
			candidate = r.Candidate
		}
		r.Gate = GateNone
		r.StopReason = "user_returned"
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      "human",
			Decision:  "returned",
			Candidate: candidate,
			Evidence:  trimmed,
		})
		return nil
	default:
		return fmt.Errorf("stage %q / gate %q cannot return candidate", r.Stage, r.Gate)
	}
}

// StopWorkbench 原地停止工作台运行并清空等待闸门。
func (r *Run) StopWorkbench(reason string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if reason != "user_returned" && reason != "cancelled" && !isFailureStopReason(reason) {
		return fmt.Errorf("invalid workbench stop reason: %q", reason)
	}
	r.StopReason = reason
	r.Gate = GateNone
	return nil
}
