package workflow

import "testing"

func requireOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestRejectRepairAndReverify(t *testing.T) {
	run := NewDemo("write a sort function", "empty input works")
	requireOK(t, run.Confirm())
	requireOK(t, run.RecordPlan("use stable sort", "add tests before implementation"))
	requireOK(t, run.Submit("candidate-1"))
	requireOK(t, run.Verdict("candidate-1", false, "empty input fails"))
	if err := run.Submit("candidate-1"); err == nil {
		t.Fatal("rejected candidate was resubmitted")
	}
	requireOK(t, run.Submit("candidate-2"))
	if err := run.Verdict("candidate-1", true, "stale result"); err == nil {
		t.Fatal("accepted a stale verdict")
	}
	if run.Stage != Verify || len(run.Events) != 5 {
		t.Fatalf("stale verdict mutated run: %+v", run)
	}
	requireOK(t, run.Verdict("candidate-2", true, "empty input passes in the mock"))
	if run.Stage != Complete || run.Events[5].Candidate != "candidate-2" {
		t.Fatalf("unexpected final run: %+v", run)
	}
}

func TestCannotSkipStagesOrEvidence(t *testing.T) {
	run := NewDemo("brief", "criteria")
	if err := run.Submit("candidate-1"); err == nil || run.Stage != Intake {
		t.Fatal("builder skipped intake")
	}
	requireOK(t, run.Confirm())
	if err := run.RecordPlan("", "plan"); err == nil || run.Stage != Plan {
		t.Fatal("builder could start without an ADR")
	}
	requireOK(t, run.RecordPlan("ADR", "plan"))
	requireOK(t, run.Submit("candidate-1"))
	if err := run.Verdict("candidate-1", true, " "); err == nil || run.Stage != Verify {
		t.Fatal("accepted without evidence")
	}
}
