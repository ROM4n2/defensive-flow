package workflow

import (
	"encoding/json"
	"strings"
	"testing"
)

var base, a, b, digest = strings.Repeat("1", 40), strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("d", 64)

func taskFixture() Task {
	return Task{SchemaVersion: 1, Revision: "1", Brief: "sort", Acceptance: "empty", ADR: "adr", Plan: "plan", BaseSHA: base, SeedSHA: a, EditPath: "sort.go", Package: "example.org/sort", Test: "TestEmpty"}
}

func ready(t *testing.T) Run {
	t.Helper()
	task := taskFixture()
	r, e := NewTrial(task, "run", digest)
	requireOK(t, e)
	requireOK(t, r.Confirm())
	requireOK(t, r.RecordPlan(task.ADR, task.Plan))
	return r
}

func snapshot(t *testing.T, r Run) string {
	data, e := json.Marshal(r)
	requireOK(t, e)
	return string(data)
}

func unchanged(t *testing.T, r *Run, f func() error) {
	t.Helper()
	before := snapshot(t, *r)
	if f() == nil || snapshot(t, *r) != before {
		t.Fatalf("未拒绝或状态被修改: %+v", r)
	}
}

func second(t *testing.T) (Run, Report) {
	t.Helper()
	r := ready(t)
	submit := func() error { _, e := r.BeginAttempt(a, "seed"); return e }
	unchanged(t, &r, func() error { return r.Submit(a) })
	k, e := r.BeginAttempt(a, "seed")
	requireOK(t, e)
	if k != (Key{"run", digest, 1, a}) {
		t.Fatal(k)
	}
	report := Report{k, "rejected", "test_failed", "attempts/1/result.json"}
	requireOK(t, r.ApplyReport(report))
	unchanged(t, &r, submit)
	unchanged(t, &r, func() error { _, e := r.BeginAttempt(a, "codex"); return e })
	k, e = r.BeginAttempt(b, "codex")
	requireOK(t, e)
	if k != (Key{"run", digest, 2, b}) {
		t.Fatal(k)
	}
	unchanged(t, &r, func() error { return r.ApplyReport(report) })
	return r, Report{k, "accepted", "", "attempts/2/result.json"}
}

func TestTrialBoundReport(t *testing.T) {
	r, p := second(t)
	unchanged(t, &r, func() error { return r.Verdict(b, true, p.Evidence) })
	for _, k := range []Key{{"other", digest, 2, b}, {"run", strings.Repeat("e", 64), 2, b}, {"run", digest, 1, b}, {"run", digest, 2, a}} {
		q := p
		q.Key = k
		unchanged(t, &r, func() error { return r.ApplyReport(q) })
	}
	for _, q := range []Report{{p.Key, "accepted", "", "attempts/1/result.json"}, {p.Key, "unknown", "", p.Evidence}, {p.Key, "rejected", "timeout", p.Evidence}} {
		unchanged(t, &r, func() error { return r.ApplyReport(q) })
	}
	copyRun := r
	before := snapshot(t, r)
	requireOK(t, copyRun.ApplyReport(p))
	if snapshot(t, r) != before {
		t.Fatal("副本污染原状态")
	}
	requireOK(t, r.ApplyReport(p))
	if r.Stage != Complete || r.StopReason != "" || *r.Attempts[1].Report != p || r.Events[5].Candidate != b {
		t.Fatal(r)
	}
	unchanged(t, &r, func() error { return r.ApplyReport(p) })
}

func TestTrialStops(t *testing.T) {
	for _, blocked := range []bool{false, true} {
		r, p := second(t)
		p.Outcome, p.Reason = "rejected", "test_failed"
		stage, reason, n := Build, "attempt_limit", 6
		if blocked {
			p.Outcome, p.Reason = "blocked", "timeout"
			stage, reason, n = Verify, "timeout", 5
		}
		requireOK(t, r.ApplyReport(p))
		if r.Stage != stage || r.StopReason != reason || len(r.Events) != n || *r.Attempts[1].Report != p {
			t.Fatal(r)
		}
		unchanged(t, &r, func() error { return r.ApplyReport(p) })
		unchanged(t, &r, func() error { _, e := r.BeginAttempt(strings.Repeat("c", 40), "codex"); return e })
	}
}

func TestTrialTaskAndSource(t *testing.T) {
	task := taskFixture()
	if _, e := NewTrial(task, "run", digest[:63]); e == nil {
		t.Fatal("短摘要")
	}
	task.SeedSHA = ""
	r, e := NewTrial(task, "run", digest)
	requireOK(t, e)
	requireOK(t, r.Confirm())
	unchanged(t, &r, func() error { return r.RecordPlan("other", task.Plan) })
	requireOK(t, r.RecordPlan(task.ADR, task.Plan))
	for _, sha := range []string{base, "main", a[:39], strings.Repeat("z", 40)} {
		unchanged(t, &r, func() error { _, e := r.BeginAttempt(sha, "codex"); return e })
	}
	unchanged(t, &r, func() error { _, e := r.BeginAttempt(a, "seed"); return e })
	_, e = r.BeginAttempt(a, "codex")
	requireOK(t, e)
	requireOK(t, r.Stop("git"))
	unchanged(t, &r, func() error { return r.Stop("executor") })
	unchanged(t, &r, func() error {
		return r.ApplyReport(Report{r.Attempts[0].Key, "accepted", "", "attempts/1/result.json"})
	})
}

func TestTrialSnapshotReadOnly(t *testing.T) {
	r, e := NewTrial(taskFixture(), "run", digest)
	requireOK(t, e)
	var loaded Run
	requireOK(t, json.Unmarshal([]byte(snapshot(t, r)), &loaded))
	unchanged(t, &loaded, loaded.Confirm)
}

func TestClaudeSource(t *testing.T) {
	r := ready(t)
	k, e := r.BeginAttempt(a, "seed")
	requireOK(t, e)
	requireOK(t, r.ApplyReport(Report{k, "rejected", "test_failed", "attempts/1/result.json"}))
	unchanged(t, &r, func() error { _, e := r.BeginAttempt(b, "other"); return e })
	_, e = r.BeginAttempt(b, "claude")
	requireOK(t, e)
	q := taskFixture()
	q.SeedSHA = ""
	r, e = NewTrial(q, "run", digest)
	requireOK(t, e)
	requireOK(t, r.Confirm())
	requireOK(t, r.RecordPlan(q.ADR, q.Plan))
	k, e = r.BeginAttempt(a, "claude")
	requireOK(t, e)
	requireOK(t, r.ApplyReport(Report{k, "rejected", "test_failed", "attempts/1/result.json"}))
	unchanged(t, &r, func() error { _, e := r.BeginAttempt(b, "codex"); return e })
}
