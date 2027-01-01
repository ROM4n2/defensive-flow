package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ROM4n2/defensive-flow/internal/workspace"
)

func TestListExternalSessionsFiltersByRepoAndAttaches(t *testing.T) {
	origHome := externalSessionHomeDir
	fakeHome := t.TempDir()
	externalSessionHomeDir = func() (string, error) { return fakeHome, nil }
	t.Cleanup(func() { externalSessionHomeDir = origHome })

	targetRepo := t.TempDir()
	otherRepo := t.TempDir()

	// 1. Codex session (matching targetRepo with Windows \\?\ prefix, oversized >70KB line, malformed line, and session_index.jsonl title).
	codexDir := filepath.Join(fakeHome, ".codex", "sessions", "2027", "01", "01")
	if err := os.MkdirAll(codexDir, 0o700); err != nil {
		t.Fatal(err)
	}
	hugeLine := `{"type":"response_item","payload":{"role":"developer","content":"` + strings.Repeat("A", 72*1024) + `"}}`
	codexTarget := strings.Join([]string{
		`{not-valid-json`,
		`{"timestamp":"2027-01-01T10:00:00Z","type":"session_meta","payload":{"id":"codex-sess-001","cwd":` + jsonQuote(`\\?\`+targetRepo) + `,"timestamp":"2027-01-01T10:00:00Z"}}`,
		hugeLine,
		`{"timestamp":"2027-01-01T10:00:05Z","type":"event_msg","payload":{"type":"user_message","message":"原始用户提问"}}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-match.jsonl"), []byte(codexTarget), 0o600); err != nil {
		t.Fatal(err)
	}
	codexIdx := `{"id":"codex-sess-001","thread_name":"修复 Windows 路径规范化问题","updated_at":"2027-01-01T12:30:00Z"}` + "\n"
	if err := os.WriteFile(filepath.Join(fakeHome, ".codex", "session_index.jsonl"), []byte(codexIdx), 0o600); err != nil {
		t.Fatal(err)
	}
	codexOther := `{"timestamp":"2027-01-01T11:00:00Z","type":"session_meta","payload":{"id":"codex-other","cwd":` + jsonQuote(otherRepo) + `,"timestamp":"2027-01-01T11:00:00Z"}}`
	if err := os.WriteFile(filepath.Join(codexDir, "rollout-other.jsonl"), []byte(codexOther), 0o600); err != nil {
		t.Fatal(err)
	}

	// 2. Claude Code session (matching targetRepo, oversized >70KB line skipped before user message, array content).
	claudeDir := filepath.Join(fakeHome, ".claude", "projects", "target-repo")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	claudeHuge := `{"type":"assistant","sessionId":"claude-sess-002","cwd":` + jsonQuote(targetRepo) + `,"blob":"` + strings.Repeat("B", 72*1024) + `"}`
	claudeTarget := strings.Join([]string{
		`{"type":"mode","mode":"normal","sessionId":"claude-sess-002"}`,
		claudeHuge,
		`{"type":"user","sessionId":"claude-sess-002","cwd":` + jsonQuote(targetRepo) + `,"timestamp":"2027-01-01T12:00:00Z","message":{"role":"user","content":[{"type":"text","text":"梳理外部会话扫描契约"}]}}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(claudeDir, "claude-sess-002.jsonl"), []byte(claudeTarget), 0o600); err != nil {
		t.Fatal(err)
	}

	// 3. CodeBuddy session (matching targetRepo, ai-title + rollback file skipped).
	cbDir := filepath.Join(fakeHome, ".codebuddy", "projects", "target-repo")
	if err := os.MkdirAll(cbDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cbTarget := strings.Join([]string{
		`{"type":"message","sessionId":"cb-sess-003","cwd":` + jsonQuote(targetRepo) + `,"timestamp":1798804800000}`,
		`{"type":"ai-title","sessionId":"cb-sess-003","cwd":` + jsonQuote(targetRepo) + `,"title":"CodeBuddy 补齐只读列表"}`,
	}, "\n")
	cbFile := filepath.Join(cbDir, "cb-sess-003.jsonl")
	if err := os.WriteFile(cbFile, []byte(cbTarget), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cbDir, "cb-sess-003.file-rollback.ndjson"), []byte(`{"type":"ai-title","sessionId":"ignored"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	svc := NewServiceWithDeps(Dependencies{
		SessionsDir: filepath.Join(t.TempDir(), "sessions"),
		Workspaces:  &stubForkWorkspaceMgr{inspectRes: workspace.RepoHead{Root: targetRepo, Branch: "main", Clean: true}},
		Sessions:    &fakeACPForkRuntime{},
		IndexStore:  NewFileRunIndexStore(filepath.Join(t.TempDir(), "index.json")),
		AgentStore:  NewFileAgentConfigStore(filepath.Join(t.TempDir(), "agents.json")),
		DiagLog:     NewFileDiagLogStore(filepath.Join(t.TempDir(), "diag.jsonl")),
	})
	res, err := svc.ListExternalSessions(context.Background(), ListExternalSessionsRequest{Repo: targetRepo})
	if err != nil {
		t.Fatalf("ListExternalSessions failed: %v", err)
	}
	if len(res.Sessions) != 3 {
		t.Fatalf("expected 3 external sessions, got %d: %+v", len(res.Sessions), res.Sessions)
	}
	// Verify descending timestamp order: Claude (12:00Z) > Codex (10:00Z) / CodeBuddy (2027-01-01T12:00:00Z = 1798804800000ms).
	seenSources := map[string]ExternalSessionItem{}
	for _, it := range res.Sessions {
		seenSources[it.Source] = it
	}
	if got := seenSources["codex"]; got.RemoteSessionID != "codex-sess-001" || !strings.Contains(got.Title, "修复 Windows 路径规范化问题") {
		t.Fatalf("unexpected codex item: %+v", got)
	}
	if got := seenSources["claude"]; got.RemoteSessionID != "claude-sess-002" || got.Title != "梳理外部会话扫描契约" {
		t.Fatalf("unexpected claude item: %+v", got)
	}
	if got := seenSources["codebuddy"]; got.RemoteSessionID != "cb-sess-003" || got.Title != "CodeBuddy 补齐只读列表" || got.ProfileID != "codebuddy-acp" {
		t.Fatalf("unexpected codebuddy item: %+v", got)
	}

	// Verify one-click attach via existing AttachRemoteACPSession keeps external file untouched.
	origStat, err := os.Stat(cbFile)
	if err != nil {
		t.Fatal(err)
	}
	attached, err := svc.AttachRemoteACPSession(context.Background(), AttachRemoteACPSessionRequest{
		Repo:            targetRepo,
		ProfileID:       seenSources["codebuddy"].ProfileID,
		RemoteSessionID: seenSources["codebuddy"].RemoteSessionID,
		Title:           seenSources["codebuddy"].Title,
	})
	if err != nil {
		t.Fatalf("AttachRemoteACPSession failed: %v", err)
	}
	if attached.Session.ProviderSessionID != "cb-sess-003" || attached.Session.ProfileID != "codebuddy-acp" {
		t.Fatalf("unexpected attached session: %+v", attached.Session)
	}
	if attached.Session.MessageCount != 1 || len(attached.Messages) != 1 || !strings.Contains(attached.Messages[0].Content, "cb-sess-003") {
		t.Fatalf("expected attached session resume notice message, got count=%d msgs=%+v", attached.Session.MessageCount, attached.Messages)
	}
	if res.Sessions[0].Source != "codex" {
		t.Fatalf("expected codex session_index updated_at (12:30Z) to sort first, got %+v", res.Sessions[0])
	}
	afterStat, err := os.Stat(cbFile)
	if err != nil {
		t.Fatal(err)
	}
	if afterStat.Size() != origStat.Size() || !afterStat.ModTime().Equal(origStat.ModTime()) {
		t.Fatalf("external file was modified during scan/attach")
	}
}

func jsonQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	return `"` + r.Replace(s) + `"`
}
