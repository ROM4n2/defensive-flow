package workflow

import (
	"encoding/json"
	"testing"
	"time"
)

func TestValidCompactionOutcome(t *testing.T) {
	for _, valid := range []CompactionOutcome{
		CompactionOutcomeCompleted,
		CompactionOutcomeUnsupported,
		CompactionOutcomeRefused,
		CompactionOutcomeCancelled,
		CompactionOutcomeUnverifiable,
	} {
		if !ValidCompactionOutcome(valid) {
			t.Fatalf("expected outcome %q valid", valid)
		}
	}
	for _, invalid := range []CompactionOutcome{"", "ok", "failed", "unknown"} {
		if ValidCompactionOutcome(invalid) {
			t.Fatalf("expected outcome %q invalid", invalid)
		}
	}
}

func TestCompactionJSONRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	ev := CompactionEvent{
		CompactionID: "cmp-1",
		Status:       "_vendor_pending",
		Summary:      "retained note",
		Error:        "",
		ObservedAt:   now,
		ClosedByHost: true,
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatalf("marshal event: %v", err)
	}
	var gotEv CompactionEvent
	if err := json.Unmarshal(raw, &gotEv); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	if gotEv.CompactionID != ev.CompactionID || gotEv.Status != "_vendor_pending" || !gotEv.ClosedByHost || !gotEv.ObservedAt.Equal(now) {
		t.Fatalf("unexpected event round-trip: %+v", gotEv)
	}

	res := CompactionResult{
		Outcome:                     CompactionOutcomeUnverifiable,
		LaneID:                      "trib-1",
		Reason:                      "worktree drifted",
		ProtocolStatus:              CompactionStatusInProgress,
		CompactionID:                "cmp-1",
		Summary:                     "summary",
		ProviderSessionID:           "sess-1",
		DeniedWrites:                2,
		WorktreeDrifted:             true,
		AuthoritativeStatePreserved: true,
	}
	rawRes, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	var gotRes CompactionResult
	if err := json.Unmarshal(rawRes, &gotRes); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if gotRes != res {
		t.Fatalf("result round-trip mismatch: got %+v want %+v", gotRes, res)
	}
}
