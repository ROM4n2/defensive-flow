package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

var base, a, b, digest = strings.Repeat("1", 40), strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("d", 64)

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
		t.Fatalf("未拒绝或状态被修改: %+v", r)
	}
}

func workbenchTaskFixture() Task {
	return Task{
		SchemaVersion: 1,
		Revision:      "1",
		Brief:         "sort",
		Acceptance:    "empty",
		ADR:           "adr",
		Plan:          "plan",
		BaseSHA:       base,
		EditPath:      "sort.go",
		Package:       "example.org/sort",
		Test:          "TestEmpty",
	}
}

func confirmedWorkbench(t *testing.T, builder string) Run {
	t.Helper()
	r, err := NewWorkbench(workbenchTaskFixture(), "wb-1", digest, builder)
	requireOK(t, err)
	requireOK(t, r.ConfirmTask())
	return r
}

func TestWorkbenchInitAndBuilderValidation(t *testing.T) {
	task := workbenchTaskFixture()
	for _, badBuilder := range []string{"", "seed", "CLAUDE", "bad name", "../x"} {
		if _, err := NewWorkbench(task, "wb-1", digest, badBuilder); err == nil {
			t.Fatalf("expected invalid builder %q to fail", badBuilder)
		}
	}
	if _, err := NewWorkbench(task, "wb-1", digest[:63], "codex"); err == nil {
		t.Fatal("expected short digest to fail")
	}

	// 允许规范自定义执行器标识（合法集合由上层 Registry 校验）。
	custom, err := NewWorkbench(task, "wb-custom", digest, "acp-agent_1")
	requireOK(t, err)
	if custom.Builder != "acp-agent_1" {
		t.Fatalf("unexpected custom builder: %+v", custom)
	}

	r, err := NewWorkbench(task, "wb-1", digest, "claude")
	requireOK(t, err)
	if r.SchemaVersion != 3 || r.Mode != "workbench" || r.Stage != Intake || r.Gate != GateConfirmTask || r.Builder != "claude" {
		t.Fatalf("unexpected initial workbench run: %+v", r)
	}

	// 反序列化快照未经过 NewWorkbench 绑定 task，不能推进。
	var loaded Run
	requireOK(t, json.Unmarshal([]byte(snapshot(t, r)), &loaded))
	unchanged(t, &loaded, loaded.ConfirmTask)
}

func TestWorkbenchConfirmAndReturnTask(t *testing.T) {
	r, err := NewWorkbench(workbenchTaskFixture(), "wb-1", digest, "codex")
	requireOK(t, err)

	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(a, "codex"); return err })

	// ReturnTask 空原因报错且不修改状态。
	unchanged(t, &r, func() error { return r.ReturnTask("   ") })

	// 非空原因退回任务：记录 lead/returned 并停机。
	ret := r
	requireOK(t, ret.ReturnTask("需要补充边界条件"))
	if ret.Stage != Intake || ret.Gate != GateNone || ret.StopReason != "user_returned" {
		t.Fatalf("unexpected returned task state: %+v", ret)
	}
	if len(ret.Events) != 1 || ret.Events[0] != (Event{Role: "lead", Decision: "returned", Evidence: "需要补充边界条件"}) {
		t.Fatalf("unexpected return task events: %+v", ret.Events)
	}
	unchanged(t, &ret, ret.ConfirmTask)

	// ConfirmTask 推进 intake -> plan -> build 并清空 gate。
	requireOK(t, r.ConfirmTask())
	if r.Stage != Build || r.Gate != GateNone || r.ADR != "adr" || r.Plan != "plan" {
		t.Fatalf("unexpected confirmed task state: %+v", r)
	}
	if len(r.Events) != 2 || r.Events[0].Decision != "confirmed" || r.Events[1].Decision != "planned" {
		t.Fatalf("unexpected confirmed events: %+v", r.Events)
	}
	unchanged(t, &r, r.ConfirmTask)
	unchanged(t, &r, func() error { return r.ReturnTask("too late") })
}

func TestWorkbenchAcceptedWaitsForConfirmDelivery(t *testing.T) {
	r := confirmedWorkbench(t, "codex")
	k, err := r.BeginWorkbenchAttempt(a, "codex")
	requireOK(t, err)
	if r.Stage != Verify || r.Gate != GateNone {
		t.Fatalf("unexpected verify state: %+v", r)
	}

	report := Report{Key: k, Outcome: "accepted", Reason: "", Evidence: "attempts/1/result.json"}
	// 副本试算不应污染原运行切片。
	copyRun := r
	before := snapshot(t, r)
	requireOK(t, copyRun.ApplyWorkbenchReport(report))
	if snapshot(t, r) != before {
		t.Fatal("副本污染原状态")
	}
	requireOK(t, r.ApplyWorkbenchReport(report))

	// 必须停在 verify 且 gate=review_delivery，不自动进入 complete。
	if r.Stage != Verify || r.Gate != GateReviewDelivery || r.StopReason != "" {
		t.Fatalf("expected review_delivery gate, got: %+v", r)
	}

	// 旧/错误/空候选 SHA 被拒绝且不改状态。
	unchanged(t, &r, func() error { return r.ConfirmDelivery("") })
	unchanged(t, &r, func() error { return r.ConfirmDelivery(b) })

	// 匹配候选推进到 complete 并清空 gate。
	requireOK(t, r.ConfirmDelivery(a))
	if r.Stage != Complete || r.Gate != GateNone || r.StopReason != "" {
		t.Fatalf("unexpected complete state: %+v", r)
	}
	unchanged(t, &r, func() error { return r.ConfirmDelivery(a) })
	unchanged(t, &r, func() error { return r.ReturnCandidate(a, "late", true) })
}

func TestWorkbenchReturnCandidateFromDelivery(t *testing.T) {
	// 第 1 轮验收通过后，人工退回：stopAfter=false 回退 build (gate=review_rejection)。
	r := confirmedWorkbench(t, "claude")
	k1, err := r.BeginWorkbenchAttempt(a, "claude")
	requireOK(t, err)
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k1, Outcome: "accepted", Evidence: "attempts/1/result.json"}))

	// 校验候选 SHA 与非空原因。
	unchanged(t, &r, func() error { return r.ReturnCandidate("", "fix edge", false) })
	unchanged(t, &r, func() error { return r.ReturnCandidate(b, "fix edge", false) })
	unchanged(t, &r, func() error { return r.ReturnCandidate(a, "   ", false) })

	// 分支测试 stopAfter=true 直接停机 user_returned。
	stopped := r
	requireOK(t, stopped.ReturnCandidate(a, "放弃本方案", true))
	if stopped.Stage != Build || stopped.Gate != GateNone || stopped.StopReason != "user_returned" {
		t.Fatalf("expected immediate user_returned stop, got: %+v", stopped)
	}
	unchanged(t, &stopped, func() error { _, err := stopped.BeginWorkbenchAttempt(b, "claude"); return err })

	// 正常第 1 轮退回后继续第 2 轮。
	requireOK(t, r.ReturnCandidate(a, "错误消息不够清晰", false))
	if r.Stage != Build || r.Gate != GateReviewRejection || r.StopReason != "" {
		t.Fatalf("expected build + review_rejection, got: %+v", r)
	}
	lastEv := r.Events[len(r.Events)-1]
	if lastEv != (Event{Role: "human", Decision: "returned", Candidate: a, Evidence: "错误消息不够清晰"}) {
		t.Fatalf("unexpected human/returned event: %+v", lastEv)
	}

	// 不能重复提交已退回的第 1 轮候选，也不能切换 Builder。
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(a, "claude"); return err })
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(b, "codex"); return err })

	// 第 2 轮提交新候选并通过验收，此时即使 stopAfter=false 退回也会直接 user_returned（已达轮次上限）。
	k2, err := r.BeginWorkbenchAttempt(b, "claude")
	requireOK(t, err)
	if r.Gate != GateNone {
		t.Fatalf("expected gate cleared on round 2 submit, got: %+v", r)
	}
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k2, Outcome: "accepted", Evidence: "attempts/2/result.json"}))

	// 旧候选 a 无法确认或退回第 2 轮候选 b。
	unchanged(t, &r, func() error { return r.ConfirmDelivery(a) })
	unchanged(t, &r, func() error { return r.ReturnCandidate(a, "stale", false) })

	// 第 2 轮退回（即使 stopAfter=false）触发 user_returned 停机。
	requireOK(t, r.ReturnCandidate(b, "仍需人工重做", false))
	if r.Stage != Build || r.Gate != GateNone || r.StopReason != "user_returned" {
		t.Fatalf("expected round 2 return to stop user_returned, got: %+v", r)
	}
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(strings.Repeat("c", 40), "claude"); return err })
}

func TestWorkbenchRejectedBlockedAndCancelled(t *testing.T) {
	// 第 1 轮 test_failed -> build (review_rejection)；从 review_rejection 选择停止退回 -> user_returned。
	r := confirmedWorkbench(t, "codex")
	k1, err := r.BeginWorkbenchAttempt(a, "codex")
	requireOK(t, err)
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k1, Outcome: "rejected", Reason: "test_failed", Evidence: "attempts/1/result.json"}))
	if r.Stage != Build || r.Gate != GateReviewRejection || r.StopReason != "" {
		t.Fatalf("expected build + review_rejection after round 1 reject, got: %+v", r)
	}

	stopAtReject := r
	unchanged(t, &stopAtReject, func() error { return stopAtReject.ReturnCandidate(a, "stop", false) })
	requireOK(t, stopAtReject.ReturnCandidate(a, "第 1 轮失败后人选择停止", true))
	if stopAtReject.StopReason != "user_returned" || stopAtReject.Gate != GateNone {
		t.Fatalf("expected user_returned from review_rejection, got: %+v", stopAtReject)
	}

	// 第 2 轮仍 rejected/test_failed -> attempt_limit 停机。
	k2, err := r.BeginWorkbenchAttempt(b, "codex")
	requireOK(t, err)
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k2, Outcome: "rejected", Reason: "test_failed", Evidence: "attempts/2/result.json"}))
	if r.Stage != Build || r.Gate != GateNone || r.StopReason != "attempt_limit" {
		t.Fatalf("expected attempt_limit after round 2 reject, got: %+v", r)
	}
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(strings.Repeat("c", 40), "codex"); return err })

	// blocked 与 StopWorkbench("cancelled") 原地停机并拒绝后续推进。
	for _, reason := range []string{"timeout", "idle_timeout", "ceiling_timeout"} {
		rBlocked := confirmedWorkbench(t, "codex")
		kb, err := rBlocked.BeginWorkbenchAttempt(a, "codex")
		requireOK(t, err)
		unchanged(t, &rBlocked, func() error {
			return rBlocked.ApplyWorkbenchReport(Report{Key: kb, Outcome: "blocked", Reason: "cancelled", Evidence: "attempts/1/result.json"})
		})
		requireOK(t, rBlocked.ApplyWorkbenchReport(Report{Key: kb, Outcome: "blocked", Reason: reason, Evidence: "attempts/1/result.json"}))
		if rBlocked.Stage != Verify || rBlocked.Gate != GateNone || rBlocked.StopReason != reason {
			t.Fatalf("unexpected blocked state for %s: %+v", reason, rBlocked)
		}
		unchanged(t, &rBlocked, func() error { return rBlocked.ConfirmDelivery(a) })
	}

	rCancel := confirmedWorkbench(t, "claude")
	requireOK(t, rCancel.StopWorkbench("cancelled"))
	if rCancel.StopReason != "cancelled" || rCancel.Gate != GateNone {
		t.Fatalf("unexpected cancelled state: %+v", rCancel)
	}
	unchanged(t, &rCancel, func() error { return rCancel.StopWorkbench("git") })
	unchanged(t, &rCancel, func() error { _, err := rCancel.BeginWorkbenchAttempt(a, "claude"); return err })
}

func TestWorkbenchSeedSHAFirstRound(t *testing.T) {
	task := workbenchTaskFixture()
	task.SeedSHA = a
	r, err := NewWorkbench(task, "wb-seed", digest, "claude")
	requireOK(t, err)
	requireOK(t, r.ConfirmTask())

	// 第 1 轮配置了 SeedSHA 时必须以 seed 提交且 SHA 匹配。
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(a, "claude"); return err })
	unchanged(t, &r, func() error { _, err := r.BeginWorkbenchAttempt(b, "seed"); return err })

	k1, err := r.BeginWorkbenchAttempt(a, "seed")
	requireOK(t, err)
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k1, Outcome: "rejected", Reason: "test_failed", Evidence: "attempts/1/result.json"}))

	// 第 2 轮使用配置的 claude。
	k2, err := r.BeginWorkbenchAttempt(b, "claude")
	requireOK(t, err)
	requireOK(t, r.ApplyWorkbenchReport(Report{Key: k2, Outcome: "accepted", Evidence: "attempts/2/result.json"}))
	requireOK(t, r.ConfirmDelivery(b))
	if r.Stage != Complete {
		t.Fatalf("expected Complete, got %+v", r)
	}
}
