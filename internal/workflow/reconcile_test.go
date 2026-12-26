package workflow_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

type goldenDeltaVector struct {
	Name                     string                   `json:"name"`
	Description              string                   `json:"description"`
	Current                  workflow.SessionSnapshot `json:"current"`
	Event                    workflow.StateDeltaEvent `json:"event"`
	WantAction               workflow.DeltaAction     `json:"want_action"`
	WantNeedsResync          bool                     `json:"want_needs_resync"`
	WantStateVersion         uint64                   `json:"want_state_version"`
	WantStaleDropped         bool                     `json:"want_stale_dropped"`
	WantInvalidatedActions   int                      `json:"want_invalidated_actions"`
	WantPendingCount         int                      `json:"want_pending_count"`
	WantPendingActionIDs     []string                 `json:"want_pending_action_ids"`
	WantExecutorExited       bool                     `json:"want_executor_exited"`
	CheckAcceptanceNotPassed bool                     `json:"check_acceptance_not_passed"`
	WantLastLifecycleAttempt string                   `json:"want_last_lifecycle_attempt"`
}

func TestGoldenStateDeltaVectors(t *testing.T) {
	path := filepath.Join("testdata", "golden_state_deltas.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var vecs []goldenDeltaVector
	if err := json.Unmarshal(data, &vecs); err != nil {
		t.Fatalf("unmarshal %s: %v", path, err)
	}
	if len(vecs) == 0 {
		t.Fatal("golden_state_deltas.json must not be empty")
	}

	for _, v := range vecs {
		t.Run(v.Name, func(t *testing.T) {
			beforeJSON, err := json.Marshal(v.Current)
			if err != nil {
				t.Fatal(err)
			}
			out := workflow.ApplyStateDelta(v.Current, v.Event)
			afterInputJSON, err := json.Marshal(v.Current)
			if err != nil {
				t.Fatal(err)
			}
			if string(beforeJSON) != string(afterInputJSON) {
				t.Fatalf("ApplyStateDelta mutated input snapshot")
			}
			if out.Action != v.WantAction {
				t.Fatalf("action=%q want %q", out.Action, v.WantAction)
			}
			if out.NeedsResync != v.WantNeedsResync {
				t.Fatalf("needsResync=%v want %v", out.NeedsResync, v.WantNeedsResync)
			}
			if out.Snapshot.StateVersion != v.WantStateVersion {
				t.Fatalf("state_version=%d want %d", out.Snapshot.StateVersion, v.WantStateVersion)
			}
			if out.StaleAttemptDropped != v.WantStaleDropped {
				t.Fatalf("staleAttemptDropped=%v want %v", out.StaleAttemptDropped, v.WantStaleDropped)
			}
			if out.InvalidatedActions != v.WantInvalidatedActions {
				t.Fatalf("invalidatedActions=%d want %d", out.InvalidatedActions, v.WantInvalidatedActions)
			}
			if len(out.Snapshot.PendingActions) != v.WantPendingCount {
				t.Fatalf("pending_actions=%d want %d (%+v)", len(out.Snapshot.PendingActions), v.WantPendingCount, out.Snapshot.PendingActions)
			}
			if v.WantPendingActionIDs == nil {
				t.Fatalf("golden vector %q must declare want_pending_action_ids", v.Name)
			}
			gotIDs := make([]string, len(out.Snapshot.PendingActions))
			for i, pa := range out.Snapshot.PendingActions {
				gotIDs[i] = pa.ActionID
			}
			if !slices.Equal(gotIDs, v.WantPendingActionIDs) {
				t.Fatalf("pending_action_ids=%v want %v", gotIDs, v.WantPendingActionIDs)
			}
			if v.WantExecutorExited {
				var found bool
				for _, tr := range out.Snapshot.Tributaries {
					if tr.TributaryID == v.Event.TributaryID && tr.ExecutorExited {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected tributary %q executor_exited=true", v.Event.TributaryID)
				}
			}
			if v.CheckAcceptanceNotPassed {
				var found bool
				for _, tr := range out.Snapshot.Tributaries {
					if tr.TributaryID != v.Event.TributaryID {
						continue
					}
					found = true
					if tr.Acceptance == nil {
						t.Fatalf("expected tributary %q acceptance summary preserved", v.Event.TributaryID)
					}
					if tr.Acceptance.AllRequiredPassed || tr.Acceptance.GateEligible {
						t.Fatalf("exited lifecycle must never mark acceptance passed/gate_eligible: %+v", tr.Acceptance)
					}
				}
				if !found {
					t.Fatalf("expected tributary %q present for acceptance check", v.Event.TributaryID)
				}
			}
			if v.WantLastLifecycleAttempt != "" {
				var found bool
				for _, tr := range out.Snapshot.Tributaries {
					if tr.TributaryID == v.Event.TributaryID && tr.LastLifecycle != nil {
						found = true
						if tr.LastLifecycle.AttemptID != v.WantLastLifecycleAttempt {
							t.Fatalf("last_lifecycle.attempt_id=%q want %q", tr.LastLifecycle.AttemptID, v.WantLastLifecycleAttempt)
						}
					}
				}
				if !found {
					t.Fatalf("expected tributary %q last_lifecycle populated", v.Event.TributaryID)
				}
			}
		})
	}
}

func TestStateDeltaPendingActionsJSONRoundTrip(t *testing.T) {
	ts := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	cur := workflow.SessionSnapshot{
		SchemaVersion: workflow.SnapshotSchemaVersion,
		SessionID:     "sess-json",
		StateVersion:  4,
		GeneratedAt:   ts,
		MainPhase:     workflow.PhaseIdle,
		Tributaries:   []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{
			{ActionID: "manual:t1:c1", Kind: workflow.PendingManualCriterion, TributaryID: "t1", Title: "c1"},
		},
	}

	// nil 指针在 JSON 中省略 pending_actions，往返后保留本地待办。
	evOmit := workflow.StateDeltaEvent{
		SessionID:    "sess-json",
		StateVersion: 5,
		Kind:         workflow.StateDeltaLifecycle,
		Timestamp:    ts,
	}
	omitRaw, err := json.Marshal(evOmit)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(omitRaw), `"pending_actions"`) {
		t.Fatalf("nil PendingActions must be omitted from JSON, got %s", omitRaw)
	}
	var evOmitRT workflow.StateDeltaEvent
	if err := json.Unmarshal(omitRaw, &evOmitRT); err != nil {
		t.Fatal(err)
	}
	outOmit := workflow.ApplyStateDelta(cur, evOmitRT)
	if outOmit.Action != workflow.DeltaApply || len(outOmit.Snapshot.PendingActions) != 1 {
		t.Fatalf("omitted pending_actions must keep local pending actions: %+v", outOmit)
	}

	// PendingActionsDelta([]PendingAction{}) 必须显式输出 "pending_actions":[] 并清空待办。
	evClear := workflow.StateDeltaEvent{
		SessionID:      "sess-json",
		StateVersion:   5,
		Kind:           workflow.StateDeltaTributaryChanged,
		PendingActions: workflow.PendingActionsDelta([]workflow.PendingAction{}),
		Timestamp:      ts,
	}
	clearRaw, err := json.Marshal(evClear)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(clearRaw), `"pending_actions":[]`) {
		t.Fatalf("empty PendingActionsDelta must serialize explicit empty array, got %s", clearRaw)
	}
	var evClearRT workflow.StateDeltaEvent
	if err := json.Unmarshal(clearRaw, &evClearRT); err != nil {
		t.Fatal(err)
	}
	outClear := workflow.ApplyStateDelta(cur, evClearRT)
	if outClear.Action != workflow.DeltaApply || outClear.Snapshot.PendingActions == nil || len(outClear.Snapshot.PendingActions) != 0 {
		t.Fatalf("explicit empty pending_actions must clear to non-nil empty slice: %+v", outClear)
	}

	// PendingActionsDelta(nil) 同样显式指向非 nil 空切片，输出 "pending_actions":[]。
	nilSlicePtr := workflow.PendingActionsDelta(nil)
	if nilSlicePtr == nil || *nilSlicePtr == nil || len(*nilSlicePtr) != 0 {
		t.Fatalf("PendingActionsDelta(nil) must return pointer to non-nil empty slice, got %+v", nilSlicePtr)
	}

	// 绕过 PendingActionsDelta 直接传入 &rawNil 时，内存态与 JSON "pending_actions":null 语义一致（均保留本地待办）。
	var rawNil []workflow.PendingAction
	evRawNil := workflow.StateDeltaEvent{
		SessionID:      "sess-json",
		StateVersion:   5,
		Kind:           workflow.StateDeltaPendingChanged,
		PendingActions: &rawNil,
		Timestamp:      ts,
	}
	outRawNilMem := workflow.ApplyStateDelta(cur, evRawNil)
	if outRawNilMem.Action != workflow.DeltaApply || len(outRawNilMem.Snapshot.PendingActions) != 1 {
		t.Fatalf("in-memory pointer to nil slice must keep local pending actions: %+v", outRawNilMem)
	}
	rawNilJSON, err := json.Marshal(evRawNil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawNilJSON), `"pending_actions":null`) {
		t.Fatalf("pointer to nil slice must serialize as null, got %s", rawNilJSON)
	}
	var evRawNilRT workflow.StateDeltaEvent
	if err := json.Unmarshal(rawNilJSON, &evRawNilRT); err != nil {
		t.Fatal(err)
	}
	outRawNilRT := workflow.ApplyStateDelta(cur, evRawNilRT)
	if outRawNilRT.Action != workflow.DeltaApply || len(outRawNilRT.Snapshot.PendingActions) != 1 {
		t.Fatalf("JSON null pending_actions must keep local pending actions: %+v", outRawNilRT)
	}
}
