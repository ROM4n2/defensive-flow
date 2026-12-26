package main

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

func TestSmokeShellUntrackedZeroAndSelfTest(t *testing.T) {
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: t.TempDir()})
	snap := workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		SessionID:      "sess-smoke",
		StateVersion:   3,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	}
	sh := newSmokeShell(svc, snap)

	tt := ui.NewTester(sh.render, 1200, 800)
	defer tt.Close()

	if !tt.HasText("dfs-flow 工作台") {
		t.Fatalf("expected title text, got %v", tt.Texts())
	}
	if !tt.HasText("v3") {
		t.Fatalf("expected state version badge v3, got %v", tt.Texts())
	}

	tt.SetScale(1.5)
	tt.Advance(16 * time.Millisecond)
	tt.Frame()

	if untracked := tt.Untracked(); len(untracked) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", untracked)
	}
	if owned := tt.OwnedWrites(); len(owned) > 0 {
		t.Fatalf("unexpected owned writes: %v", owned)
	}

	var buf bytes.Buffer
	code := runSelfTest(sh, time.Now(), &buf)
	if code != 0 {
		t.Fatalf("runSelfTest exit=%d want 0, output=%s", code, buf.String())
	}
	var rep selfTestReport
	if err := json.Unmarshal(buf.Bytes(), &rep); err != nil {
		t.Fatalf("decode self-test report: %v\nraw=%s", err, buf.String())
	}
	if !rep.OK || len(rep.Untracked) != 0 || len(rep.OwnedWrites) != 0 {
		t.Fatalf("unexpected self-test report: %+v", rep)
	}
	if rep.StateVersion != 3 {
		t.Fatalf("report state_version=%d want 3", rep.StateVersion)
	}
}
