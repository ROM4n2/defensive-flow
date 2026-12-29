package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWBHandoffJSONEnvelopeAndReadOnlyPreview(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	sessionsDir := t.TempDir()
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})

	// 缺参返回单个合法 Envelope v1。
	var errOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{"handoff", "preview", "--json"}, &errOut, svc); err == nil {
		t.Fatal("expected error for missing flags")
	}
	var errEnv app.Envelope[app.PreviewHandoffResult]
	if uErr := json.Unmarshal(errOut.Bytes(), &errEnv); uErr != nil {
		t.Fatalf("invalid error envelope JSON: %v\nraw=%s", uErr, errOut.String())
	}
	if errEnv.ProtocolVersion != app.ProtocolVersion || errEnv.OK || errEnv.Error == nil || strings.Count(errOut.String(), `"protocol_version"`) != 1 {
		t.Fatalf("unexpected error envelope: %+v raw=%s", errEnv, errOut.String())
	}

	repo, headSHA := makeCLIRepo(t)
	created, err := svc.CreateSession(context.Background(), app.CreateSessionRequest{Repo: repo, Title: "Handoff CLI"})
	if err != nil {
		t.Fatal(err)
	}
	tribID := "trib-ho-cli"
	tribDir := filepath.Join(sessionsDir, created.Session.ID, "tributaries", tribID)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{"schema_version":1,"id":"` + tribID + `","session_id":"` + created.Session.ID + `","title":"Handoff CLI Task","status":"completed","latest_commit_sha":"` + headSHA + `","current_attempt_id":"att-1","current_attempt_seq":1}`
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}

	offlinePath := filepath.Join(t.TempDir(), "exported.json")
	var expOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{
		"handoff", "export",
		"--session", created.Session.ID,
		"--tributary", tribID,
		"--kind", "executor_handoff",
		"--target-role", "builder",
		"--scope", "internal/app",
		"--goal", "cli export goal",
		"--out", offlinePath,
		"--json",
	}, &expOut, svc); err != nil {
		t.Fatalf("wb handoff export failed: %v\nraw=%s", err, expOut.String())
	}
	var expEnv app.Envelope[app.ExportHandoffResult]
	if uErr := json.Unmarshal(expOut.Bytes(), &expEnv); uErr != nil {
		t.Fatalf("invalid export envelope: %v", uErr)
	}
	if !expEnv.OK || expEnv.Data == nil || expEnv.Data.Envelope.HandoffID == "" {
		t.Fatalf("unexpected export envelope: %+v", expEnv)
	}
	hoID := expEnv.Data.Envelope.HandoffID

	// 只读 preview 前后校验目录快照零变化。
	beforeRaw, _ := os.ReadFile(expEnv.Data.Path)
	beforeSum := sha256.Sum256(beforeRaw)
	var preOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{
		"handoff", "preview",
		"--session", created.Session.ID,
		"--tributary", tribID,
		"--id", hoID,
		"--json",
	}, &preOut, svc); err != nil {
		t.Fatalf("wb handoff preview failed: %v\nraw=%s", err, preOut.String())
	}
	var preEnv app.Envelope[app.PreviewHandoffResult]
	if uErr := json.Unmarshal(preOut.Bytes(), &preEnv); uErr != nil {
		t.Fatalf("invalid preview envelope: %v", uErr)
	}
	if !preEnv.OK || preEnv.Data == nil || !preEnv.Data.Preview.RequiresExplicitApproval {
		t.Fatalf("unexpected preview envelope: %+v", preEnv)
	}
	afterRaw, _ := os.ReadFile(expEnv.Data.Path)
	afterSum := sha256.Sum256(afterRaw)
	if hex.EncodeToString(beforeSum[:]) != hex.EncodeToString(afterSum[:]) {
		t.Fatal("preview mutated envelope file")
	}

	// list 返回 1 条信封且账本为空。
	var listOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{
		"handoff", "list",
		"--session", created.Session.ID,
		"--tributary", tribID,
		"--json",
	}, &listOut, svc); err != nil {
		t.Fatalf("wb handoff list failed: %v\nraw=%s", err, listOut.String())
	}
	var listEnv app.Envelope[app.ListHandoffsResult]
	if uErr := json.Unmarshal(listOut.Bytes(), &listEnv); uErr != nil {
		t.Fatalf("invalid list envelope: %v", uErr)
	}
	if !listEnv.OK || listEnv.Data == nil || len(listEnv.Data.Envelopes) != 1 || len(listEnv.Data.Ledger.Acceptances) != 0 {
		t.Fatalf("unexpected list envelope: %+v", listEnv)
	}

	// 未确认 accept 必须返回错误 Envelope v1 且无重复 JSON。
	var accOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{
		"handoff", "accept",
		"--session", created.Session.ID,
		"--tributary", tribID,
		"--id", hoID,
		"--json",
	}, &accOut, svc); err == nil {
		t.Fatal("expected unconfirmed accept to fail")
	}
	var accEnv app.Envelope[app.AcceptHandoffResult]
	if uErr := json.Unmarshal(accOut.Bytes(), &accEnv); uErr != nil {
		t.Fatalf("invalid accept error envelope: %v\nraw=%s", uErr, accOut.String())
	}
	if accEnv.ProtocolVersion != app.ProtocolVersion || accEnv.OK || accEnv.Error == nil || strings.Count(accOut.String(), `"protocol_version"`) != 1 {
		t.Fatalf("unexpected accept error envelope: %+v raw=%s", accEnv, accOut.String())
	}
}
