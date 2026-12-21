package workflow

import (
	"fmt"
	"slices"
	"strings"
)

// Gate 表示工作台等待人工决策的原生闸门，与固定六阶段正交。
type Gate string

const (
	GateNone            Gate = ""
	GateConfirmPlan     Gate = "confirm_plan"
	GateReviewDelivery  Gate = "review_delivery"
	GateReviewRejection Gate = "review_rejection"
)

// NewWorkbench 创建 schema_version = 4 的工作台运行，初始停在 intake（等待 Planner）。
func NewWorkbench(task Task, runID, digest string) (Run, error) {
	if err := ValidateTask(task, runID, digest); err != nil {
		return Run{}, err
	}
	return Run{
		SchemaVersion: RunSchemaVersion,
		Mode:          "workbench",
		Stage:         Intake,
		Gate:          GateNone,
		Brief:         task.Brief,
		Acceptance:    task.Acceptance,
		RunID:         runID,
		SpecSHA256:    digest,
		BaseSHA:       task.BaseSHA,
		Roles:         task.Roles,
		MaxAttempts:   task.EffectiveMaxAttempts(),
		task:          task,
	}, nil
}

// NewDraftWorkbench 创建尚未冻结任务契约的草稿态 v4 工作台运行，停在 intake（等待与 Planner 对话与规划）。
func NewDraftWorkbench(runID, baseSHA, brief string, roles RoleBindings, maxAttempts int) (Run, error) {
	if strings.TrimSpace(runID) == "" || !validHex(baseSHA, 40) {
		return Run{}, fmt.Errorf("run ID and valid base SHA are required")
	}
	if !ValidProfileID(roles.Planner) || !ValidProfileID(roles.Builder) {
		return Run{}, fmt.Errorf("invalid planner or builder profile id")
	}
	if roles.Reviewer != "" && !ValidProfileID(roles.Reviewer) {
		return Run{}, fmt.Errorf("invalid reviewer profile id: %q", roles.Reviewer)
	}
	if maxAttempts < 0 || maxAttempts > MaxAllowedAttempts {
		return Run{}, fmt.Errorf("max_attempts must be between 1 and %d (or 0 for default)", MaxAllowedAttempts)
	}
	if maxAttempts == 0 {
		maxAttempts = DefaultMaxAttempts
	}
	return Run{
		SchemaVersion: RunSchemaVersion,
		Mode:          "workbench",
		Draft:         true,
		Stage:         Intake,
		Gate:          GateNone,
		Brief:         strings.TrimSpace(brief),
		RunID:         runID,
		BaseSHA:       baseSHA,
		Roles:         roles,
		MaxAttempts:   maxAttempts,
	}, nil
}

// 必须经过 NewWorkbench 绑定已校验的 v4 task（或处于 intake/plan 草稿态），纯反序列化快照只供只读查看。
func (r *Run) activeWorkbench() error {
	if r.Mode != "workbench" || r.SchemaVersion != RunSchemaVersion || r.StopReason != "" || r.Stage == Complete {
		return fmt.Errorf("an active v4 workbench run is required")
	}
	if r.Draft {
		if r.Stage != Intake && r.Stage != Plan {
			return fmt.Errorf("draft workbench run is only valid in intake or plan stage")
		}
		return nil
	}
	if r.task.SchemaVersion != TaskSchemaVersion {
		return fmt.Errorf("an active v4 workbench run is required")
	}
	return nil
}

// SetReviewer 在当前运行尚未进入 review 时动态调整生效的 Reviewer Profile（空字符串表示跳过审查）。
func (r *Run) SetReviewer(profile string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage == Review {
		return fmt.Errorf("cannot change reviewer while in review stage")
	}
	if profile != "" && !ValidProfileID(profile) {
		return fmt.Errorf("invalid reviewer profile id: %q", profile)
	}
	r.Roles.Reviewer = profile
	return nil
}

// RecordPlan 记录 Planner 产出并停在 plan / confirm_plan 闸门等待人工拍板。
func (r *Run) RecordPlan(plannerProfile, artifact string) (PlanRevision, error) {
	if err := r.activeWorkbench(); err != nil {
		return PlanRevision{}, err
	}
	if (r.Stage != Intake && r.Stage != Plan) || r.Gate != GateNone {
		return PlanRevision{}, fmt.Errorf("stage %q / gate %q cannot record plan", r.Stage, r.Gate)
	}
	if !ValidProfileID(plannerProfile) {
		return PlanRevision{}, fmt.Errorf("invalid planner profile id: %q", plannerProfile)
	}
	trimmed := strings.TrimSpace(artifact)
	if trimmed == "" {
		return PlanRevision{}, fmt.Errorf("plan artifact path is required")
	}
	rev := PlanRevision{
		Revision:       len(r.PlanRevisions) + 1,
		PlannerProfile: plannerProfile,
		Artifact:       trimmed,
	}
	r.PlanRevisions = append(slices.Clip(r.PlanRevisions), rev)
	r.Stage = Plan
	r.Gate = GateConfirmPlan
	r.Events = append(slices.Clip(r.Events), Event{
		Role:     string(RolePlanner),
		Decision: "planned",
		Evidence: trimmed,
	})
	return rev, nil
}

// ConfirmPlan 人工拍板最新方案修订并推进 plan -> build。
func (r *Run) ConfirmPlan(note string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Draft {
		return fmt.Errorf("draft run must freeze task contract via FreezeAndConfirmPlan")
	}
	if r.Stage != Plan || r.Gate != GateConfirmPlan || len(r.PlanRevisions) == 0 {
		return fmt.Errorf("stage %q / gate %q cannot confirm plan", r.Stage, r.Gate)
	}
	revs := slices.Clone(r.PlanRevisions)
	last := len(revs) - 1
	revs[last].Confirmed = true
	trimmed := strings.TrimSpace(note)
	r.PlanRevisions = revs
	r.Stage = Build
	r.Gate = GateNone
	r.Events = append(slices.Clip(r.Events), Event{
		Role:     "human",
		Decision: "plan_confirmed",
		Evidence: trimmed,
	})
	return nil
}

// FreezeAndConfirmPlan 校验并冻结草稿态任务契约，一次性绑定 spec_sha256 并推进 plan -> build。
func (r *Run) FreezeAndConfirmPlan(task Task, digest, note string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if !r.Draft {
		return fmt.Errorf("run contract is already frozen")
	}
	if r.Stage != Plan || r.Gate != GateConfirmPlan || len(r.PlanRevisions) == 0 {
		return fmt.Errorf("stage %q / gate %q cannot confirm plan", r.Stage, r.Gate)
	}
	if err := ValidateTask(task, r.RunID, digest); err != nil {
		return err
	}
	revs := slices.Clone(r.PlanRevisions)
	revs[len(revs)-1].Confirmed = true
	r.Draft = false
	r.task = task
	r.SpecSHA256 = digest
	r.Brief = task.Brief
	r.Acceptance = task.Acceptance
	r.BaseSHA = task.BaseSHA
	r.Roles = task.Roles
	r.MaxAttempts = task.EffectiveMaxAttempts()
	r.PlanRevisions = revs
	r.Stage = Build
	r.Gate = GateNone
	r.Events = append(slices.Clip(r.Events), Event{
		Role:     "human",
		Decision: "plan_confirmed",
		Evidence: strings.TrimSpace(note),
	})
	return nil
}

// ReturnPlan 人工打回最新方案修订并附意见，停回 plan / none 等待重新规划。
func (r *Run) ReturnPlan(reason string) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != Plan || r.Gate != GateConfirmPlan || len(r.PlanRevisions) == 0 {
		return fmt.Errorf("stage %q / gate %q cannot return plan", r.Stage, r.Gate)
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return fmt.Errorf("return reason is required")
	}
	revs := slices.Clone(r.PlanRevisions)
	revs[len(revs)-1].Feedback = trimmed
	r.PlanRevisions = revs
	r.Stage = Plan
	r.Gate = GateNone
	r.Events = append(slices.Clip(r.Events), Event{
		Role:     "human",
		Decision: "plan_returned",
		Evidence: trimmed,
	})
	return nil
}

// BeginAttempt 提交新候选并推进 build -> verify；允许跨轮次显式切换 builderProfile。
func (r *Run) BeginAttempt(sha, builderProfile string) (Key, error) {
	if r.Draft {
		return Key{}, fmt.Errorf("cannot execute build while task contract is unfrozen draft")
	}
	if err := r.activeWorkbench(); err != nil {
		return Key{}, err
	}
	if r.Stage != Build || (r.Gate != GateNone && r.Gate != GateReviewRejection) {
		return Key{}, fmt.Errorf("stage %q / gate %q cannot begin attempt", r.Stage, r.Gate)
	}
	n := len(r.Attempts) + 1
	if n > r.MaxAttempts || !validHex(sha, 40) || sha == r.BaseSHA {
		return Key{}, fmt.Errorf("invalid candidate or attempt limit reached (%d/%d)", n, r.MaxAttempts)
	}
	if !ValidProfileID(builderProfile) {
		return Key{}, fmt.Errorf("invalid builder profile id: %q", builderProfile)
	}
	for _, attempt := range r.Attempts {
		if attempt.Key.Candidate == sha {
			return Key{}, fmt.Errorf("candidate %q was already submitted", sha)
		}
	}
	if err := r.advance(Build, Verify, Event{
		Role:      string(RoleBuilder),
		Decision:  "submitted",
		Candidate: sha,
		Evidence:  builderProfile,
	}); err != nil {
		return Key{}, err
	}
	r.Candidate = sha
	r.Gate = GateNone
	key := Key{RunID: r.RunID, SpecSHA256: r.SpecSHA256, Attempt: n, Candidate: sha}
	r.Attempts = append(slices.Clip(r.Attempts), Attempt{Key: key, BuilderProfile: builderProfile})
	return key, nil
}

// RecordVerification 登记独立验收结果；通过时按是否配置 Reviewer 决定进入 review 或直通 review_delivery。
func (r *Run) RecordVerification(report Report) error {
	if r.Draft {
		return fmt.Errorf("cannot record verification while task contract is unfrozen draft")
	}
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	n := len(r.Attempts)
	if r.Stage != Verify || n == 0 {
		return fmt.Errorf("no pending verification attempt")
	}
	pending := r.Attempts[n-1]
	if pending.Report != nil || pending.Key != report.Key || report.Key != (Key{r.RunID, r.SpecSHA256, n, r.Candidate}) {
		return fmt.Errorf("report does not match pending attempt")
	}
	if report.Evidence != fmt.Sprintf("attempts/%d/result.json", n) {
		return fmt.Errorf("invalid evidence reference: %q", report.Evidence)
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
			return fmt.Errorf("invalid verdict reason for accepted: %q", report.Reason)
		}
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      "verifier",
			Decision:  "accepted",
			Candidate: report.Key.Candidate,
			Evidence:  report.Evidence,
		})
		if r.Roles.Reviewer != "" {
			r.Stage = Review
			r.Gate = GateNone
		} else {
			r.Gate = GateReviewDelivery
		}
	case "rejected":
		if report.Reason != "test_failed" && report.Reason != "command_failed" {
			return fmt.Errorf("invalid verdict reason for rejected: %q", report.Reason)
		}
		r.Stage = Build
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      "verifier",
			Decision:  "rejected",
			Candidate: report.Key.Candidate,
			Evidence:  report.Evidence,
		})
		if n >= r.MaxAttempts {
			r.StopReason = "attempt_limit"
			r.Gate = GateNone
		} else {
			r.Gate = GateReviewRejection
		}
	default:
		return fmt.Errorf("unknown verification outcome: %q", report.Outcome)
	}
	r.Attempts = slices.Clone(r.Attempts)
	r.Attempts[n-1].Report = &report
	return nil
}

// RecordReview 登记 Reviewer 结构化审查结论：approve -> review_delivery；reject -> build/review_rejection（达上限停机）。
func (r *Run) RecordReview(review ReviewReport) error {
	if r.Draft {
		return fmt.Errorf("cannot record review while task contract is unfrozen draft")
	}
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if r.Stage != Review || r.Gate != GateNone {
		return fmt.Errorf("stage %q / gate %q cannot record review", r.Stage, r.Gate)
	}
	if err := ValidateReviewReport(review); err != nil {
		return err
	}
	n := len(r.Attempts)
	if n == 0 || r.Attempts[n-1].Report == nil || r.Attempts[n-1].Report.Outcome != "accepted" || r.Attempts[n-1].Review != nil {
		return fmt.Errorf("no pending accepted attempt awaiting review")
	}
	if review.Attempt != n || review.Candidate != r.Candidate {
		return fmt.Errorf("review report does not match current candidate %q (attempt %d)", r.Candidate, n)
	}
	evidenceRef := review.Artifact
	if strings.TrimSpace(evidenceRef) == "" {
		evidenceRef = review.Summary
	}
	switch review.Verdict {
	case "approve":
		r.Gate = GateReviewDelivery
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      string(RoleReviewer),
			Decision:  "approved",
			Candidate: review.Candidate,
			Evidence:  evidenceRef,
		})
	case "reject":
		r.Stage = Build
		if n >= r.MaxAttempts {
			r.StopReason = "attempt_limit"
			r.Gate = GateNone
		} else {
			r.Gate = GateReviewRejection
		}
		r.Events = append(slices.Clip(r.Events), Event{
			Role:      string(RoleReviewer),
			Decision:  "rejected",
			Candidate: review.Candidate,
			Evidence:  evidenceRef,
		})
	}
	repCopy := review
	repCopy.Issues = slices.Clone(review.Issues)
	r.Attempts = slices.Clone(r.Attempts)
	r.Attempts[n-1].Review = &repCopy
	return nil
}

// ConfirmDelivery 校验当前候选 SHA 后将工作台推进至 complete。
func (r *Run) ConfirmDelivery(candidate string) error {
	if r.Draft {
		return fmt.Errorf("cannot confirm delivery while task contract is unfrozen draft")
	}
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	if (r.Stage != Verify && r.Stage != Review) || r.Gate != GateReviewDelivery {
		return fmt.Errorf("stage %q / gate %q cannot confirm delivery", r.Stage, r.Gate)
	}
	if candidate == "" || candidate != r.Candidate {
		return fmt.Errorf("delivery candidate %q does not match current candidate %q", candidate, r.Candidate)
	}
	n := len(r.Attempts)
	if n == 0 || r.Attempts[n-1].Report == nil || r.Attempts[n-1].Report.Outcome != "accepted" || r.Attempts[n-1].Key.Candidate != candidate {
		return fmt.Errorf("latest attempt has not passed verification for %q", candidate)
	}
	if r.Stage == Review && (r.Attempts[n-1].Review == nil || r.Attempts[n-1].Review.Verdict != "approve") {
		return fmt.Errorf("latest attempt has not passed review for %q", candidate)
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

// ReturnCandidate 在交付闸门或失败复核闸门人工退回候选；未达上限且 !stopAfter 则允许下一轮重做或换手。
func (r *Run) ReturnCandidate(candidate, reason string, stopAfter bool) error {
	if err := r.activeWorkbench(); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(reason)
	if trimmed == "" {
		return fmt.Errorf("return reason is required")
	}
	switch {
	case (r.Stage == Verify || r.Stage == Review) && r.Gate == GateReviewDelivery:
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
		if stopAfter || len(r.Attempts) >= r.MaxAttempts {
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
		if candidate == "" {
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
