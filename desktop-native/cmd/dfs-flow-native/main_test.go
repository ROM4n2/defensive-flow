package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
	"github.com/egoist/mygo/ui"
)

type errWriter struct{}

func (errWriter) Write([]byte) (int, error) {
	return 0, errors.New("broken pipe")
}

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
	t.Cleanup(sh.close)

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

	var buf, errBuf bytes.Buffer
	code := runSelfTest(sh, time.Now(), &buf, &errBuf)
	if code != 0 {
		t.Fatalf("runSelfTest exit=%d want 0, output=%s stderr=%s", code, buf.String(), errBuf.String())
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

func TestRunSelfTestCleansTempDir(t *testing.T) {
	isolatedTmp := t.TempDir()
	t.Setenv("TMP", isolatedTmp)
	t.Setenv("TEMP", isolatedTmp)
	t.Setenv("TMPDIR", isolatedTmp)

	var stdout, stderr bytes.Buffer
	code := run([]string{"--self-test"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run(--self-test) exit=%d want 0, stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	var rep selfTestReport
	if err := json.Unmarshal(stdout.Bytes(), &rep); err != nil {
		t.Fatalf("decode self-test report: %v\nraw=%s", err, stdout.String())
	}
	if !rep.OK || len(rep.Untracked) != 0 || len(rep.OwnedWrites) != 0 {
		t.Fatalf("unexpected self-test report: %+v", rep)
	}
	entries, err := os.ReadDir(isolatedTmp)
	if err != nil {
		t.Fatalf("read isolated temp dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected isolated temp dir empty after --self-test, leaked: %v", entries)
	}
}

func TestRunSelfTestWriteErrorReturnsNonZero(t *testing.T) {
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: t.TempDir()})
	sh := newSmokeShell(svc, workflow.SessionSnapshot{
		SchemaVersion:  workflow.SnapshotSchemaVersion,
		MainPhase:      workflow.PhaseIdle,
		Tributaries:    []workflow.TributarySnapshot{},
		PendingActions: []workflow.PendingAction{},
	})
	t.Cleanup(sh.close)

	var errBuf bytes.Buffer
	code := runSelfTest(sh, time.Now(), errWriter{}, &errBuf)
	if code != 1 {
		t.Fatalf("runSelfTest write error exit=%d want 1", code)
	}
	if !strings.Contains(errBuf.String(), "encode self-test report failed") {
		t.Fatalf("expected encode error on stderr, got %q", errBuf.String())
	}
}
