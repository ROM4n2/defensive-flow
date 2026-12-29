package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWBGuardJSONEnvelope(t *testing.T) {
	t.Setenv("DFS_FLOW_CONFIG_DIR", filepath.Join(t.TempDir(), "cfg"))
	sessionsDir := t.TempDir()
	svc := app.NewServiceWithDeps(app.Dependencies{SessionsDir: sessionsDir})

	// 错误路径：缺参仍输出单个合法 Envelope v1，无 stderr 重复文本。
	var errOut bytes.Buffer
	err := runWorkbenchCLI(context.Background(), []string{"guard", "--json"}, &errOut, svc)
	if err == nil {
		t.Fatal("expected error for missing flags")
	}
	var errEnv app.Envelope[app.GuardStateView]
	if uErr := json.Unmarshal(errOut.Bytes(), &errEnv); uErr != nil {
		t.Fatalf("invalid error envelope JSON: %v\nraw=%s", uErr, errOut.String())
	}
	if errEnv.ProtocolVersion != app.ProtocolVersion || errEnv.OK || errEnv.Error == nil {
		t.Fatalf("unexpected error envelope: %+v", errEnv)
	}

	// 错误路径：不存在的会话。
	var missOut bytes.Buffer
	err = runWorkbenchCLI(context.Background(), []string{"guard", "--session", "missing-sess", "--tributary", "missing-trib", "--json"}, &missOut, svc)
	if err == nil {
		t.Fatal("expected error for nonexistent session")
	}
	var missEnv app.Envelope[app.GuardStateView]
	if uErr := json.Unmarshal(missOut.Bytes(), &missEnv); uErr != nil {
		t.Fatalf("invalid error envelope for missing session: %v\nraw=%s", uErr, missOut.String())
	}
	if missEnv.ProtocolVersion != app.ProtocolVersion || missEnv.OK || missEnv.Command != "wb guard" {
		t.Fatalf("unexpected missing envelope: %+v", missEnv)
	}
	if strings.Count(missOut.String(), `"protocol_version"`) != 1 {
		t.Fatalf("expected exactly one JSON envelope, got: %s", missOut.String())
	}

	// 成功路径：创建真实会话与支流后读取 wb guard --json。
	repo, _ := makeCLIRepo(t)
	created, err := svc.CreateSession(context.Background(), app.CreateSessionRequest{Repo: repo, Title: "Guard CLI"})
	if err != nil {
		t.Fatal(err)
	}
	tribID := "trib-cli-ok"
	tribDir := filepath.Join(sessionsDir, created.Session.ID, "tributaries", tribID)
	if err := os.MkdirAll(tribDir, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := `{"schema_version":1,"id":"trib-cli-ok","session_id":"` + created.Session.ID + `","title":"Guard OK","status":"idle"}`
	if err := os.WriteFile(filepath.Join(tribDir, "tributary.json"), []byte(meta), 0o600); err != nil {
		t.Fatal(err)
	}
	var okOut bytes.Buffer
	if err := runWorkbenchCLI(context.Background(), []string{"guard", "--session", created.Session.ID, "--tributary", tribID, "--json"}, &okOut, svc); err != nil {
		t.Fatalf("wb guard success path failed: %v\nraw=%s", err, okOut.String())
	}
	var okEnv app.Envelope[app.GuardStateView]
	if uErr := json.Unmarshal(okOut.Bytes(), &okEnv); uErr != nil {
		t.Fatalf("invalid success envelope JSON: %v\nraw=%s", uErr, okOut.String())
	}
	if !okEnv.OK || okEnv.Data == nil || okEnv.Data.TributaryID != tribID || okEnv.Data.PolicyVersion == "" {
		t.Fatalf("unexpected success envelope: %+v", okEnv)
	}
	if strings.Count(okOut.String(), `"protocol_version"`) != 1 {
		t.Fatalf("expected single JSON envelope on success, got: %s", okOut.String())
	}
}
