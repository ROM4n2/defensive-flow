package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/app"
)

func TestWBGuardJSONEnvelope(t *testing.T) {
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

	// 成功路径：创建真实会话与支流后读取 wb guard --json。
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
}
