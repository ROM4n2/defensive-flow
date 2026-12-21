package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

var base, a, b, c, digest = strings.Repeat("1", 40), strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40), strings.Repeat("d", 64)

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, r Run) string {
	data, err := json.Marshal(r)
	requireOK(t, err)
	return string(data)
}

func unchanged(t *testing.T, r *Run, f func() error) {
	t.Helper()
	before := snapshot(t, *r)
	if f() == nil || snapshot(t, *r) != before {
		t.Fatalf("expected rejection with unchanged state, got: %+v", r)
	}
}

func v4TaskFixture() Task {
	return Task{
		SchemaVersion: TaskSchemaVersion,
		Revision:      "1",
		Brief:         "implement heterogeneous workbench",
		Acceptance:    "all tests pass",
		BaseSHA:       base,
		Scope:         []string{"internal/workflow", "internal/evidence"},
		Verify: VerifySpec{
			Kind:    VerifyKindCommand,
			Command: []string{"go", "test", "./..."},
		},
		Roles: RoleBindings{
			Planner:  "agy-acp",
			Builder:  "opencode-acp",
			Reviewer: "codex-cli",
		},
		MaxAttempts: 3,
	}
}

func confirmedPlanWorkbench(t *testing.T, task Task) Run {
	t.Helper()
	r, err := NewWorkbench(task, "wb-1", digest)
	requireOK(t, err)
	_, err = r.RecordPlan("agy-acp", "plan/rev-1.md")
	requireOK(t, err)
	requireOK(t, r.ConfirmPlan("looks good"))
	return r
}

func TestWorkbenchV4TaskValidation(t *testing.T) {
	task := v4TaskFixture()
	requireOK(t, ValidateTask(task, "wb-1", digest))

	// 默认 MaxAttempts 应回退为 3。
	noMax := task
	noMax.MaxAttempts = 0
	requireOK(t, ValidateTask(noMax, "wb-1", digest))
	if noMax.EffectiveMaxAttempts() != DefaultMaxAttempts {
		t.Fatalf("expected default max attempts %d, got %d", DefaultMaxAttempts, noMax.EffectiveMaxAttempts())
	}

	badTasks := []struct {
		name string
		edit func(*Task)
	}{
		{"wrong schema", func(t *Task) { t.SchemaVersion = 3 }},
		{"bad base sha", func(t *Task) { t.BaseSHA = "1234" }},
		{"uppercase base sha", func(t *Task) { t.BaseSHA = strings.Repeat("A", 40) }},
		{"empty brief", func(t *Task) { t.Brief = "   " }},
		{"empty acceptance", func(t *Task) { t.Acceptance = "" }},
		{"empty revision", func(t *Task) { t.Revision = "" }},
		{"empty planner", func(t *Task) { t.Roles.Planner = "" }},
		{"bad builder id", func(t *Task) { t.Roles.Builder = "BAD ID" }},
		{"bad reviewer id", func(t *Task) { t.Roles.Reviewer = "../evil" }},
		{"max attempts negative", func(t *Task) { t.MaxAttempts = -1 }},
		{"max attempts over limit", func(t *Task) { t.MaxAttempts = MaxAllowedAttempts + 1 }},
		{"scope dotdot", func(t *Task) { t.Scope = []string{"../secret"} }},
		{"scope nested dotdot", func(t *Task) { t.Scope = []string{"a/../b"} }},
		{"scope dot", func(t *Task) { t.Scope = []string{"."} }},
		{"scope abs unix", func(t *Task) { t.Scope = []string{"/etc/passwd"} }},
		{"scope abs win", func(t *Task) { t.Scope = []string{"C:/Windows"} }},
		{"scope backslash", func(t *Task) { t.Scope = []string{`internal\app`} }},
		{"scope trailing slash", func(t *Task) { t.Scope = []string{"internal/"} }},
		{"scope empty entry", func(t *Task) { t.Scope = []string{""} }},
		{"scope duplicate", func(t *Task) { t.Scope = []string{"a/b", "a/b"} }},
		{"command empty", func(t *Task) { t.Verify = VerifySpec{Kind: VerifyKindCommand} }},
		{"command blank exe", func(t *Task) { t.Verify = VerifySpec{Kind: VerifyKindCommand, Command: []string{"  "}} }},
		{"command with gotest pkg", func(t *Task) {
			t.Verify = VerifySpec{Kind: VerifyKindCommand, Command: []string{"go", "test"}, Package: "example.org/p"}
		}},
		{"gotest missing pkg", func(t *Task) { t.Verify = VerifySpec{Kind: VerifyKindGoTest, Test: "TestA"} }},
		{"gotest missing test", func(t *Task) { t.Verify = VerifySpec{Kind: VerifyKindGoTest, Package: "example.org/p"} }},
		{"gotest with command", func(t *Task) {
			t.Verify = VerifySpec{Kind: VerifyKindGoTest, Package: "example.org/p", Test: "TestA", Command: []string{"go"}}
		}},
		{"unknown verify kind", func(t *Task) { t.Verify = VerifySpec{Kind: "shell", Command: []string{"echo"}} }},
	}

	for _, tc := range badTasks {
		t.Run(tc.name, func(t *testing.T) {
			cand := task
			tc.edit(&cand)
			if err := ValidateTask(cand, "wb-1", digest); err == nil {
				t.Fatalf("expected validation error for %s: %+v", tc.name, cand)
			}
		})
	}
}

func TestWorkbenchV4SixStageFullFlowWithReviewer(t *testing.T) {
	task := v4TaskFixture()
	r, err := NewWorkbench(task, "wb-1", digest)
	requireOK(t, err)

	if r.SchemaVersion != RunSchemaVersion || r.Stage != Intake || r.Gate != GateNone || r.MaxAttempts != 3 {
		t.Fatalf("unexpected initial v4 run: %+v", r)
	}

	// 非法转移：intake 不能直接 ConfirmPlan / BeginAttempt / ConfirmDelivery。
	unchanged(t, &r, func() error { return r.ConfirmPlan("") })
	unchanged(t, &r, func() error { _, err := r.BeginAttempt(a, "opencode-acp"); return err })
	unchanged(t, &r, func() error { return r.ConfirmDelivery(a) })

	// intake -> plan (confirm_plan)
	rev1, err := r.RecordPlan("agy-acp", "plan/rev-1.md")
	requireOK(t, err)
	if rev1.Revision != 1 || r.Stage != Plan || r.Gate != GateConfirmPlan {
		t.Fatalf("unexpected plan rev1 state: rev=%+v run=%+v", rev1, r)
	}

	// 退回方案并重规划（换 planner profile）
	unchanged(t, &r, func() error { return r.ReturnPlan("   ") })
	requireOK(t, r.ReturnPlan("split M2 contract more clearly"))
	if r.Stage != Plan || r.Gate != GateNone || r.PlanRevisions[0].Feedback != "split M2 contract more clearly" {
		t.Fatalf("unexpected state after ReturnPlan: %+v", r)
	}
	rev2, err := r.RecordPlan("codex-cli", "plan/rev-2.md")
	requireOK(t, err)
	if rev2.Revision != 2 || rev2.PlannerProfile != "codex-cli" || r.Gate != GateConfirmPlan {
		t.Fatalf("unexpected plan rev2 state: rev=%+v run=%+v", rev2, r)
	}

	// ConfirmPlan -> build
	requireOK(t, r.ConfirmPlan("approved rev 2"))
	if r.Stage != Build || r.Gate != GateNone || !r.PlanRevisions[1].Confirmed {
		t.Fatalf("unexpected state after ConfirmPlan: %+v", r)
	}

	// build -> verify -> review (approve, confirm_delivery) -> complete
	k1, err := r.BeginAttempt(a, "opencode-acp")
	requireOK(t, err)
	if r.Stage != Verify || r.Gate != GateNone || r.Attempts[0].BuilderProfile != "opencode-acp" {
		t.Fatalf("unexpected verify state: %+v", r)
	}
	requireOK(t, r.RecordVerification(Report{Key: k1, Outcome: "accepted", Evidence: "attempts/1/result.json"}))
	if r.Stage != Review || r.Gate != GateNone {
		t.Fatalf("expected Stage=Review when reviewer configured, got: %+v", r)
	}
	// Review 阶段不能跳过审查直接 ConfirmDelivery。
	unchanged(t, &r, func() error { return r.ConfirmDelivery(a) })

	rep := ReviewReport{
		Attempt:         1,
		Candidate:       a,
		ReviewerProfile: "codex-cli",
		Verdict:         "approve",
		Summary:         "clean and minimal diff",
		Artifact:        "attempts/1/review.json",
	}
	// 错误候选/轮次被拒。
	badRep := rep
	badRep.Candidate = b
	unchanged(t, &r, func() error { return r.RecordReview(badRep) })

	requireOK(t, r.RecordReview(rep))
	if r.Stage != Review || r.Gate != GateReviewDelivery {
		t.Fatalf("expected Review/GateReviewDelivery after approve, got: %+v", r)
	}

	unchanged(t, &r, func() error { return r.ConfirmDelivery(b) })
	requireOK(t, r.ConfirmDelivery(a))
	if r.Stage != Complete || r.Gate != GateNone {
		t.Fatalf("expected Complete, got: %+v", r)
	}
	unchanged(t, &r, func() error { return r.ConfirmDelivery(a) })
}

func TestWorkbenchV4SkipReviewerStraightToDelivery(t *testing.T) {
	task := v4TaskFixture()
	task.Roles.Reviewer = ""
	r := confirmedPlanWorkbench(t, task)

	k1, err := r.BeginAttempt(a, "opencode-acp")
	requireOK(t, err)
	requireOK(t, r.RecordVerification(Report{Key: k1, Outcome: "accepted", Evidence: "attempts/1/result.json"}))

	// 未配置 reviewer 时应跳过 review 直通 verify / review_delivery。
	if r.Stage != Verify || r.Gate != GateReviewDelivery {
		t.Fatalf("expected Verify/GateReviewDelivery when reviewer skipped, got: %+v", r)
	}
	requireOK(t, r.ConfirmDelivery(a))
	if r.Stage != Complete || r.Gate != GateNone {
		t.Fatalf("expected Complete, got: %+v", r)
	}
}

func TestWorkbenchV4HandoffAcrossAttemptsAndMaxAttempts(t *testing.T) {
	task := v4TaskFixture()
	task.MaxAttempts = 3
	r := confirmedPlanWorkbench(t, task)

	// 第 1 轮：opencode-acp 验收失败（command_failed）-> build / review_rejection
	k1, err := r.BeginAttempt(a, "opencode-acp")
	requireOK(t, err)
	requireOK(t, r.RecordVerification(Report{Key: k1, Outcome: "rejected", Reason: "command_failed", Evidence: "attempts/1/result.json"}))
	if r.Stage != Build || r.Gate != GateReviewRejection || r.StopReason != "" {
		t.Fatalf("expected Build/GateReviewRejection after round 1 reject, got: %+v", r)
	}

	// 不能重复提交旧候选 a。
	unchanged(t, &r, func() error { _, err := r.BeginAttempt(a, "codex-cli"); return err })

	// 第 2 轮：显式换手给 codex-cli -> verify 通过 -> review 打回 -> build / review_rejection
	k2, err := r.BeginAttempt(b, "codex-cli")
	requireOK(t, err)
	if r.Attempts[1].BuilderProfile != "codex-cli" {
		t.Fatalf("expected builder switch recorded, got: %+v", r.Attempts[1])
	}
	requireOK(t, r.RecordVerification(Report{Key: k2, Outcome: "accepted", Evidence: "attempts/2/result.json"}))
	requireOK(t, r.RecordReview(ReviewReport{
		Attempt:         2,
		Candidate:       b,
		ReviewerProfile: "agy-acp",
		Verdict:         "reject",
		Summary:         "missing boundary check",
		Issues:          []ReviewIssue{{Severity: "high", File: "a.go", Message: "handle nil"}},
	}))
	if r.Stage != Build || r.Gate != GateReviewRejection || r.StopReason != "" {
		t.Fatalf("expected Build/GateReviewRejection after review reject, got: %+v", r)
	}

	// 第 3 轮：换手给 agy-acp，仍被 review reject -> attempt_limit 停机。
	k3, err := r.BeginAttempt(c, "agy-acp")
	requireOK(t, err)
	requireOK(t, r.RecordVerification(Report{Key: k3, Outcome: "accepted", Evidence: "attempts/3/result.json"}))
	requireOK(t, r.RecordReview(ReviewReport{
		Attempt:         3,
		Candidate:       c,
		ReviewerProfile: "codex-cli",
		Verdict:         "reject",
		Summary:         "still missing check",
	}))
	if r.Stage != Build || r.Gate != GateNone || r.StopReason != "attempt_limit" {
		t.Fatalf("expected attempt_limit after 3 attempts, got: %+v", r)
	}
	// 超出上限后禁止第 4 轮。
	unchanged(t, &r, func() error { _, err := r.BeginAttempt(strings.Repeat("e", 40), "opencode-acp"); return err })

	// 核实每轮来源准确留痕。
	wantBuilders := []string{"opencode-acp", "codex-cli", "agy-acp"}
	for i, want := range wantBuilders {
		if r.Attempts[i].BuilderProfile != want {
			t.Fatalf("attempt %d builder = %q, want %q", i+1, r.Attempts[i].BuilderProfile, want)
		}
	}
}

func TestWorkbenchV4ReturnCandidateAndBlockedAndSetReviewer(t *testing.T) {
	task := v4TaskFixture()
	task.Roles.Reviewer = ""
	r := confirmedPlanWorkbench(t, task)

	// 支持在验证前动态覆盖 reviewer。
	requireOK(t, r.SetReviewer("codex-cli"))
	k1, err := r.BeginAttempt(a, "opencode-acp")
	requireOK(t, err)
	requireOK(t, r.RecordVerification(Report{Key: k1, Outcome: "accepted", Evidence: "attempts/1/result.json"}))
	if r.Stage != Review || r.Gate != GateNone {
		t.Fatalf("expected Stage=Review after SetReviewer, got: %+v", r)
	}
	requireOK(t, r.RecordReview(ReviewReport{
		Attempt:         1,
		Candidate:       a,
		ReviewerProfile: "codex-cli",
		Verdict:         "approve",
		Summary:         "ok",
	}))
	requireOK(t, r.ReturnCandidate(a, "need clearer error message", false))
	if r.Stage != Build || r.Gate != GateReviewRejection {
		t.Fatalf("expected Build/GateReviewRejection after return, got: %+v", r)
	}
	// 第 2 轮 blocked 应停在 Verify 且保留故障原因。
	k2, err := r.BeginAttempt(b, "opencode-acp")
	requireOK(t, err)
	requireOK(t, r.RecordVerification(Report{Key: k2, Outcome: "blocked", Reason: "idle_timeout", Evidence: "attempts/2/result.json"}))
	if r.Stage != Verify || r.Gate != GateNone || r.StopReason != "idle_timeout" {
		t.Fatalf("expected blocked idle_timeout, got: %+v", r)
	}
	unchanged(t, &r, func() error { return r.ConfirmDelivery(b) })
}

func TestWorkbenchDraftDeferredFreezeFlow(t *testing.T) {
	roles := RoleBindings{Planner: "claude-cli", Builder: "codex-cli", Reviewer: "claude-cli"}
	base := strings.Repeat("1", 40)

	// 草稿态允许空 brief，但必须有合法 runID、baseSHA 与角色。
	r, err := NewDraftWorkbench("run-draft-1", base, "", roles, 0)
	if err != nil {
		t.Fatalf("NewDraftWorkbench failed: %v", err)
	}
	if !r.Draft || r.Stage != Intake || r.SpecSHA256 != "" || r.MaxAttempts != DefaultMaxAttempts {
		t.Fatalf("unexpected draft initial state: %+v", r)
	}

	// 草稿态下禁止直接编码或无契约确认。
	unchanged(t, &r, func() error { _, err := r.BeginAttempt(a, "codex-cli"); return err })
	unchanged(t, &r, func() error { return r.ConfirmPlan("no freeze") })

	if _, err := r.RecordPlan("claude-cli", "plan/rev-1.md"); err != nil {
		t.Fatalf("RecordPlan on draft failed: %v", err)
	}
	if r.Stage != Plan || r.Gate != GateConfirmPlan || !r.Draft {
		t.Fatalf("expected draft in plan/confirm_plan: %+v", r)
	}
	requireOK(t, r.ReturnPlan("补全边界条件"))
	if _, err := r.RecordPlan("claude-cli", "plan/rev-2.md"); err != nil {
		t.Fatalf("RecordPlan rev-2 on draft failed: %v", err)
	}

	// 仍不可绕过 FreezeAndConfirmPlan。
	unchanged(t, &r, func() error { return r.ConfirmPlan("skip freeze") })

	// 冻结契约并推进到 build。
	task := v4TaskFixture()
	task.BaseSHA = base
	digest := strings.Repeat("a", 64)
	requireOK(t, r.FreezeAndConfirmPlan(task, digest, "approved"))
	if r.Draft || r.Stage != Build || r.Gate != GateNone || r.SpecSHA256 != digest || r.Brief != task.Brief {
		t.Fatalf("unexpected frozen run state: %+v", r)
	}

	// 冻结后禁止再次冻结，且可正常开始编码尝试。
	unchanged(t, &r, func() error { return r.FreezeAndConfirmPlan(task, digest, "again") })
	k, err := r.BeginAttempt(b, "codex-cli")
	requireOK(t, err)
	if k.SpecSHA256 != digest || k.Attempt != 1 {
		t.Fatalf("unexpected attempt key after freeze: %+v", k)
	}
}
