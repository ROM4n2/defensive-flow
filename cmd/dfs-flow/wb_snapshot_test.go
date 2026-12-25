package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
	"github.com/ROM4n2/defensive-flow/internal/workflow"
)

func makeCLISnapshotFixture(t *testing.T) (*app.Service, string, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	repo, _ := makeCLIRepo(t)
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: filepath.Join(base, "sessions")})
	created, err := svc.CreateSession(t.Context(), app.CreateSessionRequest{Repo: repo, ProfileID: "opencode-acp"})
	if err != nil {
		t.Fatal(err)
	}
	sessID := created.Session.ID
	tribID := "trib-snap01"
	tribDir := filepath.Join(base, "sessions", sessID, "tributaries", tribID)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rec := app.TributaryRecord{
		SchemaVersion:  app.TributarySchemaVersion,
		ID:             tribID,
		SessionID:      sessID,
		Title:          "cli snapshot fixture",
		Brief:          "brief",
		WorkerProfile:  "codex-cli",
		Status:         "completed",
		WorktreePath:   repo,
		WorktreeBranch: "refs/heads/dfs/wb-" + sessID + "-" + tribID,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	raw, _ := json.MarshalIndent(rec, "", "  ")
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return svc, sessID, tribID
}

func TestWBSnapshotAndCheckpointJSONEnvelope(t *testing.T) {
	svc, sessID, tribID := makeCLISnapshotFixture(t)

	// 1. wb snapshot --session ID --json (success)
	var out, errOut bytes.Buffer
	code := runCLIWithService([]string{"wb", "snapshot", "--session", sessID, "--json"}, &out, &errOut, svc)
	if code != 0 || errOut.Len() != 0 {
		t.Fatalf("wb snapshot failed: code=%d stderr=%q stdout=%q", code, errOut.String(), out.String())
	}
	var snapEnv app.Envelope[workflow.SessionSnapshot]
	if err := json.Unmarshal(out.Bytes(), &snapEnv); err != nil {
		t.Fatalf("invalid snapshot JSON envelope: %v\n%s", err, out.String())
	}
	if snapEnv.ProtocolVersion != app.ProtocolVersion || !snapEnv.OK || snapEnv.Command != "wb snapshot" || snapEnv.Data == nil {
		t.Fatalf("unexpected snapshot envelope: %+v", snapEnv)
	}
	if snapEnv.Data.SessionID != sessID || len(snapEnv.Data.Tributaries) != 1 || snapEnv.Data.Tributaries[0].TributaryID != tribID {
		t.Fatalf("unexpected snapshot payload: %+v", snapEnv.Data)
	}

	// 2. wb checkpoint --session ID --tributary TID --json (success)
	out.Reset()
	errOut.Reset()
	code = runCLIWithService([]string{"wb", "checkpoint", "--session", sessID, "--tributary", tribID, "--json"}, &out, &errOut, svc)
	if code != 0 || errOut.Len() != 0 {
		t.Fatalf("wb checkpoint failed: code=%d stderr=%q stdout=%q", code, errOut.String(), out.String())
	}
	var cpEnv app.Envelope[app.ReconcileTributaryResult]
	if err := json.Unmarshal(out.Bytes(), &cpEnv); err != nil {
		t.Fatalf("invalid checkpoint JSON envelope: %v\n%s", err, out.String())
	}
	if !cpEnv.OK || cpEnv.Command != "wb checkpoint" || cpEnv.Data == nil || cpEnv.Data.Observation.Disposition != workflow.RecoveryNone {
		t.Fatalf("unexpected checkpoint envelope: %+v", cpEnv)
	}

	// 3. Error path must emit single valid JSON envelope on stdout and empty stderr.
	out.Reset()
	errOut.Reset()
	code = runCLIWithService([]string{"wb", "snapshot", "--session", "bad/id", "--json"}, &out, &errOut, svc)
	if code == 0 || errOut.Len() != 0 {
		t.Fatalf("expected non-zero exit with empty stderr on error JSON path: code=%d stderr=%q stdout=%q", code, errOut.String(), out.String())
	}
	var errEnv app.Envelope[any]
	if err := json.Unmarshal(out.Bytes(), &errEnv); err != nil || errEnv.OK || errEnv.Error == nil {
		t.Fatalf("expected structured error envelope, got err=%v raw=%q", err, out.String())
	}

	// 4. Missing required flag on checkpoint --json
	out.Reset()
	errOut.Reset()
	code = runCLIWithService([]string{"wb", "checkpoint", "--session", sessID, "--json"}, &out, &errOut, svc)
	if code == 0 || errOut.Len() != 0 {
		t.Fatalf("expected non-zero exit with empty stderr: code=%d stderr=%q", code, errOut.String())
	}
	var errEnv2 app.Envelope[any]
	if err := json.Unmarshal(out.Bytes(), &errEnv2); err != nil || errEnv2.OK || errEnv2.Error == nil {
		t.Fatalf("expected structured error envelope, got err=%v raw=%q", err, out.String())
	}
}
