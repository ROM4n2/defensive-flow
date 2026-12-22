package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func makeAcceptanceCLIFixture(t *testing.T) (*app.Service, string, string, string, string) {
	t.Helper()
	base := t.TempDir()
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(base, "config"))
	t.Setenv("DFS_FLOW_RUNS_DIR", filepath.Join(base, "runs"))
	repo, headSHA := makeCLIRepo(t)
	sessionsDir := filepath.Join(base, "sessions")
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})
	created, err := svc.CreateSession(context.Background(), app.CreateSessionRequest{
		Repo:      repo,
		ProfileID: "opencode-acp",
	})
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	sessionID := created.Session.ID
	tribID := "trib-acc001"
	tribDir := filepath.Join(sessionsDir, sessionID, "tributaries", tribID)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rec := app.TributaryRecord{
		SchemaVersion:   app.TributarySchemaVersion,
		ID:              tribID,
		SessionID:       sessionID,
		Title:           "acceptance cli",
		Brief:           "fixture",
		WorkerProfile:   "codex-cli",
		Status:          "completed",
		BaseSHA:         headSHA,
		LatestCommitSHA: headSHA,
		WorktreePath:    repo,
		WorktreeBranch:  "dfs-flow/acc-cli",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
	return svc, repo, headSHA, sessionID, tribID
}

func writeAcceptanceSpecFile(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "acceptance-spec.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func decodeSingleEnvelope[T any](t *testing.T, raw []byte) app.Envelope[T] {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	var env app.Envelope[T]
	if err := dec.Decode(&env); err != nil {
		t.Fatalf("decode envelope failed: %v raw=%s", err, string(raw))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		t.Fatalf("expected a single JSON envelope on stdout, got extra=%v raw=%s", err, string(raw))
	}
	return env
}

func TestWBAcceptanceEnvelopeAndHumanOutput(t *testing.T) {
	svc, _, headSHA, sessionID, tribID := makeAcceptanceCLIFixture(t)
	specPath := writeAcceptanceSpecFile(t, t.TempDir(), `{
  "criteria": [
    {"id": "head", "title": "HEAD readable", "required": true, "kind": "command", "command": ["git", "rev-parse", "HEAD"]},
    {"id": "readme", "title": "a.txt exists", "required": true, "kind": "artifact", "artifact_path": "a.txt"},
    {"id": "manual-ok", "title": "Manual check", "required": true, "kind": "manual"}
  ]
}`)

	var out bytes.Buffer
	if err := executeWithService([]string{
		"wb", "acceptance", "confirm",
		"--session", sessionID, "--tributary", tribID, "--spec", specPath, "--json",
	}, &out, svc); err != nil {
		t.Fatalf("wb acceptance confirm failed: %v", err)
	}
	confirmEnv := decodeSingleEnvelope[app.AcceptanceView](t, out.Bytes())
	if !confirmEnv.OK || confirmEnv.Data == nil || !confirmEnv.Data.HasSpec || confirmEnv.Data.SpecVersion != 1 || confirmEnv.Data.Spec == nil || len(confirmEnv.Data.Spec.Criteria) != 3 {
		t.Fatalf("unexpected confirm envelope: %s", out.String())
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "acceptance", "verify", "--session", sessionID, "--tributary", tribID, "--json",
	}, &out, svc); err != nil {
		t.Fatalf("wb acceptance verify failed: %v", err)
	}
	verifyEnv := decodeSingleEnvelope[app.AcceptanceView](t, out.Bytes())
	if !verifyEnv.OK || verifyEnv.Data == nil || verifyEnv.Data.Table == nil || verifyEnv.Data.HasEvidence != true {
		t.Fatalf("unexpected verify envelope: %s", out.String())
	}
	if verifyEnv.Data.Counts.Passed != 2 || verifyEnv.Data.Counts.PendingManual != 1 || verifyEnv.Data.AllRequiredPassed {
		t.Fatalf("expected 2 passed + 1 pending manual, got %+v", verifyEnv.Data.Counts)
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "acceptance", "--session", sessionID, "--tributary", tribID, "--json",
	}, &out, svc); err != nil {
		t.Fatalf("wb acceptance inspect failed: %v", err)
	}
	inspectEnv := decodeSingleEnvelope[app.AcceptanceView](t, out.Bytes())
	if !inspectEnv.OK || inspectEnv.Data == nil || inspectEnv.Data.SpecVersion != 1 || !strings.Contains(inspectEnv.Data.Summary, "规约 v1") {
		t.Fatalf("unexpected inspect envelope: %s", out.String())
	}

	var headRef string
	for _, item := range inspectEnv.Data.Table.Items {
		if item.CriterionID == "head" {
			headRef = item.EvidenceRef
		}
	}
	if headRef == "" {
		t.Fatalf("expected non-empty evidence ref for head criterion: %+v", inspectEnv.Data.Table.Items)
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "acceptance", "--session", sessionID, "--tributary", tribID,
	}, &out, svc); err != nil {
		t.Fatalf("wb acceptance human inspect failed: %v", err)
	}
	human := out.String()
	for _, needle := range []string{"head", "command", "passed", "pending_manual", "规约 v1", headRef, "证据"} {
		if !strings.Contains(human, needle) {
			t.Fatalf("expected human acceptance output to contain %q, got:\n%s", needle, human)
		}
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "acceptance", "log",
		"--session", sessionID, "--tributary", tribID,
		"--criterion", "head", "--version", "1", "--candidate", headSHA, "--json",
	}, &out, svc); err != nil {
		t.Fatalf("wb acceptance log failed: %v", err)
	}
	logEnv := decodeSingleEnvelope[app.AcceptanceCriterionLogView](t, out.Bytes())
	if !logEnv.OK || logEnv.Data == nil || logEnv.Data.Status != "passed" || !strings.Contains(logEnv.Data.Stdout, headSHA) || len(logEnv.Data.Argv) == 0 {
		t.Fatalf("unexpected log envelope: %s", out.String())
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "sessions", "--id", sessionID, "--json",
	}, &out, svc); err != nil {
		t.Fatalf("wb sessions --id failed: %v", err)
	}
	sessionEnv := decodeSingleEnvelope[app.SessionView](t, out.Bytes())
	if !sessionEnv.OK || sessionEnv.Data == nil || len(sessionEnv.Data.Tributaries) != 1 || sessionEnv.Data.Tributaries[0].Acceptance == nil {
		t.Fatalf("expected session tributary acceptance summary, got %s", out.String())
	}
	if !strings.Contains(sessionEnv.Data.Tributaries[0].Acceptance.Label, "规约 v1") {
		t.Fatalf("unexpected tributary acceptance label: %+v", sessionEnv.Data.Tributaries[0].Acceptance)
	}

	out.Reset()
	if err := executeWithService([]string{"wb", "sessions", "--id", sessionID}, &out, svc); err != nil {
		t.Fatalf("wb sessions --id human failed: %v", err)
	}
	if !strings.Contains(out.String(), "验收：") || !strings.Contains(out.String(), "规约 v1") {
		t.Fatalf("expected human session output with acceptance label, got:\n%s", out.String())
	}
}

func TestWBAcceptanceJSONErrorPathsDoNotDuplicateStderr(t *testing.T) {
	svc, _, _, sessionID, tribID := makeAcceptanceCLIFixture(t)

	var out, errOut bytes.Buffer
	code := runCLIWithService([]string{"wb", "acceptance", "--json"}, &out, &errOut, svc)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d", code)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected no stderr duplicate for --json error, got %q", errOut.String())
	}
	errEnv := decodeSingleEnvelope[any](t, out.Bytes())
	if errEnv.OK || errEnv.Error == nil || errEnv.Error.Code != "input" {
		t.Fatalf("unexpected error envelope: %s", out.String())
	}

	out.Reset()
	errOut.Reset()
	code = runCLIWithService([]string{
		"wb", "acceptance", "bogus", "--session", sessionID, "--tributary", tribID, "--json",
	}, &out, &errOut, svc)
	if code != 1 {
		t.Fatalf("expected exit code 1 for unknown action, got %d", code)
	}
	if errOut.Len() != 0 {
		t.Fatalf("expected no stderr duplicate for unknown action --json, got %q", errOut.String())
	}
	errEnv = decodeSingleEnvelope[any](t, out.Bytes())
	if errEnv.OK || errEnv.Error == nil || errEnv.Error.Code != "input" {
		t.Fatalf("unexpected unknown action envelope: %s", out.String())
	}

	out.Reset()
	if err := executeWithService([]string{
		"wb", "acceptance", "--session", "bad/id", "--tributary", tribID, "--json",
	}, &out, svc); err == nil {
		t.Fatal("expected invalid session id to fail")
	} else {
		var silent silentExitError
		if !errors.As(err, &silent) {
			t.Fatalf("expected silentExitError for JSON error path, got %v", err)
		}
	}
	errEnv = decodeSingleEnvelope[any](t, out.Bytes())
	if errEnv.OK || errEnv.Error == nil || errEnv.Error.Code != "input" {
		t.Fatalf("unexpected invalid session envelope: %s", out.String())
	}
}
